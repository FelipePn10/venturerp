#!/usr/bin/env bash
# ============================================================================
# Aceite do contrato programado (VCON0200), dos índices de reajuste e da
# conferência na doca (VAVR0200), pela API, contra uma base com calendário
# industrial e índices de verdade (o demo).
#
#   índices do Banco Central na lista + lançamento à mão que vence o oficial
#   contrato de material vencido, renova sozinho, repõe a quantidade, reajusta
#     pelo IPCA acumulado (conferido aqui contra os valores do banco) e gera os
#     pedidos aprovados no 5º dia útil de novembro e de dezembro (calendário)
#   rodar de novo não duplica nada
#   contrato de serviço todo dia 20: 20/11 é feriado, 21–22 fim de semana →
#     título em 23/11 com vencimento em 03/12; dezembro (20/12, domingo → 21/12)
#     ainda não chegou
#   "não renovar": vence e para de liberar
#   conferência: falta + avaria → entra só o bom; depois excesso → completa o
#     pedido sem passar do saldo; item errado → nada entra; tudo no IQF
#   entradas inválidas recusadas com mensagem
#
# Os cadastros (contratos, pedidos, títulos) ficam na base com número SIM-*,
# para olhar nas telas depois. Pode rodar de novo (números novos a cada rodada),
# mas a data de hoje importa: as expectativas de datas valem para hoje entre
# 07/12/2026 e 07/01/2027 (o roteiro confere e para se não for).
#
# Variáveis:
#   BASE_URL        (padrão http://localhost:5072 — o demo)
#   PGURL           (obrigatória — o banco da API)
#   ADMIN_EMAIL / ADMIN_PASSWORD  (obrigatórias — usuário ADMIN da empresa 1)
#   FORNECEDOR, ITEM_MATERIAL, ITEM_SERVICO, ALMOXARIFADO (padrões do demo: 1, 10002, 20009, 1)
#
# Uso: PGURL=postgres://... ADMIN_EMAIL=... ADMIN_PASSWORD=... bash scripts/test-fornecedor-contrato-programado.sh
# ============================================================================
set -euo pipefail
: "${PGURL:?Informe PGURL (o banco da API)}"
: "${ADMIN_EMAIL:?Informe ADMIN_EMAIL}"
: "${ADMIN_PASSWORD:?Informe ADMIN_PASSWORD}"
export BASE_URL="${BASE_URL:-http://localhost:5072}" FORNECEDOR="${FORNECEDOR:-1}" ITEM_MATERIAL="${ITEM_MATERIAL:-10002}" \
  ITEM_SERVICO="${ITEM_SERVICO:-20009}" ALMOXARIFADO="${ALMOXARIFADO:-1}"
command -v python3 >/dev/null || { echo "dependência ausente: python3" >&2; exit 1; }
command -v psql >/dev/null || { echo "dependência ausente: psql" >&2; exit 1; }

exec python3 - <<'PY'
import json, os, subprocess, sys, time, uuid, urllib.request, urllib.error
from decimal import Decimal as D, ROUND_HALF_UP

BASE = os.environ["BASE_URL"].rstrip("/")
PGURL = os.environ["PGURL"]
FORN = int(os.environ["FORNECEDOR"])
MAT = int(os.environ["ITEM_MATERIAL"])
SERV = int(os.environ["ITEM_SERVICO"])
ALMOX = int(os.environ["ALMOXARIFADO"])
TOKEN = None
ok_n = fail_n = 0
RODADA = time.strftime("%m%d%H%M%S")


