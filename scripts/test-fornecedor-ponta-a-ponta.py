#!/usr/bin/env python3
"""Simulação ponta a ponta do fornecedor (procure-to-pay) contra uma API rodando.

Solicitação → cotação → pedido (alçada/IQF) → NF-e do fornecedor (item e linha
pelo pedido citado no XML) → aviso de recebimento aberto pela nota → portaria →
conferência da doca com avaria → aprovação da nota (avariado no almoxarifado de
rejeição) → título a pagar → reclamação ao fornecedor → débito abatendo o título.

Uso (demo):  ADMIN_PASSWORD=... python3 scripts/test-fornecedor-ponta-a-ponta.py
Variáveis:   BASE_URL (http://localhost:5072), ADMIN_EMAIL, ADMIN_PASSWORD,
             FORN (1), ITEM (10002), CNPJ_FORN (CNPJ do fornecedor), PLANO (1),
             REJ (id do almoxarifado de rejeição, 4 no demo).
Cria dados novos a cada execução; sai com código 1 se alguma verificação falhar.
"""
import json, os, sys, urllib.request, datetime
API = os.environ.get("BASE_URL", "http://localhost:5072")
TOK = None
def call(m, p, body=None, raw=None, ctype="application/json"):
    data = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
    req = urllib.request.Request(API + p, data=data, method=m)
    if data is not None: req.add_header("Content-Type", ctype)
    if TOK: req.add_header("Authorization", "Bearer " + TOK)
    try:
        with urllib.request.urlopen(req) as r:
            t = r.read()
            try: return r.status, (json.loads(t) if t else None)
            except Exception: return r.status, t
    except urllib.error.HTTPError as e:
        t = e.read()
        try: return e.code, json.loads(t)
        except Exception: return e.code, t.decode(errors="replace")
st, r = call("POST", "/users/login", {"email": os.environ.get("ADMIN_EMAIL", "admin@panossoerp.demo"), "password": os.environ["ADMIN_PASSWORD"]}); TOK = r["token"]
FORN, ITEM = int(os.environ.get("FORN", 1)), int(os.environ.get("ITEM", 10002))
st, sc = call("POST", "/api/purchase-requisitions", {"notes": "P2P simulação", "items": [{"item_code": ITEM, "quantity": "50"}]})
print("SC", st, json.dumps(sc)[:600])
itens = [i["id"] for i in sc["items"]]
st, q = call("POST", "/api/purchase-quotations", {"requisition_item_ids": itens, "supplier_codes": [FORN]})
print("COT", st, json.dumps(q)[:700])
qi = q["items"][0]["id"]
st, r = call("POST", "/api/purchase-quotations/prices", {"quotation_item_id": qi, "supplier_code": FORN, "unit_price": "12.50", "lead_time_days": 5})
print("PRECO", st, json.dumps(r)[:300])
st, x = call("PATCH", f"/api/purchase-quotations/prices/{r['id']}/select", {})
print("ESCOLHE", st, json.dumps(x)[:200])
st, g = call("POST", f"/api/purchase-quotations/{q['code']}/generate-orders", {})
po = g["orders"][0]; PO = po["code"]; L = po["items"][0]
print("GERA", st, "pedido", PO, "status", po.get("status"), "cond", po.get("payment_term_code"), "almox linha", L.get("warehouse_id"), "entrega", L.get("delivery_date"))
st, a = call("POST", f"/api/purchase-order/{PO}/approve", {})
print("APROVA", st, json.dumps(a)[:300])
if not a.get("approved"):
    st, a = call("POST", f"/api/purchase-order/{PO}/authorize", {})
    print("AUTORIZA", st, json.dumps(a)[:200])
print("STATUS", call("GET", f"/api/purchase-order/{PO}")[1].get("status"))
import uuid
OK = []
def check(nome, cond, extra=""):
    OK.append(bool(cond)); print(("✓ " if cond else "✗ ") + nome + (f" — {extra}" if extra and not cond else ""))
import random
def dv(c43):
    pesos = [2,3,4,5,6,7,8,9]; s = sum(int(d)*pesos[i % 8] for i, d in enumerate(reversed(c43))); r = s % 11
    return "0" if r < 2 else str(11 - r)
