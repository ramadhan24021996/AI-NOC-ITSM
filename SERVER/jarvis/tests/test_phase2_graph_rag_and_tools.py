"""
Unit tests for Phase 2 JARVIS Core:
  1. GraphRAGEngine (2-hop Knowledge Graph traversal + RAG 2.0 enrichment)
  2. JarvisToolRegistry (15 tools including 5 new Phase 2 tools)
  3. AgenticDispatcher execution of all 5 new tools + Rule #6 governance enforcement
"""
from dataclasses import dataclass, field
from typing import Any, Dict, Optional
import unittest

from SERVER.contracts.schemas import StructuredActionContext
from SERVER.jarvis.agentic.agentic_dispatcher import AgenticDispatcher
from SERVER.jarvis.agentic.tool_registry import JarvisToolRegistry
from SERVER.jarvis.knowledge.graph_rag_engine import GraphRAGEngine


@dataclass
class _MockBridgeResp:
    success: bool
    data: Any = field(default_factory=dict)
    summary: str = ""
    error: Optional[str] = None


class _MockNOCBridge:
    def __init__(self, responses: Dict[str, _MockBridgeResp]):
        self._responses = responses
        self.calls = []

    def _get(self, path: str, params=None) -> _MockBridgeResp:
        self.calls.append(path)
        for prefix, resp in self._responses.items():
            if path.startswith(prefix):
                return resp
        return _MockBridgeResp(success=False, data=None, error="not found")


class _MockRuntime:
    def __init__(self, noc_bridge):
        self.noc_bridge = noc_bridge


