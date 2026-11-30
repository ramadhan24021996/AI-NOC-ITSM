"""NOC Bridge synchronization and verified Rule #6 resolution ingestion mixin."""

from __future__ import annotations

import hashlib
import json
import logging
import os
import time
from datetime import datetime, timezone
from typing import Any, Dict

from .episodic_models import DeviceHistory, MemoryEntry, _safe_json_key

logger = logging.getLogger("jarvis.memory.episodic")


class EpisodicBridgeMixin:
    """Synchronizes fleet intelligence from NOC Bridge and ingests Rule #6 verified SOPs."""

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