CNPJ = os.environ.get("CNPJ_FORN", "20000000000360")
NNF = random.randint(100000, 999999)
c43 = f"35{datetime.date.today():%y%m}{CNPJ}55001{NNF:09d}1{random.randint(10000000,99999999)}"
CHAVE = c43 + dv(c43)
hoje = datetime.date.today()
venc = hoje + datetime.timedelta(days=28)
xml = f'''<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe{CHAVE}" versao="4.00">
<ide><cUF>35</cUF><natOp>VENDA</natOp><mod>55</mod><serie>1</serie><nNF>{NNF}</nNF><dhEmi>{hoje}T08:00:00-03:00</dhEmi><tpNF>1</tpNF></ide>
<emit><CNPJ>{CNPJ}</CNPJ><xNome>ACOS NACIONAL LTDA</xNome><enderEmit><xLgr>RUA</xLgr><nro>1</nro><xMun>SAO PAULO</xMun><UF>SP</UF></enderEmit><IE>111111111111</IE><CRT>3</CRT></emit>
<dest><CNPJ>{os.environ.get("CNPJ_DEST", "12345678000195")}</CNPJ><xNome>DEMO</xNome></dest>
<det nItem="1"><prod><cProd>SEM-VINCULO-{NNF}</cProd><cEAN>SEM GTIN</cEAN><xProd>PECA SEM CADASTRO NO FORNECEDOR</xProd><NCM>87089990</NCM><CFOP>6101</CFOP><uCom>UN</uCom><qCom>50.0000</qCom><vUnCom>12.5000000000</vUnCom><vProd>625.00</vProd><cEANTrib>SEM GTIN</cEANTrib><uTrib>UN</uTrib><qTrib>50.0000</qTrib><vUnTrib>12.50</vUnTrib><indTot>1</indTot><xPed>{po.get("order_number") or PO}</xPed><nItemPed>1</nItemPed></prod>
<imposto><ICMS><ICMS00><orig>0</orig><CST>00</CST><modBC>3</modBC><vBC>625.00</vBC><pICMS>12.00</pICMS><vICMS>75.00</vICMS></ICMS00></ICMS><IPI><cEnq>999</cEnq><IPINT><CST>53</CST></IPINT></IPI><PIS><PISNT><CST>07</CST></PISNT></PIS><COFINS><COFINSNT><CST>07</CST></COFINSNT></COFINS></imposto></det>
<total><ICMSTot><vBC>625.00</vBC><vICMS>75.00</vICMS><vBCST>0.00</vBCST><vST>0.00</vST><vProd>625.00</vProd><vFrete>0.00</vFrete><vSeg>0.00</vSeg><vDesc>0.00</vDesc><vIPI>0.00</vIPI><vPIS>0.00</vPIS><vCOFINS>0.00</vCOFINS><vOutro>0.00</vOutro><vNF>625.00</vNF></ICMSTot></total>
<transp><modFrete>0</modFrete></transp>
<cobr><fat><nFat>{NNF}</nFat><vOrig>625.00</vOrig><vDesc>0.00</vDesc><vLiq>625.00</vLiq></fat><dup><nDup>001</nDup><dVenc>{venc}</dVenc><vDup>625.00</vDup></dup></cobr>
<pag><detPag><indPag>1</indPag><tPag>15</tPag><vPag>625.00</vPag></detPag></pag></infNFe></NFe>
<protNFe versao="4.00"><infProt><chNFe>{CHAVE}</chNFe><dhRecbto>{hoje}T08:01:00-03:00</dhRecbto><nProt>135260000000001</nProt><cStat>100</cStat></infProt></protNFe></nfeProc>'''
bnd = "----p2p" + uuid.uuid4().hex
body = (f"--{bnd}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"nfe-{NNF}.xml\"\r\nContent-Type: text/xml\r\n\r\n{xml}\r\n--{bnd}--\r\n").encode()
st, nf = call("POST", "/api/fiscal/entries/upload-xml", raw=body, ctype=f"multipart/form-data; boundary={bnd}")
if not (isinstance(nf, dict) and nf.get("resultados") and nf["resultados"][0].get("entrada")):
    print("UPLOAD", st, json.dumps(nf, ensure_ascii=False)[:800]); sys.exit(1)
