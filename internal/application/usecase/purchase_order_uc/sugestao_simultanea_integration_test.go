//go:build integration

package purchase_order_uc_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	itemsupplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item_supplier"
	plannedrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/planned_order"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

type authDaFonte struct {
	authCompras
	empresa int64
}

func (a authDaFonte) EnterpriseID(context.Context) (int64, error) { return a.empresa, nil }

// Duplo clique em "Aprovar sugestão" (VPDC0200, fila do MRP): as duas
// conversões viam a sugestão sem pedido e cada uma gravava o seu.
func TestIntegration_SugestaoDoMRPViraUmPedidoSo(t *testing.T) {
	q, pool := testutil.Queries(t)
	ctx := testutil.TenantContext(t, pool)
	uid := testutil.Actor(t, pool)
	empresa := testutil.EnterpriseID(t, ctx)
	auth := authCompras{uid: uid}

	fornecedor := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id)
		VALUES($1,'Fornecedor sugestão',$2,$3,$4)`, fornecedor, fmt.Sprintf("SUG%d", fornecedor), uid, empresa)
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, ctx, item, uid)
	if _, err := item_supplier_uc.NewItemSupplierUseCase(itemsupplierrepo.New(q, pool), authDaFonte{auth, empresa}).Upsert(ctx, request.UpsertItemPreferredSupplierDTO{
		ItemCode: item, SupplierCode: fornecedor, Ranking: 1, CreatedBy: uid,
	}); err != nil {
		t.Fatal(err)
	}
	var planejada int64
	if err := pool.QueryRow(ctx, `INSERT INTO planned_orders
		(order_number, item_code, quantity, quantity_corrected, order_type, status, demand_type, demand_code, need_date, created_by, enterprise_id, warehouse_code)
		VALUES ($1,$2,8,8,'PURCHASE','PLANNED','INDEPENDENT',0,$3::date,$4,$5,$6) RETURNING code`,
		testutil.UniqueCode(), item, time.Now().AddDate(0, 0, 20), uid, empresa, testutil.NovoAlmoxarifado(t, pool, empresa)).Scan(&planejada); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		pool.Exec(bg, `DELETE FROM purchase_order_items WHERE planned_order_code=$1`, planejada)
		pool.Exec(bg, `DELETE FROM purchase_orders po WHERE po.supplier_code=$1
			AND NOT EXISTS (SELECT 1 FROM purchase_order_items i WHERE i.purchase_order_code=po.code)`, fornecedor)
		pool.Exec(bg, `DELETE FROM planned_orders WHERE code=$1`, planejada)
		pool.Exec(bg, `DELETE FROM item_preferred_suppliers WHERE item_code=$1`, item)
		pool.Exec(bg, `DELETE FROM suppliers WHERE code=$1`, fornecedor)
		pool.Exec(bg, `DELETE FROM items WHERE code=$1`, item)
	})

	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	aprovar := &purchase_order_uc.ApprovePurchaseSuggestionUseCase{
		Planned: plannedrepo.NewPlannedOrderRepositorySQLC(q), Repo: repo, Auth: auth, Almoxarifados: repo,
		SupplierDefaults: supplier_uc.NewSupplierUseCase(supplierrepo.New(q, pool), auth),
	}
	const cliques = 5
	var fila sync.WaitGroup
	aceitos := make([]bool, cliques)
	erros := make([]error, cliques)
	for i := range cliques {
		fila.Add(1)
		go func() {
			defer fila.Done()
			po, err := aprovar.Execute(ctx, request.ApprovePurchaseSuggestionDTO{
				PlannedOrderCode: planejada, SupplierCode: &fornecedor, UnitPrice: decimal.NewFromInt(4),
			})
			aceitos[i], erros[i] = err == nil && po != nil, err
		}()
	}
	fila.Wait()
	n := 0
	for _, a := range aceitos {
		if a {
			n++
		}
	}
	var linhas int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM purchase_order_items WHERE planned_order_code=$1`, planejada).Scan(&linhas); err != nil {
		t.Fatal(err)
	}
	if n != 1 || linhas != 1 {
		t.Fatalf("%d cliques: %d conversões aceitas, %d linhas de pedido; queria 1 e 1 (%v)", cliques, n, linhas, erros)
	}

	// Outra empresa não converte a sugestão desta, nem pelo código.
	_, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {})
	if po, err := aprovar.Execute(b.Ctx, request.ApprovePurchaseSuggestionDTO{
		PlannedOrderCode: planejada, SupplierCode: &fornecedor, UnitPrice: decimal.NewFromInt(4),
	}); err == nil {
		t.Fatalf("a empresa B converteu a sugestão da A no pedido %+v", po)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM purchase_order_items WHERE planned_order_code=$1`, planejada).Scan(&linhas); err != nil || linhas != 1 {
		t.Fatalf("depois da tentativa da empresa B: %d linhas (%v)", linhas, err)
	}
}
