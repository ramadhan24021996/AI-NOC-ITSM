"""
SERVER.memory.governance package
================================
Enterprise Knowledge Governance Platform components:
  - KnowledgeVersionManager
  - KnowledgeQualityChecker
  - KnowledgeDuplicateDetector
  - KnowledgeLinker
  - KnowledgeFreshnessManager
"""
from memory.governance.version_manager import KnowledgeVersionManager
from memory.governance.quality_checker import KnowledgeQualityChecker, QualityScorecard
from memory.governance.duplicate_detector import KnowledgeDuplicateDetector, DuplicateCheckResult
from memory.governance.knowledge_linker import KnowledgeLinker
from memory.governance.freshness_manager import KnowledgeFreshnessManager, FreshnessStatus

__all__ = [
    "KnowledgeVersionManager",
    "KnowledgeQualityChecker",
    "QualityScorecard",
    "KnowledgeDuplicateDetector",
    "DuplicateCheckResult",
    "KnowledgeLinker",
    "KnowledgeFreshnessManager",
    "FreshnessStatus",
]
