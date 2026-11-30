package server

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// webLayout holds resolved frontend directories (canonical 01_tampilan_web or legacy fallback).
type webLayout struct {
	isAtomic     bool
	webDir       string
	templatesDir string
	staticDir    string
	otaDir       string
	audioDir     string
	settingsFile string
	assetIndex   map[string]string
}

var staticRootRedirects = map[string]string{
	"models/":  "8_aset_gambar_suara_offline/model_3d/",
	"sounds/":  "8_aset_gambar_suara_offline/suara/",
	"reports/": "8_aset_gambar_suara_offline/laporan_postmortem/",
	"img/":     "8_aset_gambar_suara_offline/gambar_logo/img/",
}

func resolveWebLayout(baseDir string) webLayout {
	wl := webLayout{assetIndex: make(map[string]string)}
	atomicCandidates := []string{
		filepath.Join(baseDir, "01_tampilan_web"),
		"/app/01_tampilan_web",
	}
	for _, cand := range atomicCandidates {
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			wl.isAtomic = true
			wl.webDir = cand
			wl.templatesDir = filepath.Join(cand, "hasil_web_siap_pakai")
			break
		}
	}
	cfgDirSt, cfgErr := os.Stat(filepath.Join(baseDir, "05_infrastruktur_dan_database", "config_ai_dan_portal"))
	portalStaticSt, portalStaticErr := os.Stat(filepath.Join(baseDir, "portal", "static"))
	if wl.isAtomic && (cfgErr == nil && cfgDirSt.IsDir()) {
		wl.otaDir = filepath.Join(baseDir, "02_program_siap_jalan_apps", "paket_siap_sebar_dist")
		wl.audioDir = filepath.Join(wl.webDir, "8_aset_gambar_suara_offline", "audio")
		wl.settingsFile = filepath.Join(baseDir, "05_infrastruktur_dan_database", "config_ai_dan_portal", "remote_settings.json")
	} else if portalStaticErr == nil && portalStaticSt.IsDir() {
		wl.otaDir = filepath.Join(baseDir, "portal/ota_binaries")
		wl.audioDir = filepath.Join(baseDir, "portal/audio")
		wl.settingsFile = filepath.Join(baseDir, "portal/settings.json")
		if !wl.isAtomic {
			wl.staticDir = filepath.Join(baseDir, "portal/static")
			wl.templatesDir = filepath.Join(baseDir, "portal/templates")
		}
	} else {
		wl.otaDir = filepath.Join(baseDir, "02_program_siap_jalan_apps", "paket_siap_sebar_dist")
		if _, err := os.Stat(wl.otaDir); err != nil {
			wl.otaDir = filepath.Join(baseDir, "ota_binaries")
		}
		wl.audioDir = filepath.Join(baseDir, "audio")
		wl.settingsFile = filepath.Join(baseDir, "remote_settings.json")
		if !wl.isAtomic {
			wl.staticDir = filepath.Join(baseDir, "static")
			wl.templatesDir = filepath.Join(baseDir, "templates")
		}
	}
	if wl.isAtomic {
		wl.buildAssetIndex()
	}
	return wl
}

func (wl *webLayout) buildAssetIndex() {
	absRoot, err := filepath.Abs(wl.webDir)
	if err != nil {
		return
	}
	_ = filepath.WalkDir(absRoot, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == "hasil_web_siap_pakai" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext == ".sh" || ext == ".md" {
			return nil
		}
		rel, err := filepath.Rel(absRoot, p)
		if err != nil {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		wl.assetIndex[slashRel] = p
		base := d.Name()
		if ext != ".html" {
			// Register unique asset basename for clean /static/* mapping
			if _, exists := wl.assetIndex[base]; !exists {
				wl.assetIndex[base] = p
			}
		}
		return nil
	})
}

func (wl *webLayout) serveStaticAsset(c *gin.Context) {
	reqPath := strings.TrimPrefix(c.Param("filepath"), "/")
	if reqPath == "" || strings.Contains(reqPath, "..") || strings.Contains(reqPath, "\\") {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	cleanRel := strings.TrimPrefix(path.Clean("/"+reqPath), "/")
	if cleanRel == "" || strings.Contains(cleanRel, "..") {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}

	absRoot, err := filepath.Abs(wl.webDir)
	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}

	for prefix, targetSubdir := range staticRootRedirects {
		if strings.HasPrefix(cleanRel, prefix) {
			subName := strings.TrimPrefix(cleanRel, prefix)
			if subName == "" || strings.Contains(subName, "..") {
				c.AbortWithStatus(http.StatusNotFound)
				return
			}
			absSubdir := filepath.Join(absRoot, filepath.FromSlash(targetSubdir))
			full := filepath.Join(absSubdir, filepath.FromSlash(subName))
			if strings.HasPrefix(full, absSubdir+string(os.PathSeparator)) {
				if st, statErr := os.Stat(full); statErr == nil && !st.IsDir() {
					c.File(full)
					return
				}
			}
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
	}

	if full, ok := wl.assetIndex[cleanRel]; ok {
		if strings.HasPrefix(full, absRoot+string(os.PathSeparator)) {
			c.File(full)
			return
		}
	}
	base := path.Base(cleanRel)
	if full, ok := wl.assetIndex[base]; ok && strings.HasPrefix(full, absRoot+string(os.PathSeparator)) {
		c.File(full)
		return
	}
	c.AbortWithStatus(http.StatusNotFound)
}
