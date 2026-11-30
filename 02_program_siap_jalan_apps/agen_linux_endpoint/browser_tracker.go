//go:build linux

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func parseBrowserTitle(title string, browserName string) (string, string) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", ""
	}
	var suffix string
	switch browserName {
	case "chrome":
		suffix = " - Google Chrome"
	case "edge":
		suffix = " - Microsoft Edge"
	case "firefox":
		suffix = " — Mozilla Firefox"
	case "opera":
		suffix = " - Opera"
	case "brave":
		suffix = " - Brave"
	default:
		return title, ""
	}
	if strings.HasSuffix(title, suffix) {
		tabTitle := strings.TrimSuffix(title, suffix)
		domain := estimateDomainFromTitle(tabTitle)
		return tabTitle, domain
	}
	domain := estimateDomainFromTitle(title)
	return title, domain
}

func estimateDomainFromTitle(title string) string {
	words := strings.Fields(title)
	for _, w := range words {
		if strings.Contains(w, ".") && !strings.HasSuffix(w, ".") && !strings.HasPrefix(w, ".") {
			return strings.ToLower(w)
		}
	}
	tLower := strings.ToLower(title)
	if strings.Contains(tLower, "github") {
		return "github.com"
	} else if strings.Contains(tLower, "google") {
		return "google.com"
	} else if strings.Contains(tLower, "youtube") {
		return "youtube.com"
	} else if strings.Contains(tLower, "stackoverflow") {
		return "stackoverflow.com"
	} else if strings.Contains(tLower, "azure") {
		return "portal.azure.com"
	} else if strings.Contains(tLower, "aws") || strings.Contains(tLower, "amazon web services") {
		return "aws.amazon.com"
	} else if strings.Contains(tLower, "chatgpt") || strings.Contains(tLower, "openai") {
		return "chatgpt.com"
	} else if strings.Contains(tLower, "noc") && strings.Contains(tLower, "ai") {
		return "noc.dashboard.local"
	}
	return ""
}