class TestPhase2GraphRAGAndTools(unittest.TestCase):
    def _sample_graph_resp(self) -> _MockBridgeResp:
        return _MockBridgeResp(
            success=True,
            data={
                "metrics": {"nodes": 5, "relationships": 4, "critical": 2},
                "nodes": [
                    {"id": "gw-1", "label": "Gateway-Site1", "group": "network"},
                    {"id": "sw-1", "label": "Core-Switch-1", "group": "network"},
                    {"id": "pc-1", "label": "KASIR-01", "group": "device"},
                    {"id": "pr-1", "label": "Printer-Kasir-01", "group": "printer"},
                    {"id": "db-1", "label": "PostgreSQL-Master", "group": "database"},
                ],
                "edges": [
                    {"from": "gw-1", "to": "sw-1"},
                    {"from": "sw-1", "to": "pc-1"},
                    {"from": "pc-1", "to": "pr-1"},
                    {"from": "db-1", "to": "gw-1"},
                ],
                "rca_path": [{"label": "Gateway-Site1"}, {"label": "Core-Switch-1"}, {"label": "KASIR-01"}],
            },
        )

    def _sample_rag_resp(self) -> _MockBridgeResp:
        return _MockBridgeResp(
            success=True,
            data={
                "status": "success",
                "results": [
                    {
                        "title": "SOP Restart Print Spooler & Cek Gateway",
                        "category": "SOP",
                        "similarity": 0.91,
                        "snippet": "Pastikan koneksi gateway normal sebelum restart service Spooler.",
                    }
                ],
            },
        )

    def test_tool_registry_has_15_tools_valid_gemini_schema(self):
        reg = JarvisToolRegistry()
        names = reg.get_tool_names()
        self.assertEqual(len(names), 15)
        for expected in (
            "graph_rag_diagnose",
            "simulate_blast_radius",
            "inspect_evidence_readiness",
            "query_nats_stream_health",
            "generate_postmortem_draft",
        ):
            self.assertIn(expected, names)

        cfg = reg.get_gemini_tool_config()
        decls = cfg["tools"][0]["function_declarations"]
        self.assertEqual(len(decls), 15)
        for d in decls:
            self.assertIn("name", d)
            self.assertIn("description", d)
            self.assertIn("parameters", d)
            self.assertEqual(d["parameters"]["type"], "object")

    def test_graph_rag_2hop_traversal_and_rag_enrichment(self):
        bridge = _MockNOCBridge({
            "/api/knowledge_graph": self._sample_graph_resp(),
            "/api/knowledge/rag/search": self._sample_rag_resp(),
        })
        engine = GraphRAGEngine(noc_bridge=bridge)
        res = engine.diagnose(query="printer macet", target_asset="Core-Switch-1")

        self.assertTrue(res.graph_available)
        self.assertTrue(res.rag_available)
        self.assertEqual(res.total_graph_nodes, 5)
        self.assertEqual(res.total_graph_edges, 4)
        self.assertIn("Gateway-Site1", res.upstream_dependencies)
        self.assertIn("PostgreSQL-Master", res.upstream_dependencies)  # hop-2 upstream
        self.assertIn("KASIR-01", res.downstream_blast_radius)
        self.assertIn("Printer-Kasir-01", res.downstream_blast_radius)  # hop-2 downstream
        self.assertEqual(len(res.rag_documents), 1)
        summary = res.format_summary()
        self.assertIn("Rule #6", summary)
        self.assertIn("SOP Restart Print Spooler", summary)

    def test_graph_rag_graceful_degradation_when_graph_down(self):
        bridge = _MockNOCBridge({
            "/api/knowledge/rag/search": self._sample_rag_resp(),
        })
        engine = GraphRAGEngine(noc_bridge=bridge)
        res = engine.diagnose(query="spooler error", target_asset="KASIR-01")
        self.assertFalse(res.graph_available)
        self.assertTrue(res.rag_available)
        self.assertEqual(len(res.rag_documents), 1)

    def test_dispatcher_all_5_new_tools_and_rule6(self):
        bridge = _MockNOCBridge({
            "/api/knowledge_graph": self._sample_graph_resp(),
            "/api/knowledge/rag/search": self._sample_rag_resp(),
            "/api/incidents/15/counterfactual": _MockBridgeResp(
                success=True,
                data={"summary": "Restart spooler berdampak 5 detik pada 1 printer kasir."},
            ),
            "/api/evidence_explorer/15": _MockBridgeResp(
                success=True,
                data={
                    "incident": {"status": "PENDING_VERIFICATION", "device_name": "KASIR-01"},
                    "evidences": [{"id": 1}],
                    "verification_gates": {
                        "execution_evidence": True,
                        "post_remediation_evidence": False,
                    },
                },
            ),
            "/api/evidence_explorer": _MockBridgeResp(
                success=True,
                data={
                    "readiness": {"status": "READY", "reason": "Bukti lengkap", "conflicts": 0, "missing": 0},
                    "stats": {"validated_pct": "95%"},
                },
            ),
            "/api/nats_subjects": _MockBridgeResp(
                success=True,
                data={
                    "nats_status": "CONNECTED",
                    "rtt_ms": 1.4,
                    "streams": [{"name": "TELEMETRY"}],
                    "subjects": [
                        {"subject": "agent.telemetry.>", "stream": "TELEMETRY", "messages": 12500},
                        {"subject": "chat.site.*.thread.*", "stream": "CHAT", "messages": 420},
                    ],
                },
            ),
            "/api/incidents/15/post_mortem": _MockBridgeResp(
                success=True,
                data={
                    "device_name": "KASIR-01",
                    "status": "IN_PROGRESS",
                    "root_cause": "Print Spooler hang akibat file corrupt",
                    "steps": ["Clear spooler queue", "Restart Spooler"],
                },
            ),
        })
        dispatcher = AgenticDispatcher(runtime_instance=_MockRuntime(bridge))

        # 1. graph_rag_diagnose
        ans1, ctx1 = dispatcher._execute_tool(
            "graph_rag_diagnose", {"query": "printer hang", "target_asset": "KASIR-01"}, "printer hang", {}, StructuredActionContext()
        )
        self.assertEqual(ctx1.action_taken, "GRAPH_RAG_DIAGNOSE")
        self.assertEqual(ctx1.execution_status, "SUCCESS")
        self.assertIn("Printer-Kasir-01", ans1)

        # 2. simulate_blast_radius
        ans2, ctx2 = dispatcher._execute_tool(
            "simulate_blast_radius", {"target_asset": "Core-Switch-1", "proposed_action": "REBOOT", "incident_id": "INC-15"}, "", {}, StructuredActionContext()
        )
        self.assertEqual(ctx2.action_taken, "SIMULATE_BLAST_RADIUS")
        self.assertEqual(ctx2.execution_status, "SUCCESS")
        self.assertIn("Simulasi Counterfactual Insiden #15", ans2)
        self.assertIn("Rule #6", ans2)

        # 3. inspect_evidence_readiness (incident specific — Rule #6 locked!)
        ans3, ctx3 = dispatcher._execute_tool(
            "inspect_evidence_readiness", {"incident_id": "15"}, "", {}, StructuredActionContext()
        )
        self.assertEqual(ctx3.action_taken, "INSPECT_EVIDENCE_READINESS")
        self.assertEqual(ctx3.execution_status, "SUCCESS")
        self.assertIn("PENDING_VERIFICATION", ans3)
        self.assertIn("post_remediation_evidence=BELUM ADA", ans3)

        # 4. query_nats_stream_health
        ans4, ctx4 = dispatcher._execute_tool(
            "query_nats_stream_health", {"filter_subject": "telemetry"}, "", {}, StructuredActionContext()
        )
        self.assertEqual(ctx4.action_taken, "QUERY_NATS_STREAM_HEALTH")
        self.assertEqual(ctx4.execution_status, "SUCCESS")
        self.assertIn("CONNECTED", ans4)
        self.assertIn("12,500", ans4)

        # 5. generate_postmortem_draft (Rule #6 draft warning)
        ans5, ctx5 = dispatcher._execute_tool(
            "generate_postmortem_draft", {"incident_id": "INC-15"}, "", {}, StructuredActionContext()
        )
        self.assertEqual(ctx5.action_taken, "GENERATE_POSTMORTEM_DRAFT")
        self.assertEqual(ctx5.execution_status, "SUCCESS")
        self.assertIn("PERINGATAN Rule #6", ans5)
        self.assertIn("KASIR-01", ans5)


if __name__ == "__main__":
    unittest.main()
