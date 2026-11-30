from __future__ import annotations

import hashlib
import json
import logging
import os
import re
import time
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional

logger = logging.getLogger("jarvis.memory.episodic")


# ─── File-based Episodic Memory (Production-safe tanpa DB dependency) ─────────
# Persistent ke JSON file di disk — sinkron dengan PostgreSQL jika tersedia

_MEMORY_DIR = os.path.join(
    os.path.dirname(os.path.abspath(__file__)),
    "..", "..", "..", "auto_generated_sops", ".episodic_memory"
)


def _safe_json_key(s: str) -> str:
    return re.sub(r"[^a-zA-Z0-9_\-]", "_", str(s))[:80]


@dataclass
class MemoryEntry:
    key: str
    value: str
    confidence: float = 0.8
    access_count: int = 0
    created_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())
    updated_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())
    expires_at: Optional[str] = None


@dataclass
class DeviceHistory:
    device_id: str
    incident_count: int = 0
    last_incident: str = ""
    last_action: str = ""
    common_issue: str = ""
    updated_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())


@dataclass
class OperatorProfile:
    operator_id: str
    preferred_brevity: str = "NORMAL"  # SHORT | NORMAL | DETAILED
    preferred_language: str = "ID"     # ID | EN | MIXED
    last_device: str = ""
    last_incident: str = ""
    session_count: int = 0
    updated_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())




