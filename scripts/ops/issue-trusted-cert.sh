#!/usr/bin/env bash
# GAME-JOTA — emite certificado TLS confiável (Let's Encrypt) para o player Selkies.
#
# Usa DNS-01 via Cloudflare (API token restrito à zona). Nenhum segredo é gravado
# no repositório: o token vem do ambiente (ou de ~/.config/game-jota/env, que é
# 0600) e nunca entra em argv/log.
#
# Uso:
#   GAME_JOTA_DOMAIN=<host>.<dominio> \
#   GAME_JOTA_ACME_EMAIL=<email> \
#   CF_DNS_API_TOKEN=<token> \
#     scripts/ops/issue-trusted-cert.sh [--dry-run]
#
# Variáveis:
#   GAME_JOTA_DOMAIN        hostname público do player (obrigatório)
#   GAME_JOTA_ACME_EMAIL    e-mail de registro no Let's Encrypt (obrigatório)
#   CF_DNS_API_TOKEN        token Cloudflare com DNS:Edit da zona (obrigatório fora do dry-run)
#   GAME_JOTA_CF_ZONE_API_TOKEN  opcional, se o token de DNS não tiver Zone:Read
#   GAME_JOTA_LEGO_BIN      binário do lego (default: ~/.local/bin/lego)
#   GAME_JOTA_ACME_PATH     diretório dos certificados (default: ~/.config/game-jota/acme)
#
# Depois deste script:
#   1. adicionar GAME_JOTA_TLS_CERT/KEY ao env 0600 do jota;
#   2. registrar <host> -> IP do jota no Pi-hole (DNS local);
#   3. rodar scripts/phase2/deploy-jota.sh;
#   4. rebuild do .vpkg com VEGA_PLAYER_URL=https://<host>:8443.
set -euo pipefail

DOMAIN="${GAME_JOTA_DOMAIN:-}"
EMAIL="${GAME_JOTA_ACME_EMAIL:-}"
LEGO_BIN="${GAME_JOTA_LEGO_BIN:-$HOME/.local/bin/lego}"
ACME_PATH="${GAME_JOTA_ACME_PATH:-$HOME/.config/game-jota/acme}"
DRY_RUN=0

usage() {
  sed -n '2,24p' "$0" | sed 's/^# \{0,1\}//'
}

die() {
  printf 'ERRO: %s\n' "$1" >&2
  exit "${2:-1}"
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --dry-run) DRY_RUN=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "argumento desconhecido: $1" 2 ;;
  esac
done

[[ -n "$DOMAIN" ]] || die "defina GAME_JOTA_DOMAIN=<host>.<dominio>" 2
[[ "$DOMAIN" =~ ^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$ ]] || die "domínio inválido: $DOMAIN" 2
[[ "$DOMAIN" == *.* ]] || die "domínio deve ser um FQDN (ex.: game-jota.exemplo.com)" 2
[[ -n "$EMAIL" ]] || die "defina GAME_JOTA_ACME_EMAIL" 2
[[ "$EMAIL" =~ ^[^@[:space:]]+@[^@[:space:]]+\.[A-Za-z]{2,}$ ]] || die "e-mail inválido" 2
[[ -x "$LEGO_BIN" ]] || die "lego não encontrado em $LEGO_BIN (instale em ~/.local/bin)" 3

CERT="$ACME_PATH/certificates/$DOMAIN.crt"
KEY="$ACME_PATH/certificates/$DOMAIN.key"

if [[ "$DRY_RUN" -eq 1 ]]; then
  printf 'DRY-RUN: %s run --accept-tos --email %s --dns cloudflare --domains %s --path %s\n' \
    "$LEGO_BIN" "$EMAIL" "$DOMAIN" "$ACME_PATH"
  printf 'DRY-RUN: cert esperado em %s (e chave em %s)\n' "$CERT" "$KEY"
  printf 'DRY-RUN: depois -> GAME_JOTA_TLS_CERT=%s / GAME_JOTA_TLS_KEY=%s no env 0600 + deploy\n' "$CERT" "$KEY"
  exit 0
fi

[[ -n "${CF_DNS_API_TOKEN:-}" ]] || die "CF_DNS_API_TOKEN ausente (token Cloudflare com DNS:Edit)" 4

umask 077
mkdir -p "$ACME_PATH"
chmod 700 "$ACME_PATH" 2>/dev/null || true

printf 'Emitindo certificado para %s via Let'"'"'s Encrypt (DNS-01/Cloudflare)...\n' "$DOMAIN"
"$LEGO_BIN" run \
  --accept-tos \
  --email "$EMAIL" \
  --dns cloudflare \
  --domains "$DOMAIN" \
  --path "$ACME_PATH"

[[ -f "$CERT" ]] || die "certificado não encontrado em $CERT" 5
[[ -f "$KEY" ]] || die "chave não encontrada em $KEY" 5
chmod 600 "$KEY" 2>/dev/null || true

printf 'CERT_OK domain=%s cert=%s key=%s\n' "$DOMAIN" "$CERT" "$KEY"
printf 'Próximos passos:\n'
printf '  1) adicionar ao ~/.config/game-jota/env (chmod 600):\n'
printf '     GAME_JOTA_TLS_CERT=%s\n     GAME_JOTA_TLS_KEY=%s\n' "$CERT" "$KEY"
printf '  2) registrar %s -> IP do jota no Pi-hole (DNS local)\n' "$DOMAIN"
printf '  3) ./scripts/phase2/deploy-jota.sh\n'
printf '  4) rebuild do app com VEGA_PLAYER_URL=https://%s:8443\n' "$DOMAIN"
