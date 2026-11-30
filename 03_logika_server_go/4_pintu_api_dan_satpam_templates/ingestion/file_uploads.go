package ingestion

import (
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func handleProtectedUploads(uploadDirRoot string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !requireIngestionBearerAuth(w, r) {
			return
		}
		relPath := strings.TrimPrefix(r.URL.Path, "/uploads/")
		if relPath == "" || strings.HasSuffix(r.URL.Path, "/") {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		absTarget, ok := resolveSafeUploadFile(uploadDirRoot, relPath)
		if !ok {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		// Prevent symlink escapes outside uploadDirRoot
		absRoot, rootErr := filepath.Abs(uploadDirRoot)
		if rootErr != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		if evalRoot, errR := filepath.EvalSymlinks(absRoot); errR == nil {
			absRoot = evalRoot
		}
		evalTarget, errT := filepath.EvalSymlinks(absTarget)
		if errT != nil {
			http.NotFound(w, r)
			return
		}
		if evalTarget != absRoot && !strings.HasPrefix(evalTarget, absRoot+string(filepath.Separator)) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		info, err := os.Stat(evalTarget)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if info.IsDir() {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		http.ServeFile(w, r, evalTarget)
	}
}

func isIncidentOwnedByClient(clientID, pcName string, incidentID uint) bool {
	if incidentID == 0 || database.DB == nil {
		return false
	}
	var matchCount int64
	if pcName != "" {
		database.DB.Raw(`
			SELECT COUNT(*) FROM fleet_incidents
			WHERE incident_id = ? AND (pc_name = ? OR pc_name = ?)
		`, incidentID, pcName, clientID).Scan(&matchCount)
	} else {
		database.DB.Raw(`
			SELECT COUNT(*) FROM fleet_incidents
			WHERE incident_id = ? AND (
				pc_name = ? OR pc_name IN (SELECT pc_name FROM chat_sessions WHERE client_id = ?)
			)
		`, incidentID, clientID, clientID).Scan(&matchCount)
	}
	return matchCount > 0
}

func handleFileUpload(w http.ResponseWriter, r *http.Request) {
	if !setAgentCORSHeaders(w, r, "POST, OPTIONS") {
		http.Error(w, "Forbidden origin", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !requireIngestionBearerAuth(w, r) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	_ = r.ParseMultipartForm(15 << 20)
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	allowedExts := map[string]bool{
		".png":  true,
		".jpg":  true,
		".jpeg": true,
		".gif":  true,
		".txt":  true,
		".log":  true,
		".zip":  true,
		".pdf":  true,
		".evtx": true,
		".csv":  true,
	}
	if !allowedExts[ext] {
		http.Error(w, "File type not allowed", http.StatusBadRequest)
		return
	}

	uniqueName := fmt.Sprintf("%d%s", time.Now().UnixNano(), ext)

	uploadDir := "/app/uploads/chat"
	if runtime.GOOS == "windows" {
		uploadDir = filepath.Join(".", "uploads", "chat")
	}
	os.MkdirAll(uploadDir, 0755)

	destPath := filepath.Join(uploadDir, uniqueName)

	// Save upload stream to a temporary file first to guarantee completeness
	tempFile, err := os.CreateTemp("", "osi-upload-*")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)
	defer tempFile.Close()

	written, err := io.Copy(tempFile, file)
	if err != nil {
		http.Error(w, "Upload stream interrupted: "+err.Error(), http.StatusBadRequest)
		return
	}

	// Double check header size match to prevent partial uploads
	if header.Size > 0 && written != header.Size {
		http.Error(w, "File size mismatch (partial upload)", http.StatusBadRequest)
		return
	}

	// Seek back to start of temp file for reading
	_, _ = tempFile.Seek(0, 0)

	if ext == ".png" || ext == ".jpg" || ext == ".jpeg" {
		img, _, err := image.Decode(tempFile)
		if err == nil {
			out, err := os.Create(destPath)
			if err == nil {
				_ = jpeg.Encode(out, img, &jpeg.Options{Quality: 75})
				out.Close()
			} else {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		} else {
			// Save the raw file from temp file if image decode fails
			_, _ = tempFile.Seek(0, 0)
			err = saveRawFile(tempFile, destPath)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
	} else {
		err = saveRawFile(tempFile, destPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	relPath := fmt.Sprintf("uploads/chat/%s", uniqueName)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":          "SUCCESS",
		"attachment_path": relPath,
	})
}

func saveRawFile(src io.Reader, dest string) error {
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, src)
	return err
}
