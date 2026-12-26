package purchase_tolerance_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_tolerance/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_tolerance/repository"
)

type authEmpresa struct{ ports.AuthService }

func (authEmpresa) EnterpriseID(context.Context) (int64, error) { return 1, nil }

type regraFixa struct {
	repository.Repository
	r *entity.Tolerance
}

func (f regraFixa) Resolve(context.Context, int64, *int64, string, string, decimal.Decimal) (*entity.Tolerance, error) {
	return f.r, nil
}

// A mensagem da tolerância vai para a tela da nota de entrada e do
// recebimento: tem de estar em português e dizer o que estourou.
func TestMensagemDaToleranciaEmPortugues(t *testing.T) {
	uc := &UseCase{Auth: authEmpresa{}, Repo: regraFixa{r: &entity.Tolerance{ToleranceType: entity.ToleranceItemPrice, ValueType: entity.ValuePercent, ToleranceValue: decimal.NewFromInt(5), Action: entity.ActionBlock}}}
	acao, msg, excedeu, err := uc.EvaluatePurchaseTolerance(context.Background(), nil, "ITEM_PRICE", "ENTRY_INVOICE", decimal.NewFromInt(100), decimal.RequireFromString("112.5"))
	if err != nil || !excedeu || acao != "BLOCK" {
		t.Fatalf("acao=%s excedeu=%v err=%v", acao, excedeu, err)
	}
	for _, quer := range []string{"preço do item", "12,50", "5,00", "VPCT0100"} {
		if !strings.Contains(msg, quer) {
			t.Errorf("mensagem %q sem %q", msg, quer)
		}
	}
	if strings.Contains(msg, "deviation") || strings.Contains(msg, "exceeds") {
		t.Errorf("mensagem em inglês: %q", msg)
	}
}
