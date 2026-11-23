package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriodSeconds = 30
	totpDigits        = 6
	totpSkewSteps     = 1
)

// GenerateTOTPSecret creates a cryptographically random 160-bit Base32 secret.
func GenerateTOTPSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw), nil
}

// BuildOTPAuthURI builds an RFC-compatible otpauth URI for Authenticator apps.
func BuildOTPAuthURI(issuer, account, secret string) string {
	escIssuer := url.PathEscape(issuer)
	escAccount := url.PathEscape(account)
	return fmt.Sprintf(
		"otpauth://totp/%s:%s?secret=%s&issuer=%s&algorithm=SHA1&digits=%d&period=%d",
		escIssuer, escAccount, url.QueryEscape(secret), url.QueryEscape(issuer), totpDigits, totpPeriodSeconds,
	)
}

// ComputeTOTPCode computes the 6-digit RFC 6238 HMAC-SHA1 TOTP code for timestamp t.
func ComputeTOTPCode(secret string, t time.Time) (string, error) {
	cleaned := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	cleaned = strings.TrimRight(cleaned, "=")
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(cleaned)
	if err != nil {
		return "", fmt.Errorf("invalid base32 secret: %w", err)
	}
	if len(key) == 0 {
		return "", fmt.Errorf("empty totp secret")
	}

	step := uint64(t.Unix() / totpPeriodSeconds)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], step)

	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	codeInt := (int(sum[offset]&0x7f) << 24) |
		(int(sum[offset+1]&0xff) << 16) |
		(int(sum[offset+2]&0xff) << 8) |
		int(sum[offset+3]&0xff)
	otp := codeInt % 1000000
	return fmt.Sprintf("%06d", otp), nil
}

// VerifyTOTPCode checks a 6-digit code within +/- totpSkewSteps windows using constant-time compare.
func VerifyTOTPCode(secret, code string, now time.Time) (bool, int64) {
	code = strings.TrimSpace(code)
	if len(code) != totpDigits {
		return false, 0
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return false, 0
		}
	}

	baseStep := now.Unix() / totpPeriodSeconds
	for delta := -totpSkewSteps; delta <= totpSkewSteps; delta++ {
		candidateTime := time.Unix((baseStep+int64(delta))*totpPeriodSeconds, 0)
		expected, err := ComputeTOTPCode(secret, candidateTime)
		if err != nil {
			return false, 0
		}
		if hmac.Equal([]byte(expected), []byte(code)) {
			return true, baseStep + int64(delta)
		}
	}
	return false, 0
}
