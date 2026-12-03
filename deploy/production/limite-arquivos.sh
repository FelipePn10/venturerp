#!/usr/bin/env bash
#
# Limite de espaço para arquivos de uma empresa (VADM0300). É contrato com a
# VentureERP: o cliente só vê o uso na tela, quem altera somos nós, por aqui.
#
#   limite-arquivos.sh <base> <empresa_id> --ver
#   limite-arquivos.sh <base> <empresa_id> <cota> <maximo_por_arquivo> --responsavel "Nome" [--motivo "texto"]
#   limite-arquivos.sh <base> <empresa_id> --padrao --responsavel "Nome"
#
#   <base>      base da empresa no Postgres (ex.: venturerp, venturerp_usimac)
#   <empresa_id> id da empresa (enterprise.id) dentro da base
#   tamanhos    número com unidade: 500M, 20G, 1T (M = MB, G = GB, T = TB)
#
# Faixas (as mesmas que o banco confere): cota de 100M a 10T; arquivo de 1M a
# 4G; o arquivo não passa da cota. --padrao apaga o limite próprio e a empresa
# volta ao padrão do sistema (5G / 500M). Vale no próximo envio, sem reiniciar.
#
# Variáveis: DB_DIR (credenciais, padrão /opt/venturerp/database),
# DATABASE_CONTAINER (padrão venturerp-postgres).
set -Eeuo pipefail

DB_DIR="${DB_DIR:-/opt/venturerp/database}"
DATABASE_CONTAINER="${DATABASE_CONTAINER:-venturerp-postgres}"

uso() { sed -n '6,9p' "$0" | sed 's/^# \{0,1\}//' >&2; exit 2; }
erro() { echo "limite-arquivos: $*" >&2; exit 1; }

bytes() { # 500M | 20G | 1T → bytes
  [[ "$1" =~ ^([0-9]+)([MGT])$ ]] || erro "tamanho inválido: '$1' (use 500M, 20G, 1T)"
  local n="${BASH_REMATCH[1]}"
  case "${BASH_REMATCH[2]}" in
    M) echo $((n * 1024 * 1024)) ;;
    G) echo $((n * 1024 * 1024 * 1024)) ;;
    T) echo $((n * 1024 * 1024 * 1024 * 1024)) ;;
  esac
}

[[ $# -ge 3 ]] || uso
base="$1"; empresa="$2"; shift 2
[[ "${base}" =~ ^[a-z_][a-z0-9_]{0,62}$ ]] || erro "nome de base inválido: '${base}'"
[[ "${empresa}" =~ ^[1-9][0-9]{0,18}$ ]] || erro "empresa inválida: '${empresa}'"

acao="definir"; cota=""; maximo=""; responsavel=""; motivo=""
case "$1" in
  --ver) acao="ver"; shift ;;
  --padrao) acao="padrao"; shift ;;
  *) [[ $# -ge 2 ]] || uso; cota="$(bytes "$1")"; maximo="$(bytes "$2")"; shift 2 ;;
esac
while [[ $# -gt 0 ]]; do
  case "$1" in
    --responsavel) responsavel="${2:-}"; shift 2 ;;
    --motivo) motivo="${2:-}"; shift 2 ;;
    *) uso ;;
  esac
done

if [[ "${acao}" != "ver" ]]; then
  [[ ${#responsavel} -ge 3 && ${#responsavel} -le 120 ]] || erro "informe --responsavel (quem da VentureERP está alterando)"
  [[ ${#motivo} -le 500 ]] || erro "--motivo passa de 500 caracteres"
fi
if [[ "${acao}" == "definir" ]]; then
  (( cota >= 104857600 && cota <= 10995116277760 )) || erro "a cota deve ficar entre 100M e 10T"
  (( maximo >= 1048576 && maximo <= 4294967296 )) || erro "o tamanho máximo por arquivo deve ficar entre 1M e 4G"
  (( maximo <= cota )) || erro "o tamanho máximo por arquivo não pode passar da cota"
fi

if [[ -r "${DB_DIR}/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  . "${DB_DIR}/.env"
  set +a
fi
: "${POSTGRES_ADMIN_USER:?POSTGRES_ADMIN_USER é obrigatório}"
: "${POSTGRES_ADMIN_PASSWORD:?POSTGRES_ADMIN_PASSWORD é obrigatório}"

# Valores vão como variáveis do psql (:'nome'), nunca colados no SQL.
psql_base() {
  docker exec -i -e PGPASSWORD="${POSTGRES_ADMIN_PASSWORD}" "${DATABASE_CONTAINER}" \
    psql -X -q -v ON_ERROR_STOP=1 -U "${POSTGRES_ADMIN_USER}" -d "${base}" \
      -v empresa="${empresa}" -v cota="${cota:-0}" -v maximo="${maximo:-0}" \
      -v responsavel="${responsavel}" -v motivo="${motivo}" "$@"
}

existe="$(psql_base -tA <<<"SELECT count(*) FROM enterprise WHERE id = :'empresa';")"
[[ "${existe}" == "1" ]] || erro "empresa ${empresa} não existe na base ${base}"

case "${acao}" in
  definir)
    psql_base <<'SQL'
INSERT INTO arquivo_parametros(enterprise_id, cota_bytes, tamanho_maximo, alterado_por, observacao)
VALUES (:'empresa', :'cota', :'maximo', :'responsavel', NULLIF(:'motivo', ''))
ON CONFLICT (enterprise_id) DO UPDATE
   SET cota_bytes = EXCLUDED.cota_bytes, tamanho_maximo = EXCLUDED.tamanho_maximo,
       alterado_por = EXCLUDED.alterado_por, observacao = EXCLUDED.observacao,
       updated_by = NULL, updated_at = now();
SQL
    ;;
  padrao)
    psql_base <<'SQL'
DELETE FROM arquivo_parametros WHERE enterprise_id = :'empresa';
SQL
    ;;
esac

psql_base -tA -F ' ' <<'SQL' | while read -r c m quem quando; do
SELECT COALESCE(p.cota_bytes, 5368709120), COALESCE(p.tamanho_maximo, 524288000),
       COALESCE(replace(p.alterado_por, ' ', '_'), CASE WHEN p.enterprise_id IS NULL THEN 'padrão' ELSE 'tela' END),
       COALESCE(to_char(p.updated_at, 'YYYY-MM-DD"T"HH24:MI'), '-')
  FROM (SELECT :'empresa'::bigint AS id) e
  LEFT JOIN arquivo_parametros p ON p.enterprise_id = e.id;
SQL
  printf 'limite_arquivos base=%s empresa=%s cota_bytes=%s tamanho_maximo=%s alterado_por=%s em=%s\n' \
    "${base}" "${empresa}" "${c}" "${m}" "${quem}" "${quando}"
done
