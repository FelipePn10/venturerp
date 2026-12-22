#!/usr/bin/env bash
# Ensaio da reforma tributária em HOMOLOGAÇÃO, a partir de 02/01/2027.
#
# A SEFAZ recusa nota com data futura (rejeição 703), então o ensaio roda no
# dia. São DOIS ensaios: de 02/01 a 28/02/2027 a nota tem de sair como em 2026
# (PIS/COFINS e IPI cobrados, IBS/CBS só destacado — STF, ADIs 8.053/8.071);
# a partir de 01/03/2027 (rode em 01/03 ou no primeiro dia útil), no regime
# novo. O script decide pela data de emissão da nota. Prepare na tela, em
# rascunho, uma nota de cada caso e passe os ids:
#
#   BASE_URL=https://erp.cliente/api EMAIL=fiscal@cliente EMPRESA=1 \
#   NOTAS="123:venda,124:beneficiamento,125:devolucao2026" NFSE="77" \
#   scripts/ensaio-reforma-2027.sh
#
# Para cada NF-e o script confere a prévia (até 28/02: com PIS/COFINS e o grupo
# IBS/CBS; de 01/03: sem PIS/COFINS, com o grupo IBS/CBS, IPI só na Zona
# Franca), transmite, espera a autorização e confere o
# XML autorizado (cStat 100 e o total vNFTot). A NFS-e é só transmitida e
# conferida pelo status. SENHA pode vir do ambiente; sem ela, é perguntada.
# Nunca rode contra uma empresa em PRODUÇÃO na Focus: o script transmite.
set -euo pipefail

: "${BASE_URL:?informe BASE_URL (ex.: http://localhost:5070/api)}"
: "${EMAIL:?informe EMAIL}"
EMPRESA="${EMPRESA:-1}"
NOTAS="${NOTAS:-}"
NFSE="${NFSE:-}"
ESPERA="${ESPERA:-60}"   # segundos esperando a autorização de cada nota
command -v jq >/dev/null || { echo "precisa do jq" >&2; exit 2; }
command -v python3 >/dev/null || { echo "precisa do python3" >&2; exit 2; }
[[ -n "$NOTAS$NFSE" ]] || { echo "informe NOTAS e/ou NFSE (ids dos rascunhos)" >&2; exit 2; }

if [[ "$(date +%Y)" -lt 2027 && "${FORCAR:-}" != "1" ]]; then
  echo "Ainda é $(date +%Y): a SEFAZ recusa nota de 2027 com data futura. Rode a partir de 02/01/2027 (ou FORCAR=1 só para conferir as prévias)." >&2
  exit 2
fi
if [[ -z "${SENHA:-}" ]]; then read -r -s -p "Senha de $EMAIL: " SENHA; echo; fi

TOKEN=$(jq -n --arg e "$EMAIL" --arg s "$SENHA" --argjson emp "$EMPRESA" '{email:$e,password:$s,enterprise_code:$emp}' \
  | curl -fsS -X POST "$BASE_URL/users/login" -H 'Content-Type: application/json' -d @- | jq -r '.token // empty')
