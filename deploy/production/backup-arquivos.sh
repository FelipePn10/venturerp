#!/usr/bin/env bash
#
# Backup dos ARQUIVOS enviados ao VentureERP (desenhos, modelos 3D, PDFs de
# instrução, fotos) — o banco guarda só o registro; o conteúdo fica em disco,
# em ARQUIVOS_DIR de cada empresa (ver docs/dev/documentos-e-anexos.md §1).
#
# Cada execução cria um SNAPSHOT completo por empresa com `rsync --link-dest`:
# o arquivo que não mudou desde o snapshot anterior vira hard link (não ocupa
# espaço de novo); só o que é novo ocupa. Como o conteúdo é endereçado pelo
# sha256 e nunca é reescrito, todo snapshot é uma cópia íntegra e
# independente — apagar um antigo não afeta os outros.
#
#   <BACKUP_DIR>/arquivos/<empresa>/20261202T030000Z/   (snapshot)
#   <BACKUP_DIR>/arquivos/<empresa>/ultimo -> 20261202T030000Z
#
# Verificação: todo arquivo NOVO no snapshot tem o sha256 conferido contra o
# próprio nome (o nome é o sha256 do conteúdo). Arquivo que não confere marca
# a empresa com falha e o snapshot não é promovido.
#
# Chamado ao fim de backup-databases.sh (mesma retenção) e pode rodar sozinho:
#   ARQUIVOS_ROOT=/mnt/HC_Volume_105957343/venturerp-arquivos ./backup-arquivos.sh
#
# Variáveis:
#   ARQUIVOS_ROOT     raiz com uma pasta por empresa
#                     (padrão: /mnt/HC_Volume_105957343/venturerp-arquivos)
#   BACKUP_DIR        destino (padrão: /mnt/HC_Volume_105957343/venturerp-backups)
#   RETENTION_DAYS    retenção dos snapshots (padrão: 30; o último fica sempre)
#   ALERTA_DISCO_PCT  avisa quando o disco passa deste uso (padrão: 85)
#   SKIP_EMPRESAS     pastas fora do backup (padrão: training development) — o
#                     mesmo contrato do backup do banco: ambiente de exercício não
#                     entra na retenção nem no restore de produção
set -Eeuo pipefail
umask 077

ARQUIVOS_ROOT="${ARQUIVOS_ROOT:-/mnt/HC_Volume_105957343/venturerp-arquivos}"
BACKUP_DIR="${BACKUP_DIR:-/mnt/HC_Volume_105957343/venturerp-backups}"
RETENTION_DAYS="${RETENTION_DAYS:-30}"
ALERTA_DISCO_PCT="${ALERTA_DISCO_PCT:-85}"
SKIP_EMPRESAS="${SKIP_EMPRESAS:-training development}"
DESTINO="${BACKUP_DIR}/arquivos"

command -v rsync >/dev/null || { printf 'backup_arquivos_erro motivo=rsync_ausente\n' >&2; exit 1; }

# Sem a raiz não há o que copiar — mas também não é falha: o envio de arquivos
# pode simplesmente não estar ligado nesta VPS.
if [[ ! -d "${ARQUIVOS_ROOT}" ]]; then
  printf 'backup_arquivos_resumo empresas=0 falhas=0 motivo=sem_raiz raiz=%s\n' "${ARQUIVOS_ROOT}"
  exit 0
fi

mkdir -p "${DESTINO}"
stamp="$(date -u +%Y%m%dT%H%M%SZ)"
# Duas execuções no mesmo segundo (rodada manual logo depois do timer) não
# podem cair no mesmo snapshot.
while compgen -G "${DESTINO}/*/${stamp}" >/dev/null; do
  sleep 1
  stamp="$(date -u +%Y%m%dT%H%M%SZ)"
done
corte="$(date -u -d "-${RETENTION_DAYS} days" +%Y%m%dT%H%M%SZ)"