ent = nf["resultados"][0]["entrada"]; NF = ent["id"]; it = ent["itens"][0]
avisos = ent.get("warnings") or ent.get("avisos") or nf["resultados"][0].get("warnings") or []
check("NF-e importada sem informar o pedido", st in (200, 201) and nf.get("importadas") == 1, json.dumps(nf)[:400])
check("item resolvido pela linha do pedido citada no XML (xPed/nItemPed)", str(ITEM) in (str(it.get("item_code")), str(it.get("legacy_item_code"))) and (it.get("resolution_strategy") in (None, "PEDIDO")), json.dumps(it)[:300])
check("linha do pedido ligada sozinha", it.get("purchase_order_item_code") is not None, json.dumps(it)[:200])
check("aviso de recebimento aberto pela nota", any("aviso de recebimento" in a for a in avisos), json.dumps(avisos))
lst = call("GET", "/api/procurement/receiving-notices")[1]
lst = lst if isinstance(lst, list) else (lst or {}).get("data") or []
meu = [n for n in lst if n.get("purchase_order_code") == PO and n.get("origem") == "NFE"]
check("aviso NF-e na lista da VAVR0200", len(meu) == 1, json.dumps(lst)[:300])
AV = meu[0]["id"]
det = call("GET", f"/api/procurement/receiving-notices/{AV}")[1]
check("aviso previsto com 50 da nota", det.get("status") == "SCHEDULED" and det.get("items") and float(det["items"][0]["expected_qty"]) == 50 and det.get("invoice_number") == str(NNF), json.dumps(det)[:300])
st, x = call("PATCH", f"/api/procurement/receiving-notices/{AV}/status", {"status": "ARRIVED", "blocked": False})
me = [p for p in call("GET", "/api/purchase-order/para-conferir")[1] if p["code"] == PO][0]
check("portaria marcou a chegada: fila mostra PORTARIA", me["arrival"] == "PORTARIA", json.dumps(me))
ln = call("GET", f"/api/purchase-order/{PO}/para-conferir")[1]; L0 = ln[0]; LC = L0["purchase_order_item_code"]
check("esperado pelo aviso na linha da doca", float(L0.get("expected_qty") or L0.get("aviso_qty") or 50) == 50)
st, c = call("POST", f"/api/purchase-order/{PO}/conference", {"key": str(uuid.uuid4()), "notice_id": AV, "lines": [
   {"purchase_order_item_code": LC, "expected_qty": "50", "arrived_qty": "50", "damaged_qty": "4", "warehouse_id": L0["suggested_warehouse_id"], "checklist_confirmed": True}]})
check("doca conferiu 50 com 4 avariadas", st in (200, 201) and any(d["divergence_type"] == "DAMAGE" for d in c.get("divergences", [])), json.dumps(c)[:400])
WH = L0["suggested_warehouse_id"]
st, cz = call("PUT", f"/api/fiscal/entries/{NF}/conciliacao", {"itens": [{"id": it["id"], "item_code": ITEM, "plano_contas_id": int(os.environ.get("PLANO", 1))}]})
check("conciliação da nota", st == 200, json.dumps(cz)[:300])
def saldos():
    b = call("GET", f"/api/stock/balances/item/{ITEM}")[1]
    b = b if isinstance(b, list) else (b or {}).get("data") or []
    out = {}
    for x in b:
        w = x.get("warehouse_id") or x.get("WarehouseID"); q = float(x.get("quantity") or x.get("Quantity") or 0)
        out[w] = out.get(w, 0) + q
    return out
antes = saldos()
st, ap = call("POST", f"/api/fiscal/entries/{NF}/approve", {})
check("nota aprovada", st == 200, json.dumps(ap)[:400])
dep = saldos()
REJ = int(os.environ.get("REJ", 4))
check("estoque bom não recebeu o avariado", round(dep.get(WH, 0) - antes.get(WH, 0), 4) == 0, f"{antes} -> {dep}")
check("4 avariadas no almoxarifado de rejeição", round(dep.get(REJ, 0) - antes.get(REJ, 0), 4) == 4, f"{antes} -> {dep}")
lin = call("GET", f"/api/purchase-order/{PO}")[1]["items"][0]; print("LINHA", {k: v for k, v in lin.items() if "qty" in k})
check("linha: recebido 46 (fica saldo 4 para a reposição), faturado 50", (float(lin["received_qty"]), float(lin["invoiced_qty"])) == (46, 50), json.dumps(lin)[:300])
sit = call("GET", f"/api/purchase-order/{PO}/para-conferir")[1]
check("avariado faturado não volta para a doca", all(float(x.get("pela_nota") or x.get("by_invoice") or 0) == 0 for x in sit), json.dumps(sit)[:300])
cps = call("GET", f"/api/financial/contas-pagar/list?fornecedor_id={FORN}")[1]
cps = cps if isinstance(cps, list) else (cps or {}).get("data") or []
tit = [t for t in cps if (t.get("fiscal_entry_id") or t.get("FiscalEntryID")) == NF]
check("título da nota no contas a pagar", len(tit) == 1, json.dumps(cps[:2])[:300])
livres = call("GET", f"/api/pos-venda/recuperacoes/divergencias-livres?pedido={PO}")[1]
dam = [d for d in livres if d["tipo"] == "DAMAGE"]
st, rec = call("POST", "/api/pos-venda/recuperacoes/doca", {"divergence_ids": [dam[0]["id"]], "exigencia": "ABATIMENTO"})
check("reclamação da avaria: R$ 50", st in (200, 201) and float(rec["valor_reclamado"]) == 50, json.dumps(rec)[:300])
st, r2 = call("POST", f"/api/pos-venda/recuperacoes/{rec['id']}/situacao", {"situacao": "RECUPERADA", "valor_recuperado": "50", "forma": "DEBITO", "documento": "ND 77", "recuperado_em": str(datetime.date.today())})
check("ressarcimento por débito registrado", st == 200, json.dumps(r2)[:300])
ab = (r2 or {}).get("abatimentos") or []
check("débito abateu o título do pedido", len(ab) == 1 and ab[0]["tipo"] == "TITULO" and float(ab[0]["valor"]) == 50, json.dumps(ab))
cps = call("GET", f"/api/financial/contas-pagar/list?fornecedor_id={FORN}")[1]
cps = cps if isinstance(cps, list) else (cps or {}).get("data") or []
t = [t for t in cps if (t.get("fiscal_entry_id") or t.get("FiscalEntryID")) == NF][0]
check("título com desconto de 50", float(t.get("desconto") or t.get("Desconto") or 0) == 50, json.dumps(t)[:400])
# ── Travas de negócio ──
st, x = call("PATCH", f"/api/procurement/receiving-notices/{AV}/status", {"status": "ARRIVED", "blocked": False})
check("aviso conferido não volta para chegou (situação final)", st in (400, 409, 422) and "não pode passar" in json.dumps(x, ensure_ascii=False), f"{st} {x}")
st, x = call("POST", "/api/pos-venda/recuperacoes", {"supplier_code": FORN, "motivo": "sem OS", "valor_reclamado": "10"})
check("reclamação de garantia sem OS recusada", st in (400, 409, 422) and "ordem de serviço" in json.dumps(x, ensure_ascii=False), f"{st} {x}")
forn = call("GET", f"/api/suppliers/{FORN}")[1]
inat = dict(forn); inat["is_active"] = False
st, x = call("PUT", "/api/suppliers/", inat)
if st == 200:  # a trava falhou: devolve o fornecedor da demo ao normal
    volta = dict(forn); volta["is_active"] = True; call("PUT", "/api/suppliers/", volta)
