package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	MFAChannelTOTP     = "totp"
	MFAChannelEmail    = "email"
	MFAChannelPhone    = "phone"
	MFAChannelTelegram = "telegram"

	otpTTLSeconds      = 300
	otpSendCooldownSec = 30
	otpMaxAttempts     = 5
)

var (
	phoneDigitsRe    = regexp.MustCompile(`^\+?[0-9]{9,16}$`)
	telegramChatIDRe = regexp.MustCompile(`^-?[0-9]{5,20}$`)
	otpSixDigitRe    = regexp.MustCompile(`^[0-9]{6}$`)

	// otpDeliverFn is an internal seam used exclusively by unit tests to avoid real network I/O.
	otpDeliverFn = deliverOTPCode
)

type otpChallenge struct {
	CodeHash    string `json:"code_hash"`
	Channel     string `json:"channel"`
	Destination string `json:"destination"`
	ExpiresAt   int64  `json:"expires_at"`
	SentAt      int64  `json:"sent_at"`
	Attempts    int    `json:"attempts"`
}

// ErrOTPProviderNotConfigured indicates fail-closed refusal when SMTP/WA/Telegram env vars are missing.
var ErrOTPProviderNotConfigured = errors.New("otp provider not configured")

// ErrOTPCooldown indicates an OTP was already sent within the cooldown window.
var ErrOTPCooldown = errors.New("otp cooldown active")

func NormalizeMFAChannel(raw string) (string, error) {
	ch := strings.ToLower(strings.TrimSpace(raw))
	if ch == "" {
		return MFAChannelTOTP, nil
	}
	switch ch {
	case MFAChannelTOTP, MFAChannelEmail, MFAChannelPhone, MFAChannelTelegram:
		return ch, nil
	case "whatsapp", "wa", "sms", "hp":
		return MFAChannelPhone, nil
	default:
		return "", fmt.Errorf("metode 2FA tidak dikenal: %q (pilih totp, email, phone, atau telegram)", raw)
	}
}

func ValidateEmailAddress(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 254 {
		return "", errors.New("alamat email tidak valid")
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		return "", errors.New("alamat email mengandung karakter tidak valid")
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr == nil || addr.Address == "" {
		return "", errors.New("format alamat email tidak valid")
	}
	parts := strings.Split(addr.Address, "@")
	if len(parts) != 2 || parts[0] == "" || !strings.Contains(parts[1], ".") {
		return "", errors.New("domain email tidak valid")
	}
	return strings.ToLower(addr.Address), nil
}

func ValidatePhoneNumber(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(cleaned)
	if cleaned == "" {
		return "", errors.New("nomor HP / WhatsApp tidak boleh kosong")
	}
	if strings.HasPrefix(cleaned, "08") && len(cleaned) >= 10 && len(cleaned) <= 15 {
		cleaned = "+62" + cleaned[1:]
	}
	if !phoneDigitsRe.MatchString(cleaned) {
		return "", errors.New("format nomor HP tidak valid (gunakan 9-16 digit, misal +628123456789 atau 08123456789)")
	}
	return cleaned, nil
}

func ValidateTelegramChatID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if !telegramChatIDRe.MatchString(trimmed) {
		return "", errors.New("format Telegram Chat ID tidak valid (harus berupa angka, misal 123456789)")
	}
	return trimmed, nil
}

func ValidateChannelDestination(channel, raw string) (string, error) {
	switch channel {
	case MFAChannelEmail:
		return ValidateEmailAddress(raw)
	case MFAChannelPhone:
		return ValidatePhoneNumber(raw)
	case MFAChannelTelegram:
		return ValidateTelegramChatID(raw)
	case MFAChannelTOTP:
		return "", nil
	default:
		return "", fmt.Errorf("channel tidak didukung: %s", channel)
	}
}

func ChannelDisplayLabel(channel string) string {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case MFAChannelEmail:
		return "Email (SMTP)"
	case MFAChannelPhone:
		return "No. HP / WhatsApp"
	case MFAChannelTelegram:
		return "Telegram Bot"
	default:
		return "Authenticator App (TOTP)"
	}
}

func MaskDestination(channel, dest string) string {
	dest = strings.TrimSpace(dest)
	if dest == "" {
		return ""
	}
	switch channel {
	case MFAChannelEmail:
		parts := strings.SplitN(dest, "@", 2)
		if len(parts) != 2 {
			return "***"
		}
		local := parts[0]
		if len(local) <= 2 {
			return local[:1] + "***@" + parts[1]
		}
		return local[:2] + "***@" + parts[1]
	case MFAChannelPhone:
		if len(dest) <= 6 {
			return "***"
		}
		return dest[:4] + "****" + dest[len(dest)-3:]
	case MFAChannelTelegram:
		if len(dest) <= 4 {
			return "***"
		}
		return "***" + dest[len(dest)-3:]
	default:
		return "***"
	}
}

func GetAvailableMFAChannels() map[string]bool {
	smtpHost := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	smtpFrom := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if smtpFrom == "" {
		smtpFrom = strings.TrimSpace(os.Getenv("SMTP_USER"))
	}
	waURL := strings.TrimSpace(os.Getenv("WHATSAPP_API_URL"))
	if waURL == "" {
		waURL = strings.TrimSpace(os.Getenv("SMS_WEBHOOK_URL"))
	}
	tgToken := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))

	return map[string]bool{
		MFAChannelTOTP:     true,
		MFAChannelEmail:    smtpHost != "" && smtpFrom != "",
		MFAChannelPhone:    waURL != "",
		MFAChannelTelegram: tgToken != "",
	}
}

