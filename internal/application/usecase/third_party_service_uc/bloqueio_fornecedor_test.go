package third_party_service_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	domain "github.com/FelipePn10/panossoerp/internal/domain/third_party_service"
)

type osFalsa struct {
	domain.Repository
	fornecedor int64
	gravou     string
}

func (r *osFalsa) GetOrder(context.Context, int64) (*domain.ServiceOrder, error) {
	f := r.fornecedor
	return &domain.ServiceOrder{ID: 1, SupplierCode: &f, Status: "FIRM"}, nil
}
func (r *osFalsa) UpdateOrderStatus(_ context.Context, _ int64, status string, _, _ *int64, _ uuid.UUID) (*domain.ServiceOrder, error) {
	r.gravou = status
	return &domain.ServiceOrder{ID: 1, Status: status}, nil
}

type cadastroFalso map[int64]*ports.SupplierPurchasingDefaults

func (c cadastroFalso) GetPurchasingDefaults(_ context.Context, code, _ int64) (*ports.SupplierPurchasingDefaults, error) {
	return c[code], nil
}
func (cadastroFalso) FindSupplierCodeByDocument(context.Context, string) (int64, bool, error) {
	return 0, false, nil
}

// Liberar a OS de terceiro é encomendar o serviço: fornecedor bloqueado para
// compras não recebe a OS. Cancelar continua possível.
func TestOSDeTerceiroNaoLiberaParaFornecedorBloqueado(t *testing.T) {
	cad := cadastroFalso{7: {SupplierCode: 7, SupplierName: "TERCEIRO", IsActive: true, BloqueadoParaPedido: true, MotivoDoBloqueio: "qualidade"}}
	for _, status := range []string{"RELEASED_WITHOUT_PO", "released_with_po"} {
		repo := &osFalsa{fornecedor: 7}
		uc := New(repo)
		uc.SupplierDefaults = cad
		po := int64(3)
		if _, err := uc.UpdateOrderStatus(context.Background(), 1, request.ThirdPartyOrderStatusDTO{Status: status, PurchaseOrderCode: &po}, uuid.New()); err == nil || !strings.Contains(err.Error(), "bloqueado para compras") {
			t.Fatalf("%s: err=%v", status, err)
		}
		if repo.gravou != "" {
			t.Fatalf("%s: gravou a situação %q", status, repo.gravou)
		}
	}
	repo := &osFalsa{fornecedor: 7}
	uc := New(repo)
	uc.SupplierDefaults = cad
	if _, err := uc.UpdateOrderStatus(context.Background(), 1, request.ThirdPartyOrderStatusDTO{Status: "CANCELLED"}, uuid.New()); err != nil || repo.gravou != "CANCELLED" {
		t.Fatalf("cancelar OS de fornecedor bloqueado: err=%v gravou=%q", err, repo.gravou)
	}
}
