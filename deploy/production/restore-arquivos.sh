#!/usr/bin/env bash
#
# Restaura os arquivos de uma empresa a partir de um snapshot de
# backup-arquivos.sh.
#
#   restore-arquivos.sh <empresa> [snapshot|ultimo] [--espelhar]
#
# Padrão (sem --espelhar): REPÕE o que falta ou está corrompido e não apaga
# nada. É o certo para disco perdido/arquivo apagado: o conteúdo é endereçado
# pelo sha256 e nunca é reescrito, então trazer de volta o que o snapshot tem
# não pode estragar o que já está lá. O --checksum compara pelo conteúdo, então
# arquivo corrompido com o mesmo tamanho também é reposto.
#
# --espelhar: deixa a pasta IGUAL ao snapshot (apaga o que entrou depois). Use
# junto com a restauração do banco da mesma data — senão o banco aponta para
# arquivos que acabaram de ser apagados.
#
# Variáveis: ARQUIVOS_ROOT, BACKUP_DIR (as mesmas de backup-arquivos.sh),
# APPUSER_UID (dono no contêiner, padrão 10001).
set -Eeuo pipefail

ARQUIVOS_ROOT="${ARQUIVOS_ROOT:-/mnt/HC_Volume_105957343/venturerp-arquivos}"
BACKUP_DIR="${BACKUP_DIR:-/mnt/HC_Volume_105957343/venturerp-backups}"
APPUSER_UID="${APPUSER_UID:-10001}"

empresa="${1:-}"
snapshot="${2:-ultimo}"
modo="${3:-}"
if [[ "${snapshot}" == "--espelhar" ]]; then snapshot="ultimo"; modo="--espelhar"; fi
[[ "${empresa}" =~ ^[a-z0-9_-]+$ ]] || { echo "uso: $0 <empresa> [snapshot|ultimo] [--espelhar]" >&2; exit 2; }

origem="${BACKUP_DIR}/arquivos/${empresa}/${snapshot}"
[[ -d "${origem}/" ]] || { echo "snapshot não encontrado: ${origem}" >&2; exit 1; }
destino="${ARQUIVOS_ROOT}/${empresa}"
install -d -m 0750 "${destino}"

opcoes=(-a --checksum --exclude='/.envios/')
[[ "${modo}" == "--espelhar" ]] && opcoes+=(--delete)

echo "restore-arquivos: ${origem}/ → ${destino}/ ${modo:-(repor)}"
rsync "${opcoes[@]}" "${origem}/" "${destino}/"
# O contêiner roda como appuser: sem o dono certo a API não grava nem lê.
chown -R "${APPUSER_UID}:${APPUSER_UID}" "${destino}" 2>/dev/null || echo "aviso: não consegui ajustar o dono para ${APPUSER_UID} (rode como root)" >&2

# Conferência: todo arquivo de conteúdo tem de bater com o próprio nome.
ruins=0
while IFS= read -r -d '' f; do
  [[ "$(sha256sum "${f}" | cut -d' ' -f1)" == "$(basename "${f}")" ]] || { echo "não confere: ${f}" >&2; ruins=$((ruins + 1)); }
done < <(find "${destino}" -type f -regextype posix-extended -regex '.*/[0-9a-f]{64}$' -print0)
total="$(find "${destino}" -type f -regextype posix-extended -regex '.*/[0-9a-f]{64}$' | wc -l)"
printf 'restore_arquivos empresa=%s snapshot=%s arquivos=%s nao_conferem=%s\n' "${empresa}" "$(basename "$(readlink -f "${origem}")")" "${total}" "${ruins}"
[[ "${ruins}" -eq 0 ]]