check("inativar fornecedor com pedido em aberto recusado", st == 409 and "saldo a receber" in json.dumps(x, ensure_ascii=False), f"{st} {json.dumps(x, ensure_ascii=False)[:300]}")
# ── Duplo clique: a mesma ação ao mesmo tempo compra uma vez só ──
import threading
def ao_mesmo_tempo(n, f):
    saida = []
    fios = [threading.Thread(target=lambda: saida.append(f())) for _ in range(n)]
    [x.start() for x in fios]; [x.join() for x in fios]
    return saida
def linha_nova(qtd):
    _, r = call("POST", "/api/purchase-requisitions", {"notes": "P2P duplo clique", "items": [{"item_code": ITEM, "quantity": qtd}]})
    return call("GET", f"/api/purchase-requisitions/{r['code']}")[1]["items"][0]["id"]
L1 = linha_nova("3")
gs = ao_mesmo_tempo(4, lambda: call("POST", "/api/purchase-requisitions/generate-orders", {"selections": [{"requisition_item_id": L1, "qty_to_attend": "3"}]}))
ped = [b for st, b in gs if st == 201]
check("4 cliques em gerar pedido da requisição compram uma vez", len(ped) == 1, json.dumps([st for st, _ in gs]))
st, x = call("DELETE", f"/api/purchase-order/{ped[0]['orders'][0]['code']}/cancel") if ped else (0, None)
st, x = call("POST", "/api/purchase-requisitions/generate-orders", {"selections": [{"requisition_item_id": L1, "qty_to_attend": "3"}]})
check("pedido cancelado devolve o saldo à requisição", st == 201, f"{st} {json.dumps(x, ensure_ascii=False)[:200]}")
L2 = linha_nova("2")
_, q = call("POST", "/api/purchase-quotations", {"requisition_item_ids": [L2], "supplier_codes": [FORN]})
_, pr = call("POST", "/api/purchase-quotations/prices", {"quotation_item_id": q["items"][0]["id"], "supplier_code": FORN, "unit_price": "3.00", "lead_time_days": 2})
call("PATCH", f"/api/purchase-quotations/prices/{pr['id']}/select", {})
gs = ao_mesmo_tempo(4, lambda: call("POST", f"/api/purchase-quotations/{q['code']}/generate-orders", {}))
check("4 cliques em gerar pedido da cotação compram uma vez", sum(1 for st, b in gs if st in (200, 201) and (b or {}).get("orders")) == 1, json.dumps([st for st, _ in gs]))
print(f"\n{sum(OK)}/{len(OK)} verificações · pedido {PO} · NF {NNF}")
sys.exit(0 if all(OK) else 1)
