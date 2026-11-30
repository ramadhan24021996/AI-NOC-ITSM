"""
SERVER.repositories Domain Package
Repository Pattern + Unit of Work + Concrete Persistence Implementations (PostgreSQL, pgvector, Redis).
ZERO SQL in business logic — all data access passes strictly through these interfaces.
"""
from repositories.base_repository import BaseRepository
from repositories.unit_of_work import UnitOfWork
from repositories.incident_repository import IncidentRepository
from repositories.knowledge_repository import KnowledgeEntityRepository
from repositories.memory_repository import MemoryEntityRepository
from repositories.audit_repository import AuditRepository
from repositories.vector_repository import VectorRepository
from repositories.postgres_impl.postgres_incident_repo import PostgresIncidentRepository
from repositories.postgres_impl.pgvector_knowledge_repo import PgVectorRepository
from repositories.postgres_impl.redis_state_repo import RedisStateManager
from repositories.postgres_impl.postgres_unit_of_work import PostgresUnitOfWork

__all__ = [
    "BaseRepository", "UnitOfWork",
    "IncidentRepository", "KnowledgeEntityRepository",
    "MemoryEntityRepository", "AuditRepository", "VectorRepository",
    "PostgresIncidentRepository", "PgVectorRepository",
    "RedisStateManager", "PostgresUnitOfWork",
]
