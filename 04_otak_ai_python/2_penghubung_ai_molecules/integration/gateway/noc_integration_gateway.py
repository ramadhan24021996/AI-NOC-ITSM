"""SERVER.integration.gateway — NOC Integration Gateway facade."""

from integration.gateway.unified_gateway import UnifiedGateway

from .gateway_init_mixin import GatewayInitMixin
from .gateway_platform_mixin import GatewayPlatformMixin
from .gateway_routing_mixin import GatewayRoutingMixin
from .gateway_translation_mixin import GatewayTranslationMixin


class NOCIntegrationGateway(
    GatewayInitMixin,
    GatewayRoutingMixin,
    GatewayPlatformMixin,
    GatewayTranslationMixin,
    UnifiedGateway,
):
    """Implementasi konkret UnifiedGateway untuk AI Operations Platform."""
