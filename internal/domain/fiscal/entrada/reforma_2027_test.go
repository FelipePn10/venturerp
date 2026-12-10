package entrada

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
)

// Compra de 1.000 (ICMS 120 com crédito) com IBS 1 e CBS 104 por fora.
func TestEntradaDe2027SomaIBSCBSNoFornecedorENaoReduzOCusto(t *testing.T) {
	d := decimal.RequireFromString
	plano := int64(9)
	item := func(credIBSCBS bool) *entity.FiscalEntryItem {
		return &entity.FiscalEntryItem{ValorContabil: d("1000"), ValorICMS: d("120"), GeraCreditoICMS: true,
			ValorIBS: d("1"), ValorCBS: d("104"), GeraCreditoIBSCBS: credIBSCBS, GeraFinanceiro: true, PlanoContasID: &plano}
	}

	// Com crédito: custo 880 (o IBS/CBS vai para "a recuperar"), fornecedor 1.105.
	if c := CustoAquisicao(item(true), true); !c.Equal(d("880")) {
		t.Fatalf("custo com crédito: %s", c)
	}
	// Sem crédito (uso e consumo): o IBS/CBS pago é custo.
	if c := CustoAquisicao(item(false), true); !c.Equal(d("985")) {
		t.Fatalf("custo sem crédito: %s", c)
	}
	// 2026: o destaque é informativo — nada soma nem subtrai.
	if c := CustoAquisicao(item(true), false); !c.Equal(d("880")) {
		t.Fatalf("custo 2026: %s", c)
	}

	jan27 := &entity.FiscalEntry{DataEmissao: time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC), Itens: []*entity.FiscalEntryItem{item(true)}}
	if _, aPagar, alvos, residuo := PlanoFinanceiro(jan27); !aPagar.Equal(d("1105")) || len(residuo) != 0 || !alvos[entity.ChaveConta{PlanoContasID: plano}].Equal(d("1105")) {
		t.Fatalf("2027: a pagar %s alvos %v residuo %v", aPagar, alvos, residuo)
	}
	dez26 := &entity.FiscalEntry{DataEmissao: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), Itens: []*entity.FiscalEntryItem{item(false)}}
	if _, aPagar, _, _ := PlanoFinanceiro(dez26); !aPagar.Equal(d("1000")) {
		t.Fatalf("2026: a pagar %s", aPagar)
	}
	if GeraCreditoIBSCBS(dez26.DataEmissao, d("1"), d("9")) || !GeraCreditoIBSCBS(jan27.DataEmissao, d("1"), d("104")) {
		t.Fatal("crédito de IBS/CBS só a partir de 2027")
	}
}
