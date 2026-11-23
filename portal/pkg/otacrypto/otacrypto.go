package otacrypto

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CanonicalDigest computes the domain-separated SHA-256 digest signed/verified for OTA binaries.
func CanonicalDigest(sha256Hex, version string) [32]byte {
	msg := fmt.Sprintf("OSI-OTA-v1:%s:%s", strings.ToLower(strings.TrimSpace(sha256Hex)), strings.TrimSpace(version))
	return sha256.Sum256([]byte(msg))
}

// ParsePrivateKeyPEM parses an ECDSA P-256 private key from PEM bytes (PKCS#8 or SEC1 EC format).
func ParsePrivateKeyPEM(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("invalid PEM block for OTA private key")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		ecKey, ok := key.(*ecdsa.PrivateKey)
		if !ok {
			return nil, errors.New("OTA private key is not ECDSA")
		}
		return ecKey, nil
	}
	ecKey, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed parsing ECDSA private key: %w", err)
	}
	return ecKey, nil
}

// LoadPrivateKeyFromEnv loads the portal's ECDSA OTA signing key from OTA_SIGNING_PRIVATE_KEY or OTA_SIGNING_PRIVATE_KEY_FILE.
func LoadPrivateKeyFromEnv() (*ecdsa.PrivateKey, error) {
	if raw := strings.TrimSpace(os.Getenv("OTA_SIGNING_PRIVATE_KEY")); raw != "" {
		return ParsePrivateKeyPEM([]byte(strings.ReplaceAll(raw, `\n`, "\n")))
	}
	if keyPath := strings.TrimSpace(os.Getenv("OTA_SIGNING_PRIVATE_KEY_FILE")); keyPath != "" {
		b, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, fmt.Errorf("failed reading OTA_SIGNING_PRIVATE_KEY_FILE: %w", err)
		}
		return ParsePrivateKeyPEM(b)
	}
	return nil, errors.New("OTA_SIGNING_PRIVATE_KEY or OTA_SIGNING_PRIVATE_KEY_FILE is not configured")
}

// SignDigest produces a base64-encoded ASN.1 ECDSA signature binding the binary SHA-256 hash and version.
func SignDigest(priv *ecdsa.PrivateKey, sha256Hex, version string) (string, error) {
	if priv == nil {
		return "", errors.New("missing ECDSA private key")
	}
	cleanHash := strings.ToLower(strings.TrimSpace(sha256Hex))
	if len(cleanHash) != 64 {
		return "", errors.New("invalid SHA-256 hex length")
	}
	if _, err := hex.DecodeString(cleanHash); err != nil {
		return "", errors.New("invalid SHA-256 hex encoding")
	}
	digest := CanonicalDigest(cleanHash, version)
	sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

// ParsePublicKeyPEM parses a PKIX SPKI ECDSA public key from PEM bytes.
func ParsePublicKeyPEM(pemBytes []byte) (*ecdsa.PublicKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("invalid PEM block for OTA public key")
	}
	pubAny, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed parsing OTA public key: %w", err)
	}
	ecPub, ok := pubAny.(*ecdsa.PublicKey)
	if !ok {
		return nil, errors.New("OTA public key is not ECDSA")
	}
	return ecPub, nil
}

// LoadPublicKeyFromEnvOrPaths resolves the agent's trusted ECDSA public key from env, files, or embedded PEM.
func LoadPublicKeyFromEnvOrPaths(embeddedPEM string, extraPaths ...string) (*ecdsa.PublicKey, error) {
	if raw := strings.TrimSpace(os.Getenv("OTA_PUBLIC_KEY_PEM")); raw != "" {
		return ParsePublicKeyPEM([]byte(strings.ReplaceAll(raw, `\n`, "\n")))
	}
	if p := strings.TrimSpace(os.Getenv("OTA_PUBLIC_KEY_FILE")); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("failed reading OTA_PUBLIC_KEY_FILE: %w", err)
		}
		return ParsePublicKeyPEM(b)
	}
	for _, p := range extraPaths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			return ParsePublicKeyPEM(b)
		}
	}
	if strings.TrimSpace(embeddedPEM) != "" {
		return ParsePublicKeyPEM([]byte(embeddedPEM))
	}
	return nil, errors.New("OTA public key not configured (OTA_PUBLIC_KEY_PEM / OTA_PUBLIC_KEY_FILE / embedded key)")
}

