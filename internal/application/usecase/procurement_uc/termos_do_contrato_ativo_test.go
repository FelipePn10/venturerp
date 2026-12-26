package procurement_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/contrato"
)

type authComprador struct{ ports.AuthService }

func (authComprador) CanUpdatePurchaseOrder(context.Context) bool { return true }
func (authComprador) UserID(context.Context) (uuid.UUID, error)   { return uuid.New(), nil }

type contratoNaSituacao struct {
	ContratoProgramadoRepo
	situacao string
	gravou   bool
}

func (c *contratoNaSituacao) Contrato(context.Context, int64) (*contrato.Programado, error) {
	return &contrato.Programado{ID: 1, Status: c.situacao}, nil
}
func (c *contratoNaSituacao) SalvarTermos(context.Context, int64, contrato.Termos, *int64, map[int64]decimal.Decimal, uuid.UUID) error {
	c.gravou = true
	return nil
}

type semAprovar struct{}

func (semAprovar) PodeNoModulo(context.Context, acesso.Modulo, acesso.Acao) (bool, error) {
	return false, nil
}

// Os termos (índice e % de reajuste, programação, vencimento) mudam o preço e
// o que o contrato ativo gera sozinho: com o contrato em vigor, mudá-los é de
// quem aprova em Suprimentos — a mesma liberação que o ativou.
func TestTermosDoContratoAtivoSoMudaQuemAprova(t *testing.T) {
	trinta := decimal.NewFromInt(30)
	for _, situacao := range []string{"ACTIVE", "SUSPENDED"} {
		repo := &contratoNaSituacao{situacao: situacao}
		uc := &ContratoProgramadoUseCase{Repo: repo, Auth: authComprador{}, Areas: semAprovar{}}
		_, err := uc.SalvarTermos(context.Background(), 1, request.SupplierContractTermsDTO{AdjustmentFixedPct: &trinta})
		if err == nil || !strings.Contains(err.Error(), "aprovar") {
			t.Fatalf("%s: termos mudaram sem aprovar: %v", situacao, err)
		}
		if repo.gravou {
			t.Fatalf("%s: os termos foram gravados", situacao)
		}
	}
}
