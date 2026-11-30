"""
SERVER.jarvis.knowledge.graph_rag_engine — JARVIS Phase 2 GraphRAG Engine
==========================================================================
Menggabungkan 2-hop Knowledge Graph topology traversal (upstream dependencies,
downstream blast radius, centrality, RCA propagation path) dengan pencarian
semantik RAG 2.0 (/api/knowledge/rag/search) agar JARVIS memahami dampak sistemik
lintas-aset, bukan hanya mencocokkan teks dokumen secara terisolasi.

Prinsip Desain:
  - Zero Hallucination: Seluruh node, edge, blast radius, dan dokumen SOP
    berasal dari respons live NOCBridge (tidak pernah mengarang topologi/SOP).
  - Graceful Degradation: Jika Knowledge Graph atau RAG sementara tidak
    tersedia, engine tetap mengembalikan hasil parsial yang valid.
  - Rule #6 Compliance: Tidak pernah mengklaim remediasi manual berhasil
    hanya karena SOP ditemukan di RAG.
"""
from __future__ import annotations

import logging
import urllib.parse
from collections import deque
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional, Set, Tuple

logger = logging.getLogger("jarvis.knowledge.graph_rag")


@dataclass
class GraphRAGResult:
    query: str
    target_entity: str = ""
    graph_available: bool = False
    rag_available: bool = False
    total_graph_nodes: int = 0
    total_graph_edges: int = 0
    matched_nodes: List[Dict[str, Any]] = field(default_factory=list)
    upstream_dependencies: List[str] = field(default_factory=list)
    downstream_blast_radius: List[str] = field(default_factory=list)
    rca_path: List[str] = field(default_factory=list)
    enriched_query: str = ""
    rag_documents: List[Dict[str, Any]] = field(default_factory=list)

    def to_dict(self) -> Dict[str, Any]:
        return {
            "query": self.query,
            "target_entity": self.target_entity,
            "graph_available": self.graph_available,
            "rag_available": self.rag_available,
            "total_graph_nodes": self.total_graph_nodes,
            "total_graph_edges": self.total_graph_edges,
            "matched_nodes": self.matched_nodes,
            "upstream_dependencies": self.upstream_dependencies,
            "downstream_blast_radius": self.downstream_blast_radius,
            "rca_path": self.rca_path,
            "enriched_query": self.enriched_query,
            "rag_documents": self.rag_documents,
        }

    def format_summary(self, max_docs: int = 3) -> str:
        lines: List[str] = []
        target_label = self.target_entity or (
            self.matched_nodes[0]["label"] if self.matched_nodes else "Sistem Enterprise"
        )
        lines.append(f"Hasil analisis GraphRAG untuk {target_label}:")

        if self.graph_available:
            if self.matched_nodes:
                up_txt = ", ".join(self.upstream_dependencies[:5]) if self.upstream_dependencies else "tidak ada (root/mandiri)"
                down_txt = ", ".join(self.downstream_blast_radius[:5]) if self.downstream_blast_radius else "0 aset terdampak langsung"
                lines.append(
                    f"Topologi Knowledge Graph ({self.total_graph_nodes} node, {self.total_graph_edges} relasi): "
                    f"dependensi upstream adalah {up_txt}; estimasi blast radius downstream ({len(self.downstream_blast_radius)} node) mencakup {down_txt}."
                )
            else:
                lines.append(
                    f"Knowledge Graph aktif ({self.total_graph_nodes} node, {self.total_graph_edges} relasi), "
                    f"namun entitas '{target_label}' belum memiliki relasi eksplisit."
                )
            if self.rca_path:
                lines.append(f"Jalur propagasi RCA aktif: {' -> '.join(self.rca_path[:5])}.")
        else:
            lines.append("Data Knowledge Graph sementara tidak tersedia; menggunakan pencarian RAG langsung.")

        if self.rag_documents:
            lines.append(f"Ditemukan {len(self.rag_documents)} referensi SOP/KB relevan di RAG 2.0:")
            for idx, doc in enumerate(self.rag_documents[:max_docs], 1):
                title = doc.get("title") or doc.get("name") or f"Dokumen #{idx}"
                cat = doc.get("category") or doc.get("source") or "KB"
                score = doc.get("similarity") or doc.get("score")
                match_pct = doc.get("match_pct")
                if isinstance(score, (int, float)) and score > 0:
                    score_str = f" (skor {float(score):.2f})"
                elif isinstance(match_pct, (int, float)) and match_pct > 0:
                    score_str = f" (kecocokan {int(match_pct)}%)"
                else:
                    score_str = ""
                snippet = str(doc.get("snippet") or doc.get("content") or doc.get("description") or "").strip().replace("\n", " ")[:180]
                lines.append(f"{idx}. [{cat}] {title}{score_str}: {snippet}")
            lines.append(
                "Catatan tata kelola (Rule #6): ketersediaan SOP hanya menjadi panduan tindakan; "
                "status insiden tetap memerlukan bukti eksekusi dan telemetri pasca-remediasi."
            )
        else:
            lines.append("Belum ditemukan dokumen SOP/KB yang cocok di RAG untuk konteks ini.")

        return "\n".join(lines)


