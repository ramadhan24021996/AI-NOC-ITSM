"""Unit Tests — JARVIS Persona Voice Config & Narrative Pipeline."""
import os
import sys
import unittest

sys.path.insert(0, os.path.abspath(os.path.join(os.path.dirname(__file__), "../..")))

# ============================================================================
# TEST: PersonaVoiceConfig
# ============================================================================

class TestPersonaVoiceConfig(unittest.TestCase):
    """Unit tests untuk persona_voice_config — registry suara per persona."""

    def setUp(self):
        from jarvis.voice.persona_voice_config import (
            PERSONA_VOICE_REGISTRY,
            get_voice_profile,
            get_voice_name,
            get_prosody_for_severity,
            list_all_personas,
        )
        self.registry = PERSONA_VOICE_REGISTRY
        self.get_voice_profile = get_voice_profile
        self.get_voice_name = get_voice_name
        self.get_prosody_for_severity = get_prosody_for_severity
        self.list_all_personas = list_all_personas

    def test_all_required_personas_registered(self):
        """Semua persona wajib harus terdaftar."""
        required = {"noc_engineer", "incident_manager", "executive", "alert_mode"}
        registered = set(self.registry.keys())
        missing = required - registered
        self.assertEqual(missing, set(), f"Missing personas: {missing}")

    def test_all_personas_have_primary_voice(self):
        """Setiap persona harus memiliki primary_voice yang tidak kosong."""
        for persona_id, profile in self.registry.items():
            self.assertTrue(
                profile.primary_voice,
                f"Persona '{persona_id}' has empty primary_voice"
            )
            # Voice harus format valid Microsoft Azure Neural TTS
            self.assertIn("Neural", profile.primary_voice,
                f"Voice '{profile.primary_voice}' for persona '{persona_id}' is not a Neural voice")

    def test_all_personas_have_indonesian_voice(self):
        """Semua voice harus berformat Bahasa Indonesia (id-ID)."""
        for persona_id, profile in self.registry.items():
            self.assertTrue(
                profile.primary_voice.startswith("id-ID"),
                f"Persona '{persona_id}' primary_voice '{profile.primary_voice}' is not id-ID"
            )

    def test_all_severities_have_overrides(self):
        """Setiap persona harus memiliki severity overrides untuk semua level."""
        required_severities = {"CRITICAL", "HIGH", "MEDIUM", "LOW", "INFO"}
        for persona_id, profile in self.registry.items():
            present = set(profile.severity_overrides.keys())
            missing = required_severities - present
            self.assertEqual(missing, set(),
                f"Persona '{persona_id}' missing severity overrides: {missing}")

    def test_get_voice_name_known_persona(self):
        voice = self.get_voice_name("noc_engineer")
        self.assertIn("Neural", voice)
        self.assertTrue(voice.startswith("id-ID"))

    def test_get_voice_name_unknown_persona_fallback(self):
        """Unknown persona harus fallback ke noc_engineer, bukan raise error."""
        voice = self.get_voice_name("unknown_persona_xyz")
        self.assertIn("Neural", voice)

    def test_get_prosody_critical_severity(self):
        prosody = self.get_prosody_for_severity("noc_engineer", "CRITICAL")
        self.assertIn("rate", prosody)
        self.assertIn("pitch", prosody)
        self.assertIn("volume", prosody)
        # CRITICAL harus lebih cepat dari default
        self.assertIn("+", prosody["rate"])

    def test_get_prosody_low_severity_slower(self):
        prosody_critical = self.get_prosody_for_severity("noc_engineer", "CRITICAL")
        prosody_low = self.get_prosody_for_severity("noc_engineer", "LOW")
        # Tidak bisa langsung compare string, tapi LOW harus punya minus rate
        self.assertIn("-", prosody_low["rate"])

    def test_list_all_personas_returns_dict(self):
        personas = self.list_all_personas()
        self.assertIsInstance(personas, dict)
        self.assertGreaterEqual(len(personas), 4)

    def test_get_voice_profile_returns_profile_object(self):
        from jarvis.voice.persona_voice_config import PersonaVoiceProfile
        profile = self.get_voice_profile("noc_engineer")
        self.assertIsInstance(profile, PersonaVoiceProfile)

    def test_alert_mode_louder_than_info(self):
        """alert_mode harus menghasilkan volume yang lebih keras."""
        prosody_alert = self.get_prosody_for_severity("alert_mode", "CRITICAL")
        self.assertEqual(prosody_alert["volume"], "x-loud")


# ============================================================================
# TEST: Integration — SpokenTextNormalizer + SSMLBuilder pipeline
# ============================================================================

class TestNarrativePipeline(unittest.TestCase):
    """Integration test: full normalize → SSML pipeline."""

    def setUp(self):
        from jarvis.voice.spoken_text_normalizer import SpokenTextNormalizer
        from jarvis.voice.ssml_builder import SSMLBuilder
        self.normalizer = SpokenTextNormalizer()
        self.builder = SSMLBuilder()

    def test_full_pipeline_produces_ssml_without_markdown(self):
        """LLM output → normalize → SSML tidak mengandung markdown symbols."""
        llm_output = "**CPU** naik 90% — **SLA** breach! Server `192.168.1.1` down."
        normalized = self.normalizer.normalize(llm_output)
        ssml = self.builder.build_ssml(normalized, persona_id="noc_engineer", severity="CRITICAL")

        # SSML valid
        self.assertIn("<speak", ssml)
        # Tidak ada markdown dalam SSML body
        plain = self.builder.extract_plain_text_from_ssml(ssml)
        self.assertNotIn("**", plain)
        self.assertNotIn("`", plain)
        # Akronim di-expand
        self.assertIn("C-P-U", plain)
        self.assertIn("S-L-A", plain)

    def test_full_pipeline_critical_uses_loud_volume(self):
        normalized = self.normalizer.normalize("CPU 90% down SLA breach.")
        ssml = self.builder.build_ssml(normalized, persona_id="noc_engineer", severity="CRITICAL")
        self.assertIn("loud", ssml)

    def test_full_pipeline_info_uses_soft_volume(self):
        normalized = self.normalizer.normalize("Status sistem normal.")
        ssml = self.builder.build_ssml(normalized, persona_id="noc_engineer", severity="INFO")
        self.assertIn("soft", ssml)

    def test_pipeline_empty_text(self):
        normalized = self.normalizer.normalize("")
        # Empty normalization — should handle gracefully
        ssml = self.builder.build_ssml(normalized, persona_id="noc_engineer", severity="INFO")
        self.assertEqual(ssml, "")


# ============================================================================
# MAIN
# ============================================================================

if __name__ == "__main__":
    unittest.main(verbosity=2)