[[ -n "$TOKEN" ]] || { echo "login recusado" >&2; exit 1; }
api() { curl -fsS -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' "$@"; }

FALHAS=0
falha() { echo "  FALHA: $*"; FALHAS=$((FALHAS + 1)); }

# Confere um XML de NF-e (stdin). $1 = caso; $2 = previa|autorizada.
# O programa vai em variável: num heredoc ele tomaria o stdin, onde vem o XML.
read -r -d '' CONFERE_PY <<'PY' || true
import sys, xml.etree.ElementTree as ET
from decimal import Decimal
caso, fase = sys.argv[1], sys.argv[2]
raiz = ET.fromstring(sys.stdin.read())
for el in raiz.iter():
    el.tag = el.tag.split('}')[-1]
def num(el, tag):
    v = el.findtext('.//' + tag)
    return Decimal(v) if v else Decimal(0)
erros, avisos = [], []
fin = raiz.findtext('.//finNFe') or ''
# Regime pela data de emissão: a cobrança do IBS/CBS começa em 01/03/2027.
novo = (raiz.findtext('.//ide/dhEmi') or '')[:10] >= '2027-03-01'
crt = raiz.findtext('.//emit/CRT') or ''
dets = raiz.findall('.//det')
if not dets:
    erros.append('nota sem itens')
for det in dets:
    n = det.get('nItem')
    pis, cof = num(det, 'PIS/*/vPIS'), num(det, 'COFINS/*/vCOFINS')
    if novo and caso != 'devolucao2026' and (pis > 0 or cof > 0):
        erros.append(f'item {n}: PIS/COFINS em nota a partir de 01/03/2027 (vPIS {pis}, vCOFINS {cof})')
    if not novo and caso != 'devolucao2026' and (det.find('.//PIS') is None or det.find('.//COFINS') is None):
        erros.append(f'item {n}: sem PIS/COFINS em nota até 28/02/2027 (o regime de 2026 continua — STF)')
    if caso == 'devolucao2026' and (det.find('.//PIS') is None or det.find('.//COFINS') is None):
        erros.append(f'item {n}: devolução de nota de 2026 sem o PIS/COFINS da nota original')
    if det.find('.//IBSCBS') is None:
        (avisos if crt in ('1', '4') else erros).append(f'item {n}: sem o grupo IBS/CBS' + (' (Simples: obrigatório a partir de 01/03/2027)' if crt in ('1', '4') else ''))
    if novo and num(det, 'IPI/IPITrib/vIPI') > 0:
        avisos.append(f'item {n}: IPI {num(det, "IPI/IPITrib/vIPI")} — a partir de 01/03/2027 só vale para NCM da Zona Franca')
if caso == 'devolucao2026' and fin != '4':
    erros.append(f'devolução com finNFe {fin or "vazio"} (esperado 4)')
if fase == 'autorizada':
    cstat = raiz.findtext('.//protNFe/infProt/cStat') or ''
    if cstat != '100':
        erros.append(f'cStat {cstat or "ausente"} (esperado 100)')
    vtot = raiz.findtext('.//total/vNFTot')
    if vtot is None and novo:
        avisos.append('sem vNFTot no total (obrigatório em produção a partir de 26/04/2027, NT 2025.002)')
for a in avisos: print('  aviso: ' + a)
for e in erros: print('  FALHA: ' + e)
sys.exit(1 if erros else 0)
PY
conferir_xml() { python3 -I -c "$CONFERE_PY" "$1" "$2"; }

IFS=',' read -r -a LISTA <<<"$NOTAS"
for par in "${LISTA[@]}"; do
  [[ -n "$par" ]] || continue
  id="${par%%:*}"; caso="${par#*:}"
  echo "==> NF-e $id ($caso)"
  if ! api "$BASE_URL/fiscal/exits/$id/previa/xml" | jq -r '.xml' | conferir_xml "$caso" previa; then
    falha "prévia da nota $id reprovada — não transmiti"; continue
  fi
  [[ "${FORCAR:-}" == "1" && "$(date +%Y)" -lt 2027 ]] && { echo "  prévia ok (sem transmitir: ainda não é 2027)"; continue; }
  api -X POST "$BASE_URL/fiscal/exits/$id/authorize" >/dev/null || { falha "transmissão da nota $id recusada pela API"; continue; }
  # A consulta devolve o status da Focus: autorizado, processando_autorizacao, erro_autorizacao…
  status=""; st='{}'
  for _ in $(seq 1 $((ESPERA / 5))); do
    sleep 5
    st=$(api "$BASE_URL/fiscal/exits/$id/status") || { st='{}'; continue; }  # falha passageira: tenta de novo
    status=$(jq -r '.status // ""' <<<"$st")
    case "$status" in autorizado|autorizada|rejeitado|rejeitada|erro_autorizacao|denegado|denegada|nao_encontrado) break ;; esac
  done
  if [[ "$status" != autorizado && "$status" != autorizada ]]; then
    falha "nota $id terminou em ${status:-sem resposta}: $(jq -r '.motivo // ""' <<<"$st")"; continue
  fi
  api "$BASE_URL/fiscal/exits/$id/xml" | jq -r '.xml' | conferir_xml "$caso" autorizada || falha "XML autorizado da nota $id"
  echo "  autorizada: $(jq -r '.chave_nfe' <<<"$st")"
done

IFS=',' read -r -a LISTA_NFSE <<<"$NFSE"
for id in "${LISTA_NFSE[@]}"; do
  [[ -n "$id" ]] || continue
  echo "==> NFS-e $id"
  [[ "${FORCAR:-}" == "1" && "$(date +%Y)" -lt 2027 ]] && { echo "  (sem transmitir: ainda não é 2027)"; continue; }
  api -X POST "$BASE_URL/fiscal/nfse/$id/authorize" >/dev/null || { falha "transmissão da NFS-e $id recusada"; continue; }
  sleep "${ESPERA_NFSE:-15}"
  echo "  status: $(api "$BASE_URL/fiscal/nfse/$id" | jq -r '.status // .Status // "?"')"
done

if [[ $FALHAS -gt 0 ]]; then echo "ENSAIO REPROVADO: $FALHAS falha(s)"; exit 1; fi
echo "ENSAIO APROVADO"
