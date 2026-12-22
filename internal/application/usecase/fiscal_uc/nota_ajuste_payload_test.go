package fiscal_uc

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

const chaveDaVenda = "41270122333444000155550010000012341000012345"

// notaDeAjuste: R$ 100 de desconto (crédito) ou de juros (débito) sobre a
// linha de uma venda de 2027, só com o IBS/CBS.
func notaDeAjuste(finalidade int) (*fiscalentity.FiscalExit, []*fiscalentity.FiscalExitItem) {
	nota, itens := notaDaTransicao(time.Date(2027, 3, 10, 0, 0, 0, 0, time.UTC))
	tipo, codigo, venda := 0, "04", int64(900)
	cfop := "1949"
	if finalidade == 6 {
		tipo, cfop = 1, "5949"
	}
	chave := chaveDaVenda
	nota.Finalidade, nota.TipoDocumento, nota.TipoNotaAjuste, nota.NotaAjustadaID, nota.NFeReferenciada = finalidade, &tipo, &codigo, &venda, &chave
	nota.ValorProdutos, nota.ValorICMS, nota.ValorTotal, nota.Cfop = decimal.NewFromInt(100), decimal.Zero, decimal.NewFromInt(100), cfop
	it := itens[0]
	it.Cfop, it.TotalPrice, it.UnitPrice = cfop, decimal.NewFromInt(100), decimal.NewFromInt(10)
	it.BaseICMS, it.AliqICMS, it.ValorICMS, it.CstICMS, it.CstIPI = decimal.Zero, decimal.Zero, decimal.Zero, nil, nil
	return nota, itens
}

// NT 2025.002: crédito é entrada (tpNF 0), débito é saída (tpNF 1); levam o
// tipo, a venda referenciada na capa, só o IBS/CBS (B25-80) e não cobram nada.
func TestNotaDeCreditoEDebitoSoComIBSCBS(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		finalidade int
		tipoDoc    float64
		campo      string
	}{{5, 0, "tipo_nota_credito"}, {6, 1, "tipo_nota_debito"}} {
		nota, itens := notaDeAjuste(c.finalidade)
		cfg := configBase()
		rt, err := resolverReformaDaNota(ctx, nil, nota, itens, cfg)
		if err != nil {
			t.Fatal(err)
		}
		plano, err := resolverPlanoDaNota(ctx, nota, itens, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		p, retrato := montarPayloadNFe(nota, itens, cfg, plano, rt)
		m := payloadMapa(t, p)
		if m["finalidade_emissao"] != float64(c.finalidade) || m[c.campo] != "04" || m["tipo_documento"] != c.tipoDoc || m["presenca_comprador"] != 0.0 {
			t.Fatalf("finalidade %d: cabeçalho %v %v %v %v", c.finalidade, m["finalidade_emissao"], m[c.campo], m["tipo_documento"], m["presenca_comprador"])
		}
		outro := map[string]string{"tipo_nota_credito": "tipo_nota_debito", "tipo_nota_debito": "tipo_nota_credito"}[c.campo]
		if _, ok := m[outro]; ok {
			t.Fatalf("finalidade %d não leva %s (rejeição 1139/1163)", c.finalidade, outro)
		}
		refs, _ := m["notas_referenciadas"].([]any)
		if len(refs) != 1 || refs[0].(map[string]any)["chave_nfe"] != chaveDaVenda {
			t.Fatalf("a venda vai referenciada na capa: %v", m["notas_referenciadas"])
		}
		it := m["items"].([]any)[0].(map[string]any)
		for k := range it {
			if strings.HasPrefix(k, "icms_") || strings.HasPrefix(k, "ipi_") || strings.HasPrefix(k, "pis_") || strings.HasPrefix(k, "cofins_") {
				t.Fatalf("finalidade %d só leva IBS/CBS (B25-80): %s", c.finalidade, k)
			}
		}
		// Base 100: CBS 10,4% = 10,40; IBS 0,05% + 0,05% = 0,05 + 0,05.
		if it["cbs_valor"] != 10.4 || it["ibs_cbs_base_calculo"] != 100.0 || it["valor_total_item"] != 110.5 || m["ibs_cbs_is_valor_total"] != 110.5 {
			t.Fatalf("finalidade %d: CBS %v base %v vItem %v vNFTot %v", c.finalidade, it["cbs_valor"], it["ibs_cbs_base_calculo"], it["valor_total_item"], m["ibs_cbs_is_valor_total"])
		}
		if ibs, cbs := totaisDoRetrato(retrato); !ibs.Equal(decimal.RequireFromString("0.1")) || !cbs.Equal(decimal.RequireFromString("10.4")) {
			t.Fatalf("retrato %s/%s", ibs, cbs)
		}
		if f := m["formas_pagamento"].([]any)[0].(map[string]any); f["forma_pagamento"] != "90" {
			t.Fatalf("nota de ajuste não cobra pela nota: %v", f)
		}
		if _, ok := m["duplicatas"]; ok {
			t.Fatal("nota de ajuste sem duplicata")
		}
		tag := map[int]string{5: "<tpNFCredito>04</tpNFCredito>", 6: "<tpNFDebito>04</tpNFDebito>"}[c.finalidade]
		xml := string(focusnfe.XMLDaPrevia(p, focusnfe.DadosDaPrevia{Serie: "1", Numero: 1}))
		if !strings.Contains(xml, fmt.Sprintf("<finNFe>%d</finNFe>%s", c.finalidade, tag)) || strings.Contains(xml, "<ICMS>") || strings.Contains(xml, "<IPI>") {
			t.Fatalf("prévia do XML da finalidade %d: tipo logo depois do finNFe e sem ICMS/IPI", c.finalidade)
		}
	}
}
