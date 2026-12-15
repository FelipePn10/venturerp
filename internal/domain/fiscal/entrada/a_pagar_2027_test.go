package entrada

import (
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
)

// QA-083: em 2027 o total por conta da tela é o que se paga (IBS/CBS e IS
// por fora); em 2026 o destaque não soma.
func TestTotalAPagarPorContaEm2027(t *testing.T) {
	plano := int64(7)
	it := &entity.FiscalEntryItem{PlanoContasID: &plano, ValorContabil: d("1000"), ValorIBS: d("1"), ValorCBS: d("9"), ValorIS: d("20")}
	e := &entity.FiscalEntry{DataEmissao: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), Itens: []*entity.FiscalEntryItem{it}}
	if v := TotalAPagarPorConta(e)[entity.ChaveConta{PlanoContasID: plano}]; !v.Equal(d("1030")) {
		t.Fatalf("2027: %s, quer 1030", v)
	}
	e.DataEmissao = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	if v := TotalAPagarPorConta(e)[entity.ChaveConta{PlanoContasID: plano}]; !v.Equal(d("1000")) {
		t.Fatalf("2026: %s, quer 1000", v)
	}
}
