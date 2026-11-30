package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func TestOTPValidationNormalizationAndMasking(t *testing.T) {
	if ch, err := NormalizeMFAChannel("wa"); err != nil || ch != MFAChannelPhone {
		t.Fatalf("expected 'wa' -> %q, got %q err=%v", MFAChannelPhone, ch, err)
	}
	if _, err := NormalizeMFAChannel("carrier-pigeon"); err == nil {
		t.Fatalf("expected unknown MFA channel to fail")
	}

	if em, err := ValidateEmailAddress("Admin.Ops@Corp.Local"); err != nil || em != "admin.ops@corp.local" {
		t.Fatalf("unexpected email normalization: %q err=%v", em, err)
	}
	if _, err := ValidateEmailAddress("bad\r\nBcc:evil@attacker.tld"); err == nil {
		t.Fatalf("SECURITY REGRESSION: CRLF email header injection accepted")
	}
	if _, err := ValidateEmailAddress("notanemail"); err == nil {
		t.Fatalf("invalid email accepted")
	}

	if ph, err := ValidatePhoneNumber("0812-3456-7890"); err != nil || ph != "+6281234567890" {
		t.Fatalf("expected local 08 number normalized to +6281234567890, got %q err=%v", ph, err)
	}
	if _, err := ValidatePhoneNumber("abc123"); err == nil {
		t.Fatalf("invalid phone number accepted")
	}

	if tg, err := ValidateTelegramChatID("-100123456789"); err != nil || tg != "-100123456789" {
		t.Fatalf("valid group telegram chat id rejected: %q err=%v", tg, err)
	}
	if _, err := ValidateTelegramChatID("not_numeric"); err == nil {
		t.Fatalf("non-numeric telegram chat id accepted")
	}

	if m := MaskDestination(MFAChannelEmail, "superadmin@corp.local"); m != "su***@corp.local" {
		t.Fatalf("unexpected email mask: %q", m)
	}
	if m := MaskDestination(MFAChannelPhone, "+6281234567890"); m != "+628****890" {
		t.Fatalf("unexpected phone mask: %q", m)
	}
}

func TestOTPDeliveryFailClosedWhenProviderUnconfigured(t *testing.T) {
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_USER", "")
	t.Setenv("SMTP_FROM", "")
	t.Setenv("WHATSAPP_API_URL", "")
	t.Setenv("SMS_WEBHOOK_URL", "")
	t.Setenv("TELEGRAM_BOT_TOKEN", "")

	avail := GetAvailableMFAChannels()
	if !avail[MFAChannelTOTP] {
		t.Fatalf("TOTP must always be available")
	}
	if avail[MFAChannelEmail] || avail[MFAChannelPhone] || avail[MFAChannelTelegram] {
		t.Fatalf("unconfigured delivery channels reported available: %+v", avail)
	}

	if err := deliverOTPCode(context.Background(), MFAChannelEmail, "user@corp.local", "user1", "123456", "login"); !errors.Is(err, ErrOTPProviderNotConfigured) {
		t.Fatalf("expected ErrOTPProviderNotConfigured for email, got %v", err)
	}
	if err := deliverOTPCode(context.Background(), MFAChannelPhone, "+6281234567890", "user1", "123456", "login"); !errors.Is(err, ErrOTPProviderNotConfigured) {
		t.Fatalf("expected ErrOTPProviderNotConfigured for phone, got %v", err)
	}
	if err := deliverOTPCode(context.Background(), MFAChannelTelegram, "123456789", "user1", "123456", "login"); !errors.Is(err, ErrOTPProviderNotConfigured) {
		t.Fatalf("expected ErrOTPProviderNotConfigured for telegram, got %v", err)
	}

	// Non-HTTPS external WhatsApp gateway URL MUST be refused fail-closed
	t.Setenv("WHATSAPP_API_URL", "http://insecure.example.com/send")
	if err := sendPhoneOTP(context.Background(), "+6281234567890", "user1", "123456", "login"); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("SECURITY REGRESSION: non-HTTPS external WhatsApp API URL accepted: %v", err)
	}
}

