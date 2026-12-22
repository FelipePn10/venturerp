package fiscal_uc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

// notaDaTransicao: venda de R$ 1.000 com ICMS 12% na data dada. Em 2027 a
// linha sai do motor sem PIS/COFINS (CST vazio) e com IPI zero (CST 51).
func notaDaTransicao(emissao time.Time) (*fiscalentity.FiscalExit, []*fiscalentity.FiscalExitItem) {
	nota := notaBase()
	nota.DataEmissao = emissao
	nota.ValorProdutos, nota.ValorICMS, nota.ValorTotal = decimal.NewFromInt(1000), decimal.NewFromInt(120), decimal.NewFromInt(1000)
	cst := func(s string) *string { return &s }
	it := &fiscalentity.FiscalExitItem{ID: 31, Sequence: 1, ItemCode: i64p(5), Ncm: strp("73269000"), Cfop: "6101",
		Quantity: decimal.NewFromInt(10), UnitPrice: decimal.NewFromInt(100), TotalPrice: decimal.NewFromInt(1000),
		BaseICMS: decimal.NewFromInt(1000), AliqICMS: decimal.RequireFromString("0.12"), ValorICMS: decimal.NewFromInt(120),
		CstICMS: cst("00"), OrigemMercadoria: "0", Description: strp("BALANCA"), UnidadeComercial: strp("UN")}
	if emissao.Year() >= 2027 {
		it.CstIPI, it.CstPIS, it.CstCOFINS = cst("51"), cst(""), cst("")
	} else {
		it.CstIPI, it.CstPIS, it.CstCOFINS = cst("50"), cst("01"), cst("01")
		it.AliqPIS, it.ValorPIS = decimal.RequireFromString("0.0165"), decimal.RequireFromString("14.52")
		it.AliqCOFINS, it.ValorCOFINS = decimal.RequireFromString("0.076"), decimal.RequireFromString("66.88")
		nota.ValorPIS, nota.ValorCOFINS = it.ValorPIS, it.ValorCOFINS
	}
	return nota, []*fiscalentity.FiscalExitItem{it}
}

func TestNotaDe2027SomaIBSCBSNoTotalESemPISCOFINS(t *testing.T) {
	ctx := context.Background()
	nota, itens := notaDaTransicao(time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC))
	cfg := configBase()
	rt, err := resolverReformaDaNota(ctx, nil, nota, itens, cfg)
	if err != nil {
		t.Fatal(err)
	}
	nota.ValorIBS, nota.ValorCBS = tributosPorForaDaNota(rt, nota, itens, cfg)
	// Base 1000 − ICMS 120 = 880; CBS 10,4% = 91,52; IBS 0,05% + 0,05% = 0,44 + 0,44.
	if !nota.ValorCBS.Equal(decimal.RequireFromString("91.52")) || !nota.ValorIBS.Equal(decimal.RequireFromString("0.88")) {
		t.Fatalf("IBS %s / CBS %s", nota.ValorIBS, nota.ValorCBS)
	}
	plano, err := resolverPlanoDaNota(ctx, nota, itens, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plano.Parcelas) != 1 || !plano.Parcelas[0].Valor.Equal(decimal.RequireFromString("1092.4")) {
		t.Fatalf("a parcela cobra vNF + IBS + CBS: %+v", plano.Parcelas)
	}
	p, _ := montarPayloadNFe(nota, itens, cfg, plano, rt)
	m := payloadMapa(t, p)
	it := m["items"].([]any)[0].(map[string]any)
	for _, k := range []string{"pis_situacao_tributaria", "cofins_situacao_tributaria", "pis_valor", "cofins_valor"} {
		if _, ok := it[k]; ok {
			t.Fatalf("PIS/COFINS extintos em 2027 não vão na nota: %s", k)
		}
	}
	if it["ipi_situacao_tributaria"] != "51" || it["valor_total_item"] != 1092.4 {
		t.Fatalf("IPI CST %v / vItem %v", it["ipi_situacao_tributaria"], it["valor_total_item"])
	}
	if m["valor_total"] != 1000.0 || m["ibs_cbs_is_valor_total"] != 1092.4 || m["cbs_valor_total"] != 91.52 || m["ibs_cbs_base_calculo"] != 880.0 {
		t.Fatalf("totais: vNF %v vNFTot %v CBS %v base %v", m["valor_total"], m["ibs_cbs_is_valor_total"], m["cbs_valor_total"], m["ibs_cbs_base_calculo"])
	}
	if f := m["formas_pagamento"].([]any)[0].(map[string]any); f["valor_pagamento"] != 1092.4 {
		t.Fatalf("pagamento %v deveria cobrir o vNFTot (YA03-10)", f["valor_pagamento"])
	}
	xml := string(focusnfe.XMLDaPrevia(p, focusnfe.DadosDaPrevia{Serie: "1", Numero: 1}))
	for _, want := range []string{"<vItem>1092.40</vItem>", "<vNFTot>1092.40</vNFTot>", "<vNF>1000.00</vNF>", "<pCBS>10.4000</pCBS>"} {
		if !strings.Contains(xml, want) {
			t.Fatalf("prévia do XML sem %s", want)
		}
	}
	if strings.Contains(xml, "<PIS>") || strings.Contains(xml, "<COFINS>") {
		t.Fatal("prévia do XML com grupo de PIS/COFINS em 2027")
	}
}

