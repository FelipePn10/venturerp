//go:build integration

package purchase_order_uc_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	stockrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O recebimento pelo pedido guarda a linha que recebeu. Com duas linhas do
// mesmo item (entregas em datas diferentes), o IQF e o detalhe da VAVF0300
// julgam a linha certa — antes usavam sempre a primeira.
func TestRecebimentoGuardaALinhaDoPedido(t *testing.T) {
	_, pool := testutil.Queries(t)
	ctx := testutil.TenantContext(t, pool)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	empresa := testutil.EnterpriseID(t, ctx)

	forn := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F LINHA','12345678000195',$2,$3)`, forn, uid, empresa)
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, ctx, item, uid)
	testutil.FonteDeSuprimento(t, pool, item, forn)
	almox := testutil.NovoAlmoxarifado(t, pool, empresa)
	var pedido int64
	t.Cleanup(func() {
		pool.Exec(bg, `DELETE FROM purchase_receipt_lines WHERE purchase_order_item_code IN (SELECT code FROM purchase_order_items WHERE purchase_order_code=$1)`, pedido)
		pool.Exec(bg, `DELETE FROM stock_movements WHERE reference_type='PURCHASE_ORDER' AND reference_code=$1`, pedido)
		pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code=$1`, pedido)
		pool.Exec(bg, `DELETE FROM purchase_orders WHERE code=$1`, pedido)
		pool.Exec(bg, `DELETE FROM suppliers WHERE code=$1`, forn)
	})

	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	auth := authReceber{authCompleto{authCompras{uid: uid}}}
	po, err := (&purchase_order_uc.CreatePurchaseOrderUseCase{Repo: repo, Auth: auth, Almoxarifados: repo}).Execute(ctx, request.CreatePurchaseOrderDTO{SupplierCode: &forn})
	if err != nil {
		t.Fatal(err)
	}
	pedido = po.Code
	incluir := &purchase_order_uc.AddPurchaseOrderItemUseCase{Repo: repo, Auth: auth, Almoxarifados: repo}
	hoje := time.Now()
	longe, perto := hoje.AddDate(0, 0, 40).Format("2006-01-02"), hoje.AddDate(0, 0, -20).Format("2006-01-02")
	l1, err := incluir.Execute(ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: po.Code, ItemCode: item, RequestedQty: decimal.NewFromInt(10), UnitPrice: decimal.NewFromInt(3), WarehouseID: &almox, PromisedDate: &longe})
	if err != nil {
		t.Fatal(err)
	}
	l2, err := incluir.Execute(ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: po.Code, ItemCode: item, RequestedQty: decimal.NewFromInt(5), UnitPrice: decimal.NewFromInt(3), WarehouseID: &almox, PromisedDate: &perto})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (&purchase_order_uc.ApprovePurchaseOrderUseCase{Repo: repo, Auth: auth}).Execute(ctx, po.Code); err != nil {
		t.Fatal(err)
	}

	receber := &purchase_order_uc.ReceivePurchaseOrderUseCase{Repo: repo, StockRepo: stockrepo.NewStockRepositorySQLC(pool), Auth: auth, Regras: repo,
		Transacao: func(ctx context.Context, fn func(purchase_order_uc.RecebimentoRepos) error) error {
			tx, err := pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer tx.Rollback(ctx)
			if err := fn(purchase_order_uc.RecebimentoRepos{Pedidos: purchase_order.NewPurchaseOrderRepositoryTx(tx), Estoque: stockrepo.NewStockRepositoryTx(tx)}); err != nil {
				return err
			}
			return tx.Commit(ctx)
		}}
	// Recebe só a SEGUNDA linha (a atrasada, de 5): o IQF tem de julgar o prazo
	// dela (20 dias de atraso), não o da primeira (no prazo).
	rec, err := receber.Execute(ctx, request.ReceivePurchaseOrderDTO{PurchaseOrderCode: po.Code,
		Items: []request.ReceivePurchaseOrderItemDTO{{PurchaseOrderItemCode: l2.Code, Quantity: decimal.NewFromInt(5), WarehouseID: almox}}})
	if err != nil {
		t.Fatal(err)
	}
	var linhaGravada int64
	if err := pool.QueryRow(bg, `SELECT purchase_order_item_code FROM purchase_receipt_lines WHERE stock_movement_id=$1`, rec.Movements[0].ID).Scan(&linhaGravada); err != nil || linhaGravada != l2.Code {
		t.Fatalf("a entrada devia guardar a linha %d do pedido: %d (%v)", l2.Code, linhaGravada, err)
	}

	iqfRepo := procurement.NewIQF(pool)
	fatos, err := iqfRepo.Recebimentos(ctx, []int64{forn}, hoje.AddDate(0, -1, 0), hoje.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(fatos) != 1 || fatos[0].Prometida == nil || fatos[0].Prometida.Format("2006-01-02") != perto {
		t.Fatalf("o IQF devia julgar a data prometida da linha recebida (%s): %+v", perto, fatos)
	}
	d, err := iqfRepo.Detalhe(ctx, fatos[0].Chave)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Itens) != 1 || d.Itens[0].PedidoLinha != l2.Code || d.Itens[0].QtdPedida == nil || !d.Itens[0].QtdPedida.Equal(decimal.NewFromInt(5)) {
		t.Fatalf("o detalhe devia mostrar a linha %d (5 pedidas): %+v", l2.Code, d.Itens)
	}
	if d.Itens[0].LinhaPresumida {
		t.Fatal("linha gravada no recebimento não é presumida")
	}
	_ = l1
}
