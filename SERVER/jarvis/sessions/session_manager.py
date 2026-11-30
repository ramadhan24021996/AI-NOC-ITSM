"""
SERVER.jarvis.sessions.session_manager — Backward-compatible re-export shim.
Canonical implementation lives in SERVER.jarvis.session.session_manager.
"""
from SERVER.jarvis.session.session_manager import SessionManager

__all__ = ["SessionManager"]