class GraphRAGEngine:
    """
    Phase 2 GraphRAG Engine — menggabungkan 2-hop Knowledge Graph traversal
    dengan pencarian RAG 2.0 melalui NOCBridge.
    """

    def __init__(self, noc_bridge: Any):
        self.noc_bridge = noc_bridge

    @staticmethod
    def _resp_ok(resp: Any) -> bool:
        return bool(resp and (getattr(resp, "success", False) or getattr(resp, "ok", False)))

    @staticmethod
    def _extract_graph_elements(raw: Any) -> Tuple[List[Dict[str, Any]], List[Dict[str, Any]], List[str]]:
        if not isinstance(raw, dict):
            return [], [], []
        graph_obj = raw.get("graph") if isinstance(raw.get("graph"), dict) else {}
        nodes = raw.get("nodes") or graph_obj.get("nodes") or []
        edges = raw.get("edges") or graph_obj.get("edges") or []
        raw_rca = raw.get("rca_path") or []
        rca_steps: List[str] = []
        if isinstance(raw_rca, list):
            for step in raw_rca:
                if isinstance(step, dict):
                    lbl = step.get("label") or step.get("node") or step.get("name") or step.get("title")
                    if lbl:
                        rca_steps.append(str(lbl).replace("\n", " ").strip())
                elif isinstance(step, str) and step.strip():
                    rca_steps.append(step.strip())
        return (
            nodes if isinstance(nodes, list) else [],
            edges if isinstance(edges, list) else [],
            rca_steps,
        )

    @staticmethod
    def _normalize_label(node: Dict[str, Any]) -> str:
        raw = node.get("label") or node.get("name") or node.get("id") or ""
        return str(raw).replace("\n", " ").strip()

    def _match_nodes(
        self,
        nodes: List[Dict[str, Any]],
        target_asset: str,
        query: str,
    ) -> List[Dict[str, Any]]:
        terms: List[str] = []
        if target_asset and target_asset.strip():
            terms.append(target_asset.strip().lower())
        # Ekstrak token bermakna (>= 3 karakter) dari query jika target_asset kosong
        if not terms and query:
            stopwords = {
                "yang", "dan", "atau", "dari", "pada", "untuk", "dengan", "cek", "analisa",
                "analisis", "apa", "kenapa", "bagaimana", "status", "tolong", "lihat",
                "blast", "radius", "dampak", "graph", "rag", "sop", "jika", "kalau",
            }
            for tok in query.replace(",", " ").replace("?", " ").split():
                clean = tok.strip().lower()
                if len(clean) >= 3 and clean not in stopwords:
                    terms.append(clean)

        exact: List[Dict[str, Any]] = []
        matched: List[Dict[str, Any]] = []
        seen: Set[str] = set()
        target_low = target_asset.strip().lower() if target_asset else ""
        for n in nodes:
            if not isinstance(n, dict):
                continue
            nid = str(n.get("id") or "")
            label = self._normalize_label(n)
            entry = {
                "id": nid,
                "label": label or nid,
                "group": str(n.get("group") or n.get("type") or "asset"),
            }
            if target_low and (nid.lower() == target_low or label.lower() == target_low):
                exact.append(entry)
                continue
            hay = f"{nid} {label} {n.get('group', '')} {n.get('type', '')}".lower()
            if any(t in hay for t in terms):
                if nid not in seen:
                    seen.add(nid)
                    matched.append(entry)
        return (exact or matched)[:5]

    def _traverse_2hop(
        self,
        start_ids: List[str],
        nodes: List[Dict[str, Any]],
        edges: List[Dict[str, Any]],
        max_hops: int = 2,
    ) -> Tuple[List[str], List[str]]:
        id_to_label: Dict[str, str] = {}
        for n in nodes:
            if isinstance(n, dict) and n.get("id") is not None:
                id_to_label[str(n["id"])] = self._normalize_label(n) or str(n["id"])

        downstream_adj: Dict[str, List[str]] = {}
        upstream_adj: Dict[str, List[str]] = {}
        for e in edges:
            if not isinstance(e, dict):
                continue
            src = str(e.get("from") or e.get("source") or "")
            dst = str(e.get("to") or e.get("target") or "")
            if not src or not dst:
                continue
            downstream_adj.setdefault(src, []).append(dst)
            upstream_adj.setdefault(dst, []).append(src)

        def bfs(adj: Dict[str, List[str]]) -> List[str]:
            visited: Set[str] = set(start_ids)
            queue: deque = deque((sid, 0) for sid in start_ids)
            found: List[str] = []
            while queue:
                curr, depth = queue.popleft()
                if depth >= max_hops:
                    continue
                for nxt in adj.get(curr, []):
                    if nxt not in visited:
                        visited.add(nxt)
                        found.append(id_to_label.get(nxt, nxt))
                        queue.append((nxt, depth + 1))
            return found

        return bfs(upstream_adj), bfs(downstream_adj)

    def fetch_topology_impact(self, target_asset: str = "", query: str = "") -> GraphRAGResult:
        res = GraphRAGResult(query=query, target_entity=target_asset.strip())
        if not self.noc_bridge or not hasattr(self.noc_bridge, "_get"):
            return res

        try:
            g_resp = self.noc_bridge._get("/api/knowledge_graph")
            if self._resp_ok(g_resp) and g_resp.data:
                nodes, edges, rca_steps = self._extract_graph_elements(g_resp.data)
                res.graph_available = True
                res.total_graph_nodes = len(nodes)
                res.total_graph_edges = len(edges)
                res.rca_path = rca_steps
                res.matched_nodes = self._match_nodes(nodes, target_asset, query)
                if res.matched_nodes:
                    start_ids = [m["id"] for m in res.matched_nodes]
                    up, down = self._traverse_2hop(start_ids, nodes, edges, max_hops=2)
                    res.upstream_dependencies = up
                    res.downstream_blast_radius = down
        except Exception as e:
            logger.warning("[GraphRAGEngine] Knowledge Graph fetch failed (non-fatal): %s", e)

        return res

    def _search_rag(self, q: str) -> Tuple[bool, List[Dict[str, Any]]]:
        if not self.noc_bridge or not hasattr(self.noc_bridge, "_get"):
            return False, []
        for path, params in (
            ("/api/knowledge/rag/search", {"q": q, "category": "ALL"}),
            ("/api/rag/search", {"q": q}),
        ):
            try:
                r_resp = self.noc_bridge._get(path, params=params)
                if self._resp_ok(r_resp) and r_resp.data is not None:
                    raw = r_resp.data
                    docs = raw if isinstance(raw, list) else (raw.get("results") or raw.get("documents") or [])
                    if isinstance(docs, list):
                        return True, docs
            except Exception as e:
                logger.debug("[GraphRAGEngine] RAG search path %s failed: %s", path, e)
        return False, []

    def diagnose(self, query: str, target_asset: str = "") -> GraphRAGResult:
        """
        Jalankan GraphRAG penuh:
          1. Traversal 2-hop pada Knowledge Graph untuk target_asset / entitas query.
          2. Enrich query RAG dengan konteks topologi (node terdampak & upstream).
          3. Ambil dokumen SOP/KB dari RAG 2.0 (fallback ke query asli jika hasil kosong).
        """
        res = self.fetch_topology_impact(target_asset=target_asset, query=query)

        # Bangun query yang diperkaya konteks topologi
        extra_terms: List[str] = []
        if res.target_entity and res.target_entity.lower() not in query.lower():
            extra_terms.append(res.target_entity)
        for dep in (res.upstream_dependencies[:2] + res.downstream_blast_radius[:1]):
            if dep and dep.lower() not in query.lower():
                extra_terms.append(dep)

        enriched = f"{query} {' '.join(extra_terms)}".strip() if extra_terms else query.strip()
        res.enriched_query = enriched

        rag_ok, docs = self._search_rag(enriched)
        if not docs and enriched != query.strip():
            rag_ok_fb, docs_fb = self._search_rag(query.strip())
            rag_ok = rag_ok or rag_ok_fb
            docs = docs_fb

        res.rag_available = rag_ok
        res.rag_documents = docs[:5]
        return res
