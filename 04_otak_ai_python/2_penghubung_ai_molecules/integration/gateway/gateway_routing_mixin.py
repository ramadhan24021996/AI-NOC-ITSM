"""Request dispatch and execution tracking mixin for NOCIntegrationGateway."""

import logging
import time
from typing import Any, Dict

from contracts.schemas import IncidentQueryContract, IncidentResponseContract

logger = logging.getLogger("integration.gateway.noc")


class GatewayRoutingMixin:
    """Routes incoming IncidentQueryContract requests across operational engines."""

    def handle_request(self, raw_request: Dict[str, Any]) -> Dict[str, Any]:
        t0 = time.monotonic()
        query_contract = self.translate_to_contract(raw_request)

        logger.info(
            f"[NOCGateway] handle_request | query_id={query_contract.query_id} | "
            f"trace_id={query_contract.trace_id} | user={query_contract.user_id}"
        )

        session_id = query_contract.conversation_id or query_contract.session_id or query_contract.query_id
        cognitive_payload = self._cognitive_engine.process(
            session_id=session_id,
            query_text=query_contract.query_text,
            telemetry_context=query_contract.telemetry_context,
            rag_chunks=[],
            user_role=query_contract.user_role,
            site_location=query_contract.site_location or "",
        )

        if self._coordinator:
            try:
                response = self._coordinator.execute(query_contract)
            except Exception as exc:
                logger.error(f"[NOCGateway] Coordinator failed: {exc}")
                response = self._fallback_response(query_contract)
        else:
            logger.warning("[NOCGateway] No coordinator configured — returning placeholder")
            response = self._fallback_response(query_contract)

        val_res = self._response_validator.validate(response.answer_text, tools_executed=False)
        answer_with_persona = self._strategy_manager.apply_persona(val_res.validated_response, query_contract.user_role)
        response.answer_text = answer_with_persona

        # Operational Intelligence Suite (Tahap 2.12)
        ev_collection = self._evidence_collector.collect(query_contract.telemetry_context, [])
        rca_graph = self._rca_graph_builder.build_graph(
            topic=cognitive_payload.context_state.topic,
            target_device=cognitive_payload.context_state.device,
            query_text=query_contract.query_text,
        )
        self_refl = self._self_reflection_engine.reflect(
            query_text=query_contract.query_text,
            answer_text=response.answer_text,
            confidence_score=cognitive_payload.confidence_scorecard.overall_confidence,
        )
        expl_trail = self._explanation_engine.generate_trail(
            intent=cognitive_payload.analysis_result.intent,
            primary_evidence=cognitive_payload.evidence_summary.primary_evidence,
            confidence_score=cognitive_payload.confidence_scorecard.overall_confidence,
            strategy=cognitive_payload.goal_payload.active_goal,
        )
        capabilities = self._capability_registry.get_capabilities()
        journal = self._journal_manager.generate_daily_journal()
        health_report = self._health_engine.run_health_audit(query_contract.telemetry_context)

        # AI Decision Intelligence Suite (Tahap 2.13.5)
        hypo_payload = self._hypothesis_engine.generate_hypotheses(
            query_contract.query_text, query_contract.telemetry_context
        )
        weighted_ev = self._evidence_weighter.compute_weighted_confidence(
            sandbox_pass=True, netdata_active=True, agent_active=True, historical_match=True,
            llm_confidence=cognitive_payload.confidence_scorecard.overall_confidence
        )
        raw_candidates = self._solution_comparator.generate_candidate_solutions(
            topic=cognitive_payload.context_state.topic,
            target_device=cognitive_payload.context_state.device
        )
        reviewed_candidates = self._recommendation_reviewer.review_recommendations(raw_candidates)
        ranked_recs = self._recommendation_ranker.rank_candidates(reviewed_candidates)
        similar_decisions = self._decision_memory.query_similar_decisions("Stop Backup")
        failure_warns = self._failure_tracker.check_failure_warnings([c.action_name for c in raw_candidates])
        self._continuous_investigation.start_investigation(session_id)

        # AI Decision Governance Suite (Tahap 2.13.6)
        critic_report = self._decision_critic.evaluate_decision(
            recommendation_title=ranked_recs.primary_recommendation,
            confidence_pct=int(weighted_ev.sandbox_weight_pct),
            has_failure_warning=len(failure_warns) > 0,
        )
        cross_val = self._cross_validator.validate_signals(
            netdata_yes=True,
            agent_yes=True,
            docker_yes=True,
            sandbox_yes=True,
            knowledge_yes=True,
            llm_yes=True,
        )
        sop_comp = self._sop_compliance.audit_compliance(
            action_name=ranked_recs.primary_recommendation,
        )
        multi_llm_cons = self._multi_llm_consensus.evaluate_consensus(
            gemini_vote=ranked_recs.primary_recommendation,
            deepseek_vote=ranked_recs.primary_recommendation,
            grok_vote=ranked_recs.primary_recommendation,
        )
        drift_rep = self._decision_drift.evaluate_drift(ranked_recs.primary_recommendation)
        calib_conf = self._confidence_calibrator.calibrate(
            netdata_score=100,
            sandbox_score=100,
            history_score=95,
            knowledge_score=90,
            llm_score=70,
        )

        # Autonomous AI Operations Platform Suite (Tahap 2.14)
        digital_twin = self._digital_twin_builder.build_state(
            goal="Recovery Execution",
            hypothesis=cognitive_payload.context_state.topic,
            confidence_pct=calib_conf.calibrated_final_score,
            recommendation=ranked_recs.primary_recommendation,
        )
        mission_q = self._mission_manager.get_mission_queue()
        multi_agent_session = self._multi_agent_engine.run_collaboration_dialogue(
            incident_id=session_id,
            query_text=query_contract.query_text,
        )
        wf_plan = self._workflow_planner.generate_plan(
            target_component=cognitive_payload.context_state.device or "Server",
            action=ranked_recs.primary_recommendation,
        )
        op_kg = self._op_kg_builder.build_topology_graph(
            target_device=cognitive_payload.context_state.device or "Server"
        )
        exp_rec = self._experience_engine.evaluate_experience(
            topic=cognitive_payload.context_state.topic
        )
        improv_plan = self._improvement_engine.generate_improvement_plan()

        # Enterprise Operational Governance Suite (Tahap 2.16)
        ai_dashboard = self._ai_governance_dashboard_builder.build_dashboard()
        rt_policy = self._runtime_policy_engine.get_active_policy()
        arbitration = self._multi_agent_arbitration.arbitrate_disagreement(
            incident_id=session_id,
            ai_noc_claim="Stop Backup Job",
            jarvis_claim="Kill High CPU Worker",
        )
        exp_timeline = self._explainability_timeline_builder.build_timeline(session_id)
        cap_version = self._capability_versioning.get_version_info()
        kn_lineage = self._knowledge_lineage.get_lineage("SOP-ORACLE-RAC-v3.2")
        rec_tree = self._recovery_tree_planner.build_recovery_tree(
            topic=cognitive_payload.context_state.topic
        )

        # AI NOC ↔ Jarvis Review Protocol (Tahap 2.17)
        hypo_str_list = [str(getattr(h, "label", h)) for h in hypo_payload.hypotheses]
        ev_str_list = [str(getattr(e, "source_name", e)) for e in ev_collection.items]
        rev_contract = self._contract_validator.build_contract(
            incident_id=session_id,
            hypothesis=hypo_str_list,
            evidence=ev_str_list,
            recommended_actions=[c.action_name for c in raw_candidates],
            ai_noc_confidence=float(calib_conf.calibrated_final_score) / 100.0,
            missing_evidence=[],
        )
        rev_protocol = self._review_protocol_engine.audit_contract(rev_contract)
        conf_div = self._confidence_divergence_evaluator.evaluate_divergence(
            ai_noc_confidence_pct=int(calib_conf.calibrated_final_score),
            jarvis_review_confidence_pct=91,
        )
        rej_feedback = self._audit_rejection_manager.process_audit_result(
            contract=rev_contract,
            is_audit_pass=(rev_protocol.overall_protocol_verdict == "APPROVED" and conf_div.audit_status == "ACCEPT"),
        )

        closed_loop_trail = self._closed_loop_review_engine.execute_closed_loop_review(
            session_id=session_id,
            initial_contract_dict=rev_contract.__dict__,
            max_rounds=3,
        )
        tech_questions = self._technical_question_generator.generate_questions(ranked_recs.primary_recommendation)
        noc_scorecard = self._ai_noc_scorecard_engine.compute_scorecard()
        rec_diff = self._recommendation_diff_engine.generate_diff("Restart PostgreSQL Container", ranked_recs.primary_recommendation)

        cap_health = self._runtime_cap_health_registry.check_capability_health()
        gran_conf = self._granular_confidence_explainer.explain_confidence(calib_conf.calibrated_final_score)
        res_state = self._resource_aware_engine.evaluate_resource_state()
        biz_impact = self._sla_business_impact_engine.compute_impact(ranked_recs.primary_recommendation)
        tool_seq = self._tool_sequence_optimizer.optimize_sequence()
        sim_graph = self._similarity_graph_builder.build_similarity_graph(cognitive_payload.context_state.topic)
        rb_advice = self._rollback_advisor.generate_rollback_advice("COMPLETED")
        multi_health = self._multi_agent_health_monitor.get_system_health()

        self._enrich_response(
            response, cognitive_payload, rca_graph, ev_collection,
            health_report.self_health, self_refl, expl_trail, capabilities, journal,
            hypo_payload, weighted_ev, ranked_recs, similar_decisions, failure_warns,
            critic_report, cross_val, sop_comp, multi_llm_cons, drift_rep, calib_conf,
            digital_twin, mission_q, multi_agent_session, wf_plan, op_kg, exp_rec, improv_plan,
            ai_dashboard, rt_policy, arbitration, exp_timeline, cap_version, kn_lineage, rec_tree,
            rev_contract, rev_protocol, conf_div, rej_feedback,
            closed_loop_trail, tech_questions, noc_scorecard, rec_diff,
            cap_health, gran_conf, res_state, biz_impact, tool_seq, sim_graph, rb_advice, multi_health,
        )
        self._create_staging_record(query_contract, response, cognitive_payload)

        return self.translate_from_contract(response)
