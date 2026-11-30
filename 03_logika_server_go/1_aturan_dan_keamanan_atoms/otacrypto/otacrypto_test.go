package otacrypto

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func generateTestECKeyPair(t *testing.T) (privPEM string, pubPEM string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed generating EC key: %v", err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("failed marshaling private key: %v", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatalf("failed marshaling public key: %v", err)
	}
	privBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER})
	pubBytes := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})
	return string(privBytes), string(pubBytes)
}

func TestSignAndVerifyOTABinary(t *testing.T) {
	privPEM, pubPEM := generateTestECKeyPair(t)
	priv, err := ParsePrivateKeyPEM([]byte(privPEM))
	if err != nil {
		t.Fatalf("ParsePrivateKeyPEM failed: %v", err)
	}
	pub, err := ParsePublicKeyPEM([]byte(pubPEM))
	if err != nil {
		t.Fatalf("ParsePublicKeyPEM failed: %v", err)
	}

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "agent.bin")
	payload := []byte("fake-compiled-agent-binary-v2.1.1")
	if err := os.WriteFile(binPath, payload, 0600); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	sum := sha256.Sum256(payload)
	hashHex := hex.EncodeToString(sum[:])

	sig, err := SignDigest(priv, hashHex, "v2.1.1-Go")
	if err != nil {
		t.Fatalf("SignDigest failed: %v", err)
	}

	if err := VerifyDownloadedBinary(binPath, hashHex, "v2.1.1-Go", sig, pub); err != nil {
		t.Fatalf("expected valid binary+signature to pass, got: %v", err)
	}

	// Tampered version must fail
	if err := VerifyDownloadedBinary(binPath, hashHex, "v9.9.9-Evil", sig, pub); err == nil {
		t.Fatalf("SECURITY REGRESSION: version downgrade/tamper passed verification")
	}

	// Tampered binary content must fail even with matching original signature
	if err := os.WriteFile(binPath, []byte("trojan-binary"), 0600); err != nil {
		t.Fatalf("rewrite failed: %v", err)
	}
	if err := VerifyDownloadedBinary(binPath, hashHex, "v2.1.1-Go", sig, pub); err == nil {
		t.Fatalf("SECURITY REGRESSION: tampered binary passed verification")
	}

	// Wrong public key must fail
	_, otherPubPEM := generateTestECKeyPair(t)
	otherPub, _ := ParsePublicKeyPEM([]byte(otherPubPEM))
	_ = os.WriteFile(binPath, payload, 0600)
	if err := VerifyDownloadedBinary(binPath, hashHex, "v2.1.1-Go", sig, otherPub); err == nil {
		t.Fatalf("SECURITY REGRESSION: binary verified against wrong public key")
	}
}

func TestValidateDownloadURL_EnforcesHTTPS(t *testing.T) {
	if _, err := ValidateDownloadURL("http://10.20.0.1/api/fleet/ota/download", false); err == nil {
		t.Fatalf("expected plaintext http:// to be rejected when allowInsecureHTTP=false")
	}
	if _, err := ValidateDownloadURL("https://10.20.0.1/api/fleet/ota/download", false); err != nil {
		t.Fatalf("expected https:// to be allowed, got: %v", err)
	}
	if _, err := ValidateDownloadURL("file:///etc/passwd", true); err == nil {
		t.Fatalf("expected file:// scheme to always be rejected")
	}
}
