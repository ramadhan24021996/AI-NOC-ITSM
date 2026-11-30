"""Lazy optional subsystem property accessors and compatibility helpers for Jarvis Runtime."""

import logging

logger = logging.getLogger("jarvis.runtime")


class RuntimePropertiesMixin:
    """Provides lazy property initializers for CoT, episodic memory, planning, XAI, and providers."""

    @property
    def _cot_engine(self):
        if self._lazy_cot_engine is self._UNINITIALIZED:
            try:
                from jarvis.cognition.chain_of_thought_engine import ChainOfThoughtEngine
                self._lazy_cot_engine = ChainOfThoughtEngine(noc_bridge=self.noc_bridge)
                logger.info("[JarvisRuntime] ✅ Chain-of-Thought Engine connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] CoT Engine not available: %s", e)
                self._lazy_cot_engine = None
        return self._lazy_cot_engine

    @_cot_engine.setter
    def _cot_engine(self, value):
        self._lazy_cot_engine = value

    @property
    def _episodic_memory(self):
        if self._lazy_episodic_memory is self._UNINITIALIZED:
            try:
                from jarvis.memory.episodic_memory import get_episodic_memory
                self._lazy_episodic_memory = get_episodic_memory()
                try:
                    self._lazy_episodic_memory.sync_from_noc_bridge(self.noc_bridge)
                except Exception as sync_err:
                    logger.debug("[JarvisRuntime] Episodic Memory NOC sync non-fatal: %s", sync_err)
                logger.info("[JarvisRuntime] ✅ Episodic Memory connected (lazy, %d devices, %d operators, %d facts).",
                            len(self._lazy_episodic_memory._devices),
                            len(self._lazy_episodic_memory._operators),
                            len(self._lazy_episodic_memory._facts))
            except Exception as e:
                logger.warning("[JarvisRuntime] Episodic Memory not available: %s", e)
                self._lazy_episodic_memory = None
        return self._lazy_episodic_memory

    @_episodic_memory.setter
    def _episodic_memory(self, value):
        self._lazy_episodic_memory = value

    @property
    def _alert_dedup(self):
        if self._lazy_alert_dedup is self._UNINITIALIZED:
            try:
                from jarvis.proactive.alert_dedup_engine import get_alert_dedup_engine
                self._lazy_alert_dedup = get_alert_dedup_engine()
                logger.info("[JarvisRuntime] ✅ Alert Dedup Engine connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] Alert Dedup not available: %s", e)
                self._lazy_alert_dedup = None
        return self._lazy_alert_dedup

    @_alert_dedup.setter
    def _alert_dedup(self, value):
        self._lazy_alert_dedup = value

    @property
    def _task_planner(self):
        if self._lazy_task_planner is self._UNINITIALIZED:
            try:
                from jarvis.planning.autonomous_task_planner import get_task_planner
                self._lazy_task_planner = get_task_planner(noc_bridge=self.noc_bridge)
                logger.info("[JarvisRuntime] ✅ Autonomous Task Planner connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] Task Planner not available: %s", e)
                self._lazy_task_planner = None
        return self._lazy_task_planner

    @_task_planner.setter
    def _task_planner(self, value):
        self._lazy_task_planner = value

    @property
    def _shift_briefer(self):
        if self._lazy_shift_briefer is self._UNINITIALIZED:
            try:
                from jarvis.runtime.shift_handoff_briefer import get_shift_briefer
                self._lazy_shift_briefer = get_shift_briefer(noc_bridge=self.noc_bridge)
                logger.info("[JarvisRuntime] ✅ Shift Handoff Briefer connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] Shift Briefer not available: %s", e)
                self._lazy_shift_briefer = None
        return self._lazy_shift_briefer

    @_shift_briefer.setter
    def _shift_briefer(self, value):
        self._lazy_shift_briefer = value

    @property
    def _event_correlator(self):
        if self._lazy_event_correlator is self._UNINITIALIZED:
            try:
                from engines.event_correlation_engine import get_correlation_engine
                self._lazy_event_correlator = get_correlation_engine()
                logger.info("[JarvisRuntime] ✅ Event Correlation Engine connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] Event Correlator not available: %s", e)
                self._lazy_event_correlator = None
        return self._lazy_event_correlator

    @_event_correlator.setter
    def _event_correlator(self, value):
        self._lazy_event_correlator = value

    @property
    def _xai_engine(self):
        if self._lazy_xai_engine is self._UNINITIALIZED:
            try:
                from engines.xai_engine import get_xai_engine
                self._lazy_xai_engine = get_xai_engine(episodic_memory=self._episodic_memory)
                logger.info("[JarvisRuntime] ✅ XAI Engine connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] XAI Engine not available: %s", e)
                self._lazy_xai_engine = None
        return self._lazy_xai_engine

    @_xai_engine.setter
    def _xai_engine(self, value):
        self._lazy_xai_engine = value

    @property
    def _capacity_planner(self):
        if self._lazy_capacity_planner is self._UNINITIALIZED:
            try:
                from planning.capacity_planner import get_capacity_planner
                self._lazy_capacity_planner = get_capacity_planner()
                logger.info("[JarvisRuntime] ✅ Capacity Planner connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] Capacity Planner not available: %s", e)
                self._lazy_capacity_planner = None
        return self._lazy_capacity_planner

    @_capacity_planner.setter
    def _capacity_planner(self, value):
        self._lazy_capacity_planner = value

    @property
    def _vendor_diag(self):
        if self._lazy_vendor_diag is self._UNINITIALIZED:
            try:
                from services.vendor_diagnostics_engine import get_vendor_diagnostics_engine
                self._lazy_vendor_diag = get_vendor_diagnostics_engine()
                logger.info("[JarvisRuntime] ✅ Vendor Diagnostics connected (lazy, %d profiles).",
                            len(self._lazy_vendor_diag._profiles))
            except Exception as e:
                logger.warning("[JarvisRuntime] Vendor Diagnostics not available: %s", e)
                self._lazy_vendor_diag = None
        return self._lazy_vendor_diag

    @_vendor_diag.setter
    def _vendor_diag(self, value):
        self._lazy_vendor_diag = value

    # ── Runtime Provider & Healthcheck Compatibility Properties [WS-J2] ───────

    @property
    def stt_provider(self):
        return getattr(self.stt_service, "provider", None) if self.stt_service else None

    @property
    def tts_provider(self):
        return getattr(self.tts_service, "provider", None) if self.tts_service else None

    @property
    def hitl_approver(self):
        return self.hitl_feedback
