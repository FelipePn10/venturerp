package production_order_uc

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	employeeuc "github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
)

type equipeFake struct{ recebida []employeeuc.CrewMemberInput }

func (e *equipeFake) PrepareCrew(_ context.Context, in employeeuc.CrewInput) (*employeeuc.Crew, error) {
	e.recebida = in.Members
	return &employeeuc.Crew{}, nil
}
func (e *equipeFake) SelfID(context.Context) (int64, bool) { return 10, true }

// QA-105: sem operador informado, quem executa é o logado — pelo id interno,
// que não pode ser lido como CÓDIGO de outro funcionário.
func TestEquipeDaEtapaUsaOIdDoLogado(t *testing.T) {
	eq := &equipeFake{}
	uc := &OrderOperationsUseCase{Equipe: eq}
	if _, _, err := uc.equipeDaEtapa(context.Background(), request.AdvanceOperationDTO{OperationID: 1, Status: "IN_PROGRESS"}); err != nil {
		t.Fatal(err)
	}
	if len(eq.recebida) != 1 || eq.recebida[0].ID == nil || *eq.recebida[0].ID != 10 || eq.recebida[0].CodeOrID != nil {
		t.Fatalf("membro do logado: %+v", eq.recebida)
	}
}
