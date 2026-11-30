import os

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))


def _read(rel_path: str) -> str:
    with open(os.path.join(ROOT, rel_path), "r", encoding="utf-8") as f:
        return f.read()


def test_p12_dompurify_is_fail_closed_not_noop_stub():
    src = _read("01_tampilan_web/2_elemen_dasar_atoms/penyaring_teks_aman/a-dom-purify.js")
    assert "DROP_SUBTREE_TAGS" in src
    assert "'SCRIPT'" in src
    assert "name.startsWith('on')" in src
    assert "_sanitizeSafeUrl" in src
    assert "javascript" in src
    # Ensure no trivial passthrough stub remains
    assert "sanitize: function(dirty) { return dirty; }" not in src
    assert "sanitize: (html) => html" not in src


def test_p12_notify_and_modal_sanitize_dynamic_content():
    notify_src = _read("01_tampilan_web/3_gabungan_elemen_molecules/pengirim_notifikasi/m-notify.js")
    assert "DOMPurify.sanitize" in notify_src
    assert "safeTitle" in notify_src
    assert "safeMsg" in notify_src

    modal_src = _read("01_tampilan_web/3_gabungan_elemen_molecules/jendela_dialog_modal/m-modal.js")
    assert "DOMPurify.sanitize" in modal_src or "_esc(" in modal_src


def test_p12_nav_router_client_rbac_is_fail_closed():
    nav_src = _read("01_tampilan_web/4_komponen_besar_organisms/menu_samping_sidebar/o-nav-router.js")
    assert "window.currentUserRole || 'superadmin'" not in nav_src
    assert "let allowed = [];" in nav_src
    assert "allowed.push('rbac')" not in nav_src


def test_p12_nginx_csp_and_hsts_hardened():
    conf = _read("05_infrastruktur_dan_database/pengaman_gerbang_nginx/nginx_ha.conf")
    assert "Strict-Transport-Security" in conf
    assert "unsafe-eval" not in conf
    assert "object-src 'none'" in conf
    assert "frame-ancestors 'none'" in conf
    assert "base-uri 'self'" in conf
    assert "X-Frame-Options \"DENY\"" in conf