// 31/12/2026: tudo como hoje — PIS/COFINS na nota, IBS/CBS só informativo.
func TestNotaDe2026NaoMudaOTotal(t *testing.T) {
	ctx := context.Background()
	nota, itens := notaDaTransicao(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))
	cfg := configBase()
	rt, err := resolverReformaDaNota(ctx, nil, nota, itens, cfg)
	if err != nil {
		t.Fatal(err)
	}
	nota.ValorIBS, nota.ValorCBS = tributosPorForaDaNota(rt, nota, itens, cfg)
	if !nota.ValorIBS.IsZero() || !nota.ValorCBS.IsZero() {
		t.Fatalf("2026 não cobra IBS/CBS: %s %s", nota.ValorIBS, nota.ValorCBS)
	}
	plano, _ := resolverPlanoDaNota(ctx, nota, itens, nil, nil)
	if !plano.Parcelas[0].Valor.Equal(decimal.NewFromInt(1000)) {
		t.Fatalf("parcela %s", plano.Parcelas[0].Valor)
	}
	p, _ := montarPayloadNFe(nota, itens, cfg, plano, rt)
	m := payloadMapa(t, p)
	it := m["items"].([]any)[0].(map[string]any)
	if it["pis_situacao_tributaria"] != "01" || it["cofins_valor"] != 66.88 {
		t.Fatalf("PIS/COFINS de 2026: %v %v", it["pis_situacao_tributaria"], it["cofins_valor"])
	}
	if _, ok := it["valor_total_item"]; ok {
		t.Fatal("vItem não vai em 2026")
	}
	if _, ok := m["ibs_cbs_is_valor_total"]; ok {
		t.Fatal("vNFTot não vai em 2026")
	}
	// Grupo IBS/CBS informativo continua: CBS 0,9% sobre 1000 − 120 − 14,52 − 66,88.
	if it["cbs_valor"] != 7.19 {
		t.Fatalf("CBS 2026 %v", it["cbs_valor"])
	}
}

