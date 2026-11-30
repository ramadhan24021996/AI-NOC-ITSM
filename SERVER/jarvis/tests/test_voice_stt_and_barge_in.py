"""
Unit tests for Voice Enhancements #2 & #3:
  - #2: FasterWhisperSTTProvider.build_dynamic_noc_prompt() injects Phase 2/3 glossary + live EpisodicMemory devices
  - #3: JarvisVoiceDuplexSession generation_id prevents stale worker chunks or IDLE emission after barge-in
"""
import threading
import time
import unittest
from dataclasses import dataclass

from SERVER.jarvis.voice.duplex_session import JarvisVoiceDuplexSession
from SERVER.jarvis.voice.stt_provider import FasterWhisperSTTProvider


@dataclass
class _FakeTTSChunk:
    audio_bytes: bytes
    audio_format: str = "mp3"
    sample_rate: int = 16000
    text_caption: str = "chunk"


class _SlowTTSProvider:
    def synthesize_stream_generator(self, text):
        for i in range(5):
            time.sleep(0.05)
            yield _FakeTTSChunk(audio_bytes=f"chunk-{i}".encode(), text_caption=f"kalimat {i}")


class _FakeRuntime:
    def __init__(self):
        self.tts_provider = _SlowTTSProvider()

    def process_voice_query(self, session_id, audio_payload, **kwargs):
        return {
            "answer_text": f"Jawaban untuk {audio_payload.text_caption}",
            "spoken_text": f"Jawaban untuk {audio_payload.text_caption}",
            "intent": "QUERY",
            "intent_confidence": 0.95,
        }


class TestVoiceSTTAndBargeIn(unittest.TestCase):
    def test_dynamic_stt_prompt_includes_glossary_and_live_devices(self):
        stt = FasterWhisperSTTProvider(model_size="base")
        prompt = stt.build_dynamic_noc_prompt(ttl_sec=0.0)
        for term in ("GraphRAG", "pgvector", "Evidence Explorer", "Rule 6", "NATS JetStream", "print spooler"):
            self.assertIn(term, prompt)

    def test_duplex_barge_in_generation_guard_stops_stale_chunks(self):
        session = JarvisVoiceDuplexSession(session_id="test-duplex-1", operator_user="admin")
        rt = _FakeRuntime()
        events = []

        def emit(ev):
            events.append(ev)

        t1 = threading.Thread(
            target=session.process_text_query_stream,
            args=("pertanyaan pertama", rt, emit),
        )
        t1.start()
        time.sleep(0.08)
        # Trigger barge-in mid-TTS stream
        session.trigger_barge_in(emit)
        t1.join(timeout=2.0)

        ack_events = [e for e in events if e.get("event") == "barge_in_ack"]
        self.assertEqual(len(ack_events), 1)
        barge_gen = ack_events[0]["generation_id"]
        self.assertGreaterEqual(barge_gen, 2)

        # Ensure stale worker did NOT emit IDLE after barge-in advanced generation_id
        idle_after_barge = [e for e in events if e.get("avatar_state") == "IDLE"]
        self.assertEqual(len(idle_after_barge), 0)

        # Ensure audio emission stopped early (< 5 chunks)
        audio_chunks = [e for e in events if e.get("audio_chunk_b64")]
        self.assertLess(len(audio_chunks), 5)


if __name__ == "__main__":
    unittest.main()
