"""Intent classification training corpus and OSI layer domain mapping tables."""

TRAINING_DATA = {
    # Infrastructure & Compute
    "CPU_EXHAUSTION": "cpu high 95% utilization processor wmiprvse msmpeng task manager slow lag spike thread pool prosesor lemot terbeban 100%",
    "MEMORY_LEAK": "ram memory leak swap 95% usage out of memory oom kill exhausted consumption memori bocor penuh kehabisan ram habis",
    "DISK_FULL": "disk full space 500mb storage c: cleanup temp block io bottleneck harddisk penuh kapasitas sisa sedikit bersih temp",
    "GPU_OVERHEAT": "gpu utilization nvidia amd overheat 90% cuda graphics thermal throttling vga panas kipas mati",
    "LINUX_KERNEL_PANIC": "linux kernel panic oops crash segmentation fault dmesg trace sistem hang crash mati mendadak",
    
    # Network & Connectivity
    "NETWORK_OFFLINE": "network offline ping failed connection dropped tracert timeout unreachable router switch jaringan putus rto tidak bisa ping terputus internet mati",
    "DNS_RESOLUTION_FAILURE": "dns resolution failed name server timeout unresolvable cache expired 53 gagal resolved nslookup domain tidak terhubung",
    "DHCP_EXHAUSTION": "dhcp pool exhausted no ip address lease failed apipa 169.254 ip tidak dapat alokasi ip habis full",
    "VPN_DISCONNECT": "vpn disconnect forticlient cisco anyconnect rasdial tunnel dropped ipsec vpn terputus gagal konek",
    "WIFI_DEGRADATION": "wifi signal weak dropped access point interference packet loss wlan sinyal jelek lemot rontok",
    "FIREWALL_BLOCK": "firewall blocked drop deny port closed policy security group iptables ufw diblokir port tertutup blokir policy",
    
    # Web & Application Servers
    "IIS_CRASH": "iis application pool crash w3wp stopped worker process 503 unavailable web apppool mati web error",
    "APACHE_TIMEOUT": "apache httpd worker timeout connection reset maxclients queued web lemot ngantri max client",
    "NGINX_GATEWAY_ERROR": "nginx 502 bad gateway 504 timeout upstream failed web proxy 502 error gateway rto",
    
    # Databases & Queues
    "POSTGRESQL_LOCK": "postgresql pgsql lock deadlock connection pool max_connections slow query database terkunci kueri lambat macet lock pg",
    "MYSQL_CRASH": "mysql mariadb innodb crash out of memory max_allowed_packet db error mariadb mati crash korup",
    "SQL_SERVER_TIMEOUT": "sql server mssql deadlocked timeout query execution tempdb full database timeout query gantung",
    "ORACLE_TABLESPACE_FULL": "oracle ora- tablespace full temp extent maximum database ora error tablespace habis",
    "REDIS_OOM": "redis oom command not allowed memory maxmemory eviction cache penuh redis crash out of memory",
    "KAFKA_LAG": "kafka consumer lag broker offline partition rebalance zookeeper timeout antrean kafka tertahan lag tinggi",
    "RABBITMQ_QUEUE_FULL": "rabbitmq queue full unacked messages connection blocked memory alarm antrian rabbitmq sisa 0",
    
    # Virtualization & Containers
    "DOCKER_CONTAINER_EXIT": "docker container exit crashed restart loop oomkilled dockerd kontainer mati restart terus",
    "KUBERNETES_POD_CRASH": "kubernetes k8s pod crashloopbackoff evict pending node offline kubelet pod crash k8s error",
    "VMWARE_DATASTORE_LATENCY": "vmware esxi vsphere datastore latency snapshot consolidate vcenter vmware lambat io tinggi",
    "HYPERV_VM_STUCK": "hyper-v vm stuck saved state stopping checkpoint virtual machine vm hang tidak bisa di-start",
    
    # Storage & Backup
    "SAN_PATH_DOWN": "san storage area network multipath dead fiber channel iscsi lun dropped jalur san putus lun hilang",
    "NAS_UNREACHABLE": "nas nfs smb cifs mount failed stale file handle unreachable nas tidak bisa di-akses share folder mati",
    "BACKUP_FAILED": "backup failed snapshot vss writer error veeam shadow copy timeout gagal backup snapshot error",
    
    # Security & Identity
    "SECURITY_THREAT_LOGIN": "failed login event 4625 ssh failed password brute force security auth akun dikunci password salah berkali kali",
    "ACTIVE_DIRECTORY_REPLICATION": "active directory ad replication failed tombstone dcdiag domain controller ad gagal replikasi domain controller error",
    "CERTIFICATE_EXPIRED": "certificate expired ssl tls cert invalid sslv3 handshake failed x509 sertifikat ssl kadaluarsa cert expired",
    "WINDOWS_UPDATE_FAILED": "windows update failed wsus patch error rollback pending reboot gagal update patch windows restart loop",
    
    # Peripherals
    "PRINTER_STALLED": "printer spooler offline stalled queue printjob print spooling jam printer macet gagal cetak struk kasir spooler mati",

    # Fix F3 — Service Status
    "SERVICE_STATUS": "service layanan cek service status service nats rabbitmq api gateway websocket redis kafka broker running stopped core services n8n workflow ota agent",

    # Feature 4 — Panel Navigation
    "PANEL_NAVIGATE": "panel buka panel tampilkan dashboard navigate pergi ke halaman insiden fleet perangkat ai log logs printer sla overview ringkasan",

    # Feature 5 — Network Diagnostics
    "NETWORK_DIAGNOSTICS": "ping traceroute cek koneksi tes jaringan network test diagnosa jaringan latency delay packet loss mtr pathping hop unreachable icmp",

    # Feature 6 — Offline Device Summary
    "OFFLINE_DEVICES": "siapa offline mana offline perangkat mati device offline node mati offline sekarang berapa yang mati tidak online tidak terhubung disconnected unreachable",

    # Feature 8 — HITL Approval
    "HITL_APPROVAL": "approve setujui hitl konfirmasi persetujuan tolak reject batalkan hitl pending approval insiden INC remediasi tindakan disetujui ditolak",

    # Feature 9 — Audit Log
    "AUDIT_LOG_QUERY": "audit log riwayat operasional history audit trail log aktivitas siapa melakukan apa terjadi rekam jejak activity log catatan sistem",

    # Feature 10 — Dispatch Engineer
    "DISPATCH_ENGINEER": "teknisi assign tugaskan kirim teknisi work order dispatch field engineer insiden lapangan penugasan tim lapangan siapa bertugas"
}

