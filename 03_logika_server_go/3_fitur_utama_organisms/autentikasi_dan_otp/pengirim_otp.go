package auth

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"time"
)

func deliverOTPCode(ctx context.Context, channel, destination, username, code, purpose string) error {
	switch channel {
	case MFAChannelEmail:
		return sendEmailOTP(ctx, destination, username, code, purpose)
	case MFAChannelPhone:
		return sendPhoneOTP(ctx, destination, username, code, purpose)
	case MFAChannelTelegram:
		return sendTelegramOTP(ctx, destination, username, code, purpose)
	default:
		return fmt.Errorf("channel pengiriman OTP tidak didukung: %s", channel)
	}
}

func otpMessageText(username, code, purpose string) (string, string) {
	action := "verifikasi login"
	if purpose == "enroll" {
		action = "aktivasi 2FA"
	} else if purpose == "disable" {
		action = "penonaktifan 2FA"
	}
	subject := fmt.Sprintf("[NOC-IT-AI] Kode OTP 2FA (%s)", action)
	body := fmt.Sprintf(
		"Kode OTP 6-digit Anda untuk %s akun '%s' pada NOC-IT-AI adalah: %s\n\nBerlaku selama 5 menit. Jangan bagikan kode ini kepada siapa pun.",
		action, username, code,
	)
	return subject, body
}

func sendEmailOTP(ctx context.Context, toEmail, username, code, purpose string) error {
	host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	port := strings.TrimSpace(os.Getenv("SMTP_PORT"))
	if port == "" {
		port = "587"
	}
	smtpUser := strings.TrimSpace(os.Getenv("SMTP_USER"))
	smtpPass := os.Getenv("SMTP_PASS")
	fromAddr := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if fromAddr == "" {
		fromAddr = smtpUser
	}
	if host == "" || fromAddr == "" {
		return fmt.Errorf("%w: SMTP Email belum dikonfigurasi di .env (wajib isi SMTP_HOST, SMTP_PORT, SMTP_USER, SMTP_PASS, SMTP_FROM)", ErrOTPProviderNotConfigured)
	}
	if _, err := ValidateEmailAddress(fromAddr); err != nil {
		return fmt.Errorf("%w: SMTP_FROM tidak valid", ErrOTPProviderNotConfigured)
	}
	cleanTo, err := ValidateEmailAddress(toEmail)
	if err != nil {
		return err
	}

	subject, body := otpMessageText(username, code, purpose)
	msg := strings.Join([]string{
		"From: NOC-IT-AI Security <" + fromAddr + ">",
		"To: " + cleanTo,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		body,
	}, "\r\n")

	addr := net.JoinHostPort(host, port)
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: host,
	}
	tlsMode := strings.ToLower(strings.TrimSpace(os.Getenv("SMTP_TLS_MODE")))
	dialer := &net.Dialer{Timeout: 10 * time.Second}

	var client *smtp.Client
	if tlsMode == "tls" || port == "465" {
		rawConn, dErr := tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
		if dErr != nil {
			return fmt.Errorf("gagal terhubung ke SMTP TLS %s: %v", addr, dErr)
		}
		client, err = smtp.NewClient(rawConn, host)
		if err != nil {
			_ = rawConn.Close()
			return fmt.Errorf("gagal inisialisasi SMTP client: %v", err)
		}
	} else {
		rawConn, dErr := dialer.DialContext(ctx, "tcp", addr)
		if dErr != nil {
			return fmt.Errorf("gagal terhubung ke SMTP %s: %v", addr, dErr)
		}
		client, err = smtp.NewClient(rawConn, host)
		if err != nil {
			_ = rawConn.Close()
			return fmt.Errorf("gagal inisialisasi SMTP client: %v", err)
		}
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err = client.StartTLS(tlsCfg); err != nil {
				_ = client.Close()
				return fmt.Errorf("gagal negosiasi SMTP StartTLS: %v", err)
			}
		} else if tlsMode != "insecure-plain" {
			_ = client.Close()
			return errors.New("server SMTP tidak mendukung StartTLS (ditolak secara fail-closed; gunakan port 587/465 dengan TLS)")
		}
	}
	defer client.Close()

	if smtpUser != "" && smtpPass != "" {
		if err = client.Auth(smtp.PlainAuth("", smtpUser, smtpPass, host)); err != nil {
			return fmt.Errorf("autentikasi SMTP gagal: %v", err)
		}
	}
	if err = client.Mail(fromAddr); err != nil {
		return fmt.Errorf("SMTP MAIL FROM ditolak: %v", err)
	}
	if err = client.Rcpt(cleanTo); err != nil {
		return fmt.Errorf("SMTP RCPT TO ditolak: %v", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP DATA gagal: %v", err)
	}
	if _, err = w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return fmt.Errorf("gagal menulis isi email OTP: %v", err)
	}
	if err = w.Close(); err != nil {
		return fmt.Errorf("gagal menyelesaikan pengiriman email OTP: %v", err)
	}
	_ = client.Quit()
	return nil
}

func newHardenedOTPHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return errors.New("redirects blocked for OTP delivery requests")
		},
	}
}

func sendPhoneOTP(ctx context.Context, phone, username, code, purpose string) error {
	apiURL := strings.TrimSpace(os.Getenv("WHATSAPP_API_URL"))
	if apiURL == "" {
		apiURL = strings.TrimSpace(os.Getenv("SMS_WEBHOOK_URL"))
	}
	if apiURL == "" {
		return fmt.Errorf("%w: Gateway WhatsApp/SMS belum dikonfigurasi di .env (wajib isi WHATSAPP_API_URL & WHATSAPP_API_TOKEN)", ErrOTPProviderNotConfigured)
	}
	if !strings.HasPrefix(strings.ToLower(apiURL), "https://") && !strings.HasPrefix(strings.ToLower(apiURL), "http://127.0.0.1") && !strings.HasPrefix(strings.ToLower(apiURL), "http://localhost") {
		return errors.New("WHATSAPP_API_URL harus menggunakan HTTPS (kecuali localhost)")
	}
	cleanPhone, err := ValidatePhoneNumber(phone)
	if err != nil {
		return err
	}

	_, bodyText := otpMessageText(username, code, purpose)
	payload, _ := json.Marshal(map[string]string{
		"target":  strings.TrimPrefix(cleanPhone, "+"),
		"phone":   cleanPhone,
		"to":      cleanPhone,
		"message": bodyText,
		"channel": "otp",
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token := strings.TrimSpace(os.Getenv("WHATSAPP_API_TOKEN")); token != "" {
		headerName := strings.TrimSpace(os.Getenv("WHATSAPP_AUTH_HEADER"))
		if headerName == "" {
			headerName = "Authorization"
		}
		provider := strings.ToLower(strings.TrimSpace(os.Getenv("WHATSAPP_API_PROVIDER")))
		if provider == "fonnte" || strings.HasPrefix(strings.ToLower(token), "bearer ") {
			req.Header.Set(headerName, token)
		} else {
			req.Header.Set(headerName, "Bearer "+token)
		}
	}

	resp, err := newHardenedOTPHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("gagal mengirim OTP ke gateway WhatsApp/SMS: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("gateway WhatsApp/SMS mengembalikan HTTP %d", resp.StatusCode)
	}
	return nil
}

func sendTelegramOTP(ctx context.Context, chatID, username, code, purpose string) error {
	botToken := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	if botToken == "" {
		return fmt.Errorf("%w: TELEGRAM_BOT_TOKEN belum dikonfigurasi di .env", ErrOTPProviderNotConfigured)
	}
	cleanChatID, err := ValidateTelegramChatID(chatID)
	if err != nil {
		return err
	}

	_, bodyText := otpMessageText(username, code, purpose)
	payload, _ := json.Marshal(map[string]interface{}{
		"chat_id": cleanChatID,
		"text":    "🔐 " + bodyText,
	})

	endpoint := "https://api.telegram.org/bot" + botToken + "/sendMessage"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("gagal membuat request Telegram OTP")
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := newHardenedOTPHTTPClient().Do(req)
	if err != nil {
		return errors.New("gagal terhubung ke Telegram API untuk mengirim OTP")
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Telegram API menolak pengiriman OTP (HTTP %d); pastikan Chat ID benar dan Anda sudah mengirim /start ke bot", resp.StatusCode)
	}
	var tgResp struct {
		OK bool `json:"ok"`
	}
	if json.Unmarshal(respBytes, &tgResp) == nil && !tgResp.OK {
		return errors.New("Telegram API gagal mengirim pesan OTP ke Chat ID tersebut")
	}
	return nil
}
