package fiscal_uc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

// Venda a ente governamental: o cliente cadastrado como Estado leva o grupo
// gCompraGov na nota e, por item, o IBS todo na UF com o redutor do ano e o
// gTribCompraGov (o que caberia a cada ente sem o art. 473).
func TestPayloadVendaAoGoverno(t *testing.T) {
	d := decimal.RequireFromString
	repo := &reformaFake{
		candidatos: map[int64]reforma.Candidatos{11: {DaClassificacao: "000001"}, 12: {DaClassificacao: "410001"}},
		tabela:     tabelaTeste(),
		compraGov:  reforma.CompraGov{Ente: reforma.EnteEstado, Redutor: d("10")},
	}
	nota, itens := notaBase(), duasLinhas()
	nota.DataEmissao = time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	rt, err := resolverReformaDaNota(context.Background(), repo, nota, itens, configBase())
	if err != nil {
		t.Fatal(err)
	}
	p, _ := montarPayloadNFe(nota, itens, configBase(), PlanoDaNota{}, rt)
	if p.CompraGov == nil || p.CompraGov.Ente != 2 || p.CompraGov.Redutor != 10 || p.CompraGov.Operacao != 1 {
		t.Fatalf("gCompraGov: %+v", p.CompraGov)
	}
	g := p.Items[0].IBSCBS
	if g.AliqIBSUF != 0.1 || g.EfetIBSUF != 0.09 || g.AliqIBSMun != 0 || g.EfetCBS != 9.36 || !g.ComReducao || g.Gov == nil {
		t.Fatalf("grupo do item: %+v", g)
	}
	if g.Gov.AliqIBSUF != 0.045 || g.Gov.AliqCBS != 9.36 || g.Gov.ValorCBS != g.ValorCBS {
		t.Fatalf("gTribCompraGov: %+v", g.Gov)
	}
	if p.Items[1].IBSCBS.Gov != nil {
		t.Fatal("linha sem tributo não leva gTribCompraGov")
	}
	m := payloadMapa(t, p)
	for k, v := range map[string]any{"tipo_compra_governamental": 2.0, "perc_reducao_aliquota_compra_governamental": 10.0, "tipo_operacao_governamental": 1.0} {
		if m[k] != v {
			t.Fatalf("%s = %v, esperado %v", k, m[k], v)
		}
	}
	it := m["items"].([]any)[0].(map[string]any)
	for k, v := range map[string]any{"ibs_uf_aliquota": 0.1, "ibs_uf_aliquota_efetiva": 0.09, "ibs_mun_aliquota": 0.0,
		"ibs_aliquota_competencia_uf": 0.045, "ibs_valor_tributo_calculado_uf": 0.45, "ibs_aliquota_competencia_municipio": 0.045,
		"ibs_valor_tributo_calculado_municipio": 0.45, "cbs_aliquota_compra_governamental": 9.36} {
		if it[k] != v {
			t.Fatalf("item %s = %v, esperado %v", k, it[k], v)
		}
	}

	xml := string(focusnfe.XMLDaPrevia(p, focusnfe.DadosDaPrevia{}))
	for _, tag := range []string{"<gCompraGov><tpEnteGov>2</tpEnteGov><pRedutor>10.0000</pRedutor><tpOperGov>1</tpOperGov></gCompraGov>", "<gTribCompraGov><pAliqIBSUF>0.0450</pAliqIBSUF>"} {
		if !strings.Contains(xml, tag) {
			t.Fatalf("prévia do XML sem %s", tag)
		}
	}
	// Nota de 2026 ao mesmo cliente: sem gCompraGov (o art. 473 vale de 2027).
	n26 := notaBase()
	n26.DataEmissao = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	rt26, err := resolverReformaDaNota(context.Background(), repo, n26, itens, configBase())
	if err != nil || rt26.CompraGov != nil {
		t.Fatalf("2026: %v %+v", err, rt26.CompraGov)
	}
	// Sem redutor cadastrado para o ano: recusa antes da SEFAZ.
	repo.compraGov.Redutor = decimal.Zero
	if _, err := resolverReformaDaNota(context.Background(), repo, nota, itens, configBase()); err == nil {
		t.Fatal("venda ao governo sem redutor devia ser recusada")
	}
	// Cliente comum: nada de compra governamental.
	repo.compraGov = reforma.CompraGov{}
	rt, _ = resolverReformaDaNota(context.Background(), repo, nota, itens, configBase())
	if p, _ := montarPayloadNFe(nota, itens, configBase(), PlanoDaNota{}, rt); p.CompraGov != nil || p.Items[0].IBSCBS.Gov != nil {
		t.Fatalf("cliente comum: %+v", p.CompraGov)
	}
}
