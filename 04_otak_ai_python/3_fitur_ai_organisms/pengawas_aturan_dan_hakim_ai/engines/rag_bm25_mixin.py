"""BM25 full-text search and similar-incident lookup mixin for RAGEngine."""

import logging
import re
from typing import Dict, List, Tuple

from psycopg2.extras import RealDictCursor

logger = logging.getLogger("RAG_ENGINE")


class RAGBM25Mixin:
    """Handles FTS tokenization, sanitization, and BM25 historical queries."""

    def query_similar_incidents(self, embedding_vector: list, limit=10):
        """
        1. Vector Search: Queries the knowledge_vectors table for semantic similarity using pgvector.
        Uses <=> operator for Cosine Distance. Returns Top-10 candidates.
        """
        if not self.conn:
            self.connect()
        if not self.conn:
            logger.warning("DB not connected. RAG skipping.")
            return []
            
        try:
            if not embedding_vector:
                logger.warning("RAG query received empty/None embedding_vector.")
                return []
            vector_str = "[" + ",".join(map(str, embedding_vector)) + "]"
            with self.conn.cursor(cursor_factory=RealDictCursor) as cur:
                cur.execute("""
                    SELECT incident_id, title, symptoms, root_cause, resolution,
                           COALESCE(freshness_score, 1.0) AS freshness_score,
                           COALESCE(status, 'ACTIVE') AS status,
                           tags,
                           (1 - (embedding <=> %s::vector)) as similarity_score
                    FROM knowledge_vectors
                    WHERE embedding IS NOT NULL
                      AND COALESCE(status, 'ACTIVE') NOT IN ('DEPRECATED', 'ARCHIVED', 'REJECTED')
                      AND COALESCE(status, 'ACTIVE') NOT IN ('REJECTED_SANDBOX', 'PENDING_HITL_REVIEW')
                    ORDER BY embedding <=> %s::vector
                    LIMIT %s
                """, (vector_str, vector_str, limit))
                
                results = cur.fetchall()
                parsed_results = []
                try:
                    from probabilistic.probabilistic_engine import ProbabilityCalibrator
                    calibrator = ProbabilityCalibrator()
                except Exception:
                    calibrator = None

                for row in results:
                    r_dict = dict(row)
                    sim = float(r_dict.get("similarity_score", 0.0) or 0.0)
                    if calibrator:
                        prob = calibrator.calibrate_cosine_similarity(sim)
                    else:
                        prob = round(sim, 4)
                    r_dict["calibrated_probability"] = prob
                    r_dict["calibrated_probability_percent"] = f"{round(prob * 100, 2)}%"
                    parsed_results.append(r_dict)

                return parsed_results
                
        except Exception as e:
            logger.error(f"RAG Vector query failed: {e}")
            try:
                self.conn.rollback()
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
            return []

    # ── FTS Configuration ─────────────────────────────────────────────────────
    # 'simple' — Tidak ada stemming, tidak ada stop word filter bawaan.
    # Pilihan tepat untuk:
    #   - Bahasa Indonesia (stemmer 'indonesian' bukan bawaan PG, perlu extension)
    #   - Istilah teknis NOC: BGP, OSPF, spooler, kasir, RDP, SLA, CPU
    #   - Error codes: OOMKilled, ERR_123, NATS_TIMEOUT
    # Kelemahan: query 'the server' → 'the' dan 'server' sama bobotnya.
    # Diatasi dengan: INDONESIAN_STOP_WORDS manual filter di bawah.
    _FTS_CONFIG: str = "simple"

    # Stop word Bahasa Indonesia yang paling umum — difilter sebelum FTS query
    # agar tidak menjadi noise dalam hasil BM25.
    _INDONESIAN_STOP_WORDS: frozenset = frozenset({
        "dan", "atau", "yang", "di", "ke", "dari", "ini", "itu", "ada",
        "adalah", "dengan", "untuk", "pada", "oleh", "tidak", "juga",
        "sudah", "belum", "saat", "ketika", "karena", "jika", "bila",
        "the", "a", "an", "is", "in", "on", "at", "of", "to", "for",
        "and", "or", "not", "with", "was", "has", "have", "be", "as",
    })

    # Karakter yang harus di-strip sebelum dikirim ke tsquery PostgreSQL.
    # Menggunakan frozenset per-char untuk menghindari masalah escaping string.
    # Mencakup semua operator tsquery + karakter SQL yang berpotensi berbahaya.
    _FTS_SPECIAL_CHARS: frozenset = frozenset({
        "&", "|", "!", ":", "*", "(", ")", "'", '"',
        "<", ">", "-", ";", "\\", ",", "%", "=", "+",
    })

    def _sanitize_fts_query(self, raw_query: str) -> str:
        """Sanitize raw query string untuk aman digunakan dalam PostgreSQL FTS.

        - Escape special tsquery chars: &|!:*()'"<->
        - Hapus karakter kontrol
        - Trim ke maks 300 karakter
        """
        import re
        # Hapus karakter kontrol dan null
        sanitized = re.sub(r'[\x00-\x1f\x7f]', ' ', raw_query)
        # Escape special tsquery characters
        for char in self._FTS_SPECIAL_CHARS:
            sanitized = sanitized.replace(char, ' ')
        # Collapse whitespace
        sanitized = ' '.join(sanitized.split())
        return sanitized[:300]

    def _build_fts_query_tokens(self, query_text: str, max_tokens: int = 8) -> str:
        """Bangun FTS tsquery dari teks query.

        Pipeline:
          1. Sanitize special chars
          2. Split ke tokens
          3. Filter token pendek (< 2 char) dan Indonesian stop words
          4. Gabung dengan OR operator (' | ') untuk BM25 recall tinggi

        Args:
            query_text: Raw query dari upstream
            max_tokens: Maks token yang digunakan (default 8 — cukup untuk precision)

        Returns:
            FTS tsquery string, misal: "cpu | kasir | spooler | offline"
        """
        sanitized = self._sanitize_fts_query(query_text)
        raw_tokens = sanitized.lower().split()
        # Filter: panjang minimal 2, bukan stop word
        tokens = [
            t for t in raw_tokens
            if len(t) >= 2 and t not in self._INDONESIAN_STOP_WORDS
        ][:max_tokens]

        if not tokens:
            # Fallback: gunakan kata pertama dari sanitized query
            fallback = sanitized.split()[:3]
            tokens = [t for t in fallback if len(t) >= 2] or [sanitized[:50]]

        return " | ".join(tokens)

    def query_bm25_search(self, query_text: str, limit: int = 10) -> List[Dict]:
        """
        BM25 Full-Text Search via PostgreSQL — Production v2.0 (P0-1 Fix).

        Perubahan dari versi sebelumnya:
          - FTS config: 'english' → 'simple'
            Alasan: 'english' melakukan stemming (printer→print, kasir→kasir OK,
            spooler→spooler OK, tetapi 'BGP' → 'bgp' match tergantung stemmer).
            Lebih penting: 'english' membuang stop words seperti 'is', 'the',
            TAPI juga bisa salah buang kata Indonesia. 'simple' tidak melakukan
            stemming dan tidak ada built-in stop word filter — kita kontrol sendiri
            via _build_fts_query_tokens().

          - Weighted ts_rank per field (symptoms > title > root_cause > resolution):
            symptoms adalah sinyal retrieval utama — operator mencari berdasarkan
            gejala yang diamati, bukan judul atau solusinya.

          - Sanitized query: escape semua special FTS chars sebelum query.

          - ILIKE fallback tetap dipertahankan sebagai safety net.

        Args:
            query_text: Teks query mentah dari upstream (incident description, dll)
            limit:      Jumlah hasil maksimum (default 10)

        Returns:
            List of Dict dengan keys: incident_id, title, symptoms, root_cause,
            resolution, bm25_score. Sorted by bm25_score DESC.
        """
        if not self.conn:
            self.connect()
        if not self.conn or not query_text.strip():
            logger.warning("[BM25] Skipped — no connection or empty query.")
            return []

        # Build FTS query tokens dengan filtering Indonesian stop words
        fts_query_str = self._build_fts_query_tokens(query_text)
        # ILIKE pattern untuk fallback (max 40 char agar tidak terlalu broad)
        ilike_pattern = f"%{self._sanitize_fts_query(query_text)[:40]}%"

        logger.debug(
            "[BM25] query='%s' → fts_tokens='%s' | config='%s'",
            query_text[:60], fts_query_str, self._FTS_CONFIG
        )

        try:
            with self.conn.cursor(cursor_factory=RealDictCursor) as cur:
                cur.execute("""
                    SELECT
                        incident_id,
                        title,
                        symptoms,
                        root_cause,
                        resolution,
                        COALESCE(freshness_score, 1.0) AS freshness_score,
                        COALESCE(status, 'ACTIVE') AS status,
                        tags,
                        -- Weighted BM25 score: symptoms lebih penting dari resolution
                        -- Bobot mengikuti signifikansi field untuk retrieval NOC:
                        --   symptoms  (1.0) — operator query berdasarkan gejala
                        --   title     (0.5) — judul biasanya ringkas
                        --   root_cause(0.3) — relevan untuk RCA lookup
                        --   resolution(0.2) — bonus jika query menyebut solusi
                        (
                            ts_rank_cd(
                                setweight(to_tsvector(%(cfg)s, coalesce(symptoms, '')),    'A') ||
                                setweight(to_tsvector(%(cfg)s, coalesce(title, '')),       'B') ||
                                setweight(to_tsvector(%(cfg)s, coalesce(root_cause, '')), 'C') ||
                                setweight(to_tsvector(%(cfg)s, coalesce(resolution, '')), 'D'),
                                to_tsquery(%(cfg)s, %(fts_q)s),
                                -- normalization: 1=length, 4=unique words, 32=log(rank+1)
                                32
                            )
                        ) AS bm25_score
                    FROM knowledge_vectors
                    WHERE COALESCE(status, 'ACTIVE') NOT IN ('DEPRECATED', 'ARCHIVED', 'REJECTED')
                      AND COALESCE(status, 'ACTIVE') NOT IN ('REJECTED_SANDBOX', 'PENDING_HITL_REVIEW')
                      AND (
                            (
                                setweight(to_tsvector(%(cfg)s, coalesce(symptoms, '')),    'A') ||
                                setweight(to_tsvector(%(cfg)s, coalesce(title, '')),       'B') ||
                                setweight(to_tsvector(%(cfg)s, coalesce(root_cause, '')), 'C') ||
                                setweight(to_tsvector(%(cfg)s, coalesce(resolution, '')), 'D')
                            ) @@ to_tsquery(%(cfg)s, %(fts_q)s)
                            OR title ILIKE %(ilike)s
                            OR symptoms ILIKE %(ilike)s
                            OR resolution ILIKE %(ilike)s
                      )
                    ORDER BY bm25_score DESC
                    LIMIT %(lim)s
                """, {
                    "cfg":   self._FTS_CONFIG,
                    "fts_q": fts_query_str,
                    "ilike": ilike_pattern,
                    "lim":   limit,
                })

                rows = cur.fetchall()
                results = [dict(row) for row in rows]

                logger.info(
                    "[BM25] Found %d results | query='%s' | fts='%s' | config='%s'",
                    len(results), query_text[:60], fts_query_str, self._FTS_CONFIG
                )
                return results

        except Exception as e:
            logger.warning(
                "[BM25] FTS query failed (fts_q='%s', config='%s'): %s — "
                "attempting ILIKE-only fallback.",
                fts_query_str, self._FTS_CONFIG, e
            )
            try:
                self.conn.rollback()
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

            # ── ILIKE-Only Safety Fallback ────────────────────────────────────
            # Jika FTS gagal (misal: invalid fts_query_str), gunakan pure ILIKE
            # sebagai last resort agar BM25 path tidak sepenuhnya kosong.
            try:
                with self.conn.cursor(cursor_factory=RealDictCursor) as cur_fb:
                    first_token = self._sanitize_fts_query(query_text).split()[0][:40] if query_text.strip() else ""
                    if not first_token:
                        return []
                    cur_fb.execute("""
                        SELECT incident_id, title, symptoms, root_cause, resolution,
                               0.1::float AS bm25_score
                        FROM knowledge_vectors
                        WHERE COALESCE(status, 'ACTIVE') NOT IN ('DEPRECATED', 'ARCHIVED', 'REJECTED')
                          AND COALESCE(status, 'ACTIVE') NOT IN ('REJECTED_SANDBOX', 'PENDING_HITL_REVIEW')
                          AND (title ILIKE %(p)s OR symptoms ILIKE %(p)s)
                        ORDER BY incident_id
                        LIMIT %(lim)s
                    """, {"p": f"%{first_token}%", "lim": limit})
                    fallback_rows = cur_fb.fetchall()
                    logger.info(
                        "[BM25] ILIKE fallback returned %d results for token='%s'",
                        len(fallback_rows), first_token
                    )
                    return [dict(r) for r in fallback_rows]
            except Exception as e2:
                logger.error("[BM25] ILIKE fallback also failed: %s", e2)
                try:
                    self.conn.rollback()
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
                return []