// VerifySignature verifies a base64 ASN.1 ECDSA signature over the SHA-256 hash and version.
func VerifySignature(pub *ecdsa.PublicKey, sha256Hex, version, signatureB64 string) error {
	if pub == nil {
		return errors.New("missing OTA verification public key")
	}
	cleanHash := strings.ToLower(strings.TrimSpace(sha256Hex))
	if len(cleanHash) != 64 {
		return errors.New("invalid expected SHA-256 length")
	}
	if _, err := hex.DecodeString(cleanHash); err != nil {
		return errors.New("invalid expected SHA-256 hex")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signatureB64))
	if err != nil || len(sigBytes) == 0 {
		return errors.New("invalid base64 OTA signature")
	}
	digest := CanonicalDigest(cleanHash, version)
	if !ecdsa.VerifyASN1(pub, digest[:], sigBytes) {
		return errors.New("ECDSA OTA signature verification failed")
	}
	return nil
}

// ValidateDownloadURL enforces HTTPS transport unless explicitly permitted via allowInsecureHTTP.
func ValidateDownloadURL(rawURL string, allowInsecureHTTP bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil || u.Host == "" {
		return nil, errors.New("invalid OTA download_url")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "https" {
		return u, nil
	}
	if scheme == "http" && allowInsecureHTTP {
		return u, nil
	}
	return nil, fmt.Errorf("insecure or unsupported OTA download URL scheme %q (https required)", u.Scheme)
}

// VerifyDownloadedBinary checks both the file's SHA-256 hash and its ECDSA signature.
func VerifyDownloadedBinary(filePath, expectedHash, version, signatureB64 string, pub *ecdsa.PublicKey) error {
	cleanExpected := strings.ToLower(strings.TrimSpace(expectedHash))
	if len(cleanExpected) != 64 || cleanExpected == "skip" {
		return errors.New("invalid or missing SHA-256 digest")
	}
	if err := VerifySignature(pub, cleanExpected, version, signatureB64); err != nil {
		return err
	}
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("failed to open downloaded binary: %w", err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("hashing downloaded binary failed: %w", err)
	}
	actualHash := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(actualHash), []byte(cleanExpected)) != 1 {
		return fmt.Errorf("SHA-256 mismatch: expected %s, got %s", cleanExpected, actualHash)
	}
	return nil
}

// StageVerifiedOTADownload validates HTTPS transport, downloads to an exclusive staging file,
// and verifies both SHA-256 and ECDSA P-256 signature before returning the temporary file path.
func StageVerifiedOTADownload(params map[string]interface{}, embeddedPubPEM, exePath string) (string, error) {
	urlStr, _ := params["download_url"].(string)
	expectedHash, _ := params["sha256"].(string)
	sigB64, _ := params["signature"].(string)
	version, _ := params["version"].(string)

	if strings.TrimSpace(urlStr) == "" || strings.TrimSpace(expectedHash) == "" || strings.TrimSpace(sigB64) == "" {
		return "", errors.New("missing download_url, sha256, or ECDSA signature")
	}

	var keySearchPaths []string
	if strings.TrimSpace(exePath) != "" {
		keySearchPaths = append(keySearchPaths, filepath.Join(filepath.Dir(exePath), "ota_pub.pem"))
	}
	keySearchPaths = append(keySearchPaths, "/etc/osi-agent/ota_pub.pem")

	pubKey, err := LoadPublicKeyFromEnvOrPaths(embeddedPubPEM, keySearchPaths...)
	if err != nil {
		return "", err
	}

	if _, err := ValidateDownloadURL(urlStr, strings.EqualFold(strings.TrimSpace(os.Getenv("OTA_ALLOW_INSECURE_HTTP")), "true")); err != nil {
		return "", err
	}

	if err := VerifySignature(pubKey, expectedHash, version, sigB64); err != nil {
		return "", err
	}

	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Get(urlStr)
	if err != nil {
		return "", fmt.Errorf("OTA download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("OTA download returned HTTP %d", resp.StatusCode)
	}

	stageDir := ""
	if strings.TrimSpace(exePath) != "" {
		stageDir = filepath.Dir(exePath)
	}
	tmpFile, err := os.CreateTemp(stageDir, ".osi_ota_*")
	if err != nil && stageDir != "" {
		tmpFile, err = os.CreateTemp("", "osi_ota_*")
	}
	if err != nil {
		return "", fmt.Errorf("failed creating exclusive OTA temp file: %w", err)
	}
	tmpPath := tmpFile.Name()

	const maxOTASize = 256 << 20 // 256 MiB
	_, copyErr := io.Copy(tmpFile, io.LimitReader(resp.Body, maxOTASize))
	closeErr := tmpFile.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("failed writing OTA temp file: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("failed closing OTA temp file: %w", closeErr)
	}

	if err := VerifyDownloadedBinary(tmpPath, expectedHash, version, sigB64, pubKey); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return tmpPath, nil
}
