"""Test-only deterministic OutputSynthesizerImplementation moved out of production adapters."""

import asyncio
from typing import Any, Dict, Optional, Tuple

from adapters.output_synthesizer import OutputSynthesizerInterface, SynthesizerConfig


class DeterministicTestSynthesizer(OutputSynthesizerInterface):
    """Deterministic structured synthesizer reserved strictly for automated tests."""

    def __init__(self, config: SynthesizerConfig):
        self.config = config

    async def synthesize_async(
        self,
        raw_input: Optional[str] = "",
        evidence: str = "",
        metadata: Optional[Dict[str, Any]] = None,
    ) -> Tuple[str, float]:
        raw_input = raw_input or ""
        await asyncio.sleep(0.001)
        res = f"""### Executive Summary
Sistem terdeteksi mengalami anomali operasional.

### Issue Analysis
{evidence or 'Netdata telemetry anomaly detected.'}

### Root Cause Analysis
Automated Causal Analysis determined potential root cause.

### Recommendation
1. Lakukan pemantauan beban kerja.

### Action Plan
- Verifikasi status konektivitas agent."""
        return res, 1.0
