package purchase_quotation_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	poentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	qentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_quotation/entity"
)

// cadastroFalso devolve o cadastro de compra de cada fornecedor.
type cadastroFalso map[int64]*ports.SupplierPurchasingDefaults

func (c cadastroFalso) GetPurchasingDefaults(_ context.Context, code, _ int64) (*ports.SupplierPurchasingDefaults, error) {
	return c[code], nil
}
func (cadastroFalso) FindSupplierCodeByDocument(context.Context, string) (int64, bool, error) {
	return 0, false, nil
}

var fornecedores = cadastroFalso{
	500: {SupplierCode: 500, SupplierName: "LIVRE", IsActive: true},
	600: {SupplierCode: 600, SupplierName: "BLOQUEADO", IsActive: true, BloqueadoParaPedido: true, MotivoDoBloqueio: "auditoria"},
}

// A cotação não gera pedido para fornecedor bloqueado para compras: os itens
// dele ficam de fora, com o motivo; o resto da cotação segue.
func TestCotacaoNaoGeraPedidoParaFornecedorBloqueado(t *testing.T) {
	cot := &cotacaoFalsa{
		itens: []*qentity.PurchaseQuotationItem{{ID: 1, ItemCode: 10, Quantity: decimal.NewFromInt(1)}, {ID: 2, ItemCode: 11, Quantity: decimal.NewFromInt(1)}},
		precos: []*qentity.PurchaseQuotationPrice{
			{QuotationItemID: 1, SupplierCode: 500, UnitPrice: decimal.NewFromInt(10)},
			{QuotationItemID: 2, SupplierCode: 600, UnitPrice: decimal.NewFromInt(10)},
		},
	}
	pos := &poFalso{pedidos: map[int64]*poentity.PurchaseOrder{}, itens: map[int64][]*poentity.PurchaseOrderItem{}}
	uc := &GenerateOrdersFromQuotationUseCase{Quotations: cot, Reqs: &reqFalsa{atendido: map[int64]float64{}}, POs: pos, Auth: authGerar{},
		SupplierDefaults: fornecedores, Geracao: &purchase_order_uc.Geracao{Repo: pos, Almoxarifados: almoxFixo{}}}
	res, err := uc.Execute(context.Background(), request.GenerateOrdersFromQuotationDTO{QuotationCode: 5, CreatedBy: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Orders) != 1 || res.Orders[0].SupplierCode == nil || *res.Orders[0].SupplierCode != 500 {
		t.Fatalf("pedidos gerados: %+v", res.Orders)
	}
	if !strings.Contains(strings.Join(res.Skipped, " | "), "o fornecedor 600 (BLOQUEADO) está bloqueado para compras (motivo: auditoria)") {
		t.Fatalf("aviso do fornecedor bloqueado: %v", res.Skipped)
	}
}

// Convidar para a cotação um fornecedor bloqueado para compras é recusado.
func TestCotacaoNaoConvidaFornecedorBloqueado(t *testing.T) {
	cot := &cotacaoFalsa{}
	uc := NewPurchaseQuotationUseCase(cot, nil, nil)
	uc.SupplierDefaults = fornecedores
	if _, err := uc.AddSupplier(context.Background(), request.AddQuotationSupplierDTO{QuotationCode: 5, SupplierCode: 600}); err == nil || !strings.Contains(err.Error(), "bloqueado para compras") {
		t.Fatalf("convite de fornecedor bloqueado: err=%v", err)
	}
}