func GenerateSixDigitOTP() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func hashOTPCode(username, purpose, code string) string {
	pepper := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if pepper == "" {
		pepper = strings.TrimSpace(os.Getenv("JWT_SECRET_KEY"))
	}
	sum := sha256.Sum256([]byte(pepper + "|mfa-otp|" + strings.ToLower(strings.TrimSpace(username)) + "|" + purpose + "|" + strings.TrimSpace(code)))
	return hex.EncodeToString(sum[:])
}

func otpRedisKey(purpose, username string) string {
	return fmt.Sprintf("mfa_otp:%s:%s", purpose, strings.ToLower(strings.TrimSpace(username)))
}

func (h *Handler) loadOTPChallenge(ctx context.Context, purpose, username string) (*otpChallenge, bool) {
	key := otpRedisKey(purpose, username)
	if h.rdb != nil {
		if raw, err := h.rdb.Get(ctx, key).Result(); err == nil && raw != "" {
			var ch otpChallenge
			if json.Unmarshal([]byte(raw), &ch) == nil {
				return &ch, true
			}
		}
	}
	if val, ok := h.otpChallenges.Load(key); ok {
		if ch, ok2 := val.(otpChallenge); ok2 {
			return &ch, true
		}
	}
	return nil, false
}

func (h *Handler) saveOTPChallenge(ctx context.Context, purpose, username string, ch otpChallenge) {
	key := otpRedisKey(purpose, username)
	if h.rdb != nil {
		if raw, err := json.Marshal(ch); err == nil {
			ttl := time.Until(time.Unix(ch.ExpiresAt, 0))
			if ttl <= 0 {
				ttl = time.Duration(otpTTLSeconds) * time.Second
			}
			_ = h.rdb.Set(ctx, key, string(raw), ttl).Err()
		}
	}
	h.otpChallenges.Store(key, ch)
}

func (h *Handler) deleteOTPChallenge(ctx context.Context, purpose, username string) {
	key := otpRedisKey(purpose, username)
	if h.rdb != nil {
		_ = h.rdb.Del(ctx, key).Err()
	}
	h.otpChallenges.Delete(key)
}

// issueAndSendOTP enforces rate-limit cooldown, generates a CSPRNG 6-digit OTP,
// delivers it fail-closed via the configured channel, and persists only its salted SHA-256 hash.
func (h *Handler) issueAndSendOTP(ctx context.Context, username, purpose, channel, destination string) (string, error) {
	now := time.Now().Unix()
	if existing, ok := h.loadOTPChallenge(ctx, purpose, username); ok {
		if existing.ExpiresAt > now && (now-existing.SentAt) < otpSendCooldownSec && existing.Channel == channel && existing.Destination == destination {
			return MaskDestination(channel, destination), ErrOTPCooldown
		}
	}

	code, err := GenerateSixDigitOTP()
	if err != nil {
		return "", fmt.Errorf("gagal menghasilkan kode OTP: %w", err)
	}

	if err := otpDeliverFn(ctx, channel, destination, username, code, purpose); err != nil {
		return "", err
	}

	ch := otpChallenge{
		CodeHash:    hashOTPCode(username, purpose, code),
		Channel:     channel,
		Destination: destination,
		ExpiresAt:   now + otpTTLSeconds,
		SentAt:      now,
		Attempts:    0,
	}
	h.saveOTPChallenge(ctx, purpose, username, ch)
	return MaskDestination(channel, destination), nil
}

// verifyAndConsumeOTP validates a 6-digit OTP in constant time with brute-force lockout and single-use consumption.
func (h *Handler) verifyAndConsumeOTP(ctx context.Context, username, purpose, expectedChannel, code string) (string, bool, string) {
	code = strings.TrimSpace(code)
	if !otpSixDigitRe.MatchString(code) {
		return "", false, "Kode OTP harus terdiri dari 6 digit angka."
	}

	ch, ok := h.loadOTPChallenge(ctx, purpose, username)
	if !ok || ch == nil {
		return "", false, "Tidak ada kode OTP aktif. Silakan klik Kirim Kode OTP terlebih dahulu."
	}
	if time.Now().Unix() > ch.ExpiresAt {
		h.deleteOTPChallenge(ctx, purpose, username)
		return "", false, "Kode OTP sudah kedaluwarsa. Silakan kirim ulang kode OTP baru."
	}
	if expectedChannel != "" && ch.Channel != expectedChannel {
		return "", false, "Kode OTP tidak sesuai dengan metode 2FA yang dipilih."
	}

	candidateHash := hashOTPCode(username, purpose, code)
	if subtle.ConstantTimeCompare([]byte(ch.CodeHash), []byte(candidateHash)) == 1 {
		dest := ch.Destination
		h.deleteOTPChallenge(ctx, purpose, username)
		return dest, true, ""
	}

	ch.Attempts++
	if ch.Attempts >= otpMaxAttempts {
		h.deleteOTPChallenge(ctx, purpose, username)
		return "", false, "Kode OTP dibatalkan setelah terlalu banyak percobaan gagal. Silakan kirim ulang kode OTP baru."
	}
	h.saveOTPChallenge(ctx, purpose, username, *ch)
	return "", false, "Kode OTP tidak valid."
}
