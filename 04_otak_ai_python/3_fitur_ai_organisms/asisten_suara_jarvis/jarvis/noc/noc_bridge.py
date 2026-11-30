"""
SERVER.jarvis.noc.noc_bridge — JARVIS NOC Bridge
=================================================
Facade combining modular NOC Bridge mixins (<= 350L each).
"""
from jarvis.noc.noc_bridge_models import _HTTP_BACKEND, NOCBridgeBaseMixin, NOCBridgeResponse
from jarvis.noc.noc_bridge_dashboard import NOCBridgeDashboardMixin
from jarvis.noc.noc_bridge_ops import NOCBridgeOpsMixin
from jarvis.noc.noc_bridge_rca import NOCBridgeRCAMixin
from jarvis.noc.noc_bridge_fleet import NOCBridgeFleetMixin
from jarvis.noc.noc_bridge_menu import NOCBridgeMenuMixin

__all__ = ["NOCBridgeResponse", "JarvisNOCBridge", "_HTTP_BACKEND"]


class JarvisNOCBridge(
    NOCBridgeBaseMixin,
    NOCBridgeDashboardMixin,
    NOCBridgeOpsMixin,
    NOCBridgeRCAMixin,
    NOCBridgeFleetMixin,
    NOCBridgeMenuMixin,
):
    """Unified interface connecting JARVIS Presentation Runtime to Dashboard NOC Go API."""
    pass
