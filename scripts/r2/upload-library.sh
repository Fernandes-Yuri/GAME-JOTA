#!/usr/bin/env bash
# GAME-JOTA — upload seguro de um arquivo local (ROM/firmware) para o R2.
#
# Uso:
#   scripts/r2/upload-library.sh --platform psp --local "/caminho/Jogo.iso" [--dry-run]
#
# Opções:
#   --platform psp|ps2|ps3|firmware   obrigatório: destino padronizado no bucket
#   --local <arquivo>                 obrigatório: arquivo local já validado
#   --env-file <arquivo>             credenciais (default: ~/.config/game-jota/env)
#   --dry-run                        mostra o que faria, sem enviar nada
#   -h, --help
#
# Segurança (repo público + credenciais):
#   * Exige arquivo regular, não-symlink, extensão permitida para a plataforma,
#     tamanho dentro do teto e caminho fora de .secrets/.git/docs/.ssh/etc.
#   * Credenciais vêm de variáveis de ambiente ou do env-file (chmod 600) e são
#     passadas ao rclone via ambiente (nunca em argv/logs).
#   * Nunca imprime valores de credenciais; erros saem sem o segredo.
#   * `--dry-run` valida tudo e não envia bytes.
set -euo pipefail

ENV_FILE="${GAME_JOTA_ENV_FILE:-$HOME/.config/game-jota/env}"
MAX_UPLOAD_GB="${GAME_JOTA_R2_MAX_UPLOAD_GB:-20}"
PLATFORM=""
LOCAL=""
DRY_RUN=0

usage() {
  sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//'
}

die() {
  printf 'ERRO: %s\n' "$1" >&2
  exit "${2:-1}"
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --platform)
      [[ $# -ge 2 ]] || die "--platform exige um valor" 2
      PLATFORM="$2"; shift 2 ;;
    --local)
      [[ $# -ge 2 ]] || die "--local exige um valor" 2
      LOCAL="$2"; shift 2 ;;
    --env-file)
      [[ $# -ge 2 ]] || die "--env-file exige um valor" 2
      ENV_FILE="$2"; shift 2 ;;
    --dry-run)
      DRY_RUN=1; shift ;;
    -h|--help)
      usage; exit 0 ;;
    *)
      die "argumento desconhecido: $1" 2 ;;
  esac
done

case "$PLATFORM" in
  psp)       ALLOWED_EXTS=" iso cso pbp " ;;
  ps2)       ALLOWED_EXTS=" iso bin chd " ;;
  ps3)       ALLOWED_EXTS=" iso pkg self elf " ;;
  firmware)  ALLOWED_EXTS=" bin rom img zip pup pbp " ;;
  *)         die "plataforma inválida '${PLATFORM}': use psp, ps2, ps3 ou firmware" 2 ;;
esac

[[ -n "$LOCAL" ]] || die "--local é obrigatório" 2
# Rejeita opção disfarçada de caminho e valores com caracteres de controle.
[[ "$LOCAL" == -* ]] && die "caminho não pode começar com '-'" 2
[[ "$LOCAL" =~ [[:cntrl:]] ]] && die "caminho contém caracteres de controle" 2
[[ -L "$LOCAL" ]] && die "symlinks não são aceitos (proteção contra upload acidental)" 2
[[ -e "$LOCAL" ]] || die "arquivo não encontrado: $LOCAL" 2
[[ -f "$LOCAL" ]] || die "não é um arquivo regular: $LOCAL" 2

# Resolve o caminho real e confina a leitura a diretórios seguros.
REAL="$(readlink -f -- "$LOCAL")"
[[ -f "$REAL" ]] || die "arquivo inválido após resolver o caminho" 2
FORBIDDEN_SEGMENTS=".secrets .git docs node_modules .ssh .gnupg .config"
IFS='/' read -r -a PARTS <<< "$REAL"
for part in "${PARTS[@]}"; do
  for forbidden in $FORBIDDEN_SEGMENTS; do
    [[ "$part" == "$forbidden" ]] && die "caminho proibido ($forbidden): upload recusado" 3
  done