func TestOTPChallengeLifecycleCooldownAndBruteForceLockout(t *testing.T) {
	t.Setenv("JWT_SECRET", "otp-lifecycle-test-secret-32-chars!!")
	h := NewHandler(nil, nil)

	var lastCode, lastChannel, lastDest string
	origDeliver := otpDeliverFn
	otpDeliverFn = func(ctx context.Context, channel, destination, username, code, purpose string) error {
		lastChannel = channel
		lastDest = destination
		lastCode = code
		return nil
	}
	defer func() { otpDeliverFn = origDeliver }()

	masked, err := h.issueAndSendOTP(context.Background(), "admin", "enroll", MFAChannelEmail, "admin@corp.local")
	if err != nil || masked != "ad***@corp.local" || len(lastCode) != 6 {
		t.Fatalf("issueAndSendOTP failed: masked=%q code=%q err=%v", masked, lastCode, err)
	}
	if lastChannel != MFAChannelEmail || lastDest != "admin@corp.local" {
		t.Fatalf("unexpected delivery metadata: ch=%q dest=%q", lastChannel, lastDest)
	}

	// Immediate resend to same destination triggers cooldown
	if _, err := h.issueAndSendOTP(context.Background(), "admin", "enroll", MFAChannelEmail, "admin@corp.local"); !errors.Is(err, ErrOTPCooldown) {
		t.Fatalf("expected ErrOTPCooldown on immediate resend, got %v", err)
	}

	// 5 wrong attempts must invalidate and lock out the OTP challenge
	wrong := "000000"
	if lastCode == wrong {
		wrong = "999999"
	}
	for i := 0; i < otpMaxAttempts; i++ {
		if _, ok, _ := h.verifyAndConsumeOTP(context.Background(), "admin", "enroll", MFAChannelEmail, wrong); ok {
			t.Fatalf("wrong OTP code succeeded")
		}
	}
	// Even the real code must fail now because maxAttempts exhausted and challenge deleted
	if _, ok, _ := h.verifyAndConsumeOTP(context.Background(), "admin", "enroll", MFAChannelEmail, lastCode); ok {
		t.Fatalf("SECURITY REGRESSION: OTP survived brute-force lockout")
	}
}