class EpisodicMemory:
    """
    JARVIS Cross-Session Episodic Memory.
    Persisten ke JSON file + optional PostgreSQL sync.
    """

    def __init__(self, db_conn: Optional[Any] = None):
        import os as _os
        import re as _re
        self._re = _re
        self._db = db_conn
        self._memory_dir = os.path.abspath(_MEMORY_DIR)
        os.makedirs(self._memory_dir, exist_ok=True)
        self._devices_file = os.path.join(self._memory_dir, "device_history.json")
        self._operators_file = os.path.join(self._memory_dir, "operator_profiles.json")
        self._facts_file = os.path.join(self._memory_dir, "facts.json")

        self._devices: Dict[str, Dict] = self._load(self._devices_file)
        self._operators: Dict[str, Dict] = self._load(self._operators_file)
        self._facts: Dict[str, Dict] = self._load(self._facts_file)

        logger.info("[EpisodicMemory] Loaded: %d devices, %d operators, %d facts",
                    len(self._devices), len(self._operators), len(self._facts))

    def _load(self, path: str) -> Dict:
        if not os.path.exists(path):
            return {}
        try:
            with open(path, "r", encoding="utf-8") as f:
                return json.load(f)
        except Exception:
            return {}

    def _save(self, path: str, data: Dict) -> None:
        try:
            with open(path, "w", encoding="utf-8") as f:
                json.dump(data, f, indent=2, ensure_ascii=False)
        except Exception as e:
            logger.warning("[EpisodicMemory] Save error: %s", e)

    def _sync_to_db(self, table: str, payload: Dict[str, Any]) -> bool:
        """
        Optional PostgreSQL/DB adapter sync (ADR-005 compliant: delegates to service layer).
        Gracefully degrades to JSON-only persistence when db_conn is None.
        """
        if self._db is None:
            return False
        try:
            from SERVER.python_ai_core.services.shift_forensic_db_helper import sync_episodic_record
            return sync_episodic_record(self._db, table, payload)
        except Exception as db_err:
            logger.debug("[EpisodicMemory] Optional DB sync skipped: %s", db_err)
        return False

    # ─── Device History ────────────────────────────────────────────────────────

    def record_device_incident(self, device_id: str, action: str, issue_type: str = "") -> None:
        """Catat insiden device. Akumulasi dari semua session."""
        key = str(device_id).upper().strip()
        now = datetime.now(timezone.utc).isoformat()
        if key not in self._devices:
            self._devices[key] = {
                "device_id": key, "incident_count": 0,
                "last_action": "", "last_incident": now, "common_issue": issue_type
            }
        self._devices[key]["incident_count"] = self._devices[key].get("incident_count", 0) + 1
        self._devices[key]["last_action"] = action
        self._devices[key]["last_incident"] = now
        if issue_type:
            self._devices[key]["common_issue"] = issue_type
        self._save(self._devices_file, self._devices)
        self._sync_to_db("episodic_memory", self._devices[key])
        logger.debug("[EpisodicMemory] Device %s: incident_count=%d", key, self._devices[key]["incident_count"])

    def get_device_context(self, device_id: str) -> Optional[str]:
        """
        Recall: Apa yang JARVIS ingat tentang device ini.
        Return: Ringkasan kontekstual untuk diinjeksi ke respons.
        """
        key = str(device_id).upper().strip()
        if key not in self._devices:
            return None
        d = self._devices[key]
        count = d.get("incident_count", 0)
        last_action = d.get("last_action", "")
        common_issue = d.get("common_issue", "")

        if count == 0:
            return None

        from random import choice
        templates = [
            f"(Catatan: {key} sudah {count}x insiden. Terakhir: {last_action})",
            f"(FYI: saya ingat {key} pernah {count}x ada masalah.)",
            f"({key} sudah {count}x insiden terdaftar dalam memori saya.)",
        ]
        base = choice(templates)
        if common_issue and count >= 3:
            base += f" Pola utama: {common_issue}."
        return base

    def get_device_risk_level(self, device_id: str) -> str:
        """Return HIGH/MEDIUM/LOW berdasarkan history insiden."""
        key = str(device_id).upper().strip()
        if key not in self._devices:
            return "LOW"
        count = self._devices[key].get("incident_count", 0)
        if count >= 5:
            return "HIGH"
        elif count >= 2:
            return "MEDIUM"
        return "LOW"

    # ─── Operator Profiles ────────────────────────────────────────────────────

    def update_operator_preference(self, operator_id: str, preference_key: str, value: str) -> None:
        """
        Simpan preferensi operator berdasarkan pola interaksi.
        Contoh: brevity=SHORT jika operator sering menginterupsi respons panjang.
        """
        key = str(operator_id).lower().strip()
        if key not in self._operators:
            self._operators[key] = {
                "operator_id": key,
                "preferred_brevity": "NORMAL",
                "preferred_language": "ID",
                "last_device": "",
                "last_incident": "",
                "session_count": 0,
            }
        self._operators[key][preference_key] = value
        self._operators[key]["updated_at"] = datetime.now(timezone.utc).isoformat()
        self._save(self._operators_file, self._operators)

    def get_operator_context(self, operator_id: str) -> Dict[str, str]:
        """Recall operator context untuk adaptive communication."""
        key = str(operator_id).lower().strip()
        default = {
            "preferred_brevity": "NORMAL",
            "preferred_language": "ID",
            "last_device": "",
            "last_incident": "",
        }
        if key not in self._operators:
            return default
        return {**default, **self._operators[key]}

    def record_session_interaction(self, operator_id: str, device: str = "", incident: str = "") -> None:
        """Update last known context untuk operator."""
        key = str(operator_id).lower().strip()
        if key not in self._operators:
            self._operators[key] = {"operator_id": key, "session_count": 0}
        if device:
            self._operators[key]["last_device"] = device
        if incident:
            self._operators[key]["last_incident"] = incident
        self._operators[key]["session_count"] = self._operators[key].get("session_count", 0) + 1
        self._operators[key]["updated_at"] = datetime.now(timezone.utc).isoformat()
        self._save(self._operators_file, self._operators)

    def infer_and_update_operator_preferences(
        self, operator_id: str, query_text: str, barge_in: bool = False
    ) -> Dict[str, Any]:
        """
        Adaptive Operator Profiling (Pilar 2):
        Secara otomatis mempelajari preferensi gaya bicara operator (SHORT / NORMAL / DETAILED)
        dan bahasa (ID / EN / MIXED) dari interaksi suara maupun frekuensi barge-in.
        """
        key = str(operator_id or "voice_user").lower().strip()
        if key not in self._operators:
            self._operators[key] = {
                "operator_id": key,
                "preferred_brevity": "NORMAL",
                "preferred_language": "ID",
                "last_device": "",
                "last_incident": "",
                "session_count": 0,
                "barge_in_count": 0,
            }
        profile = self._operators[key]
        q_low = (query_text or "").lower()

        if barge_in:
            profile["barge_in_count"] = int(profile.get("barge_in_count", 0)) + 1
            if profile["barge_in_count"] >= 2:
                profile["preferred_brevity"] = "SHORT"

        if any(w in q_low for w in ("singkat saja", "ringkas saja", "to the point", "langsung inti", "jangan panjang")):
            profile["preferred_brevity"] = "SHORT"
        elif any(w in q_low for w in ("jelaskan detail", "secara detail", "rincian lengkap", "analisis mendalam", "jelaskan lengkap")):
            profile["preferred_brevity"] = "DETAILED"
        elif any(w in q_low for w in ("mode normal", "gaya normal")):
            profile["preferred_brevity"] = "NORMAL"

        # Deteksi preferensi bahasa
        en_markers = ("what is", "how many", "check status", "show me", "why is", "please explain")
        id_markers = ("berapa", "apakah", "kenapa", "jelaskan", "bagaimana", "tolong cek")
        has_en = any(m in q_low for m in en_markers)
        has_id = any(m in q_low for m in id_markers)
        if has_en and has_id:
            profile["preferred_language"] = "MIXED"
        elif has_en:
            profile["preferred_language"] = "EN"
        elif has_id:
            profile["preferred_language"] = "ID"

        profile["updated_at"] = datetime.now(timezone.utc).isoformat()
        self._save(self._operators_file, self._operators)
        return profile

    def record_voice_feedback(
        self,
        operator_id: str,
        feedback_text: str,
        target_device: str = "",
        target_incident: str = "",
        is_positive: bool = True,
        correction_note: str = "",
    ) -> Dict[str, Any]:
        """
        Simpan umpan balik / koreksi lisan operator (Pilar 4: Voice RLHF / DPO)
        ke Episodic Facts dan sinkronkan ke DB feedback_history bila tersedia.
        """
        fact_key = f"voice_feedback:{target_device or target_incident or operator_id}:{int(time.time())}"
        summary_val = (
            f"[{'POSITIVE' if is_positive else 'CORRECTION'}] "
            f"op={operator_id} dev={target_device or 'GLOBAL'} inc={target_incident or 'N/A'} | "
            f"{correction_note or feedback_text}"
        )
        self.remember(fact_key, summary_val, confidence=0.95 if not is_positive else 0.90, ttl_hours=720)
        payload = {
            "incident_id": target_incident or target_device or "INC-VOICE",
            "operator_id": operator_id,
            "action": "VOICE_CONFIRM" if is_positive else "VOICE_CORRECTION",
            "feedback_text": feedback_text,
            "correction_note": correction_note,
            "target_device": target_device,
            "timestamp": datetime.now(timezone.utc).isoformat(),
        }
        self._sync_to_db("feedback_history", payload)
        return payload

    # ─── General Facts ────────────────────────────────────────────────────────

    def remember(self, fact_key: str, fact_value: str, confidence: float = 0.8,
                 ttl_hours: int = 168) -> None:
        """
        Simpan fakta umum dengan TTL.
        Contoh: remember("site_a_pattern", "network flap tiap Senin pagi", 0.92)
        """
        key = hashlib.md5(fact_key.encode(), usedforsecurity=False).hexdigest()[:16]
        now = datetime.now(timezone.utc)
        expires = None
        if ttl_hours > 0:
            from datetime import timedelta
            exp = now + timedelta(hours=ttl_hours)
            expires = exp.isoformat()

        self._facts[key] = {
            "fact_key": fact_key,
            "fact_value": fact_value,
            "confidence": confidence,
            "created_at": now.isoformat(),
            "expires_at": expires,
            "access_count": 0,
        }
        self._save(self._facts_file, self._facts)

    def recall(self, query: str, top_k: int = 3) -> List[Dict]:
        """
        Cari fakta relevan dari memori.
        Simple keyword matching — bisa diupgrade ke embedding search.
        """
        query_words = set(query.lower().split())
        results = []
        now = datetime.now(timezone.utc)

        for key, fact in self._facts.items():
            # Cek TTL
            if fact.get("expires_at"):
                try:
                    exp = datetime.fromisoformat(fact["expires_at"])
                    if exp < now:
                        continue
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

            # Simple relevance score
            fact_words = set((fact.get("fact_key","") + " " + fact.get("fact_value","")).lower().split())
            overlap = len(query_words & fact_words)
            if overlap > 0:
                results.append({
                    "fact": fact.get("fact_value", ""),
                    "confidence": fact.get("confidence", 0.5),
                    "relevance": overlap / max(len(query_words), 1),
                })

        results.sort(key=lambda x: x["relevance"] * x["confidence"], reverse=True)
        return results[:top_k]

    def forget_stale(self, days: int = 30) -> int:
        """Hapus fakta yang sudah kedaluwarsa atau lama tidak diakses."""
        now = datetime.now(timezone.utc)
        to_delete = []
        for key, fact in self._facts.items():
            if fact.get("expires_at"):
                try:
                    if datetime.fromisoformat(fact["expires_at"]) < now:
                        to_delete.append(key)
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        for key in to_delete:
            del self._facts[key]
        if to_delete:
            self._save(self._facts_file, self._facts)
        return len(to_delete)

    def get_summary(self) -> str:
        """Ringkasan status episodic memory."""
        high_risk = [dev for dev, data in self._devices.items()
                     if data.get("incident_count", 0) >= 5]
        medium_risk = [dev for dev, data in self._devices.items()
                       if 2 <= data.get("incident_count", 0) < 5]
        return (
            f"🧠 Episodic Memory:\n"
            f"  Devices terpantau: {len(self._devices)}\n"
            f"    🔴 High risk (≥5 incident): {len(high_risk)} — {', '.join(high_risk[:3]) or 'tidak ada'}\n"
            f"    🟡 Medium risk (2-4 incident): {len(medium_risk)} — {', '.join(medium_risk[:3]) or 'tidak ada'}\n"
            f"  Operator profiles: {len(self._operators)}\n"
            f"  Fakta tersimpan: {len(self._facts)}"
        )

    def sync_from_noc_bridge(self, noc_bridge: Any) -> Dict[str, int]:
        """
        Sinkronisasi awal EpisodicMemory dengan data live NOC (fleet_devices, rbac_users,
        dan fakta resolusi insiden yang sudah RESOLVED/CLOSED sesuai Rule #6).
        """
        stats = {"devices": 0, "operators": 0, "facts": 0}
        if noc_bridge is None or not hasattr(noc_bridge, "_get"):
            return stats

        now = datetime.now(timezone.utc).isoformat()
        dirty_devices = False
        dirty_operators = False
        dirty_facts = False

        # 1. Sync Fleet Devices
        try:
            dev_resp = noc_bridge._get("/api/fleet/admin/devices")
            raw_devs = dev_resp.data if (dev_resp and (getattr(dev_resp, "success", False) or getattr(dev_resp, "ok", False))) else None
            if isinstance(raw_devs, dict):
                raw_devs = raw_devs.get("devices") or raw_devs.get("data") or []
            if isinstance(raw_devs, list):
                for d in raw_devs:
                    if not isinstance(d, dict):
                        continue
                    name = str(d.get("pc_name") or d.get("hostname") or d.get("device_name") or d.get("name") or "").upper().strip()
                    if not name:
                        continue
                    existing = self._devices.get(name) or {
                        "device_id": name,
                        "incident_count": 0,
                        "last_action": "",
                        "last_incident": "",
                        "common_issue": "",
                    }
                    existing["site_id"] = str(d.get("site_id") or d.get("site") or existing.get("site_id") or "")
                    existing["status"] = str(d.get("status") or existing.get("status") or "UNKNOWN")
                    existing["ip_address"] = str(d.get("ip_address") or d.get("ip") or existing.get("ip_address") or "")
                    existing["updated_at"] = now
                    self._devices[name] = existing
                    dirty_devices = True
                    stats["devices"] += 1
        except Exception as e:
            logger.debug("[EpisodicMemory] Fleet device sync skipped: %s", e)

        # 2. Sync RBAC Operators
        try:
            usr_resp = noc_bridge._get("/api/rbac/users")
            raw_users = usr_resp.data if (usr_resp and (getattr(usr_resp, "success", False) or getattr(usr_resp, "ok", False))) else None
            if isinstance(raw_users, dict):
                raw_users = raw_users.get("users") or raw_users.get("data") or []
            if isinstance(raw_users, list):
                for u in raw_users:
                    if not isinstance(u, dict):
                        continue
                    uname = str(u.get("username") or "").strip().lower()
                    if not uname:
                        continue
                    existing = self._operators.get(uname) or {
                        "operator_id": uname,
                        "preferred_brevity": "NORMAL",
                        "preferred_language": "ID",
                        "last_device": "",
                        "last_incident": "",
                        "session_count": 0,
                    }
                    existing["role"] = str(u.get("role_name") or u.get("role") or existing.get("role") or "")
                    existing["display_name"] = str(u.get("display_name") or existing.get("display_name") or uname)
                    existing["updated_at"] = now
                    self._operators[uname] = existing
                    dirty_operators = True
                    stats["operators"] += 1
        except Exception as e:
            logger.debug("[EpisodicMemory] Operator sync skipped: %s", e)

        # 3. Sync Verified Operational Facts from RESOLVED/CLOSED Incidents (Rule #6 Compliant)
        try:
            inc_resp = noc_bridge._get("/api/incidents")
            raw_incs = inc_resp.data if (inc_resp and (getattr(inc_resp, "success", False) or getattr(inc_resp, "ok", False))) else None
            if isinstance(raw_incs, dict):
                raw_incs = raw_incs.get("incidents") or raw_incs.get("data") or []
            if isinstance(raw_incs, list):
                dev_counts: Dict[str, int] = {}
                dev_issue: Dict[str, str] = {}
                for inc in raw_incs[:100]:
                    if not isinstance(inc, dict):
                        continue
                    dev = str(inc.get("device_name") or inc.get("agent") or "").upper().strip()
                    flag = str(inc.get("flag") or "").strip()
                    status = str(inc.get("status") or "").upper().strip()
                    inc_id = inc.get("incident_id") or inc.get("id")
                    if dev:
                        dev_counts[dev] = dev_counts.get(dev, 0) + 1
                        if flag and dev not in dev_issue:
                            dev_issue[dev] = flag
                    # Hanya catat fakta resolusi yang telah RESOLVED/CLOSED & memiliki analisis/bukti
                    analysis = str(inc.get("analysis") or "").strip()
                    evidence = str(inc.get("evidence") or "").strip()
                    if status in ("RESOLVED", "CLOSED") and inc_id and (analysis or evidence):
                        fact_key = _safe_json_key(f"verified_inc_{inc_id}")
                        if fact_key not in self._facts:
                            summary = (analysis or evidence)[:240]
                            self._facts[fact_key] = {
                                "fact_key": f"incident_{inc_id}_{dev or 'system'}_{flag or 'resolved'}",
                                "fact_value": f"Insiden #{inc_id} pada {dev or 'SYSTEM'} ({flag or 'GENERAL'}) telah {status}: {summary}",
                                "confidence": float(inc.get("confidence") or 0.85),
                                "access_count": 0,
                                "created_at": now,
                                "updated_at": now,
                                "expires_at": None,
                            }
                            dirty_facts = True
                            stats["facts"] += 1
                for dev, cnt in dev_counts.items():
                    entry = self._devices.get(dev) or {
                        "device_id": dev,
                        "incident_count": 0,
                        "last_action": "",
                        "last_incident": now,
                        "common_issue": "",
                    }
                    if cnt > entry.get("incident_count", 0):
                        entry["incident_count"] = cnt
                    if dev_issue.get(dev) and not entry.get("common_issue"):
                        entry["common_issue"] = dev_issue[dev]
                    entry["updated_at"] = now
                    self._devices[dev] = entry
                    dirty_devices = True
        except Exception as e:
            logger.debug("[EpisodicMemory] Incident facts sync skipped: %s", e)

        if dirty_devices:
            self._save(self._devices_file, self._devices)
        if dirty_operators:
            self._save(self._operators_file, self._operators)
        if dirty_facts:
            self._save(self._facts_file, self._facts)

        logger.info(
            "[EpisodicMemory] ✅ Synced from NOCBridge: %d devices, %d operators, %d facts (total: %d devices, %d operators, %d facts)",
            stats["devices"], stats["operators"], stats["facts"],
            len(self._devices), len(self._operators), len(self._facts),
        )
        return stats

    def ingest_verified_resolution(
        self,
        incident_id: Any,
        device_id: str,
        flag: str,
        root_cause: str,
        resolution: str,
        confidence: float = 0.9,
        rule6_verified: bool = False,
        vector_id: str = "",
    ) -> Dict[str, Any]:
        """
        Phase 3 Self-Learning: Ingest fakta resolusi pasca-insiden ke EpisodicMemory
        HANYA JIKA sudah lolos verifikasi Rule #6 Dual-Evidence Binding.
        """
        if not rule6_verified:
            logger.warning(
                "[EpisodicMemory] ⛔ Blocked unverified self-learning for incident #%s (Rule #6)",
                incident_id,
            )
            return {"ingested": False, "reason": "RULE_6_UNVERIFIED"}

        now = datetime.now(timezone.utc).isoformat()
        dev_key = str(device_id or "ENTERPRISE-NODE").upper().strip()
        flag_clean = str(flag or "GENERAL").upper().strip()
        inc_str = str(incident_id).strip()
        fact_key = _safe_json_key(f"verified_inc_{inc_str}")

        fact_text = (
            f"Insiden #{inc_str} pada {dev_key} ({flag_clean}) RESOLVED (Rule #6 Verified): "
            f"RCA={str(root_cause or '-')[:160]} | Solusi={str(resolution or '-')[:200]}"
        )
        self._facts[fact_key] = {
            "fact_key": f"verified_resolution_{inc_str}_{dev_key}_{flag_clean}",
            "fact_value": fact_text,
            "vector_id": vector_id or f"PM-VERIFIED-{inc_str}",
            "confidence": float(confidence or 0.9),
            "rule6_verified": True,
            "access_count": 0,
            "created_at": now,
            "updated_at": now,
            "expires_at": None,
        }
        self._save(self._facts_file, self._facts)

        dev_entry = self._devices.get(dev_key) or {
            "device_id": dev_key,
            "incident_count": 0,
            "last_action": "",
            "last_incident": now,
            "common_issue": flag_clean,
        }
        dev_entry["last_action"] = str(resolution or "")[:180]
        dev_entry["last_verified_incident"] = inc_str
        dev_entry["last_incident"] = now
        if flag_clean and not dev_entry.get("common_issue"):
            dev_entry["common_issue"] = flag_clean
        dev_entry["updated_at"] = now
        self._devices[dev_key] = dev_entry
        self._save(self._devices_file, self._devices)
        self._sync_to_db("episodic_memory", self._facts[fact_key])

        logger.info(
            "[EpisodicMemory] ✅ Phase 3 Self-Learned Rule #6 fact for #%s (%s) — total facts=%d",
            inc_str, dev_key, len(self._facts),
        )
        return {
            "ingested": True,
            "fact_key": fact_key,
            "device_id": dev_key,
            "total_facts": len(self._facts),
            "total_devices": len(self._devices),
        }


# ─── Singleton ────────────────────────────────────────────────────────────────
_instance: Optional[EpisodicMemory] = None

def get_episodic_memory() -> EpisodicMemory:
    global _instance
    if _instance is None:
        _instance = EpisodicMemory()
    return _instance
