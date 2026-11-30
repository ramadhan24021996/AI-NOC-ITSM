# Pusat Pengujian Kualitas (`07_pengujian_kualitas_tests`)

Seluruh suite pengujian terstruktur mengikuti piramida testing Atomic Design:

- **`tes_unit_fungsi/`**: Pengujian fungsi terisolasi, keamanan Rule #6, ML Judge, RAG, LF-1 Learning Framework, dan kontrak governance.
- **`tes_integrasi_antar_bagian/`**: Pengujian alur antar-modul Go Portal, Python AI Orchestrator, Jarvis Voice, Redis, NATS JetStream, dan PostgreSQL pgvector.
- **`tes_alur_lengkap_e2e/`**: Pengujian End-to-End browser Playwright (`panels.spec.js`), validasi runtime (`runtime_validation.sh`), dan `milestone_e2e/`.
- **`data_contoh_pengujian/`**: Data fixture dan contoh SOP Vault khusus pengujian (terpisah dari `08_dokumentasi_dan_sop/`).

## Cara Menjalankan
- Python: `pytest 07_pengujian_kualitas_tests/tes_unit_fungsi/ -v`
- Go: `go test -race ./03_logika_server_go/... ./02_program_siap_jalan_apps/...`
