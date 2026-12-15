package technical_assistance_uc

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	prodentity "github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	prodrepo "github.com/FelipePn10/panossoerp/internal/domain/production_order/repository"
	"github.com/FelipePn10/panossoerp/internal/domain/technical_assistance/entity"
)

type fakeOFs struct {
	prodrepo.ProductionOrderRepository
	cancelada int64
}

func (f *fakeOFs) GetNextOrderNumber(context.Context) (int64, error) { return 7, nil }
func (f *fakeOFs) Create(_ context.Context, o *prodentity.ProductionOrder) (*prodentity.ProductionOrder, error) {
	o.ID = 70
	return o, nil
}
func (f *fakeOFs) Cancel(_ context.Context, id int64) (*prodentity.ProductionOrder, error) {
	f.cancelada = id
	return &prodentity.ProductionOrder{ID: id}, nil
}

// QA-045: sem o vínculo com o chamado a OF é cancelada, não fica órfã.
func TestOFDaAssistenciaSemVinculoECancelada(t *testing.T) {
	ofs := &fakeOFs{}
	uc := &UseCase{Repo: &fakeTARepo{tenantID: 1, falhaVinculo: true}, ProductionOrders: ofs, Auth: taAllowAuth{}}
	_, err := uc.generateProductionOrder(context.Background(), &entity.Call{Code: 1, CallNumber: 1},
		&entity.CallItem{Code: 2, ItemCode: 3, Quantity: decimal.NewFromInt(1)}, request.GenerateTechnicalAssistanceOrdersDTO{}, uuid.New())
	if err == nil || ofs.cancelada != 70 {
		t.Fatalf("erro %v, OF cancelada %d", err, ofs.cancelada)
	}
}
