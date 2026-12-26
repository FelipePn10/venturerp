//go:build integration

package purchase_requisition_uc_test

import (
	"errors"

	"context"
	"fmt"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/shopspring/decimal"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_requisition_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	supplierentity "github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	itemsupplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item_supplier"
	productionrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/production_order"
	porepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	reqrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_requisition"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

// allowAuth embeds ports.AuthService (nil) and only overrides the permission the
// generation use case actually calls.
type allowAuth struct{ ports.AuthService }

func (allowAuth) CanCreatePurchaseOrder(context.Context) bool { return true }
func (allowAuth) EnterpriseID(ctx context.Context) (int64, error) {
	return ctx.Value(contextkey.UserKey).(*security.AuthUser).EnterpriseID, nil
}

// A geração resolve a empresa pela sessão (o handler não a preenchia e o
// pedido era recusado com "empresa do pedido diverge do tenant autenticado").
func (allowAuth) EnterpriseCode(ctx context.Context) (int64, error) {
	return ctx.Value(contextkey.UserKey).(*security.AuthUser).EnterpriseCode, nil
}
func (allowAuth) UserID(context.Context) (uuid.UUID, error) { return uuid.New(), nil }

func TestIntegration_GeneratePurchaseOrders_E2E(t *testing.T) {
	q, pool := testutil.Queries(t)
	ctx := context.Background()
	var enterpriseID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM enterprise WHERE code=1").Scan(&enterpriseID); err != nil {
		t.Fatal(err)
	}
	ctx = testutil.TenantContext(t, pool)

	suppRepo := supplierrepo.New(q, pool)
	reqRepository := reqrepo.New(q, pool)
	poRepository := porepo.NewPurchaseOrderRepositorySQLC(pool)
	itemSupplierUC := item_supplier_uc.NewItemSupplierUseCase(itemsupplierrepo.New(q, pool), allowAuth{})
	supplierUC := supplier_uc.NewSupplierUseCase(suppRepo, allowAuth{})

	// 1) A registered supplier (PO.supplier_code FK requires it to exist).
	supplierCode := testutil.UniqueCode()
	ie := "1234567890"
	s, err := supplierentity.NewSupplier(supplierCode, supplierentity.SupplierInput{
		Name: "Fornecedor E2E", PersonType: supplierentity.PersonJuridica,
		DocumentType: supplierentity.DocumentEstrangeiro, DocumentNumber: fmt.Sprintf("EXT%d", supplierCode),
		StateRegistration: &ie,
	}, uuid.New())
	if err != nil {
		t.Fatalf("NewSupplier: %v", err)
	}
	if _, err := suppRepo.CreateSupplier(ctx, s); err != nil {
		t.Fatalf("CreateSupplier: %v", err)
	}

	// O vínculo item×fornecedor exige item e fornecedor da própria empresa.
	itemCode := testutil.UniqueCode()
	testutil.SeedItem(t, pool, ctx, itemCode, testutil.Actor(t, pool))

	// 2) Preferred supplier for the item.
	if _, err := itemSupplierUC.Upsert(ctx, request.UpsertItemPreferredSupplierDTO{
		ItemCode: itemCode, SupplierCode: supplierCode, Ranking: 1, CreatedBy: uuid.New(),
	}); err != nil {
		t.Fatalf("Upsert preferred supplier: %v", err)
	}

	// Item sem fornecedor: a requisição aceita (é livre) e marca a linha.
	semFonte := testutil.UniqueCode()
	testutil.SeedItem(t, pool, ctx, semFonte, testutil.Actor(t, pool))
	t.Cleanup(func() { testutil.Exec(t, pool, "DELETE FROM items WHERE code=$1", semFonte) })

	// 3) A purchase requisition with one open item.
	reqUC := purchase_requisition_uc.NewPurchaseRequisitionUseCase(reqRepository).ComFontes(itemSupplierUC)
	req, err := reqUC.Create(ctx, request.CreatePurchaseRequisitionDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Items: []request.RequisitionItemInput{
			{ItemCode: itemCode, Quantity: decimal.NewFromFloat(10), SuggestedPrice: decimal.NewFromFloat(5)},
			{ItemCode: itemCode, Quantity: decimal.NewFromFloat(3), SuggestedPrice: decimal.NewFromFloat(5)},
			{ItemCode: semFonte, Quantity: decimal.NewFromFloat(1)},
		},
	})
	if err != nil {
		t.Fatalf("create requisition: %v", err)
	}
	reqItemID := req.Items[0].ID
	detalhe, err := reqUC.Get(ctx, req.Code)
	if err != nil {
		t.Fatal(err)
	}
	if len(detalhe.Items) != 3 || detalhe.Items[0].SemFornecedor || !detalhe.Items[2].SemFornecedor {
		t.Fatalf("marca de linha sem fornecedor errada: %+v", detalhe.Items)
	}
	productionRepository := productionrepo.NewProductionOrderRepositoryPGX(pool)
	var productionOrderID int64
	if err := pool.QueryRow(ctx, `INSERT INTO production_orders
		(order_number,item_code,planned_qty,status,created_by,enterprise_id)
		VALUES ($1,$2,10,'RELEASED',$3,$4) RETURNING id`, testutil.UniqueCode(), itemCode, uuid.New(), enterpriseID).Scan(&productionOrderID); err != nil {
		t.Fatal(err)
	}
	if err := productionRepository.LinkServiceRequisition(ctx, productionOrderID, req.Code); err != nil {
		t.Fatalf("LinkServiceRequisition: %v", err)
	}

	// Cleanup (FK-safe order): PO items → PO → supplier/requisition/preferred.
	var generatedPOCode int64
	defer func() {
		testutil.Exec(t, pool, "DELETE FROM production_order_service_links WHERE production_order_id=$1", productionOrderID)
		testutil.Exec(t, pool, "DELETE FROM production_order_service_requisition_links WHERE production_order_id=$1", productionOrderID)
		if generatedPOCode != 0 {
			testutil.Exec(t, pool, "DELETE FROM purchase_order_items WHERE purchase_order_code = $1", generatedPOCode)
			testutil.Exec(t, pool, "DELETE FROM purchase_orders WHERE code = $1", generatedPOCode)
		}
		testutil.Exec(t, pool, "DELETE FROM purchase_requisitions WHERE code = $1", req.Code)
		testutil.Exec(t, pool, "DELETE FROM item_preferred_suppliers WHERE item_code = $1", itemCode)
		testutil.Exec(t, pool, "DELETE FROM suppliers WHERE code = $1", supplierCode)
		testutil.Exec(t, pool, "DELETE FROM production_orders WHERE id=$1", productionOrderID)
		testutil.Exec(t, pool, "DELETE FROM items WHERE code=$1", itemCode)
	}()

	// 4) Generate purchase orders from the selected requisition item.
	gen := &purchase_requisition_uc.GeneratePurchaseOrdersUseCase{
		Reqs:             reqRepository,
		POs:              poRepository,
		Auth:             allowAuth{},
		Preferred:        itemSupplierUC,
		SupplierDefaults: supplierUC,
		PriceProvider:    nil, // suggested price from the requisition is used
		ServiceLinker:    productionRepository,
	}
	// Fornecedor bloqueado para compras (VSUP0500): a linha fica de fora, com
	// o motivo, e nada é gerado. Desbloqueado, a geração segue.
	testutil.Exec(t, pool, `UPDATE suppliers SET blocked=TRUE, block_reason='auditoria', block_scope='PEDIDO' WHERE code=$1`, supplierCode)
	if bloqueado, err := gen.Execute(ctx, request.GeneratePurchaseOrdersDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Selections: []request.GenerationSelection{{RequisitionItemID: reqItemID, QtyToAttend: decimal.NewFromFloat(10)}},
	}); err == nil || !strings.Contains(err.Error(), "bloqueado para compras (motivo: auditoria)") {
		t.Fatalf("fornecedor bloqueado: res=%+v err=%v", bloqueado, err)
	}
	testutil.Exec(t, pool, `UPDATE suppliers SET blocked=FALSE, block_reason=NULL, block_scope='TUDO' WHERE code=$1`, supplierCode)

	res, err := gen.Execute(ctx, request.GeneratePurchaseOrdersDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Selections: []request.GenerationSelection{{RequisitionItemID: reqItemID, QtyToAttend: decimal.NewFromFloat(10)}},
	})
	if err != nil {
		t.Fatalf("GeneratePurchaseOrders: %v", err)
	}
	if len(res.Orders) != 1 {
		t.Fatalf("expected 1 generated order, got %d (skipped=%v)", len(res.Orders), res.Skipped)
	}
	po := res.Orders[0]
	generatedPOCode = po.Code
	var linked bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM production_order_service_links
		WHERE enterprise_id=$1 AND production_order_id=$2 AND purchase_order_code=$3)`, enterpriseID, productionOrderID, po.Code).Scan(&linked); err != nil || !linked {
		t.Fatalf("service PO was not linked to production order: linked=%v err=%v", linked, err)
	}
	if err := productionRepository.LinkServicePurchaseOrder(ctx, reqItemID, po.Code); err != nil {
		t.Fatalf("service PO link must be idempotent: %v", err)
	}

	if po.SupplierCode == nil || *po.SupplierCode != supplierCode {
		t.Errorf("PO supplier = %v, want %d", po.SupplierCode, supplierCode)
	}
	if len(po.Items) != 1 || po.Items[0].ItemCode != itemCode || !po.Items[0].RequestedQty.Equal(decimal.NewFromFloat(10)) {
		t.Fatalf("unexpected PO item: %+v", po.Items)
	}
	if !po.Items[0].UnitPrice.Equal(decimal.NewFromFloat(5)) {
		t.Errorf("PO item price = %v, want 5 (from requisition suggested price)", po.Items[0].UnitPrice)
	}

	// 5) Requisition item must be marked fully attended.
	item, err := reqRepository.GetItem(ctx, reqItemID)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if !item.AttendedQty.Equal(decimal.NewFromFloat(10)) || !item.Balance().IsZero() {
		t.Errorf("requisition attendance = %v (balance %v), want 10 / 0", item.AttendedQty, item.Balance())
	}

	// QA-032: o item já atendido não gera outro pedido (antes saía o pedido de
	// 10 e só o atendimento era limitado ao saldo zero).
	if _, err := gen.Execute(ctx, request.GeneratePurchaseOrdersDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Selections: []request.GenerationSelection{{RequisitionItemID: reqItemID, QtyToAttend: decimal.NewFromFloat(10)}},
	}); err == nil || !strings.Contains(err.Error(), "passa do saldo") {
		t.Fatalf("gerou pedido acima do saldo da requisição: %v", err)
	}

	// 6) Fornecedor informado que não é fonte do item (VSUP0130): a linha fica
	// de fora com o motivo — sem erro e sem pedido pela metade.
	outro := testutil.UniqueCode()
	so, err := supplierentity.NewSupplier(outro, supplierentity.SupplierInput{
		Name: "Fornecedor sem vínculo", PersonType: supplierentity.PersonJuridica,
		DocumentType: supplierentity.DocumentEstrangeiro, DocumentNumber: fmt.Sprintf("EXT%d", outro),
		StateRegistration: &ie,
	}, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := suppRepo.CreateSupplier(ctx, so); err != nil {
		t.Fatal(err)
	}
	defer testutil.Exec(t, pool, "DELETE FROM suppliers WHERE code = $1", outro)
	// Nada gerado é recusa com o motivo (antes: 201 com "orders: []" e o
	// motivo escondido em "skipped").
	_, err = gen.Execute(ctx, request.GeneratePurchaseOrdersDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Selections: []request.GenerationSelection{{RequisitionItemID: req.Items[1].ID, QtyToAttend: decimal.NewFromFloat(3), SupplierCode: &outro}},
	})
	var validacao *errorsuc.ValidationError
	if !errors.As(err, &validacao) || !strings.Contains(err.Error(), "VSUP0130") {
		t.Fatalf("esperava recusa (422) com o motivo VSUP0130: %v", err)
	}
}