# ── 2. INTENT -> OSI LAYER MAPPING ─────────────────────────────────────────
OSI_MAPPING = {
    "CPU_EXHAUSTION": {"osi_layer": 7, "domain": "Compute/Application", "evidence_required": ["Process List", "CPU Metrics", "Service States"]},
    "MEMORY_LEAK": {"osi_layer": 7, "domain": "Compute/Application", "evidence_required": ["RAM Metrics", "OOM Logs", "Process Heap"]},
    "DISK_FULL": {"osi_layer": 1, "domain": "Storage", "evidence_required": ["Disk Usage", "Temp Files", "IOPS"]},
    "GPU_OVERHEAT": {"osi_layer": 1, "domain": "Compute", "evidence_required": ["Thermal Sensors", "GPU Load"]},
    "LINUX_KERNEL_PANIC": {"osi_layer": 1, "domain": "OS/Kernel", "evidence_required": ["dmesg", "syslog", "Kernel Trace"]},
    
    "NETWORK_OFFLINE": {"osi_layer": 3, "domain": "Network", "evidence_required": ["ICMP Ping", "Gateway ARP", "Routing Table"]},
    "DNS_RESOLUTION_FAILURE": {"osi_layer": 7, "domain": "Network Services", "evidence_required": ["nslookup", "resolv.conf", "DNS Cache"]},
    "DHCP_EXHAUSTION": {"osi_layer": 3, "domain": "Network Services", "evidence_required": ["DHCP Leases", "IPConfig", "Scope Stats"]},
    "VPN_DISCONNECT": {"osi_layer": 4, "domain": "Network Security", "evidence_required": ["VPN Logs", "Tunnel Status", "Routing"]},
    "WIFI_DEGRADATION": {"osi_layer": 1, "domain": "Wireless", "evidence_required": ["Signal Strength", "WLAN AutoConfig", "BSSID"]},
    "FIREWALL_BLOCK": {"osi_layer": 4, "domain": "Security", "evidence_required": ["Firewall Rules", "Dropped Packets", "Port Scan"]},
    
    "IIS_CRASH": {"osi_layer": 7, "domain": "Web Server", "evidence_required": ["IIS Logs", "Event Viewer", "AppPool Status"]},
    "APACHE_TIMEOUT": {"osi_layer": 7, "domain": "Web Server", "evidence_required": ["Apache Error Log", "Connection Count", "Resource Limits"]},
    "NGINX_GATEWAY_ERROR": {"osi_layer": 7, "domain": "Web Server", "evidence_required": ["Nginx Access Log", "Upstream Status", "TCP Sockets"]},
    
    "POSTGRESQL_LOCK": {"osi_layer": 7, "domain": "Database", "evidence_required": ["pg_stat_activity", "Lock Wait Info", "Slow Queries"]},
    "MYSQL_CRASH": {"osi_layer": 7, "domain": "Database", "evidence_required": ["MySQL Error Log", "InnoDB Status", "System RAM"]},
    "SQL_SERVER_TIMEOUT": {"osi_layer": 7, "domain": "Database", "evidence_required": ["SQL Error Log", "Active Sessions", "Blocking Locks"]},
    "ORACLE_TABLESPACE_FULL": {"osi_layer": 7, "domain": "Database", "evidence_required": ["DBA_TABLESPACES", "Alert Log", "Datafile Sizes"]},
    "REDIS_OOM": {"osi_layer": 7, "domain": "In-Memory DB", "evidence_required": ["INFO memory", "Eviction Stats", "Keyspace"]},
    "KAFKA_LAG": {"osi_layer": 7, "domain": "Message Queue", "evidence_required": ["Consumer Group Lag", "Broker Logs", "Partition State"]},
    "RABBITMQ_QUEUE_FULL": {"osi_layer": 7, "domain": "Message Queue", "evidence_required": ["Queue Depth", "Unacked Msgs", "Memory Alarms"]},
    
    "DOCKER_CONTAINER_EXIT": {"osi_layer": 7, "domain": "Container", "evidence_required": ["Docker Inspect", "Container Logs", "OOM Stats"]},
    "KUBERNETES_POD_CRASH": {"osi_layer": 7, "domain": "Orchestration", "evidence_required": ["kubectl describe", "Pod Logs", "Node Events"]},
    "VMWARE_DATASTORE_LATENCY": {"osi_layer": 2, "domain": "Virtualization", "evidence_required": ["esxtop", "Datastore IOPS", "VMware Events"]},
    "HYPERV_VM_STUCK": {"osi_layer": 2, "domain": "Virtualization", "evidence_required": ["Hyper-V Logs", "VM State", "Host Resources"]},
    
    "SAN_PATH_DOWN": {"osi_layer": 2, "domain": "Storage Network", "evidence_required": ["Multipath status", "iSCSI sessions", "FC Zoning"]},
    "NAS_UNREACHABLE": {"osi_layer": 3, "domain": "Storage Network", "evidence_required": ["NFS/SMB Mounts", "Network Ping", "NAS Uptime"]},
    "BACKUP_FAILED": {"osi_layer": 7, "domain": "Data Protection", "evidence_required": ["Backup Logs", "VSS Writers", "Snapshot Storage"]},
    
    "SECURITY_THREAT_LOGIN": {"osi_layer": 7, "domain": "Security", "evidence_required": ["Event ID 4625", "auth.log", "Source IP"]},
    "ACTIVE_DIRECTORY_REPLICATION": {"osi_layer": 7, "domain": "Identity", "evidence_required": ["repadmin", "dcdiag", "Event Viewer Directory"]},
    "CERTIFICATE_EXPIRED": {"osi_layer": 6, "domain": "Security", "evidence_required": ["Cert Expiry Date", "Keystore", "SSL Labs"]},
    "WINDOWS_UPDATE_FAILED": {"osi_layer": 7, "domain": "OS", "evidence_required": ["WindowsUpdate.log", "CBS.log", "Pending Reboots"]},
    
    "PRINTER_STALLED": {"osi_layer": 7, "domain": "Peripheral", "evidence_required": ["Spooler State", "Printer Queue", "Device Ping"]},

    # Fix F3 & New Features
    "SERVICE_STATUS": {"osi_layer": 7, "domain": "Core Services", "evidence_required": ["Service State", "Port Reachability", "Process Status"]},
    "PANEL_NAVIGATE": {"osi_layer": 7, "domain": "Dashboard UI", "evidence_required": ["Panel ID", "Target URL"]},
    "NETWORK_DIAGNOSTICS": {"osi_layer": 3, "domain": "Network", "evidence_required": ["ICMP Ping", "Traceroute", "Latency"]},
    "OFFLINE_DEVICES": {"osi_layer": 1, "domain": "Fleet Health", "evidence_required": ["Device Status DB", "Last Seen Timestamp", "Site ID"]},
    "HITL_APPROVAL": {"osi_layer": 7, "domain": "Governance", "evidence_required": ["Incident ID", "Approval Status", "Operator Auth"]},
    "AUDIT_LOG_QUERY": {"osi_layer": 7, "domain": "Audit", "evidence_required": ["jarvis_audit_trail", "Timestamp", "Operator"]},
    "DISPATCH_ENGINEER": {"osi_layer": 7, "domain": "Operations", "evidence_required": ["Incident ID", "Site ID", "Telegram Notification"]}
}
