"""Database connection and evidence gathering mixin for AdversarialCriticEngine."""

import json
import logging
import os
from typing import Any, Dict

import psycopg2

logger = logging.getLogger("CRITIC_ENGINE")


class CriticEvidenceMixin:
    """Gathers PostgreSQL telemetry, incidents, and post-mortem history for adversarial review."""

    def _get_db_connection(self):
        try:
            from shared.db_pool import get_db_connection as _pool_conn
            return _pool_conn()
        except Exception:
            try:
                return psycopg2.connect(
                    host=self.db_host,
                    port=self.db_port,
                    database=self.db_name,
                    user=self.user,
                    password=self.password,
                    connect_timeout=5,
                )
            except Exception as e:
                logger.error(f"Failed to connect to database in critic engine: {e}")
                return None

    def gather_evidence(self, incident_details: dict) -> dict:
        """
        Queries specific tables to collect deployment history, recent similarities,
        rollback failures, dependency topology, service coupling maps, and trust anomalies.
        """
        logger.info("Adversarial Critic gathering evidence from 6 system/database sources...")
        evidence = {
            "deployment_history": "No deployment history available.",
            "last_10_incident_similarities": "No similar historical incidents found.",
            "rollback_failures": "No rollback failures recorded.",
            "dependency_topology": "No dependency topology available.",
            "service_coupling_map": "No service coupling map available.",
            "trust_anomalies": "No trust anomalies found.",
            "shadow_execution": self.simulate_shadow_execution(
                incident_details.get("action", "DIAGNOSE"),
                incident_details.get("pc_name", "UNKNOWN"),
                {"dry_run": True}
            )
        }

        conn = self._get_db_connection()
        if not conn:
            return evidence

        try:
            # 1. Deployment History
            configs = []
            policies = []
            try:
                with conn.cursor() as cur:
                    cur.execute("SELECT version_number, description, created_at, is_active FROM config_versions ORDER BY version_number DESC LIMIT 3")
                    configs = cur.fetchall()
            except Exception as e:
                logger.warning(f"Error querying config_versions: {e}")
                conn.rollback()

            try:
                with conn.cursor() as cur:
                    cur.execute("SELECT version, description, created_at, is_active FROM policy_versions ORDER BY version DESC LIMIT 3")
                    policies = cur.fetchall()
            except Exception as e:
                logger.warning(f"Error querying policy_versions: {e}")
                conn.rollback()

            dep_str = ""
            if configs:
                dep_str += "Recent Config Deployments:\n"
                for row in configs:
                    dep_str += f"  - Config Version {row[0]} ({row[1]}) deployed at {row[2]} (Active: {row[3]})\n"
            if policies:
                dep_str += "Recent Policy Rules Deployments:\n"
                for row in policies:
                    dep_str += f"  - Policy Rules Version {row[0]} ({row[1]}) deployed at {row[2]} (Active: {row[3]})\n"
            if dep_str:
                evidence["deployment_history"] = dep_str.strip()

            # 2. Last 10 Incident Similarities
            pc_name = incident_details.get("pc_name") or ""
            desc = incident_details.get("description") or incident_details.get("symptoms") or ""
            incidents = []
            try:
                with conn.cursor() as cur:
                    search_term = f"%{desc[:25]}%" if len(desc) > 25 else f"%{desc}%"
                    cur.execute("""
                        SELECT incident_id, pc_name, severity, status, description, created_at FROM fleet_incidents
                        WHERE pc_name = %s OR description ILIKE %s
                        ORDER BY incident_id DESC LIMIT 10
                    """, (pc_name, search_term))
                    incidents = cur.fetchall()
                    
                    if len(incidents) < 10:
                        already_fetched_ids = {row[0] for row in incidents}
                        cur.execute("""
                            SELECT incident_id, pc_name, severity, status, description, created_at FROM fleet_incidents
                            ORDER BY incident_id DESC LIMIT 10
                        """)
                        additional = cur.fetchall()
                        for row in additional:
                            if row[0] not in already_fetched_ids and len(incidents) < 10:
                                incidents.append(row)
            except Exception as e:
                logger.warning(f"Error querying fleet_incidents: {e}")
                conn.rollback()

            if incidents:
                inc_str = "Last 10 Historical Incidents:\n"
                for row in incidents:
                    inc_str += f"  - Incident ID {row[0]} on {row[1]} | Severity: {row[2]} | Status: {row[3]} | Description: {row[4]} | Created: {row[5]}\n"
                evidence["last_10_incident_similarities"] = inc_str.strip()

            # 3. Rollback Failures
            rollbacks = []
            try:
                with conn.cursor() as cur:
                    cur.execute("""
                        SELECT id, incident_id, original_action, rollback_command, trigger_reason, created_at FROM rollback_logs
                        WHERE rollback_result = 'FAILED'
                        ORDER BY id DESC LIMIT 5
                    """)
                    rollbacks = cur.fetchall()
            except Exception as e:
                logger.warning(f"Error querying rollback_logs: {e}")
                conn.rollback()

            if rollbacks:
                rb_str = "Recent Failed Rollbacks (Danger Indicators):\n"
                for row in rollbacks:
                    rb_str += f"  - Rollback ID {row[0]} for Incident {row[1]} | Action: {row[2]} | Trigger: {row[4]} | Attempted: {row[5]}\n"
                evidence["rollback_failures"] = rb_str.strip()

            # 4. Dependency Topology
            topology = []
            try:
                with conn.cursor() as cur:
                    cur.execute("SELECT source_node, target_node, dependency_type FROM dependency_map LIMIT 10")
                    topology = cur.fetchall()
            except Exception as e:
                logger.warning(f"Error querying dependency_map: {e}")
                conn.rollback()

            top_str = "NOC Fleet Topology Mapping:\n"
            top_str += "  - Predefined: dashboard-server -> ingestion-server (API Gateway)\n"
            top_str += "  - Predefined: ingestion-server -> nats-broker (Message Queue)\n"
            top_str += "  - Predefined: nats-broker -> python-ai-core (Cognitive Supervisor)\n"
            top_str += "  - Predefined: python-ai-core -> postgres (Vector/Audit DB)\n"
            if topology:
                for row in topology:
                    top_str += f"  - CMDB: {row[0]} -> {row[1]} (Dependency Type: {row[2]})\n"
            evidence["dependency_topology"] = top_str.strip()

            # 5. Service Coupling Map
            services = []
            try:
                with conn.cursor() as cur:
                    cur.execute("""
                        SELECT service_name, status, start_type FROM fleet_services
                        WHERE pc_name = %s LIMIT 10
                    """, (pc_name,))
                    services = cur.fetchall()
            except Exception as e:
                logger.warning(f"Error querying fleet_services: {e}")
                conn.rollback()

            sc_str = ""
            if services:
                sc_str += f"Active Services on target {pc_name}:\n"
                for row in services:
                    sc_str += f"  - Service: {row[0]} | Status: {row[1]} | Startup: {row[2]}\n"
            sc_str += "General Service Coupling Map:\n"
            sc_str += "  - Service 'Winmgmt' (WMI) couples with remote execution launchers and health reporting agents.\n"
            sc_str += "  - Service 'Spooler' (Print spooler) couples with fleet printers and document queues.\n"
            evidence["service_coupling_map"] = sc_str.strip()

            # 6. Trust Anomalies
            anomalies = []
            try:
                with conn.cursor() as cur:
                    cur.execute("""
                        SELECT agent_name, site_id, trust_score, telemetry_integrity_score, spoof_detection_flag FROM agent_trust_scores
                        WHERE trust_score < 100 OR spoof_detection_flag = TRUE
                        ORDER BY trust_score ASC LIMIT 5
                    """)
                    anomalies = cur.fetchall()
            except Exception as e:
                logger.warning(f"Error querying agent_trust_scores: {e}")
                conn.rollback()

            if anomalies:
                anom_str = "Agent Trust Anomalies Detected:\n"
                for row in anomalies:
                    anom_str += f"  - Agent: {row[0]} (Site: {row[1]}) | Trust: {row[2]}% | Integrity: {row[3]}% | Spoofed: {row[4]}\n"
                evidence["trust_anomalies"] = anom_str.strip()
                
        finally:
            conn.close()

        return evidence

    def gather_post_mortem_memory(self, action: str, incident_details: dict, embedding: list | None = None) -> str:
        """
        P1-A: Queries the database for historical human failure records, RCAs,
        rollback failures, and operator rejections related to the action.
        """
        logger.info("Adversarial Critic retrieving Post-Mortem and Human Failure Memory...")
        conn = self._get_db_connection()
        if not conn:
            return "No historical post-mortem memory available (DB connection failed)."

        memories = []
        try:
            # 1. Semantic Match from knowledge_vectors joined with incident_post_mortems
            if embedding and len(embedding) == 768:
                try:
                    vector_str = "[" + ",".join(map(str, embedding)) + "]"
                    with conn.cursor() as cur:
                        cur.execute("""
                            SELECT kv.incident_id, kv.title, kv.root_cause, kv.resolution,
                                   (1 - (kv.embedding <=> %s::vector)) as similarity_score,
                                   pm.rca_summary, pm.prevention_steps, pm.report_data
                            FROM knowledge_vectors kv
                            LEFT JOIN incident_post_mortems pm ON kv.incident_id = pm.incident_id::text
                            WHERE kv.embedding IS NOT NULL
                              AND UPPER(COALESCE(kv.status, 'ACTIVE')) NOT IN (
                                  'ARCHIVED', 'REJECTED', 'REJECTED_SANDBOX', 'PENDING_HITL_REVIEW', 'DEPRECATED'
                              )
                            ORDER BY kv.embedding <=> %s::vector
                            LIMIT 3
                        """, (vector_str, vector_str))
                        rows = cur.fetchall()
                        for row in rows:
                            score = float(row[4])
                            if score > 0.70:
                                rc_text = row[2] or "Unknown root cause"
                                rca_sum = row[5] or "No post-mortem report filed."
                                memories.append(
                                    f"- Semantic Similarity Match (Score: {score:.2f}) for Incident {row[0]}: '{row[1]}'\n"
                                    f"  * Root Cause: {rc_text}\n"
                                    f"  * Resolution: {row[3]}\n"
                                    f"  * Post-Mortem RCA: {rca_sum}"
                                )
                except Exception as sem_err:
                    logger.warning(f"Error querying semantic post-mortems: {sem_err}")
                    conn.rollback()

            # 2. Keyword Match in incident_post_mortems for same action or device
            try:
                device = incident_details.get("pc_name") or ""
                with conn.cursor() as cur:
                    cur.execute("""
                        SELECT incident_id, device_name, rca_summary, remediation_effectiveness, prevention_steps, report_data
                        FROM incident_post_mortems
                        WHERE device_name = %s OR rca_summary ILIKE %s OR report_data->>'failed_action' ILIKE %s
                        LIMIT 5
                    """, (device, f"%{action[:20]}%", f"%{action[:20]}%"))
                    rows = cur.fetchall()
                    for row in rows:
                        failed_act = row[5].get("failed_action") if row[5] else "Unknown Action"
                        why_failed = row[5].get("why_failed") if row[5] else "Unknown reason"
                        memories.append(
                            f"- Historical Operator Failure in Post-Mortem (Incident ID: {row[0]} on {row[1]}):\n"
                            f"  * Action Attempted: '{failed_act}' (Effectiveness: {row[3]})\n"
                            f"  * Root Cause Analysis: {row[2]}\n"
                            f"  * Failure Diagnosis: {why_failed}\n"
                            f"  * Prevention Steps: {', '.join(row[4]) if row[4] else 'None'}"
                        )
            except Exception as kw_err:
                logger.warning(f"Error querying keyword post-mortems: {kw_err}")
                conn.rollback()

            # 3. Past HITL Rejections/Overrides
            try:
                with conn.cursor() as cur:
                    cur.execute("""
                        SELECT incident_id, action_name, force_hitl_reason, created_at
                        FROM hitl_audit_logs
                        WHERE action_name ILIKE %s
                        ORDER BY id DESC LIMIT 3
                    """, (f"%{action[:25]}%",))
                    rows = cur.fetchall()
                    for row in rows:
                        memories.append(
                            f"- Past Cognitive Rejection Warning (Incident ID: {row[0]}):\n"
                            f"  * Action: '{row[1]}'\n"
                            f"  * Safety Violation triggering HITL: {row[2]} (Logged at: {row[3]})"
                        )
            except Exception as hitl_err:
                logger.warning(f"Error querying hitl_audit_logs for rejections: {hitl_err}")
                conn.rollback()

        finally:
            conn.close()

        if memories:
            return "\n\n".join(memories)
        else:
            return "No historical failures or post-mortem records matching this action were found in memory."
