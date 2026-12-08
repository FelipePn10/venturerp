package structure_uc

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/structure/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/structure_query/repository"
	"github.com/shopspring/decimal"
)

type consultaFalsa struct {
	repository.StructureQueryRepository
	respostas map[int64]map[string]decimal.Decimal
}

func (c consultaFalsa) GetMaskAnswersWithNames(_ context.Context, item int64, _ string) (map[string]decimal.Decimal, error) {
	return c.respostas[item], nil
}
func (c consultaFalsa) GetLatestMaskForItem(context.Context, int64) (string, error) { return "", nil }

// QA-034: 9 com 10% de perda mostra 10 (fórmula padrão, a da OP e do custo), não
// 9,9; e a fórmula de quantidade de um componente sem máscara própria usa as
// perguntas do pai.
func TestConsultaUsaAFormulaDePerdaEAsPerguntasDoPai(t *testing.T) {
	uc := &ConsultStructureUseCase{Repo: consultaFalsa{respostas: map[int64]map[string]decimal.Decimal{1: {"COMPRIMENTO": decimal.NewFromInt(3)}}}}
	f := "COMPRIMENTO * 3"
	s := &entity.ItemStructure{ParentCode: 1, ChildCode: 2, Quantity: decimal.NewFromInt(1), QuantityFormula: &f, LossPercentage: decimal.NewFromInt(10)}
	row, _, err := uc.buildRow(context.Background(), s, 0, 0, "MASCARA-PAI", 1, entity.FormulaPerdaPadrao)
	if err != nil {
		t.Fatal(err)
	}
	if row.Quantity != 9 || row.CorrectedQuantity != 10 {
		t.Fatalf("quantidade %v / corrigida %v, quer 9 / 10", row.Quantity, row.CorrectedQuantity)
	}
}