// ── Native Browser History (tanpa extension) ──────────────────────────────
//
// getNativeBrowserHistory membaca riwayat browser dari file SQLite lokal
// (Chrome, Chromium, Brave, Edge, Firefox) secara langsung tanpa memerlukan
// ekstensi browser. File di-copy ke /tmp sebelum dibaca agar terhindar dari
// SQLite SQLITE_BUSY/database-is-locked error.
//
// Strategi:
//   - chrome/chromium/brave/edge: tabel `urls` kolom (url, title, last_visit_time)
//     last_visit_time = microseconds since 1601-01-01 (Windows epoch).
//   - firefox: tabel `moz_places` kolom (url, title, last_visit_date)
//     last_visit_date = microseconds since Unix epoch.
func getNativeBrowserHistory(limit int) []map[string]interface{} {
	results := []map[string]interface{}{}

	// Cari semua home directory user yang aktif
	homeDirs := []string{}
	if home := os.Getenv("HOME"); home != "" {
		homeDirs = append(homeDirs, home)
	}
	// Tambah /root dan /home/* untuk coverage multi-user
	if entries, err := os.ReadDir("/home"); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				homeDirs = append(homeDirs, filepath.Join("/home", e.Name()))
			}
		}
	}
	homeDirs = append(homeDirs, "/root")

	// Deduplicate home dirs
	seenDirs := map[string]bool{}
	uniqDirs := []string{}
	for _, d := range homeDirs {
		if !seenDirs[d] {
			seenDirs[d] = true
			uniqDirs = append(uniqDirs, d)
		}
	}

	type browserProfile struct {
		pattern     string
		browserName string
		isFirefox   bool
	}

	profilePatterns := []browserProfile{
		{".config/google-chrome/*/History", "chrome", false},
		{".config/chromium/*/History", "chromium", false},
		{".config/BraveSoftware/Brave-Browser/*/History", "brave", false},
		{".config/microsoft-edge/*/History", "edge", false},
		{".mozilla/firefox/*/places.sqlite", "firefox", true},
	}

	// Threshold: hanya URL dari 10 menit terakhir (gunakan 60 menit untuk fallback jika kosong)
	now := time.Now()
	tenMinAgo := now.Add(-10 * time.Minute)
	sixtyMinAgo := now.Add(-60 * time.Minute)

	for _, homeDir := range uniqDirs {
		for _, bp := range profilePatterns {
			pattern := filepath.Join(homeDir, bp.pattern)
			matches, err := filepath.Glob(pattern)
			if err != nil || len(matches) == 0 {
				continue
			}
			for _, histFile := range matches {
				if _, err := os.Stat(histFile); err != nil {
					continue
				}
				// Copy ke /tmp agar terhindar dari lock
				tempFile := fmt.Sprintf("/tmp/osi_bh_%d_%s.db", os.Getpid(), bp.browserName)
				if err := copyFile(histFile, tempFile); err != nil {
					continue
				}
				defer os.Remove(tempFile)

				var query string
				if bp.isFirefox {
					// Firefox: last_visit_date = microseconds since Unix epoch
					query = fmt.Sprintf(
						`SELECT url, COALESCE(title,''), last_visit_date FROM moz_places WHERE url LIKE 'http%%' AND last_visit_date > 0 ORDER BY last_visit_date DESC LIMIT %d;`,
						limit,
					)
				} else {
					// Chrome/Chromium/Brave/Edge: last_visit_time = microseconds since 1601-01-01
					query = fmt.Sprintf(
						`SELECT url, COALESCE(title,''), last_visit_time FROM urls WHERE url LIKE 'http%%' ORDER BY last_visit_time DESC LIMIT %d;`,
						limit,
					)
				}

				// Jalankan sqlite3 CLI
				out, err := exec.Command("sqlite3", "-separator", "\x1F", tempFile, query).Output()
				if err != nil {
					continue
				}

				// Parse output — setiap baris dipisah "\x1F"
				lines := strings.Split(strings.TrimSpace(string(out)), "\n")
				for _, line := range lines {
					if line == "" {
						continue
					}
					parts := strings.SplitN(line, "\x1F", 3)
					if len(parts) < 3 {
						continue
					}
					urlStr := strings.TrimSpace(parts[0])
					tabTitle := strings.TrimSpace(parts[1])
					tsRaw := strings.TrimSpace(parts[2])

					if urlStr == "" {
						continue
					}

					// Parse timestamp
					var visitTime time.Time
					tsInt, err := strconv.ParseInt(tsRaw, 10, 64)
					if err == nil && tsInt > 0 {
						if bp.isFirefox {
							// Firefox: microseconds since Unix epoch
							visitTime = time.Unix(0, tsInt*int64(time.Microsecond))
						} else {
							// Chrome: microseconds since 1601-01-01
							// 11644473600 seconds = offset dari 1601-01-01 ke 1970-01-01
							unixSec := tsInt/1000000 - 11644473600
							visitTime = time.Unix(unixSec, 0)
						}
					} else {
						visitTime = now
					}

					// Filter waktu: utamakan 10 menit, fallback 60 menit jika hasil kosong
					if visitTime.Before(sixtyMinAgo) && len(results) > 0 {
						continue
					}

					// Ekstrak domain dari URL
					domain := ""
					if idx := strings.Index(urlStr, "://"); idx >= 0 {
						after := urlStr[idx+3:]
						if slashIdx := strings.Index(after, "/"); slashIdx >= 0 {
							domain = after[:slashIdx]
						} else {
							domain = after
						}
						// Hapus port jika ada
						if colonIdx := strings.LastIndex(domain, ":"); colonIdx > 0 {
							domain = domain[:colonIdx]
						}
					}

					if tabTitle == "" {
						tabTitle = domain
					}

					// Tentukan label waktu
					tabState := "history"
					if visitTime.After(tenMinAgo) {
						tabState = "recent"
					}

					results = append(results, map[string]interface{}{
						"type":      "web_activity",
						"browser":   bp.browserName,
						"url":       urlStr,
						"domain":    domain,
						"tab_title": tabTitle,
						"tab_state": tabState,
						"timestamp": visitTime.In(time.Local).Format("2006-01-02 15:04:05"),
						"source":    "native_sqlite",
					})

					if len(results) >= limit {
						break
					}
				}
				if len(results) >= limit {
					break
				}
			}
			if len(results) >= limit {
				break
			}
		}
		if len(results) >= limit {
			break
		}
	}

	return results
}

// copyFile menyalin file src ke dst.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