alerta_disco() { # caminho
  local uso
  uso="$(df -P "$1" 2>/dev/null | awk 'NR==2 { gsub("%", "", $5); print $5 }')"
  if [[ -n "${uso}" ]] && (( uso >= ALERTA_DISCO_PCT )); then
    printf 'backup_alerta disco=%s uso_pct=%s limite_pct=%s\n' "$1" "${uso}" "${ALERTA_DISCO_PCT}" >&2
  fi
}

empresas=0
falhas=0
for origem in "${ARQUIVOS_ROOT}"/*/; do
  [[ -d "${origem}" ]] || continue
  empresa="$(basename "${origem}")"
  [[ " ${SKIP_EMPRESAS} " == *" ${empresa} "* ]] && continue
  empresas=$((empresas + 1))
  base="${DESTINO}/${empresa}"
  mkdir -p "${base}"
  parcial="${base}/.${stamp}.partial"
  final="${base}/${stamp}"

  link=()
  if [[ -L "${base}/ultimo" && -d "${base}/ultimo/" ]]; then
    link=(--link-dest="$(readlink -f "${base}/ultimo")")
  fi

  # .envios: upload em andamento (parte de arquivo), não é conteúdo.
  if ! rsync -a --delete --exclude='/.envios/' "${link[@]}" "${origem}" "${parcial}/" 2>/dev/null; then
    rm -rf "${parcial}"
    printf 'backup_arquivos_erro empresa=%s etapa=rsync\n' "${empresa}" >&2
    falhas=$((falhas + 1))
    continue
  fi

  # Novos = os que não viraram hard link do snapshot anterior (1 link só).
  novos=0
  bytes_novos=0
  corrompidos=0
  while IFS= read -r -d '' f; do
    nome="$(basename "${f}")"
    # Só os arquivos de conteúdo (nome = sha256) têm como ser conferidos.
    [[ "${nome}" =~ ^[0-9a-f]{64}$ ]] || continue
    novos=$((novos + 1))
    bytes_novos=$((bytes_novos + $(stat -c %s "${f}")))
    if [[ "$(sha256sum "${f}" | cut -d' ' -f1)" != "${nome}" ]]; then
      corrompidos=$((corrompidos + 1))
      printf 'backup_arquivos_erro empresa=%s etapa=verificacao arquivo=%s\n' "${empresa}" "${f#"${parcial}/"}" >&2
    fi
  done < <(find "${parcial}" -type f -links 1 -print0)

  if (( corrompidos > 0 )); then
    # O snapshot anterior continua sendo o "ultimo": um arquivo corrompido na
    # origem não pode substituir a cópia boa.
    rm -rf "${parcial}"
    falhas=$((falhas + 1))
    continue
  fi

  mv "${parcial}" "${final}"
  ln -sfn "${stamp}" "${base}/ultimo"
  total="$(find "${final}" -type f -regextype posix-extended -regex '.*/[0-9a-f]{64}$' | wc -l)"
  printf 'backup_arquivos_ok empresa=%s snapshot=%s arquivos=%s novos=%s bytes_novos=%s\n' \
    "${empresa}" "${final}" "${total}" "${novos}" "${bytes_novos}"

  # Retenção pelo NOME (o rsync -a preserva o mtime da origem, então a data da
  # pasta não diz quando o snapshot foi feito). O mais recente nunca sai.
  while IFS= read -r antigo; do
    [[ "${antigo}" < "${corte}" && "${antigo}" != "${stamp}" ]] && rm -rf "${base:?}/${antigo}"
  done < <(find "${base}" -mindepth 1 -maxdepth 1 -type d -name '20*Z' -printf '%f\n' | sort)

  # Partials de execução interrompida não acumulam.
  find "${base}" -mindepth 1 -maxdepth 1 -type d -name '.*.partial' -mmin +720 -exec rm -rf {} + 2>/dev/null || true
done

alerta_disco "${ARQUIVOS_ROOT}"
alerta_disco "${BACKUP_DIR}"

printf 'backup_arquivos_resumo empresas=%d falhas=%d\n' "${empresas}" "${falhas}"
[[ "${falhas}" -eq 0 ]]
