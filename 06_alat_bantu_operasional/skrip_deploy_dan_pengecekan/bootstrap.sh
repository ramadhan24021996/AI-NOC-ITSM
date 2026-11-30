#!/usr/bin/env bash
# ==============================================================================
# AI-NOC-ITSM Environment Bootstrap Script
# Safely initializes configuration and credentials from .example templates
# without overwriting existing production or customized configs.
# ==============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd)"

echo "🚀 [Bootstrap] Initializing AI-NOC-ITSM configuration..."

# 1. Root .env
if [ ! -f "${ROOT_DIR}/.env" ]; then
    echo "  -> Copying .env.example to .env..."
    cp "${ROOT_DIR}/.env.example" "${ROOT_DIR}/.env"
    echo "     ⚠️ Please review and fill all required secrets in .env before running docker compose up!"
else
    echo "  -> .env already exists (preserving)."
fi

# 2. Portal ai_config.json
CFG_DIR="${ROOT_DIR}/05_infrastruktur_dan_database/config_ai_dan_portal"
mkdir -p "${CFG_DIR}"
if [ ! -f "${CFG_DIR}/ai_config.json" ]; then
    echo "  -> Creating 05_infrastruktur_dan_database/config_ai_dan_portal/ai_config.json from template..."
    cp "${CFG_DIR}/ai_config.example.json" "${CFG_DIR}/ai_config.json"
    chmod 600 "${CFG_DIR}/ai_config.json"
else
    echo "  -> ai_config.json already exists (preserving)."
fi

# 3. Nginx .htpasswd
NGINX_DIR="${ROOT_DIR}/05_infrastruktur_dan_database/pengaman_gerbang_nginx"
mkdir -p "${NGINX_DIR}"
if [ ! -f "${NGINX_DIR}/.htpasswd" ]; then
    echo "  -> Creating .htpasswd from template..."
    cp "${NGINX_DIR}/.htpasswd.example" "${NGINX_DIR}/.htpasswd"
    chmod 600 "${NGINX_DIR}/.htpasswd"
else
    echo "  -> .htpasswd already exists (preserving)."
fi

echo "✅ [Bootstrap] Environment files verified successfully."
