//go:build integration

package purchase_requisition_uc_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_requisition_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	supplierentity "github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	itemsupplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item_supplier"
	porepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	reqrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_requisition"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Duplo clique em "Gerar pedidos" (ou dois compradores na mesma requisição):
// as gerações conferiam o saldo ao mesmo tempo, todas passavam e cada uma
// gravava o seu pedido — quatro cliques compravam 4× a requisição. O saldo
// agora é reservado no banco antes do pedido: só uma geração leva o saldo.
func TestIntegration_GeracaoSimultaneaNaoCompraAlemDaRequisicao(t *testing.T) {
	q, pool := testutil.Queries(t)
	ctx := testutil.TenantContext(t, pool)
	actor := testutil.Actor(t, pool)

	suppRepo := supplierrepo.New(q, pool)
	reqRepository := reqrepo.New(q, pool)
	itemSupplierUC := item_supplier_uc.NewItemSupplierUseCase(itemsupplierrepo.New(q, pool), allowAuth{})

	supplierCode := testutil.UniqueCode()
	ie := "1234567890"
	s, err := supplierentity.NewSupplier(supplierCode, supplierentity.SupplierInput{
		Name: "Fornecedor corrida", PersonType: supplierentity.PersonJuridica,
		DocumentType: supplierentity.DocumentEstrangeiro, DocumentNumber: fmt.Sprintf("EXT%d", supplierCode),
		StateRegistration: &ie,
	}, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := suppRepo.CreateSupplier(ctx, s); err != nil {
		t.Fatal(err)
	}
	itemCode := testutil.UniqueCode()
	testutil.SeedItem(t, pool, ctx, itemCode, actor)
	if _, err := itemSupplierUC.Upsert(ctx, request.UpsertItemPreferredSupplierDTO{
		ItemCode: itemCode, SupplierCode: supplierCode, Ranking: 1, CreatedBy: uuid.New(),
	}); err != nil {
		t.Fatal(err)
	}
	reqUC := purchase_requisition_uc.NewPurchaseRequisitionUseCase(reqRepository)
	req, err := reqUC.Create(ctx, request.CreatePurchaseRequisitionDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Items: []request.RequisitionItemInput{{ItemCode: itemCode, Quantity: decimal.NewFromInt(10), SuggestedPrice: decimal.NewFromInt(5)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reqItemID := req.Items[0].ID
	t.Cleanup(func() {
		testutil.Exec(t, pool, `DELETE FROM purchase_order_items WHERE purchase_requisition_item_id=$1`, reqItemID)
		testutil.Exec(t, pool, `DELETE FROM purchase_orders po WHERE po.supplier_code=$1
			AND NOT EXISTS (SELECT 1 FROM purchase_order_items i WHERE i.purchase_order_code=po.code)`, supplierCode)
		testutil.Exec(t, pool, "DELETE FROM purchase_requisitions WHERE code=$1", req.Code)
		testutil.Exec(t, pool, "DELETE FROM item_preferred_suppliers WHERE item_code=$1", itemCode)
		testutil.Exec(t, pool, "DELETE FROM suppliers WHERE code=$1", supplierCode)
		testutil.Exec(t, pool, "DELETE FROM items WHERE code=$1", itemCode)
	})

	gen := &purchase_requisition_uc.GeneratePurchaseOrdersUseCase{
		Reqs: reqRepository, POs: porepo.NewPurchaseOrderRepositorySQLC(pool), Auth: allowAuth{},
		Preferred: itemSupplierUC, SupplierDefaults: supplier_uc.NewSupplierUseCase(suppRepo, allowAuth{}),
	}
	const cliques = 6
	var fila sync.WaitGroup
	gerados := make([]bool, cliques)
	for i := range cliques {
		fila.Add(1)
		go func() {
			defer fila.Done()
			res, err := gen.Execute(ctx, request.GeneratePurchaseOrdersDTO{
				Selections: []request.GenerationSelection{{RequisitionItemID: reqItemID, QtyToAttend: decimal.NewFromInt(10)}},
			})
			gerados[i] = err == nil && res != nil && len(res.Orders) == 1
		}()
	}
	fila.Wait()

	n := 0
	for _, g := range gerados {
		if g {
			n++
		}
	}
	var linhas int
	var comprado decimal.Decimal
	if err := pool.QueryRow(ctx, `SELECT count(*), COALESCE(SUM(requested_qty),0) FROM purchase_order_items
		WHERE purchase_requisition_item_id=$1`, reqItemID).Scan(&linhas, &comprado); err != nil {
		t.Fatal(err)
	}
	item, err := reqRepository.GetItem(ctx, reqItemID)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || linhas != 1 || !comprado.Equal(decimal.NewFromInt(10)) || !item.AttendedQty.Equal(decimal.NewFromInt(10)) {
		t.Fatalf("%d cliques: %d gerações aceitas, %d linhas de pedido, %s comprado, %s atendido; queria 1, 1, 10, 10",
			cliques, n, linhas, comprado, item.AttendedQty)
	}

	// Outra empresa não mexe no saldo da requisição desta, nem pelo id da linha.
	_, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {})
	reserva := reqRepository.(interface {
		ReservarAtendimento(context.Context, int64, decimal.Decimal) (bool, error)
		DevolverAtendimento(context.Context, int64, decimal.Decimal) error
	})
	if err := reserva.DevolverAtendimento(b.Ctx, reqItemID, decimal.NewFromInt(10)); err != nil {
		t.Fatal(err)
	}
	if ok, err := reserva.ReservarAtendimento(b.Ctx, reqItemID, decimal.NewFromInt(1)); err != nil || ok {
		t.Fatalf("empresa B reservou o saldo da A: ok=%v err=%v", ok, err)
	}
	if depois, _ := reqRepository.GetItem(ctx, reqItemID); !depois.AttendedQty.Equal(decimal.NewFromInt(10)) {
		t.Fatalf("empresa B devolveu o saldo da A: atendido=%s", depois.AttendedQty)
	}
}

func (allowAuth) CanUpdatePurchaseOrder(context.Context) bool { return true }

// Pedido cancelado devolve o saldo à requisição: a necessidade continua, e a
// requisição ficava "atendida" sem pedido nenhum — ninguém mais comprava.
func TestIntegration_PedidoCanceladoDevolveOSaldoDaRequisicao(t *testing.T) {
	q, pool := testutil.Queries(t)
	ctx := testutil.TenantContext(t, pool)
	actor := testutil.Actor(t, pool)
	suppRepo := supplierrepo.New(q, pool)
	reqRepository := reqrepo.New(q, pool)
	poRepository := porepo.NewPurchaseOrderRepositorySQLC(pool)
	itemSupplierUC := item_supplier_uc.NewItemSupplierUseCase(itemsupplierrepo.New(q, pool), allowAuth{})
	supplierCode := testutil.UniqueCode()
	ie := "1234567890"
	s, err := supplierentity.NewSupplier(supplierCode, supplierentity.SupplierInput{
		Name: "Fornecedor cancelamento", PersonType: supplierentity.PersonJuridica,
		DocumentType: supplierentity.DocumentEstrangeiro, DocumentNumber: fmt.Sprintf("EXT%d", supplierCode),
		StateRegistration: &ie,
	}, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := suppRepo.CreateSupplier(ctx, s); err != nil {
		t.Fatal(err)
	}
	itemCode := testutil.UniqueCode()
	testutil.SeedItem(t, pool, ctx, itemCode, actor)
	if _, err := itemSupplierUC.Upsert(ctx, request.UpsertItemPreferredSupplierDTO{ItemCode: itemCode, SupplierCode: supplierCode, Ranking: 1, CreatedBy: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	req, err := purchase_requisition_uc.NewPurchaseRequisitionUseCase(reqRepository).Create(ctx, request.CreatePurchaseRequisitionDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Items: []request.RequisitionItemInput{
			{ItemCode: itemCode, Quantity: decimal.NewFromInt(10), SuggestedPrice: decimal.NewFromInt(5)},
			{ItemCode: itemCode, Quantity: decimal.NewFromInt(4), SuggestedPrice: decimal.NewFromInt(5)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	linhaA, linhaB := req.Items[0].ID, req.Items[1].ID
	t.Cleanup(func() {
		testutil.Exec(t, pool, `DELETE FROM purchase_order_items WHERE purchase_requisition_item_id IN ($1,$2)`, linhaA, linhaB)
		testutil.Exec(t, pool, `DELETE FROM purchase_orders po WHERE po.supplier_code=$1
			AND NOT EXISTS (SELECT 1 FROM purchase_order_items i WHERE i.purchase_order_code=po.code)`, supplierCode)
		testutil.Exec(t, pool, "DELETE FROM purchase_requisitions WHERE code=$1", req.Code)
		testutil.Exec(t, pool, "DELETE FROM item_preferred_suppliers WHERE item_code=$1", itemCode)
		testutil.Exec(t, pool, "DELETE FROM suppliers WHERE code=$1", supplierCode)
		testutil.Exec(t, pool, "DELETE FROM items WHERE code=$1", itemCode)
	})
	gen := &purchase_requisition_uc.GeneratePurchaseOrdersUseCase{
		Reqs: reqRepository, POs: poRepository, Auth: allowAuth{},
		Preferred: itemSupplierUC, SupplierDefaults: supplier_uc.NewSupplierUseCase(suppRepo, allowAuth{}),
	}
	res, err := gen.Execute(ctx, request.GeneratePurchaseOrdersDTO{Selections: []request.GenerationSelection{
		{RequisitionItemID: linhaA, QtyToAttend: decimal.NewFromInt(10)},
		{RequisitionItemID: linhaB, QtyToAttend: decimal.NewFromInt(4)},
	}})
	if err != nil || len(res.Orders) != 1 {
		t.Fatalf("geração: %v %+v", err, res)
	}
	pedido := res.Orders[0].Code
	atendido := func(id int64) decimal.Decimal {
		it, err := reqRepository.GetItem(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return it.AttendedQty
	}

	// Linha tirada do pedido em digitação: só ela volta para a requisição.
	itens, err := poRepository.ListItems(ctx, pedido)
	if err != nil {
		t.Fatal(err)
	}
	var linhaDoPedidoB int64
	for _, it := range itens {
		if it.PurchaseRequisitionItemID != nil && *it.PurchaseRequisitionItemID == linhaB {
			linhaDoPedidoB = it.Code
		}
	}
	tirar := &purchase_order_uc.CancelPurchaseOrderItemUseCase{Repo: poRepository, Auth: allowAuth{}}
	if _, err := tirar.Execute(ctx, request.CancelPurchaseOrderItemDTO{PurchaseOrderCode: pedido, ItemLineCode: linhaDoPedidoB}); err != nil {
		t.Fatalf("tirar a linha: %v", err)
	}
	if !atendido(linhaB).IsZero() || !atendido(linhaA).Equal(decimal.NewFromInt(10)) {
		t.Fatalf("depois de tirar a linha: A=%s B=%s; queria 10 e 0", atendido(linhaA), atendido(linhaB))
	}

	// Pedido cancelado: o resto volta; a linha já devolvida não volta duas vezes.
	cancelar := &purchase_order_uc.CancelPurchaseOrderUseCase{Repo: poRepository, Auth: allowAuth{}}
	if err := cancelar.Execute(ctx, pedido); err != nil {
		t.Fatalf("cancelar: %v", err)
	}
	if !atendido(linhaA).IsZero() || !atendido(linhaB).IsZero() {
		t.Fatalf("depois de cancelar: A=%s B=%s; queria 0 e 0", atendido(linhaA), atendido(linhaB))
	}
	// E a requisição volta a gerar pedido.
	if _, err := gen.Execute(ctx, request.GeneratePurchaseOrdersDTO{Selections: []request.GenerationSelection{
		{RequisitionItemID: linhaA, QtyToAttend: decimal.NewFromInt(10)},
	}}); err != nil {
		t.Fatalf("gerar de novo depois do cancelamento: %v", err)
	}
}

// O aviso da linha que ficou de fora cita a solicitação, a linha e o código
// do item como a tela mostra — não o número interno da linha nem do item.
func TestIntegration_AvisoDaGeracaoCitaCodigoDoItem(t *testing.T) {
	q, pool := testutil.Queries(t)
	ctx := testutil.TenantContext(t, pool)
	actor := testutil.Actor(t, pool)
	reqRepository := reqrepo.New(q, pool)
	itemCode := testutil.UniqueCode()
	testutil.SeedItem(t, pool, ctx, itemCode, actor)
	codigoTela := fmt.Sprintf("TP-%d", itemCode%100000)
	testutil.Exec(t, pool, `UPDATE items SET business_code=$1 WHERE code=$2`, codigoTela, itemCode)
	req, err := purchase_requisition_uc.NewPurchaseRequisitionUseCase(reqRepository).Create(ctx, request.CreatePurchaseRequisitionDTO{
		EnterpriseCode: 1, CreatedBy: uuid.New(),
		Items: []request.RequisitionItemInput{{ItemCode: itemCode, Quantity: decimal.NewFromInt(5), SuggestedPrice: decimal.NewFromInt(5)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, pool, "DELETE FROM purchase_requisitions WHERE code=$1", req.Code)
		testutil.Exec(t, pool, "DELETE FROM items WHERE code=$1", itemCode)
	})
	gen := &purchase_requisition_uc.GeneratePurchaseOrdersUseCase{Reqs: reqRepository, POs: porepo.NewPurchaseOrderRepositorySQLC(pool), Auth: allowAuth{}}
	res, err := gen.Execute(ctx, request.GeneratePurchaseOrdersDTO{
		Selections: []request.GenerationSelection{{RequisitionItemID: req.Items[0].ID, QtyToAttend: decimal.NewFromInt(9)}},
	})
	if err == nil && (res == nil || len(res.Skipped) == 0) {
		t.Fatal("quantidade acima do saldo não ficou de fora")
	}
	aviso := fmt.Sprint(err)
	if res != nil {
		aviso += strings.Join(res.Skipped, "; ")
	}
	quer := fmt.Sprintf("solicitação %d, linha 1 (item %s)", req.Code, codigoTela)
	if !strings.Contains(aviso, quer) {
		t.Fatalf("aviso %q não cita %q", aviso, quer)
	}
}