// Linha sem CST de PIS/COFINS gravado: em 2026 vai o "01" de sempre; em 2027
// não vai grupo. CST explícito só fica em nota que se refere a outra
// (devolução, complementar, ajuste): a devolução de venda de 2026 espelha a
// original. Em nota normal de 2027 (ex.: o CST 49 do retorno de
// beneficiamento) ele sai.
func TestSemPISCOFINSPadraoSoEm2027(t *testing.T) {
	explicito := "98"
	items := []*fiscalentity.FiscalExitItem{{ID: 1}, {ID: 2, CstPIS: &explicito, CstCOFINS: &explicito}}
	montar := func() []focusnfe.NFEItem {
		return []focusnfe.NFEItem{
			{CodigoSituacaoTributariaPIS: "01", CodigoSituacaoTributariaCOFINS: "01"},
			{CodigoSituacaoTributariaPIS: "98", CodigoSituacaoTributariaCOFINS: "98", AliquotaPIS: 1.65, ValorPIS: 16.5, AliquotaCOFINS: 7.6, ValorCOFINS: 76},
		}
	}
	it26 := montar()
	semPISCOFINSPadrao(it26, items, time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), 1)
	if it26[0].CodigoSituacaoTributariaPIS != "01" {
		t.Fatalf("2026 mudou: %+v", it26[0])
	}
	it27 := montar()
	semPISCOFINSPadrao(it27, items, time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC), 4)
	if it27[0].CodigoSituacaoTributariaPIS != "" || it27[0].CodigoSituacaoTributariaCOFINS != "" {
		t.Fatalf("2027 sem CST gravado levou PIS/COFINS: %+v", it27[0])
	}
	if it27[1].CodigoSituacaoTributariaPIS != "98" {
		t.Fatalf("CST explícito da devolução foi apagado: %+v", it27[1])
	}
	normal := montar()
	semPISCOFINSPadrao(normal, items, time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC), 1)
	if normal[1].CodigoSituacaoTributariaPIS != "" || normal[1].CodigoSituacaoTributariaCOFINS != "" {
		t.Fatalf("nota normal de 2027 manteve CST de PIS/COFINS: %+v", normal[1])
	}
	// Sem CST o valor iria sozinho para a Focus (pis_valor > 0) e a SEFAZ rejeitaria.
	if normal[1].ValorPIS != 0 || normal[1].AliquotaPIS != 0 || normal[1].ValorCOFINS != 0 || normal[1].AliquotaCOFINS != 0 {
		t.Fatalf("nota normal de 2027 ficou com alíquota/valor de PIS/COFINS sem CST: %+v", normal[1])
	}
	if it27[1].ValorPIS != 16.5 {
		t.Fatalf("devolução perdeu o valor do PIS da nota original: %+v", it27[1])
	}
}

// Carga com vários pedidos (sem pedido único na nota): a linha do pedido sai
// sem o IBS/CBS embutido; a linha avulsa fica com o preço digitado.
func TestAjustarPrecosEmbutidosPorLinhaDoPedido(t *testing.T) {
	d := decimal.RequireFromString
	linhaPedido := int64(7)
	itens := []request.CreateFiscalExitItemDTO{
		{Quantity: d("10"), UnitPrice: d("100"), SalesOrderItemCode: &linhaPedido},
		{Quantity: d("1"), UnitPrice: d("500")},
	}
	// IBS 1,00 + CBS 104,00 sobre 1.000 → vProd = 1000 × 1000 / 1105 = 904,98.
	grupos := []reforma.Grupo{
		{IBS: d("1"), CBS: reforma.Tributo{Valor: d("104")}},
		{IBS: d("0.5"), CBS: reforma.Tributo{Valor: d("52")}},
	}
	total := ajustarPrecosEmbutidos(itens, grupos, nil, func(i int) bool { return itens[i].SalesOrderItemCode != nil })
	if !itens[0].TotalPrice.Equal(d("904.98")) || !itens[0].UnitPrice.Equal(d("90.498")) {
		t.Fatalf("linha do pedido: total %s unitário %s", itens[0].TotalPrice, itens[0].UnitPrice)
	}
	if !itens[1].UnitPrice.Equal(d("500")) {
		t.Fatalf("linha avulsa mudou: %s", itens[1].UnitPrice)
	}
	if !total.Equal(d("1404.98")) {
		t.Fatalf("total dos produtos: %s", total)
	}
}
