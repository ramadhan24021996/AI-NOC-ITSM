"""Technical NOC acronym expansion map and Indonesian cardinal number verbalizer."""

from typing import Dict, List


ACRONYM_MAP: Dict[str, str] = {
    # Sistem & Infrastruktur
    "CPU":   "C-P-U",
    "RAM":   "R-A-M",
    "GPU":   "G-P-U",
    "HDD":   "H-D-D",
    "SSD":   "S-S-D",
    "UPS":   "U-P-S",
    "NAS":   "N-A-S",
    "SAN":   "S-A-N",
    "PDU":   "P-D-U",
    # Jaringan & Protokol
    "BGP":   "B-G-P",
    "OSPF":  "O-S-P-F",
    "VLAN":  "V-L-A-N",
    "VPN":   "V-P-N",
    "DNS":   "D-N-S",
    "DHCP":  "D-H-C-P",
    "NTP":   "N-T-P",
    "SNMP":  "S-N-M-P",
    "ICMP":  "I-C-M-P",
    "TCP":   "T-C-P",
    "UDP":   "U-D-P",
    "HTTP":  "H-T-T-P",
    "HTTPS": "H-T-T-P-S",
    "FTP":   "F-T-P",
    "SSH":   "S-S-H",
    "RDP":   "R-D-P",
    "VNC":   "V-N-C",
    "API":   "A-P-I",
    "IP":    "I-P",
    # ITSM & SLA
    "SLA":   "S-L-A",
    "SLO":   "S-L-O",
    "SLI":   "S-L-I",
    "ITSM":  "I-T-S-M",
    "CMDB":  "C-M-D-B",
    "ITIL":  "I-T-I-L",
    "OLA":   "O-L-A",
    "NOC":   "N-O-C",
    "SOC":   "S-O-C",
    "HITL":  "H-I-T-L",
    "MTTR":  "M-T-T-R",
    "MTBF":  "M-T-B-F",
    "RTO":   "R-T-O",
    "RPO":   "R-P-O",
    # Platform & Tools
    "RCA":   "R-C-A",
    "OPA":   "O-P-A",
    "MCP":   "M-C-P",
    "LLM":   "L-L-M",
    "AI":    "A-I",
    "ML":    "M-L",
    "CI":    "C-I",
    "CD":    "C-D",
    "DB":    "D-B",
    "SQL":   "S-Q-L",
    "ORM":   "O-R-M",
    "GW":    "Gateway",
    "SBY":   "Surabaya",
    "JKT":   "Jakarta",
    "BDG":   "Bandung",
    "TTF":   "T-T-F",
    "DAG":   "D-A-G",
    "RRF":   "R-R-F",
    "OLS":   "O-L-S",
    "PCM":   "P-C-M",
    "WS":    "Web-Socket",
    "OK":    "O-K",
}

# =============================================================================
# ANGKA KARDINAL → KATA BAHASA INDONESIA
# =============================================================================
_ONES: List[str] = [
    "", "satu", "dua", "tiga", "empat", "lima",
    "enam", "tujuh", "delapan", "sembilan", "sepuluh",
    "sebelas", "dua belas", "tiga belas", "empat belas", "lima belas",
    "enam belas", "tujuh belas", "delapan belas", "sembilan belas",
]
_TENS: List[str] = [
    "", "", "dua puluh", "tiga puluh", "empat puluh", "lima puluh",
    "enam puluh", "tujuh puluh", "delapan puluh", "sembilan puluh",
]


def _number_to_words_id(n: int) -> str:
    """Konversi integer ke kata Bahasa Indonesia (0-999.999)."""
    if n < 0:
        return "minus " + _number_to_words_id(-n)
    if n == 0:
        return "nol"
    if n < 20:
        return _ONES[n]
    if n < 100:
        t, o = divmod(n, 10)
        return _TENS[t] + (" " + _ONES[o] if o else "")
    if n < 1000:
        h, rem = divmod(n, 100)
        prefix = "seratus" if h == 1 else _ONES[h] + " ratus"
        return prefix + (" " + _number_to_words_id(rem) if rem else "")
    if n < 1_000_000:
        th, rem = divmod(n, 1000)
        prefix = "seribu" if th == 1 else _number_to_words_id(th) + " ribu"
        return prefix + (" " + _number_to_words_id(rem) if rem else "")
    return str(n)
