#!/usr/bin/env bash
# ==============================================================================
# Perakit Tampilan Web Atomic Design — Mega Kreasi Tech NOC IT AI
# Merakit seluruh komponen dari 01_tampilan_web/{2..6}_*/ ke:
#   01_tampilan_web/hasil_web_siap_pakai/index.html
# ==============================================================================
set -e

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
OUTPUT_DIR="$DIR/hasil_web_siap_pakai"
OUTPUT_FILE="$OUTPUT_DIR/index.html"
BACKUP_DIR="/tmp/osi_template_backups"

echo "[RAKIT] Memulai perakitan tampilan web Atomic Design..."
mkdir -p "$BACKUP_DIR" "$OUTPUT_DIR"

TIMESTAMP=$(date +%Y%m%d_%H%M%S)
if [ -f "$OUTPUT_FILE" ]; then
    cp -p "$OUTPUT_FILE" "$BACKUP_DIR/index.html.bak_${TIMESTAMP}"
fi

{
    echo "<!DOCTYPE html>"
    echo "<html lang=\"id\">"
    echo ""
    echo "<head>"
    cat "$DIR/5_kerangka_halaman_templates/t-head.html"
    echo "</head>"
    echo ""
    echo "<body>"
    echo ""
    echo "  <!-- 1. LAYAR MASUK & OTP -->"
    cat "$DIR/4_komponen_besar_organisms/layar_masuk_dan_otp/o-login_overlay.html"
    echo ""
    echo "  <!-- 2. MODAL & TOAST REUSABLE -->"
    cat "$DIR/3_gabungan_elemen_molecules/jendela_dialog_modal/m-modal_dialog.html"
    cat "$DIR/2_elemen_dasar_atoms/kotak_notifikasi_toast/a-toast_stack.html"
    cat "$DIR/3_gabungan_elemen_molecules/jendela_dialog_modal/m-action_modals.html"
    echo ""
    echo "  <!-- 3. KERANGKA UTAMA DASHBOARD -->"
    echo "  <div class=\"shell\">"
    echo ""
    echo "    <!-- MENU SAMPING SIDEBAR -->"
    cat "$DIR/4_komponen_besar_organisms/menu_samping_sidebar/o-sidebar.html"
    echo ""
    echo "    <div class=\"content\">"
    echo ""
    echo "      <!-- BILAH ATAS TOPBAR -->"
    cat "$DIR/4_komponen_besar_organisms/bilah_atas_topbar/o-topbar.html"
    echo ""
    echo "      <div class=\"main\" id=\"main-content\">"
    echo ""

    MOD_DIR="$DIR/6_halaman_fitur_modules"

    echo "        <!-- DOMAIN 1: RINGKASAN UTAMA -->"
    cat "$MOD_DIR/01_ringkasan_utama/overview.html"
    echo ""
    for f in "$MOD_DIR/01_ringkasan_utama"/*.html; do
        [ -e "$f" ] || continue
        fname=$(basename "$f")
        if [ "$fname" != "overview.html" ]; then
            echo "        <!-- [01_ringkasan_utama] $fname -->"
            cat "$f"
            echo ""
        fi
    done

    for mod in \
        "02_kesehatan_perangkat" \
        "03_penanganan_insiden" \
        "04_kecerdasan_ai_dan_suara" \
        "05_keamanan_dan_hak_akses" \
        "06_aliran_data_langsung"; do
        echo "        <!-- DOMAIN: $mod -->"
        for f in "$MOD_DIR/$mod"/*.html; do
            [ -e "$f" ] || continue
            fname=$(basename "$f")
            echo "        <!-- [$mod] $fname -->"
            cat "$f"
            echo ""
        done
    done

    echo "      </div><!-- /main-content -->"
    echo "    </div><!-- /content -->"
    echo "  </div><!-- /shell -->"
    echo ""
    echo "  <!-- 4. MODAL AKSES REMOTE & KONFIGURASI SISTEM -->"
    cat "$DIR/4_komponen_besar_organisms/pengaturan_akses_remote/o-modal_remote.html"
    echo ""
    echo "  <!-- 5. PIPELINE JAVASCRIPT PRODUKSI -->"
    cat "$DIR/5_kerangka_halaman_templates/t-scripts.html"
    echo "</body>"
    echo "</html>"
} > "$OUTPUT_FILE.tmp"

mv "$OUTPUT_FILE.tmp" "$OUTPUT_FILE"
echo "[RAKIT] Assembly Atomic Design SUKSES -> $OUTPUT_FILE ($(wc -c < "$OUTPUT_FILE") bytes, $(wc -l < "$OUTPUT_FILE") lines)"
