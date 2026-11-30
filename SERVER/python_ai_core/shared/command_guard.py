"""
SERVER.python_ai_core.shared.command_guard
==========================================
Shared guardrail scanner detecting destructive commands, obfuscated flags,
pipe-to-shell patterns, command chaining, and subshell injections.
"""

import re
from typing import List, Optional

_DANGEROUS_LITERAL_PATTERNS = (
    "rm -rf /",
    "rm -rf /*",
    "mkfs",
    "dd if=/dev/zero",
    "dd if=/dev/urandom",
    "format c:",
    "del /f /s /q c:\\*",
    "del /q /f c:\\windows\\system32",
    "rd /s /q c:\\",
    "chmod -r 777 /",
    "drop database",
    "drop table",
    "truncate table",
    "iptables -f",
    "ufw disable",
    "> /dev/sda",
    ":(){ :|:& };:",
)

_DANGEROUS_REGEXES = (
    # `rm` recursive+force in arbitrary flag order/spacing targeting filesystem paths
    (r"(?<![a-z0-9_])rm\s+(?:-[a-z]*[rf][a-z]*\s+)*(?:--no-preserve-root\s+)?(?:/|\*|~)", "rm -rf / recursive deletion"),
    (r"(?<![a-z0-9_])rm\s+-[a-z]*r[a-z]*\s+-[a-z]*f[a-z]*\s+", "rm -r -f deletion"),
    (r"(?<![a-z0-9_])mkfs(?:\.[a-z0-9]+)?\b", "mkfs filesystem format"),
    (r"\bdd\s+if=/dev/(?:zero|urandom|null)\b", "dd raw block overwrite"),
    (r"\bformat\s+[a-z]:", "disk format command"),
    (r"\b(?:drop\s+(?:database|table|schema)|truncate\s+table)\b", "destructive SQL DDL"),
    (r"\b(?:curl|wget)\b[^|;\n]*\|\s*(?:ba|z|da)?sh\b", "remote payload piped to shell"),
    (r"\|\s*(?:ba|z|da)?sh\b", "pipe directly into shell interpreter"),
    (r"\bbase64\s+(?:-d|--decode)\b[^|\n]*\|", "base64 decode pipeline"),
    (r"\bpowershell(?:\.exe)?\s+[^\n]*-(?:e|ec|enc|encodedcommand)\b", "encoded PowerShell execution"),
    (r"(?:^|[;&|]\s*)(?:bash|sh|zsh|python[23]?|perl)\s+-(?:c|e)\b", "inline interpreter code execution"),
    (r"(?:;\s*|&&\s*|\|\|\s*)(?:rm|del|rd|mkfs|dd|format|shutdown|reboot|poweroff|killall|pkill|iptables|ufw|curl|wget|nc|ncat|bash|sh)\b", "chained shell command injection"),
    (r"\$\([^)]+\)|`[^`]+`", "subshell command substitution"),
)

_COMPILED_REGEXES = tuple((re.compile(pat, re.IGNORECASE), label) for pat, label in _DANGEROUS_REGEXES)

_FENCED_BLOCK_RE = re.compile(r"```([a-zA-Z0-9_-]*)\s*\n(.*?)```", re.DOTALL | re.IGNORECASE)
_SHELL_FENCE_LANGS = {"", "sh", "bash", "shell", "zsh", "powershell", "pwsh", "cmd", "bat", "sql"}


def find_dangerous_command_pattern(command_or_text: Optional[str]) -> Optional[str]:
    """
    Scans a command or script block for destructive or injection patterns.
    Returns a human-readable matched pattern label, or None if clean.
    """
    if not command_or_text or not isinstance(command_or_text, str):
        return None

    normalized_ws = re.sub(r"[ \t]+", " ", command_or_text).strip()
    lower_norm = normalized_ws.lower()

    for pat in _DANGEROUS_LITERAL_PATTERNS:
        if pat in lower_norm:
            return pat

    for regex, label in _COMPILED_REGEXES:
        if regex.search(normalized_ws):
            return label

    return None


def has_unmatched_quotes(command: Optional[str]) -> bool:
    """Checks basic double/single quote parity for CLI command strings."""
    if not command or not isinstance(command, str):
        return False
    return command.count('"') % 2 != 0 or command.count("'") % 2 != 0


def extract_fenced_command_blocks(markdown_text: Optional[str]) -> List[str]:
    """
    Extracts all fenced code blocks (sh, bash, powershell, cmd, sql, untagged, etc.)
    from markdown SOP text regardless of tag casing.
    """
    if not markdown_text or not isinstance(markdown_text, str):
        return []
    blocks: List[str] = []
    for lang, body in _FENCED_BLOCK_RE.findall(markdown_text):
        lang_norm = (lang or "").strip().lower()
        if lang_norm in _SHELL_FENCE_LANGS and body.strip():
            blocks.append(body.strip())
    return blocks
