-- Multi-Channel 2FA OTP Migration (Email SMTP, Phone/WhatsApp, Telegram, TOTP)
-- Idempotent & backward-compatible with existing rbac_users rows.

ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS email TEXT NOT NULL DEFAULT '';
ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS phone_number TEXT NOT NULL DEFAULT '';
ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS telegram_chat_id TEXT NOT NULL DEFAULT '';
ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS mfa_channel TEXT NOT NULL DEFAULT 'totp';
ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS mfa_enabled BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE rbac_users
SET mfa_enabled = TRUE, mfa_channel = 'totp'
WHERE COALESCE(mfa_secret, '') != '' AND mfa_enabled = FALSE;
