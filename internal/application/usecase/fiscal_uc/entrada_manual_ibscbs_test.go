package fiscal_uc

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entrada"
)

// Nota digitada (sem XML) de 01/03/2027 em diante traz o IBS/CBS por fora: sem
// ele a entrada perdia o crédito e a duplicata saía menor que a cobrada.
func TestEntradaManualLevaIBSCBS(t *testing.T) {
	dto := manualBoa()
	dto.Itens[0].ValorIBS = decimal.RequireFromString("0.10")
	dto.Itens[0].ValorCBS = decimal.RequireFromString("10.40")

	nota := func(emissao time.Time) (*entity.FiscalEntry, decimal.Decimal) {
		it := entryItemFromDTO(dto.Itens[0])
		it.ValorContabil = decimal.NewFromInt(115)
		e := &entity.FiscalEntry{DataEmissao: emissao, Itens: []*entity.FiscalEntryItem{it}}
		ibsCbsDaNotaManual(e)
		_, aPagar, _, _ := entrada.PlanoFinanceiro(e)
		return e, aPagar
	}

	marco, aPagar := nota(time.Date(2027, 3, 5, 0, 0, 0, 0, time.UTC))
	if !marco.Itens[0].GeraCreditoIBSCBS {
		t.Fatal("nota de março/2027 com IBS/CBS gera crédito")
	}
	if !marco.ValorIBS.Equal(decimal.RequireFromString("0.10")) || !marco.ValorCBS.Equal(decimal.RequireFromString("10.40")) {
		t.Fatalf("totais da nota: IBS %s, CBS %s", marco.ValorIBS, marco.ValorCBS)
	}
	if !aPagar.Equal(decimal.RequireFromString("125.50")) {
		t.Fatalf("a pagar em março = 115 + 0,10 + 10,40; veio %s", aPagar)
	}

	fev, aPagar := nota(time.Date(2027, 2, 26, 0, 0, 0, 0, time.UTC))
	if fev.Itens[0].GeraCreditoIBSCBS {
		t.Fatal("até 28/02/2027 o IBS/CBS é informativo: não gera crédito")
	}
	if !aPagar.Equal(decimal.NewFromInt(115)) {
		t.Fatalf("a pagar em fevereiro não soma o IBS/CBS; veio %s", aPagar)
	}

	negativo := manualBoa()
	negativo.Itens[0].ValorCBS = decimal.NewFromInt(-1)
	emissao := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	if err := conferirNotaManual(negativo, emissao, emissao, "PR", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("CBS negativa é recusada")
	}
}
