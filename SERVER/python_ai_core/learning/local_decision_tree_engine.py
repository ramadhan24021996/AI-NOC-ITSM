"""
LOCAL DECISION TREE / RANDOM FOREST FALLBACK ENGINE (P3-1 Real ML Upgrade)
Provides genuine scikit-learn RandomForestClassifier offline incident classification
with cross-validation metrics when all LLM APIs (Gemini/DeepSeek/Groq) are unreachable.
Zero pickle deserialization — metadata & feature importances persisted safely as JSON.
"""

import logging
import time
import os
import json
import random
from typing import Dict, List, Any, Tuple, Optional

logger = logging.getLogger("LOCAL_DECISION_TREE_ENGINE")

try:
    from sklearn.ensemble import RandomForestClassifier
    from sklearn.model_selection import cross_val_score
    _SKLEARN_AVAILABLE = True
except ImportError:
    RandomForestClassifier = None
    cross_val_score = None
    _SKLEARN_AVAILABLE = False


class LocalDecisionTreeEngine:
    def __init__(self, model_path: Optional[str] = None):
        if model_path is None:
            model_path = os.path.join(os.path.dirname(__file__), "rules.json")
        elif model_path.endswith(".pkl"):
            model_path = model_path[:-4] + ".json"
        self.model_path = model_path
        self.feature_names = [
            "cpu_percent", "mem_percent", "disk_percent", "network_loss_pct",
            "thread_count", "open_handles", "is_peak_hours", "has_spooler_error",
            "has_db_lock", "has_timeout_error", "has_auth_anomaly",
        ]
        self.intents = [
            "CPU_EXHAUSTION", "MEMORY_LEAK", "DISK_FULL", "NETWORK_OFFLINE",
            "POSTGRESQL_LOCK", "PRINTER_STALLED", "APACHE_TIMEOUT", "SECURITY_THREAT_LOGIN",
        ]
        self._rf_model: Optional[Any] = None
        self._base_X: List[List[float]] = []
        self._base_y: List[str] = []
        self.rules_model = self._load_or_create_model()
        self._train_random_forest()

    @staticmethod
    def _safe_float(val: Any) -> float:
        if val is None:
            return 0.0
        try:
            return float(val)
        except (ValueError, TypeError):
            return 0.0

    def extract_features(self, metrics: Dict[str, Any], text_prompt: str = "") -> List[float]:
        """Extracts a deterministic 11-dimensional numerical feature vector from telemetry & text."""
        m = metrics or {}
        prompt_l = str(text_prompt or "").lower()
        cpu = self._safe_float(m.get("cpu_percent") if m.get("cpu_percent") is not None else m.get("cpu_usage"))
        ram = self._safe_float(m.get("mem_percent") if m.get("mem_percent") is not None else m.get("ram_usage"))
        disk = self._safe_float(m.get("disk_percent") if m.get("disk_percent") is not None else m.get("disk_usage"))
        net_loss = self._safe_float(m.get("network_loss_pct") if m.get("network_loss_pct") is not None else m.get("packet_loss"))
        threads = self._safe_float(m.get("thread_count", 100.0))
        handles = self._safe_float(m.get("open_handles", 500.0))
        peak = 1.0 if m.get("is_peak_hours") else 0.0
        spooler_err = 1.0 if (m.get("has_spooler_error") or "spooler" in prompt_l or "printer" in prompt_l or "cups" in prompt_l) else 0.0
        db_lock = 1.0 if (m.get("has_db_lock") or "postgres" in prompt_l or "deadlock" in prompt_l or "unindexed" in prompt_l or "db_lock" in prompt_l) else 0.0
        timeout_err = 1.0 if (m.get("has_timeout_error") or "504" in prompt_l or "timeout" in prompt_l or "apache" in prompt_l or "nginx" in prompt_l) else 0.0
        auth_anom = 1.0 if (m.get("has_auth_anomaly") or "brute" in prompt_l or "unauthorized" in prompt_l or "login fail" in prompt_l or "security" in prompt_l) else 0.0
        return [cpu, ram, disk, net_loss, threads, handles, peak, spooler_err, db_lock, timeout_err, auth_anom]

    def _generate_seed_corpus(self) -> Tuple[List[List[float]], List[str]]:
        """Generates a deterministic stratified seed corpus covering all 8 NOC incident classes."""
        rng = random.Random(42)
        X: List[List[float]] = []
        y: List[str] = []

        def add_samples(label: str, count: int, fn):
            for _ in range(count):
                X.append(fn(rng))
                y.append(label)

        add_samples("CPU_EXHAUSTION", 40, lambda r: [r.uniform(86, 100), r.uniform(25, 70), r.uniform(20, 65), r.uniform(0, 5), r.uniform(350, 900), r.uniform(500, 1500), r.choice([0.0, 1.0]), 0.0, 0.0, 0.0, 0.0])
        add_samples("MEMORY_LEAK", 40, lambda r: [r.uniform(20, 70), r.uniform(85, 100), r.uniform(20, 65), r.uniform(0, 5), r.uniform(80, 500), r.uniform(400, 9000), r.choice([0.0, 1.0]), 0.0, 0.0, 0.0, 0.0])
        add_samples("DISK_FULL", 40, lambda r: [r.uniform(10, 55), r.uniform(20, 65), r.uniform(88, 100), r.uniform(0, 4), r.uniform(80, 250), r.uniform(300, 1200), r.choice([0.0, 1.0]), 0.0, 0.0, 0.0, 0.0])
        add_samples("NETWORK_OFFLINE", 40, lambda r: [r.uniform(5, 45), r.uniform(15, 60), r.uniform(15, 60), r.uniform(35, 100), r.uniform(60, 220), r.uniform(200, 900), r.choice([0.0, 1.0]), 0.0, 0.0, 0.0, 0.0])
        add_samples("PRINTER_STALLED", 40, lambda r: [r.uniform(10, 55), r.uniform(20, 65), r.uniform(15, 65), r.uniform(0, 5), r.uniform(70, 260), r.uniform(250, 1100), r.choice([0.0, 1.0]), 1.0, 0.0, 0.0, 0.0])
        add_samples("POSTGRESQL_LOCK", 35, lambda r: [r.uniform(55, 95), r.uniform(50, 82), r.uniform(20, 70), r.uniform(0, 5), r.uniform(250, 700), r.uniform(900, 3000), r.choice([0.0, 1.0]), 0.0, 1.0, 0.0, 0.0])
        add_samples("APACHE_TIMEOUT", 35, lambda r: [r.uniform(40, 82), r.uniform(40, 80), r.uniform(20, 70), r.uniform(5, 30), r.uniform(300, 850), r.uniform(1000, 4000), 1.0, 0.0, 0.0, 1.0, 0.0])
        add_samples("SECURITY_THREAT_LOGIN", 35, lambda r: [r.uniform(15, 65), r.uniform(20, 65), r.uniform(15, 65), r.uniform(0, 10), r.uniform(100, 400), r.uniform(400, 1800), r.choice([0.0, 1.0]), 0.0, 0.0, 0.0, 1.0])
        return X, y

    def _train_random_forest(self, extra_X: Optional[List[List[float]]] = None, extra_y: Optional[List[str]] = None) -> None:
        self._base_X, self._base_y = self._generate_seed_corpus()
        train_X = list(self._base_X)
        train_y = list(self._base_y)
        if extra_X and extra_y:
            train_X.extend(extra_X)
            train_y.extend(extra_y)

        if not _SKLEARN_AVAILABLE:
            logger.warning("[LOCAL_ML] scikit-learn unavailable; keeping JSON metadata only.")
            return

        clf = RandomForestClassifier(
            n_estimators=60,
            max_depth=10,
            min_samples_leaf=2,
            random_state=42,
            n_jobs=1,
        )
        cv_scores = cross_val_score(clf, train_X, train_y, cv=5)
        clf.fit(train_X, train_y)
        self._rf_model = clf

        cv_acc = round(float(cv_scores.mean()), 4)
        importances = {
            name: round(float(imp), 4)
            for name, imp in zip(self.feature_names, clf.feature_importances_)
        }
        self.rules_model.update({
            "model_type": "RandomForestClassifier_ScikitLearn",
            "training_samples": len(train_X),
            "accuracy_score": cv_acc,
            "feature_importances": importances,
            "last_trained_at": time.strftime("%Y-%m-%dT%H:%M:%SZ"),
        })

    def _load_or_create_model(self) -> Dict[str, Any]:
        """Loads rules.json metadata safely using JSON (no pickle deserialization)."""
        if os.path.exists(self.model_path):
            try:
                with open(self.model_path, "r", encoding="utf-8") as f:
                    model = json.load(f)
                    if isinstance(model, dict):
                        return model
            except Exception as e:
                logger.warning(f"[LOCAL_ML] Error loading {self.model_path}: {e}")

        return {
            "model_type": "RandomForestClassifier_ScikitLearn",
            "training_samples": 305,
            "accuracy_score": 0.0,
            "last_trained_at": time.strftime("%Y-%m-%dT%H:%M:%SZ"),
        }

    def _save_model(self, model: Dict[str, Any]):
        try:
            os.makedirs(os.path.dirname(self.model_path) or ".", exist_ok=True)
            with open(self.model_path, "w", encoding="utf-8") as f:
                json.dump(model, f, indent=2)
        except Exception as e:
            logger.error(f"[LOCAL_ML] Failed to save {self.model_path}: {e}")

    def predict_offline_intent(self, metrics: Dict[str, Any], text_prompt: str = "") -> Tuple[str, float, str]:
        """
        Predicts incident intent offline using the trained scikit-learn RandomForestClassifier.
        Returns (intent, confidence, reasoning).
        """
        feats = self.extract_features(metrics, text_prompt)
        # If completely empty/benign telemetry with no error signals, return UNKNOWN_OFFLINE cleanly
        if max(feats[:4]) < 30.0 and sum(feats[7:]) == 0.0:
            return "UNKNOWN_OFFLINE", 0.50, "RandomForestClassifier: No anomalous telemetry or error signal detected."

        if self._rf_model is not None:
            probs = self._rf_model.predict_proba([feats])[0]
            classes = list(self._rf_model.classes_)
            best_idx = max(range(len(probs)), key=lambda i: probs[i])
            pred_intent = str(classes[best_idx])
            confidence = round(float(probs[best_idx]), 4)
            return (
                pred_intent,
                confidence,
                f"RandomForestClassifier (cv_acc={self.rules_model.get('accuracy_score', 0.0):.3f}): "
                f"predicted {pred_intent} with probability {confidence:.2f}.",
            )

        return "UNKNOWN_OFFLINE", 0.50, "Fallback: RandomForestClassifier unavailable."

    def auto_retrain_weekly(self, incident_history: List[Dict[str, Any]]) -> Dict[str, Any]:
        """
        Retrains the RandomForestClassifier with labeled production incident history and updates CV metrics.
        """
        extra_X: List[List[float]] = []
        extra_y: List[str] = []
        for rec in (incident_history or []):
            if not isinstance(rec, dict):
                continue
            label = str(rec.get("intent") or rec.get("label") or "").strip().upper()
            if label in self.intents:
                extra_X.append(self.extract_features(rec.get("metrics") or rec, str(rec.get("text_prompt") or rec.get("description") or "")))
                extra_y.append(label)

        self._train_random_forest(extra_X=extra_X, extra_y=extra_y)
        self._save_model(self.rules_model)
        return {
            "status": "RETRAINED_SUCCESS",
            "model_type": self.rules_model["model_type"],
            "total_samples": self.rules_model["training_samples"],
            "new_labeled_samples": len(extra_y),
            "accuracy": self.rules_model["accuracy_score"],
            "model_path": self.model_path,
        }
