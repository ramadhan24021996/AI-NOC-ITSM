import os
import subprocess

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))


def _read(rel_path: str) -> str:
    with open(os.path.join(ROOT, rel_path), "r", encoding="utf-8") as f:
        return f.read()


def test_multichannel_otp_frontend_js_syntax():
    for rel in (
        "01_tampilan_web/4_komponen_besar_organisms/layar_masuk_dan_otp/o-login.js",
        "01_tampilan_web/6_halaman_fitur_modules/05_keamanan_dan_hak_akses/rbac.js",
        "01_tampilan_web/7_kurir_data_services/api-interceptor.service.js",
        "01_tampilan_web/7_kurir_data_services/ws.service.js",
        "01_tampilan_web/3_gabungan_elemen_molecules/pemilih_metode_otp/m-otp-channel.js",
    ):
        res = subprocess.run(["node", "--check", os.path.join(ROOT, rel)], capture_output=True, text=True)
        assert res.returncode == 0, f"node --check failed for {rel}: {res.stderr}"


def test_multichannel_otp_dom_ids_wired_consistently():
    index_html = _read("01_tampilan_web/hasil_web_siap_pakai/index.html")
    rbac_html = _read("01_tampilan_web/6_halaman_fitur_modules/05_keamanan_dan_hak_akses/rbac_policies.html")
    login_html = _read("01_tampilan_web/4_komponen_besar_organisms/layar_masuk_dan_otp/o-login_overlay.html")

    for required_login_id in ("login-mfa-group", "login-mfa-label", "login-mfa-resend-btn", "login-mfa-hint", "login-mfa"):
        assert required_login_id in login_html, f"missing {required_login_id} in o-login_overlay.html"
        assert required_login_id in index_html, f"missing {required_login_id} in index.html"

    for required_profile_id in (
        "prof-email",
        "prof-phone",
        "prof-telegram-chat-id",
        "prof-mfa-channel-tabs",
        "prof-mfa-otp-box",
        "prof-mfa-totp-box",
        "prof-mfa-destination",
        "prof-mfa-send-otp-btn",
        "prof-mfa-provider-status",
        "prof-mfa-otp-sent-hint",
        "prof-mfa-disable-otp-row",
        "prof-mfa-send-disable-otp-btn",
    ):
        assert required_profile_id in rbac_html, f"missing {required_profile_id} in rbac_policies.html"
        assert required_profile_id in index_html, f"missing {required_profile_id} in index.html"
