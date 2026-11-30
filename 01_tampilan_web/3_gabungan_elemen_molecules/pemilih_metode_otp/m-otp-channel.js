/* m-otp-channel.js
 * Molecule: OtpChannelSelector — multi-channel 2FA OTP metadata & UI descriptor.
 * Layer: 3_gabungan_elemen_molecules > pemilih_metode_otp
 * Supports: email, totp, telegram
 */
(function () {
  'use strict';

  const CHANNELS = {
    email: {
      id: 'email',
      label: 'Email OTP',
      icon: 'fa-envelope',
      hint: 'Kode OTP 6-digit dikirim ke alamat email terdaftar Anda.',
      badgeClass: 'tag-blue'
    },
    totp: {
      id: 'totp',
      label: 'Authenticator App (TOTP)',
      icon: 'fa-shield-halved',
      hint: 'Masukkan 6-digit kode dari aplikasi Authenticator (Google/Microsoft Auth).',
      badgeClass: 'tag-purple'
    },
    telegram: {
      id: 'telegram',
      label: 'Telegram Bot OTP',
      icon: 'fa-paper-plane',
      hint: 'Kode OTP dikirim instan ke akun Telegram Chat ID Anda.',
      badgeClass: 'tag-cyan'
    }
  };

  const OtpChannelSelector = {
    channels: CHANNELS,
    getMeta(channel) {
      const key = String(channel || 'totp').toLowerCase();
      return CHANNELS[key] || CHANNELS.totp;
    },
    isEmailPreferred(channel) {
      return String(channel || '').toLowerCase() === 'email';
    },
    supportedChannels() {
      return Object.keys(CHANNELS);
    }
  };

  window.OtpChannelSelector = OtpChannelSelector;
  window.UI = window.UI || {};
  window.UI.Molecules = window.UI.Molecules || {};
  window.UI.Molecules.OtpChannel = OtpChannelSelector;
})();
