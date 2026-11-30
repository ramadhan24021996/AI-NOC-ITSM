"""Formal OSI 7-Layer Knowledge Table for Enterprise AI-NOC-ITSM."""

from typing import Any, Dict


OSI_LAYER_KNOWLEDGE: Dict[int, Dict[str, Any]] = {
    1: {
        "layer": 1,
        "name": "Physical",
        "indonesian_name": "Lapisan Fisik & Media Transmisi",
        "description": "Media transmisi data fisik, link kabel, transceiver optik, daya, dan disk fisik storage host.",
        "components": [
            "Kabel UTP/STP RJ45", "Fiber Optic Patchcord", "Transceiver SFP/SFP+",
            "NIC Controller & PHY Chip", "Power Supply (PSU)", "Storage SAS/SATA/NVMe",
            "Port Switch Fisik", "Antarmuka eth0/enp3s0"
        ],
        "symptoms": [
            "carrier = 0 (Link Down)", "rx_crc_errors bertambah drastis",
            "Optical RX Power drop (< -20 dBm)", "Speed/Duplex Mismatch (100Mbps Half-Duplex)",
            "Disk Full / ENOSPC (Free Space < 5%)", "SMART Bad Sector Disk Error"
        ],
        "cascading_targets": [2, 3, 4, 5, 6, 7],
        "sops": [
            {"id": "SOP-PHY-01", "name": "Disk Space Vacuum & Journal Cleanup", "risk": "LOW", "command": "rm -rf /tmp/*; journalctl --vacuum-size=500M"},
            {"id": "SOP-PHY-02", "name": "Physical NIC Link Cycle", "risk": "MEDIUM", "command": "ip link set <iface> down && sleep 2 && ip link set <iface> up"},
            {"id": "SOP-PHY-03", "name": "SFP Port Bounce & Hardware Re-seat", "risk": "HIGH", "command": "Manual HITL Technician Action"}
        ],
        "rule6_verification": {
            "required_post_metrics": ["carrier == 1", "speed >= 100Mbps", "disk_free_pct >= 10"],
            "verification_explanation": "Link fisik wajib terdeteksi aktif (carrier 1) atau partisi disk memiliki ruang bebas aman (>10%)."
        }
    },
    2: {
        "layer": 2,
        "name": "Data Link",
        "indonesian_name": "Lapisan Jalur Data & Switching",
        "description": "Pengalamatan MAC perangkat keras, switching Ethernet, pemisahan VLAN, STP, dan resolusi ARP.",
        "components": [
            "Switch Layer-2", "Frame Ethernet", "MAC Address Table",
            "VLAN 802.1Q", "Spanning Tree Protocol (STP/RSTP)", "ARP Table & Neighbor Cache",
            "Virtual Bridge (docker0, ovs)", "Wi-Fi Access Point (BSSID, RSSI 802.11)"
        ],
        "symptoms": [
            "ARP Inconsistency / Table Drop", "MAC Address Flapping",
            "STP Topology Change Notification (TCN) Storm", "Broadcast Storm (> 50k pps)",
            "Wi-Fi RSSI Drop (< -85 dBm)", "Virtual Bridge Port Desynchronization"
        ],
        "cascading_targets": [3, 4, 5, 6, 7],
        "sops": [
            {"id": "SOP-DAT-01", "name": "Flush ARP Cache & Neighbor Table", "risk": "LOW", "command": "ip neighbor flush all"},
            {"id": "SOP-DAT-02", "name": "Reset Virtual Bridge Interface", "risk": "MEDIUM", "command": "ip link set docker0 down && ip link set docker0 up"},
            {"id": "SOP-DAT-03", "name": "STP Root Guard & Loop Port Disable", "risk": "HIGH", "command": "HITL Switch Port Shutdown"}
        ],
        "rule6_verification": {
            "required_post_metrics": ["arp_resolved == True", "wifi_rssi_dbm > -75", "broadcast_pps < 5000"],
            "verification_explanation": "MAC default gateway wajib teresolusi (REACHABLE), broadcast pps normal, atau RSSI Wi-Fi kembali di atas -75 dBm."
        }
    },
    3: {
        "layer": 3,
        "name": "Network",
        "indonesian_name": "Lapisan Jaringan & Routing",
        "description": "Pengalamatan logika IP, pemilihan rute default gateway, dynamic routing BGP/OSPF, dan inspeksi ICMP.",
        "components": [
            "IP Address (IPv4/IPv6)", "Subnet & CIDR", "Default Gateway",
            "Kernel Route Table", "BGP / OSPF Router Daemons", "ICMP Protocol",
            "NAT / PAT Engine", "Firewall (iptables, nftables, conntrack)"
        ],
        "symptoms": [
            "ICMP Packet Loss > 5% ke gateway", "RTT Latensi melonjak (> 250ms)",
            "Default route 0.0.0.0/0 hilang", "BGP Peer Down / Flapping",
            "conntrack: table full, dropping packet", "Destination Host Unreachable"
        ],
        "cascading_targets": [4, 5, 6, 7],
        "sops": [
            {"id": "SOP-NET-01", "name": "Kernel Route Table & Cache Flush", "risk": "LOW", "command": "ip route flush cache"},
            {"id": "SOP-NET-02", "name": "Conntrack Table Flush & Firewall Sync", "risk": "MEDIUM", "command": "conntrack -F && iptables -Z"},
            {"id": "SOP-NET-03", "name": "Dual-ISP Gateway Failover Switch", "risk": "HIGH", "command": "ip route replace default via <backup_gw>"}
        ],
        "rule6_verification": {
            "required_post_metrics": ["ping_loss_pct == 0", "latency_ms < 50", "route_active == True"],
            "verification_explanation": "Ping ICMP ke default gateway wajib 100% reply (0% packet loss) dan latensi normal di bawah 50ms."
        }
    },
    4: {
        "layer": 4,
        "name": "Transport",
        "indonesian_name": "Lapisan Transportasi & Port/Socket",
        "description": "Komunikasi ujung-ke-ujung berbasis port TCP/UDP, handshake koneksi, dan kontrol aliran data.",
        "components": [
            "Protokol TCP (3-Way Handshake, ACK)", "Protokol UDP", "Port Numbers (1-65535)",
            "Ephemeral Port Pool", "Kernel Socket Buffers", "Flow Control & Window Size"
        ],
        "symptoms": [
            "TCP Retransmission Rate > 3%", "Akumulasi TIME_WAIT / CLOSE_WAIT > 10.000",
            "TCP Connection Refused (port closed)", "Ephemeral Port Allocation Exhaustion",
            "TCP RST Flag berulang", "TCP SYN Timeout (SYN_SENT)"
        ],
        "cascading_targets": [5, 6, 7],
        "sops": [
            {"id": "SOP-TRN-01", "name": "TCP TIME_WAIT Socket Recycling", "risk": "LOW", "command": "sysctl -w net.ipv4.tcp_tw_reuse=1"},
            {"id": "SOP-TRN-02", "name": "Ephemeral Port Pool Expansion", "risk": "LOW", "command": "sysctl -w net.ipv4.ip_local_port_range='1024 65535'"},
            {"id": "SOP-TRN-03", "name": "Purge Hanging Network Socket Daemon", "risk": "MEDIUM", "command": "kill -HUP <socket_pid>"}
        ],
        "rule6_verification": {
            "required_post_metrics": ["handshake_success == True", "time_wait_count < 1000", "port_listening == True"],
            "verification_explanation": "Koneksi handshake TCP berhasil (< 30ms), akumulasi socket TIME_WAIT turun di bawah 1.000, dan port target LISTEN."
        }
    },
    5: {
        "layer": 5,
        "name": "Session",
        "indonesian_name": "Lapisan Sesi & Komunikasi Antar-Layanan",
        "description": "Manajemen sesi terdistribusi, message broker queues, remote procedure call (RPC), dan status autentikasi.",
        "components": [
            "Distributed Session Cache (Redis)", "Message Streaming Bus (NATS JetStream, Kafka)",
            "Remote Procedure Call (gRPC Channels)", "SMB / CIFS File Shares",
            "Session Heartbeat & Keepalive", "Auth Token Lifecycle"
        ],
        "symptoms": [
            "Redis connection timeout / NOAUTH", "NATS Queue Backlog > 5.000 messages",
            "gRPC Channel TRANSIENT_FAILURE", "SMB File Share Disconnected",
            "Session Auth Token expired massal", "Distributed Lock Deadlock"
        ],
        "cascading_targets": [6, 7],
        "sops": [
            {"id": "SOP-SES-01", "name": "Redis Cache & Session Store Sync", "risk": "LOW", "command": "redis-cli ping"},
            {"id": "SOP-SES-02", "name": "NATS JetStream Messaging Broker Auto-Heal", "risk": "MEDIUM", "command": "docker restart osi-nats"},
            {"id": "SOP-SES-03", "name": "Reset gRPC Channel Connection Pool", "risk": "LOW", "command": "Re-instantiate gRPC Client Stubs"}
        ],
        "rule6_verification": {
            "required_post_metrics": ["redis_pong == True", "nats_backlog == 0", "grpc_ready == True"],
            "verification_explanation": "Redis merespon PONG (< 5ms), antrean backlog NATS habis (0 pesan), atau channel gRPC berstatus READY."
        }
    },
    6: {
        "layer": 6,
        "name": "Presentation",
        "indonesian_name": "Lapisan Presentasi, Enkripsi, & Format Data",
        "description": "Enkripsi dan dekripsi SSL/TLS, sertifikat keamanan X.509, serialisasi format data (JSON/Protobuf), dan kompresi.",
        "components": [
            "TLS / SSL Engine (OpenSSL, TLS 1.3)", "Sertifikat Digital X.509 & CA Bundles",
            "Nginx TLS Ingress Termination", "Data Serializer (JSON, Protobuf, Base64)",
            "Data Compression (gzip, brotli)", "Character Set Encoders (UTF-8)"
        ],
        "symptoms": [
            "SSL_ERROR_SYSCALL / Handshake Failure", "TLS Certificate Expired (sisa <= 0 hari)",
            "Cipher Suite Mismatch", "JSON Parse Error / Malformed Protobuf Payload",
            "Compression Buffer Overflow"
        ],
        "cascading_targets": [7],
        "sops": [
            {"id": "SOP-PRS-01", "name": "TLS Certificate Reload & Nginx Graceful Reload", "risk": "LOW", "command": "nginx -t && nginx -s reload"},
            {"id": "SOP-PRS-02", "name": "Purge Compression & Encoding Buffer Cache", "risk": "LOW", "command": "Purge static cache buffers"},
            {"id": "SOP-PRS-03", "name": "Re-bind Root CA bundle & key permissions", "risk": "MEDIUM", "command": "chmod 600 /etc/ssl/certs/*.key"}
        ],
        "rule6_verification": {
            "required_post_metrics": ["tls_handshake_ok == True", "cert_valid_days > 15"],
            "verification_explanation": "Handshake OpenSSL TLS sukses (exit-code 0) dan masa berlaku sertifikat terkonfirmasi > 15 hari."
        }
    },
    7: {
        "layer": 7,
        "name": "Application",
        "indonesian_name": "Lapisan Aplikasi & Layanan Bisnis",
        "description": "Aplikasi pengguna akhir, web portal, basis data operasional, proses kasir POS, dan layanan cetak toko.",
        "components": [
            "Web Ingress Server (Nginx)", "Basis Data Operasional (PostgreSQL)",
            "Windows Print Spooler Service", "Python AI Core & Ingestion Daemon",
            "n8n Workflow Automation", "POS Transaction Manager", "DNS Resolver (systemd-resolved)"
        ],
        "symptoms": [
            "HTTP 500, 502 Bad Gateway, 504 Timeout", "PostgreSQL Deadlock / Idle in Transaction > 5m",
            "Windows Print Spooler Frozen (spoolsv.exe hang)", "Print Queue Macet (> 10 dokumen)",
            "Python AI Core Token/Memory Exhaustion", "DNS SERVFAIL / NXDOMAIN"
        ],
        "cascading_targets": [],
        "sops": [
            {"id": "SOP-APP-01", "name": "PostgreSQL Deadlock Termination", "risk": "MEDIUM", "command": "SELECT pg_terminate_backend(pid)..."},
            {"id": "SOP-APP-02", "name": "Windows Print Spooler Auto-Restart & Queue Purge", "risk": "LOW", "command": "net stop spooler && del /Q /F ... && net start spooler"},
            {"id": "SOP-APP-03", "name": "Python AI Supervision Daemon Auto-Heal", "risk": "LOW", "command": "docker restart osi-python-ai-core"},
            {"id": "SOP-APP-04", "name": "Ingestion Stream Buffer Reset", "risk": "LOW", "command": "docker restart osi-ingestion-server"}
        ],
        "rule6_verification": {
            "required_post_metrics": ["http_status == 200", "deadlocks_count == 0", "spooler_running == True", "print_queue_length == 0"],
            "verification_explanation": "HTTP status 200 OK, active deadlock database 0, atau service Spooler berstatus RUNNING dengan print queue 0."
        }
    }
}