def call(method, path, body=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    req.add_header("X-ERP-Client-Version", "99.0.0")
    req.add_header("Idempotency-Key", str(uuid.uuid4()))
    if TOKEN:
        req.add_header("Authorization", "Bearer " + TOKEN)
    try:
        with urllib.request.urlopen(req, timeout=120) as r:
            raw, status = r.read(), r.status
    except urllib.error.HTTPError as e:
        raw, status = e.read(), e.code
    try:
        return status, json.loads(raw) if raw else None
    except ValueError:
        return status, raw.decode(errors="replace")


def sql(q):
    out = subprocess.run(["psql", PGURL, "-v", "ON_ERROR_STOP=1", "-qtAX", "-c", q], capture_output=True, text=True)
    if out.returncode != 0:
        print(out.stderr)
        raise SystemExit(f"SQL falhou: {q[:200]}")
    return out.stdout.strip()


def secao(t):
    print(f"\n\033[1;36m── {t}\033[0m")


def check(cond, label, detalhe=""):
    global ok_n, fail_n
    if cond:
        ok_n += 1
        print(f"\033[0;32m  ✓ {label}\033[0m")
    else:
        fail_n += 1
        print(f"\033[0;31m  ✗ {label}\033[0m {str(detalhe)[:500]}")
    return cond


def exige(cond, label, detalhe=""):
    if not check(cond, label, detalhe):
        resumo()


def resumo():
    print(f"\nTotal: {ok_n + fail_n}   \033[0;32mPASS: {ok_n}\033[0m   \033[0;31mFAIL: {fail_n}\033[0m")
    sys.exit(1 if fail_n else 0)


def d(v):
    return D(str(v if v is not None else 0))


# ── 0. Login e data ─────────────────────────────────────────────────────────
secao("0. Login e data de hoje")
st, r = call("POST", "/users/login", {"email": os.environ["ADMIN_EMAIL"], "password": os.environ["ADMIN_PASSWORD"]})
exige(st == 200 and isinstance(r, dict) and r.get("token"), "login do administrador", st)
TOKEN = r["token"]
hoje = sql("SELECT contrato_hoje(1)")
exige("2026-12-07" <= hoje <= "2027-01-07", f"hoje na empresa = {hoje} (as datas esperadas valem de 07/12/2026 a 07/01/2027)")
DEZ_SERVICO_JA = hoje >= "2026-12-21"  # 20/12 é domingo: o serviço de dezembro libera em 21/12

# ── 1. Índices ──────────────────────────────────────────────────────────────
secao("1. Índices de reajuste")
call("DELETE", "/api/procurement/economic-indices/IPCA/values/2026-11")  # sobra de rodada interrompida
st, idx = call("GET", "/api/procurement/economic-indices")
exige(st == 200 and isinstance(idx, list), "lista dos índices", (st, idx))
codigos = [i["code"] for i in idx]
check(set(codigos) >= {"IPCA", "IGPM", "INPC", "IGPDI", "INCC", "IPCFIPE", "IPCA15", "SELIC", "CDI"}, "os 9 índices disponíveis", codigos)
ipca = next(i for i in idx if i["code"] == "IPCA")
check(len(ipca["values"]) >= 12 and all(v["source"] == "BCB" for v in ipca["values"]), "IPCA com 12+ meses oficiais do Banco Central", len(ipca["values"]))
oficial_nov = d(sql("SELECT percent FROM economic_index_values WHERE index_code='IPCA' AND enterprise_id IS NULL AND competence='2026-11-01'") or 0)
st, _ = call("PUT", "/api/procurement/economic-indices/IPCA/values", {"competence": "2026-11", "percent": "0.50"})
check(st == 204, "lançar IPCA de 11/2026 = 0,50% à mão", st)
st, idx = call("GET", "/api/procurement/economic-indices")
nov = next(v for v in next(i for i in idx if i["code"] == "IPCA")["values"] if v["competence"] == "2026-11")
check(nov["source"] == "MANUAL" and d(nov["percent"]) == D("0.5") and d(nov.get("official")) == oficial_nov,
      "o lançado à mão vale no lugar do oficial e o oficial continua à vista", nov)
st, r = call("PUT", "/api/procurement/economic-indices/XPTO/values", {"competence": "2026-11", "percent": "1"})
check(st in (400, 422), "índice inexistente é recusado", (st, r))
st, r = call("PUT", "/api/procurement/economic-indices/IPCA/values", {"competence": "11/2026", "percent": "1"})
check(st in (400, 422), "mês em formato errado é recusado", (st, r))

# IPCA acumulado de 12/2025 a 11/2026, com o 0,50 de novembro (o que vale na empresa).
mensais = sql("""SELECT string_agg(p::text, ' ' ORDER BY c) FROM (
  SELECT DISTINCT ON (competence) competence c, percent p FROM economic_index_values
   WHERE index_code='IPCA' AND (enterprise_id=1 OR enterprise_id IS NULL) AND competence BETWEEN '2025-12-01' AND '2026-11-01'
   ORDER BY competence, enterprise_id NULLS LAST) x""").split()
exige(len(mensais) == 12, "12 meses de IPCA para o reajuste", mensais)
fator = D(1)
for m in mensais:
    fator *= 1 + D(m) / 100
acumulado = ((fator - 1) * 100).quantize(D("0.0001"), ROUND_HALF_UP)
preco_novo = (D(10) * (1 + acumulado / 100)).quantize(D("0.0001"), ROUND_HALF_UP)
print(f"     IPCA acumulado esperado: {acumulado}% → preço 10 vira {preco_novo}")


def contrato(numero, de, item, qtd, preco):
    st, r = call("POST", "/api/procurement/supplier-contracts", {"supplier_code": FORN, "contract_number": numero, "status": "ACTIVE",
                 "currency": "BRL", "valid_from": de, "description": "Simulação do contrato programado",
                 "items": [{"item_code": item, "mask": "", "contracted_qty": str(qtd), "unit_price": str(preco), "min_order_qty": "0"}]})
    exige(st in (200, 201) and r.get("id"), f"contrato {numero} criado", (st, r))
    st, c = call("GET", f"/api/procurement/supplier-contracts/{r['id']}")
    return r["id"], c["items"][0]["id"]


def termos(cid, corpo, rotulo):
    st, r = call("PUT", f"/api/procurement/supplier-contracts/{cid}/terms", corpo)
    exige(st == 200, rotulo, (st, r))
    return r


# ── 2. Contrato de material: renova, reajusta e libera ──────────────────────
secao("2. Material: vencido em 30/11, renova sozinho, reajusta pelo IPCA e libera no 5º dia útil")
mat, mat_item = contrato(f"SIM-MAT-{RODADA}", "2025-12-01", MAT, 1200, 10)
t = termos(mat, {"contract_kind": "MATERIAL", "term_months": 12, "auto_renew": True, "adjustment_index": "IPCA",
                 "adjustment_every_months": 12, "adjustment_allows_reduction": False, "next_adjustment_date": "2026-12-01",
                 "release_every_months": 1, "release_rule": "DIA_UTIL", "release_day": 5, "first_release_competence": "2026-11",
                 "payment_days": 0, "warehouse_id": ALMOX, "items": [{"contract_item_id": mat_item, "release_qty": "100"}]},
           "programação salva (12 meses, renova, IPCA, 5º dia útil, 100 por mês)")
check(sql(f"SELECT valid_to FROM supplier_contracts WHERE id={mat}") == "2026-11-30", "sem fim informado, a vigência vai até 30/11/2026 (início + prazo)")
check(t.get("next_release_date") == "2026-11-09", "5º dia útil de novembro = 09/11 (02/11 Finados e fins de semana não contam)", t.get("next_release_date"))
st, p = call("POST", f"/api/procurement/supplier-contracts/{mat}/process", {})
exige(st == 200, "processar agora", (st, p))
check(p["renewals"] == 1 and p["adjustments"] == 1 and p["purchase_orders"] == 2 and not p["failures"],
      "1 renovação, 1 reajuste e 2 pedidos (novembro e dezembro), sem falha", p)
check(sql(f"SELECT valid_to FROM supplier_contracts WHERE id={mat}") == "2027-11-30", "vigência renovada até 30/11/2027")
check(d(sql(f"SELECT contracted_qty FROM supplier_contract_items WHERE id={mat_item}")) == D(2400), "a renovação repôs a quantidade do período (1200 → 2400)")
check(d(sql(f"SELECT unit_price FROM supplier_contract_items WHERE id={mat_item}")) == preco_novo, f"preço reajustado para {preco_novo}",
      sql(f"SELECT unit_price FROM supplier_contract_items WHERE id={mat_item}"))
pedidos = sql(f"""SELECT string_agg(po.code||'|'||po.status||'|'||i.promised_date||'|'||i.unit_price||'|'||i.requested_qty||'|'||i.code, ';' ORDER BY i.promised_date)
  FROM purchase_order_items i JOIN purchase_orders po ON po.code=i.purchase_order_code WHERE i.contract_code={mat}""").split(";")
check(len(pedidos) == 2, "dois pedidos ligados ao contrato", pedidos)
(nov_po, nov_st, nov_dt, nov_pr, nov_q, nov_linha), (dez_po, dez_st, dez_dt, dez_pr, dez_q, dez_linha) = [x.split("|") for x in pedidos]
check(nov_dt == "2026-11-09" and dez_dt == "2026-12-07", "datas prometidas 09/11 e 07/12 (5º dia útil do calendário)", (nov_dt, dez_dt))
check(nov_st in ("APPROVED", "REQUESTED") and nov_st == dez_st,
      "pedidos aprovados — ou aguardando autorização quando a alçada ou a classe do fornecedor no IQF exigem", (nov_st, dez_st))
check(d(nov_q) == 100 and d(dez_pr) == preco_novo, "100 por pedido, com o preço do contrato reajustado", (nov_q, dez_pr))
st, t = call("GET", f"/api/procurement/supplier-contracts/{mat}/terms")
eventos = {e["event"]: e for e in t["events"]}
rj = eventos.get("REAJUSTE", {})
check(rj.get("index_code") == "IPCA" and rj.get("window_from") == "2025-12-01" and rj.get("window_to") == "2026-11-01" and d(rj.get("percent")) == acumulado,
      f"histórico: reajuste IPCA {acumulado}% sobre 12/2025–11/2026", rj)
check(eventos.get("RENOVACAO", {}).get("new_valid_to") == "2027-11-30", "histórico: renovação até 30/11/2027", eventos.get("RENOVACAO"))
check(t.get("next_release_date") == "2027-01-08" and t.get("next_adjustment_date", "").startswith("2027-12-01"),
      "próxima liberação 08/01/2027 (dias 1º, 2–3 sem expediente) e próximo reajuste 01/12/2027", (t.get("next_release_date"), t.get("next_adjustment_date")))
check(len(t["releases"]) == 2 and all(x["status"] == "GERADA" and x["purchase_order_code"] and x.get("purchase_order_status") == nov_st for x in t["releases"]),
      "duas liberações gravadas com o pedido e a situação de hoje dele", t["releases"])
check(d(sql(f"SELECT round(sum(i.requested_qty),0) FROM purchase_order_items i JOIN purchase_orders po ON po.code=i.purchase_order_code WHERE i.contract_code={mat} AND po.status<>'CANCELLED'")) == 200,
      "o saldo do contrato desconta os 200 em pedidos")

secao("3. Rodar de novo não duplica")
st, p = call("POST", f"/api/procurement/supplier-contracts/{mat}/process", {})
check(st == 200 and p["purchase_orders"] == 0 and p["renewals"] == 0 and p["adjustments"] == 0, "segundo processamento não faz nada", p)
check(sql(f"SELECT count(*) FROM purchase_order_items WHERE contract_code={mat}") == "2", "continua com 2 pedidos")

# ── 4. Serviço ──────────────────────────────────────────────────────────────
secao("4. Serviço todo dia 20: feriado e fim de semana passam para o próximo dia útil")
srv, srv_item = contrato(f"SIM-SRV-{RODADA}", "2026-11-01", SERV, 12, 2500)
t = termos(srv, {"contract_kind": "SERVICO", "term_months": 12, "auto_renew": True, "adjustment_index": "",
                 "adjustment_every_months": 12, "adjustment_allows_reduction": False, "release_every_months": 1,
                 "release_rule": "DIA_DO_MES", "release_day": 20, "first_release_competence": "2026-11", "payment_days": 10,
                 "items": [{"contract_item_id": srv_item, "release_qty": "1"}]}, "programação do serviço salva")
st, p = call("POST", f"/api/procurement/supplier-contracts/{srv}/process", {})
esperados = 2 if DEZ_SERVICO_JA else 1
check(st == 200 and p["payables"] == esperados and not p["failures"], f"{esperados} título(s) lançado(s) (novembro{' e dezembro' if DEZ_SERVICO_JA else ''})", p)
titulo = sql(f"SELECT valor_bruto||'|'||data_emissao||'|'||data_vencimento||'|'||tipo_documento||'|'||fornecedor_id FROM contas_pagar WHERE enterprise_id=1 AND numero_documento='SIM-SRV-{RODADA}-202611'")
check(titulo.startswith("2500") and "|2026-11-23|2026-12-03|CONTRATO|" + str(FORN) in titulo,
      "título de 2.500,00 emitido em 23/11 (20/11 feriado, 21–22 fim de semana), vence 03/12", titulo)
st, t = call("GET", f"/api/procurement/supplier-contracts/{srv}/terms")
if DEZ_SERVICO_JA:
    tdez = sql(f"SELECT data_emissao||'|'||data_vencimento FROM contas_pagar WHERE enterprise_id=1 AND numero_documento='SIM-SRV-{RODADA}-202612'")
    check(tdez == "2026-12-21|2026-12-31", "dezembro: 20/12 é domingo → emitido em 21/12, vence 31/12", tdez)
    check(t.get("next_release_date") == "2027-01-21", "janeiro: 20/01 sem expediente → 21/01", t.get("next_release_date"))
else:
    check(t.get("next_release_date") == "2026-12-21", "dezembro: 20/12 é domingo → 21/12, ainda não chegou", t.get("next_release_date"))

# ── 5. Não renovar ──────────────────────────────────────────────────────────
secao("5. Avisado que não renova: vence e para de liberar")
nr, nr_item = contrato(f"SIM-NR-{RODADA}", "2025-12-01", MAT, 600, 10)
termos(nr, {"contract_kind": "MATERIAL", "term_months": 12, "auto_renew": True, "adjustment_index": "", "adjustment_every_months": 12,
            "adjustment_allows_reduction": False, "release_every_months": 1, "release_rule": "DIA_UTIL", "release_day": 1,
            "first_release_competence": "2026-12", "payment_days": 0, "warehouse_id": ALMOX,
            "items": [{"contract_item_id": nr_item, "release_qty": "10"}]}, "programação salva")
st, t = call("POST", f"/api/procurement/supplier-contracts/{nr}/not-renew", {"not_renew": True})
check(st == 200 and t["not_renew"], "aviso de não renovar registrado", (st, t))
st, p = call("POST", f"/api/procurement/supplier-contracts/{nr}/process", {})
check(st == 200 and p["renewals"] == 0 and p["purchase_orders"] == 0, "não renovou nem gerou pedido", p)
st, t = call("GET", f"/api/procurement/supplier-contracts/{nr}/terms")
check({"NAO_RENOVAR", "VENCIDO"} <= {e["event"] for e in t["events"]}, "histórico: aviso e vencimento", [e["event"] for e in t["events"]])

# ── 6. Entradas inválidas ───────────────────────────────────────────────────
secao("6. Entradas inválidas são recusadas com mensagem")
for rotulo, corpo in [
    ("dia útil 30 não existe", {"release_day": 30, "release_rule": "DIA_UTIL"}),
    ("dia do mês 40 não existe", {"release_day": 40, "release_rule": "DIA_DO_MES"}),
    ("frequência de 5 meses não existe", {"release_every_months": 5}),
    ("índice inexistente", {"adjustment_index": "XPTO"}),
    ("renovar sozinho sem prazo", {"term_months": None, "auto_renew": True}),
    ("percentual fixo sem percentual", {"adjustment_index": "FIXO"}),
]:
    base = {"contract_kind": "MATERIAL", "term_months": 12, "auto_renew": False, "adjustment_index": "", "adjustment_every_months": 12,
            "adjustment_allows_reduction": False, "release_every_months": 1, "release_rule": "DIA_UTIL", "release_day": 5,
            "payment_days": 0, "warehouse_id": ALMOX, "items": [{"contract_item_id": nr_item, "release_qty": "10"}]}
    base.update(corpo)
    st, r = call("PUT", f"/api/procurement/supplier-contracts/{nr}/terms", base)
    check(st in (400, 422) and isinstance(r, dict) and r.get("error"), f"{rotulo} → recusado", (st, r))
# Percentual fixo combinado (a opção da tela) grava: antes a chave para os
# índices do Banco Central recusava o FIXO.
fixo = {"contract_kind": "MATERIAL", "term_months": 12, "auto_renew": False, "adjustment_index": "FIXO", "adjustment_fixed_pct": "3.5",
        "adjustment_every_months": 12, "adjustment_allows_reduction": False, "release_every_months": 0, "payment_days": 0}
st, r = call("PUT", f"/api/procurement/supplier-contracts/{nr}/terms", fixo)
check(st == 200 and r.get("adjustment_index") == "FIXO" and d(r.get("adjustment_fixed_pct") or 0) == d("3.5"), "percentual fixo combinado → gravado", (st, r))
st, r = call("PUT", f"/api/procurement/supplier-contracts/{nr}/terms", {"contract_kind": "MATERIAL", "release_every_months": 1, "release_rule": "DIA_UTIL",
             "release_day": 5, "adjustment_every_months": 12, "items": [{"contract_item_id": mat_item, "release_qty": "1"}]})
check(st in (400, 422), "item de outro contrato → recusado", (st, r))
st, r = call("GET", "/api/procurement/supplier-contracts/999999999/terms")
check(st == 404, "contrato inexistente → não encontrado", st)

# ── 7. Conferência na doca ──────────────────────────────────────────────────
secao("7. Conferência na doca (pedido de dezembro)")
if nov_st == "REQUESTED":
    for po in (nov_po, dez_po):
        st, r = call("POST", f"/api/purchase-order/{po}/authorize")
        check(st == 200 and sql(f"SELECT status FROM purchase_orders WHERE code={po}") == "APPROVED", f"gestor autoriza o pedido {po}", (st, r))
    st, t = call("GET", f"/api/procurement/supplier-contracts/{mat}/terms")
    check(all(x.get("purchase_order_status") == "APPROVED" for x in t["releases"]), "a lista de liberações passa a mostrar aprovado", t["releases"])
mov_antes = d(sql(f"SELECT coalesce(sum(quantity),0) FROM stock_movements WHERE enterprise_id=1 AND item_code={MAT} AND movement_type='IN'"))
st, r = call("POST", f"/api/purchase-order/{dez_po}/conference", {"lines": [{"purchase_order_item_code": int(dez_linha), "expected_qty": "100",
             "arrived_qty": "90", "damaged_qty": "5", "warehouse_id": ALMOX, "lot": f"SIM-{RODADA}", "checklist_confirmed": True}]})
check(st == 200, "conferência gravada", (st, r))
tipos = sorted(x["divergence_type"] for x in (r or {}).get("divergences", []))
check(tipos == ["DAMAGE", "SHORTAGE"], "divergências registradas: falta e avaria", r)
check(d(sql(f"SELECT received_qty FROM purchase_order_items WHERE code={dez_linha}")) == 85, "entrou só o bom: 85 (90 − 5 avariadas)")
check(sql(f"SELECT status FROM purchase_orders WHERE code={dez_po}") == "PARTIAL", "pedido parcialmente recebido")
check(d(sql(f"SELECT coalesce(sum(quantity),0) FROM stock_movements WHERE enterprise_id=1 AND item_code={MAT} AND movement_type='IN'")) - mov_antes == 85,
      "estoque recebeu 85")
st, r = call("POST", f"/api/purchase-order/{dez_po}/conference", {"lines": [{"purchase_order_item_code": int(dez_linha), "expected_qty": "15",
             "arrived_qty": "20", "damaged_qty": "0", "warehouse_id": ALMOX, "checklist_confirmed": True}]})
check(st == 200 and [x["divergence_type"] for x in r.get("divergences", [])] == ["EXCESS"], "segunda entrega: 20 para um saldo de 15 → excesso", (st, r))
check(d(sql(f"SELECT received_qty FROM purchase_order_items WHERE code={dez_linha}")) == 100 and sql(f"SELECT status FROM purchase_orders WHERE code={dez_po}") == "RECEIVED",
      "entra só até o saldo: pedido completo (100) e recebido")
st, r = call("POST", f"/api/purchase-order/{nov_po}/conference", {"lines": [{"purchase_order_item_code": int(nov_linha), "expected_qty": "100",
             "arrived_qty": "100", "damaged_qty": "0", "wrong_item": True, "warehouse_id": ALMOX}]})
check(st == 200 and [x["divergence_type"] for x in r.get("divergences", [])] == ["WRONG_ITEM"], "pedido de novembro: veio outro material → item errado", (st, r))
check(d(sql(f"SELECT received_qty FROM purchase_order_items WHERE code={nov_linha}")) == 0 and sql(f"SELECT status FROM purchase_orders WHERE code={nov_po}") == "APPROVED",
      "nada entrou; o pedido continua aberto")
for rotulo, linha in [("avariado maior que o que chegou", {"arrived_qty": "5", "damaged_qty": "6"}),
                      ("quantidade negativa", {"arrived_qty": "-1", "damaged_qty": "0"})]:
    corpo = {"purchase_order_item_code": int(nov_linha), "expected_qty": "10", "warehouse_id": ALMOX, **linha}
    st, r = call("POST", f"/api/purchase-order/{nov_po}/conference", {"lines": [corpo]})
    check(st in (400, 422) and r.get("error"), f"{rotulo} → recusado", (st, r))
st, r = call("POST", f"/api/purchase-order/{dez_po}/conference", {"lines": [{"purchase_order_item_code": int(dez_linha), "expected_qty": "1", "arrived_qty": "1", "warehouse_id": ALMOX}]})
check(st in (400, 409, 422) and "conferida" in str(r.get("error", "")) and d(sql(f"SELECT received_qty FROM purchase_order_items WHERE code={dez_linha}")) == 100,
      "pedido já recebido e conferido: nova conferência é recusada e nada muda", (st, r))
st, lst = call("GET", "/api/purchase-order/para-conferir")
check(st == 200 and all(p["code"] != int(dez_po) for p in lst) and any(p["code"] == int(nov_po) for p in lst),
      "a doca só lista o que falta chegar ou conferir (dezembro saiu, novembro continua)", (st, lst))
div = sql(f"SELECT count(*) FROM receiving_divergences WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=1) AND purchase_order_code IN ({dez_po},{nov_po}) AND affects_supplier_score")
check(div == "4", "4 divergências valendo para o IQF (falta, avaria, excesso, item errado)", div)

secao("Reclamação ao fornecedor das divergências da doca")
st, livres = call("GET", f"/api/pos-venda/recuperacoes/divergencias-livres?pedido={dez_po}")
ids = [x["id"] for x in (livres or [])] if st == 200 else []
check(len(ids) == 3, "as 3 divergências de dezembro estão livres para reclamar", (st, livres))
st, r = call("POST", "/api/pos-venda/recuperacoes/doca", {"divergence_ids": ids + [int(sql(f"SELECT id FROM receiving_divergences WHERE purchase_order_code={nov_po} LIMIT 1"))], "exigencia": "TROCA"})
check(st in (400, 409, 422), "misturar pedidos numa reclamação é recusado", (st, r))
st, rec = call("POST", "/api/pos-venda/recuperacoes/doca", {"divergence_ids": ids, "exigencia": "TROCA", "prazo_dias": 5})
check(st in (200, 201) and rec.get("origem") == "DOCA" and rec.get("prazo_resposta") and d(rec.get("valor_reclamado")) > 0,
      "reclamação aberta com prazo e valor (falta e avaria; excesso sem valor)", (st, rec))
st, r = call("POST", "/api/pos-venda/recuperacoes/doca", {"divergence_ids": ids[:1], "exigencia": "TROCA"})
check(st in (400, 409, 422) and "já está na reclamação" in str(r.get("error", "")), "a mesma divergência não entra em duas reclamações", (st, r))
if isinstance(rec, dict) and rec.get("id"):
    req = urllib.request.Request(BASE + f"/api/pos-venda/recuperacoes/{rec['id']}/pdf")
    req.add_header("Authorization", "Bearer " + TOKEN); req.add_header("X-ERP-Client-Version", "99.0.0")
    with urllib.request.urlopen(req, timeout=120) as resp:
        corpo = resp.read()
    check(corpo[:5] == b"%PDF-", "PDF da reclamação para enviar ao fornecedor", corpo[:40])
    st, r = call("POST", f"/api/pos-venda/recuperacoes/{rec['id']}/enviada")
    check(st == 200 and r.get("enviada_em"), "reclamação marcada como enviada", (st, r))
    st, r = call("POST", f"/api/pos-venda/recuperacoes/{rec['id']}/situacao", {"situacao": "RECUPERADA", "forma": "REPOSICAO", "valor_recuperado": "0", "recuperado_em": hoje})
    check(st == 200 and r.get("situacao") == "RECUPERADA", "troca registrada (reposição sem valor)", (st, r))

secao("8. A avaliação do fornecedor (VAVF0300) enxerga a conferência")
st, f = call("GET", f"/api/procurement/supplier-evaluation/suppliers/{FORN}")
exige(st == 200, "ficha do fornecedor no IQF", (st, f))
dele = [x for x in f["recebimentos"] if x.get("purchase_order_code") in (int(dez_po), int(nov_po))]
check(sum(1 for x in dele if x["tipo"] != "DIVERGENCIA") >= 2, "as duas entregas pelo pedido aparecem", [(x["tipo"], x["documento"]) for x in dele])
check(sum(1 for x in dele if x["tipo"] == "DIVERGENCIA") == 4, "as 4 divergências aparecem", [(x["tipo"], x["documento"]) for x in dele])

secao("9. Limpeza do lançamento manual")
st, _ = call("DELETE", "/api/procurement/economic-indices/IPCA/values/2026-11")
check(st == 204, "tirar o IPCA de 11/2026 lançado à mão", st)
st, idx = call("GET", "/api/procurement/economic-indices")
nov = next(v for v in next(i for i in idx if i["code"] == "IPCA")["values"] if v["competence"] == "2026-11")
check(nov["source"] == "BCB", "voltou a valer o oficial", nov)

print(f"\n     Cenário na base: contratos SIM-MAT-{RODADA}, SIM-SRV-{RODADA}, SIM-NR-{RODADA}; pedidos {nov_po} e {dez_po}.")
resumo()
PY
