package certificado

import (
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/quality/lote"
)

// QA-078: o mesmo lote repetido não multiplica o que pode ser certificado.
func TestLoteRepetidoNaoSomaDuasVezes(t *testing.T) {
	l := &lote.Lote{ID: 42, Numero: 42, ItemCode: 1, Status: lote.Decidido, Decisao: &lote.Decisao{Aceita: decimal.NewFromInt(10)}}
	if err := ConferirLotes(1, decimal.NewFromInt(20), decimal.Zero, []*lote.Lote{l, l}); err == nil {
		t.Fatal("certificou 20 com um lote de 10 aprovadas repetido")
	}
	if err := ConferirLotes(1, decimal.NewFromInt(10), decimal.Zero, []*lote.Lote{l}); err != nil {
		t.Fatal(err)
	}
}