done
case "$REAL" in
  /proc/*|/sys/*|/dev/*) die "caminho de sistema proibido: upload recusado" 3 ;;
esac
BASENAME="$(basename -- "$REAL")"
[[ "$BASENAME" == .* ]] && die "arquivos ocultos são recusados (proteção contra upload acidental)" 3
[[ "$BASENAME" =~ [[:cntrl:]] ]] && die "nome de arquivo com caracteres de controle" 3
[[ "$BASENAME" == -* ]] && die "nome de arquivo não pode começar com '-'" 3

# Extensão allowlist (case-insensitive, sem depender de locale).
EXT="${BASENAME##*.}"
EXT_LC="$(printf '%s' "$EXT" | tr '[:upper:]' '[:lower:]')"
if [[ "$BASENAME" == "$EXT" ]] || [[ " $ALLOWED_EXTS " != *" $EXT_LC "* ]]; then
  die "extensão '.$EXT_LC' não permitida para $PLATFORM (permitidas:$ALLOWED_EXTS)" 3
fi

SIZE_BYTES="$(stat -c '%s' -- "$REAL")"
[[ "$SIZE_BYTES" -gt 0 ]] || die "arquivo vazio: upload recusado" 3
MAX_BYTES=$((MAX_UPLOAD_GB * 1024 * 1024 * 1024))
[[ "$SIZE_BYTES" -le "$MAX_BYTES" ]] || die "arquivo acima do teto de ${MAX_UPLOAD_GB} GB: upload recusado" 3

# ---------------------------------------------------------------------------
# Credenciais: variáveis de ambiente têm prioridade; senão lê o env-file
# (formato CHAVE=valor, chmod 600) sem executar o arquivo.
# ---------------------------------------------------------------------------
read_env_var() {
  local key="$1"
  [[ -f "$ENV_FILE" ]] || return 0
  local line
  line="$(grep -E "^${key}=" -- "$ENV_FILE" 2>/dev/null | head -n 1 || true)"
  [[ -n "$line" ]] || return 0
  printf '%s' "${line#*=}" | sed -E 's/^"(.*)"$/\1/; s/^'\''(.*)'\''$/\1/'
}

: "${R2_ENDPOINT:=$(read_env_var R2_ENDPOINT)}"
: "${R2_ACCESS_KEY_ID:=$(read_env_var R2_ACCESS_KEY_ID)}"
: "${R2_SECRET_ACCESS_KEY:=$(read_env_var R2_SECRET_ACCESS_KEY)}"
: "${R2_BUCKET:=$(read_env_var R2_BUCKET)}"

[[ -n "${R2_ENDPOINT:-}" ]] || die "R2_ENDPOINT ausente (defina no ambiente ou em $ENV_FILE)" 4
[[ -n "${R2_ACCESS_KEY_ID:-}" ]] || die "R2_ACCESS_KEY_ID ausente" 4
[[ -n "${R2_SECRET_ACCESS_KEY:-}" ]] || die "R2_SECRET_ACCESS_KEY ausente" 4
[[ -n "${R2_BUCKET:-}" ]] || die "R2_BUCKET ausente" 4
[[ "$R2_ENDPOINT" =~ ^https://[A-Za-z0-9.-]+$ ]] || die "R2_ENDPOINT inválido" 4
[[ "$R2_BUCKET" =~ ^[a-z0-9][a-z0-9.-]{1,62}$ ]] || die "R2_BUCKET inválido" 4

RCLONE_BIN="${GAME_JOTA_RCLONE_BIN:-$(command -v rclone 2>/dev/null || true)}"
[[ -n "$RCLONE_BIN" && -x "$RCLONE_BIN" ]] || die "rclone não encontrado (instale ou defina GAME_JOTA_RCLONE_BIN)" 5

# rclone lê as credenciais do ambiente: nada sensível entra em argv.
export RCLONE_CONFIG_R2_TYPE="s3"
export RCLONE_CONFIG_R2_PROVIDER="Cloudflare"
export RCLONE_CONFIG_R2_ACCESS_KEY_ID="$R2_ACCESS_KEY_ID"
export RCLONE_CONFIG_R2_SECRET_ACCESS_KEY="$R2_SECRET_ACCESS_KEY"
export RCLONE_CONFIG_R2_ENDPOINT="$R2_ENDPOINT"
export RCLONE_CONFIG_R2_NO_CHECK_BUCKET="true"
export RCLONE_CONFIG_R2_ACL="private"

if [[ "$PLATFORM" == "firmware" ]]; then
  DEST_KEY="firmware/${BASENAME}"
else
  DEST_KEY="roms/${PLATFORM}/${BASENAME}"
fi
DEST="r2:${R2_BUCKET}/${DEST_KEY}"

# Flags SEMPRE antes do terminador "--": o que vem depois é posicional.
RCLONE_ARGS=(
  copyto
  --config /dev/null
  --transfers 1 --checkers 1
  --contimeout 15s --timeout 120s
  --retries 2 --low-level-retries 2
  --stats 0 --log-level ERROR
)
if [[ "$DRY_RUN" -eq 1 ]]; then
  RCLONE_ARGS+=(--dry-run)
  printf 'DRY-RUN: %s -> %s (%s bytes)\n' "$REAL" "$DEST" "$SIZE_BYTES"
else
  printf 'UPLOAD: %s -> %s (%s bytes)\n' "$REAL" "$DEST" "$SIZE_BYTES"
fi
RCLONE_ARGS+=(-- "$REAL" "$DEST")

if ! "$RCLONE_BIN" "${RCLONE_ARGS[@]}"; then
  die "falha no rclone (verifique credenciais/permissão de escrita no bucket)" 6
fi

if [[ "$DRY_RUN" -eq 1 ]]; then
  echo "DRY-RUN OK: nenhum byte enviado"
else
  echo "UPLOAD_OK: $DEST"
fi