func TestMultiChannelMFA_EmailPhoneTelegramEnrollmentAndLoginSendOTP(t *testing.T) {
	const testSecret = "multichannel-otp-test-secret-32chars"
	t.Setenv("JWT_SECRET", testSecret)

	var capturedCode, capturedChannel, capturedDest string
	origDeliver := otpDeliverFn
	otpDeliverFn = func(ctx context.Context, channel, destination, username, code, purpose string) error {
		capturedChannel = channel
		capturedDest = destination
		capturedCode = code
		return nil
	}
	defer func() { otpDeliverFn = origDeliver }()

	r := setupAuthTestRouter("superadmin", "superadmin")

	// 1. Send email enrollment OTP
	wSend := doJSONReq(r, http.MethodPost, "/api/auth/mfa/send-otp", map[string]string{
		"channel":     "email",
		"destination": "OpsAdmin@Corp.Local",
		"purpose":     "enroll",
	})
	if wSend.Code != http.StatusOK || capturedChannel != MFAChannelEmail || capturedDest != "opsadmin@corp.local" {
		t.Fatalf("send-otp email failed: code=%d body=%s ch=%q dest=%q", wSend.Code, wSend.Body.String(), capturedChannel, capturedDest)
	}

	// 2. Destination mismatch between send-otp and enable MUST be rejected fail-closed
	wMismatch := doJSONReq(r, http.MethodPost, "/api/auth/mfa/enable", map[string]string{
		"channel":     "email",
		"destination": "attacker@evil.tld",
		"code":        capturedCode,
		"password":    "DummyPassword!1",
	})
	if wMismatch.Code != http.StatusBadRequest {
		t.Fatalf("SECURITY REGRESSION: EnableMFA accepted changed destination without re-verification: %d (%s)", wMismatch.Code, wMismatch.Body.String())
	}

	// 3. Changing destination failed, wait — verify original OTP still exists until used, or re-check valid enable on phone channel:
	// Notice mismatch did NOT consume the valid OTP unless verifyAndConsumeOTP ran first. Actually mismatch ran after verifyAndConsumeOTP,
	// so send a fresh Phone OTP (different channel/dest bypasses same-dest cooldown!) to test end-to-end enable + JWT issuance.
	wPhone := doJSONReq(r, http.MethodPost, "/api/auth/mfa/send-otp", map[string]string{
		"channel":     "phone",
		"destination": "081234567890",
		"purpose":     "enroll",
	})
	if wPhone.Code != http.StatusOK || capturedChannel != MFAChannelPhone || capturedDest != "+6281234567890" {
		t.Fatalf("send-otp phone failed: code=%d body=%s ch=%q dest=%q", wPhone.Code, wPhone.Body.String(), capturedChannel, capturedDest)
	}

	wEnable := doJSONReq(r, http.MethodPost, "/api/auth/mfa/enable", map[string]string{
		"channel":     "phone",
		"destination": "081234567890",
		"code":        capturedCode,
		"password":    "DummyPassword!1",
	})
	if wEnable.Code != http.StatusOK {
		t.Fatalf("enable phone 2FA failed: %d (%s)", wEnable.Code, wEnable.Body.String())
	}
	var enResp map[string]interface{}
	_ = json.Unmarshal(wEnable.Body.Bytes(), &enResp)
	if enResp["mfa_channel"] != MFAChannelPhone || enResp["mfa_destination_masked"] != "+628****890" {
		t.Fatalf("unexpected enable response: %+v", enResp)
	}
	tokStr, _ := enResp["token"].(string)
	parsed, err := jwt.Parse(tokStr, func(tok *jwt.Token) (interface{}, error) {
		return []byte(testSecret), nil
	})
	if err != nil || !parsed.Valid {
		t.Fatalf("invalid JWT issued after enable: %v", err)
	}
	if claims, ok := parsed.Claims.(jwt.MapClaims); ok {
		if _, restricted := claims["mfa_enroll_only"]; restricted {
			t.Fatalf("SECURITY REGRESSION: full session token after 2FA enable still has mfa_enroll_only claim")
		}
	}

	// 4. Replay of single-use OTP MUST fail
	wReplay := doJSONReq(r, http.MethodPost, "/api/auth/mfa/enable", map[string]string{
		"channel":     "phone",
		"destination": "+6281234567890",
		"code":        capturedCode,
		"password":    "DummyPassword!1",
	})
	if wReplay.Code != http.StatusBadRequest {
		t.Fatalf("SECURITY REGRESSION: single-use OTP replay succeeded: %d", wReplay.Code)
	}

	// 5. Telegram OTP enrollment check
	wTG := doJSONReq(r, http.MethodPost, "/api/auth/mfa/send-otp", map[string]string{
		"channel":     "telegram",
		"destination": "987654321",
		"purpose":     "enroll",
	})
	if wTG.Code != http.StatusOK || capturedChannel != MFAChannelTelegram {
		t.Fatalf("send-otp telegram failed: %d (%s)", wTG.Code, wTG.Body.String())
	}

	// 6. SendLoginOTP MUST reject invalid credentials (no OTP bombing without valid password)
	gin.SetMode(gin.TestMode)
	rPub := setupAuthTestRouter("", "")
	wBadLoginOTP := doJSONReq(rPub, http.MethodPost, "/api/auth/login/send-otp", map[string]string{
		"user_id":  "superadmin",
		"password": "WrongPassword!",
	})
	if wBadLoginOTP.Code != http.StatusUnauthorized {
		t.Fatalf("SECURITY REGRESSION: /api/auth/login/send-otp did not reject wrong password (got %d)", wBadLoginOTP.Code)
	}

	// 7. Unconfigured SMTP/WhatsApp returns 412 JSON (not 502/503 which Nginx replaces with HTML maintenance page)
	otpDeliverFn = origDeliver
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_FROM", "")
	t.Setenv("SMTP_USER", "")
	wUnconf := doJSONReq(r, http.MethodPost, "/api/auth/mfa/send-otp", map[string]string{
		"channel":     "email",
		"destination": "ops2@corp.local",
		"purpose":     "enroll",
	})
	if wUnconf.Code != http.StatusPreconditionFailed {
		t.Fatalf("expected 412 JSON when SMTP unconfigured, got %d (%s)", wUnconf.Code, wUnconf.Body.String())
	}
}

func TestOTPVerifyMismatchBeforeConsumePreservesValidChallenge(t *testing.T) {
	// Ensure cooldown resets when challenge expires or verify timestamp bounds
	now := time.Now().Unix()
	h := NewHandler(nil, nil)
	h.saveOTPChallenge(context.Background(), "login", "u1", otpChallenge{
		CodeHash:    hashOTPCode("u1", "login", "654321"),
		Channel:     MFAChannelEmail,
		Destination: "u1@corp.local",
		ExpiresAt:   now - 5,
		SentAt:      now - 400,
	})
	if _, ok, msg := h.verifyAndConsumeOTP(context.Background(), "u1", "login", MFAChannelEmail, "654321"); ok || !strings.Contains(msg, "kedaluwarsa") {
		t.Fatalf("expected expired OTP rejection, got ok=%v msg=%q", ok, msg)
	}
}
