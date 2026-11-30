package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestServeStaticAssetFromAtomicLayout(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	webRoot := filepath.Join(tmp, "01_tampilan_web")
	mustMk := func(rel string, body string) {
		p := filepath.Join(webRoot, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	mustMk("1_aturan_warna_dan_gaya_tokens/1_tokens.css", ":root{--ok:1}")
	mustMk("8_aset_gambar_suara_offline/laporan_postmortem/postmortem_INC-1.html", "<h1>ok</h1>")
	mustMk("hasil_web_siap_pakai/index.html", "<html>secret-bundle</html>")

	wl := resolveWebLayout(tmp)
	if !wl.isAtomic {
		t.Fatalf("expected atomic layout detection")
	}

	r := gin.New()
	r.GET("/static/*filepath", wl.serveStaticAsset)

	for _, tc := range []struct {
		url  string
		code int
	}{
		{"/static/css/1_tokens.css", http.StatusOK},
		{"/static/reports/postmortem_INC-1.html", http.StatusOK},
		{"/static/hasil_web_siap_pakai/index.html", http.StatusNotFound},
		{"/static/../../etc/passwd", http.StatusBadRequest},
		{"/static/reports/../1_aturan_warna_dan_gaya_tokens/1_tokens.css", http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tc.url, nil)
		r.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Errorf("GET %s -> %d, want %d", tc.url, w.Code, tc.code)
		}
	}
}
