package purchase_quotation_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	reqentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_requisition/entity"
	reqrepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_requisition/repository"
)

type cotacaoNumerada struct{ *cotacaoFalsa }

func (cotacaoNumerada) NextCode(context.Context) (int64, error) { return 99, nil }

type reqAtendida struct {
	reqrepo.PurchaseRequisitionRepository
}

func (reqAtendida) GetItem(_ context.Context, id int64) (*reqentity.PurchaseRequisitionItem, error) {
	return &reqentity.PurchaseRequisitionItem{ID: id, RequisitionCode: 7, ItemCode: 10,
		Quantity: decimal.NewFromInt(5), AttendedQty: decimal.NewFromInt(5)}, nil
}

// A linha da requisição já comprada não entra na cotação: entrava com
// quantidade zero e o fornecedor recebia um pedido de cotação vazio.
func TestLinhaJaAtendidaNaoEntraNaCotacao(t *testing.T) {
	uc := NewPurchaseQuotationUseCase(cotacaoNumerada{&cotacaoFalsa{}}, reqAtendida{}, nil)
	_, err := uc.Create(context.Background(), request.CreatePurchaseQuotationDTO{EnterpriseCode: 1, RequisitionItemIDs: []int64{3}})
	if err == nil || !strings.Contains(err.Error(), "já foi atendida") {
		t.Fatalf("linha atendida na cotação: err=%v", err)
	}
}
