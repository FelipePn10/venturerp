//go:build integration

package purchase_order_uc_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/supplier_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O bloqueio do fornecedor com abrangência PEDIDO (ou TUDO) impede comprar
// dele: criar pedido, trocar o fornecedor da capa e aprovar um pedido que já
// existia. Bloqueio só de RECEBIMENTO ou de PAGAMENTO não impede o pedido.
func TestBloqueioDoFornecedorImpedePedido(t *testing.T) {
	q, pool := testutil.Queries(t)
	ctx := testutil.TenantContext(t, pool)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	empresa := testutil.EnterpriseID(t, ctx)

	codigos := map[string]int64{}
	for _, escopo := range []string{"LIVRE", "PEDIDO", "TUDO", "RECEBIMENTO", "PAGAMENTO"} {
		code := testutil.UniqueCode()
		codigos[escopo] = code
		bloqueado := escopo != "LIVRE"
		esc := escopo
		if !bloqueado {
			esc = "TUDO"
		}
		testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id,blocked,block_reason,block_scope)
			VALUES($1,$2,$3,$4,$5,$6,CASE WHEN $6 THEN 'nota fiscal irregular' END,$7)`,
			code, "Fornecedor "+escopo, fmt.Sprintf("BLQ%d", code), uid, empresa, bloqueado, esc)
	}
	var pedidos []int64
	t.Cleanup(func() {
		pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code = ANY($1)`, pedidos)
		pool.Exec(bg, `DELETE FROM purchase_orders WHERE code = ANY($1)`, pedidos)
		for _, c := range codigos {
			pool.Exec(bg, `DELETE FROM suppliers WHERE code=$1`, c)
		}
	})

	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	auth := authCompras{uid: uid}
	supUC := supplier_uc.NewSupplierUseCase(supplierrepo.New(q, pool), auth)
	criar := &purchase_order_uc.CreatePurchaseOrderUseCase{Repo: repo, Auth: auth, SupplierDefaults: supUC, Almoxarifados: repo}
	alterar := &purchase_order_uc.UpdatePurchaseOrderUseCase{Repo: repo, Auth: auth, SupplierDefaults: supUC}

	for _, escopo := range []string{"PEDIDO", "TUDO"} {
		f := codigos[escopo]
		out, err := criar.Execute(ctx, request.CreatePurchaseOrderDTO{SupplierCode: &f})
		if err == nil {
			pedidos = append(pedidos, out.Code)
			t.Fatalf("bloqueio %s: criar aceitou o pedido %d", escopo, out.Code)
		}
		if !strings.Contains(err.Error(), "bloqueado para compras") || !strings.Contains(err.Error(), "nota fiscal irregular") {
			t.Fatalf("bloqueio %s: mensagem sem o motivo: %q", escopo, err.Error())
		}
	}
	for _, escopo := range []string{"LIVRE", "RECEBIMENTO", "PAGAMENTO"} {
		f := codigos[escopo]
		out, err := criar.Execute(ctx, request.CreatePurchaseOrderDTO{SupplierCode: &f})
		if err != nil {
			t.Fatalf("bloqueio %s não impede pedido, mas criar recusou: %v", escopo, err)
		}
		pedidos = append(pedidos, out.Code)
	}

	// Trocar o fornecedor da capa por um bloqueado para pedido.
	livre := codigos["LIVRE"]
	po, err := criar.Execute(ctx, request.CreatePurchaseOrderDTO{SupplierCode: &livre})
	if err != nil {
		t.Fatal(err)
	}
	pedidos = append(pedidos, po.Code)
	bloq := codigos["PEDIDO"]
	if _, err := alterar.Execute(ctx, request.UpdatePurchaseOrderDTO{Code: po.Code, SupplierCode: &bloq}); err == nil || !strings.Contains(err.Error(), "bloqueado para compras") {
		t.Fatalf("alterar para fornecedor bloqueado: err=%v", err)
	}

	// Pedido feito antes do bloqueio não é aprovado depois dele.
	var almox int64
	if err := pool.QueryRow(bg, `INSERT INTO warehouse(code,description,created_by,location,type,disposition,reservations_allowed,enterprise_id) VALUES($1,'Almox bloqueio',$2,'INTERNO','NORMAL',TRUE,TRUE,$3) RETURNING id`,
		"BQ-"+uuid.NewString()[:8], uid, empresa).Scan(&almox); err != nil {
		t.Fatal(err)
	}
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, ctx, item, uid)
	testutil.Exec(t, pool, `UPDATE items SET supplies_warehouse_code=$2 WHERE code=$1`, item, almox)
	testutil.FonteDeSuprimento(t, pool, item, livre)
	t.Cleanup(func() {
		pool.Exec(bg, `DELETE FROM items WHERE code=$1`, item)
		pool.Exec(bg, `DELETE FROM warehouse WHERE id=$1`, almox)
	})
	incluir := &purchase_order_uc.AddPurchaseOrderItemUseCase{Repo: repo, Auth: auth, Almoxarifados: repo}
	if _, err := incluir.Execute(ctx, request.CreatePurchaseOrderItemDTO{PurchaseOrderCode: po.Code, ItemCode: item, RequestedQty: decimal.NewFromInt(1), UnitPrice: decimal.NewFromInt(10)}); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `UPDATE suppliers SET blocked=TRUE, block_reason='auditoria', block_scope='PEDIDO' WHERE code=$1`, livre)
	aprovar := &purchase_order_uc.ApprovePurchaseOrderUseCase{Repo: repo, Auth: auth, SupplierDefaults: supUC}
	if _, err := aprovar.Execute(ctx, po.Code); err == nil || !strings.Contains(err.Error(), "bloqueado para compras") {
		t.Fatalf("aprovar pedido de fornecedor bloqueado: err=%v", err)
	}
	testutil.Exec(t, pool, `UPDATE suppliers SET block_scope='PAGAMENTO' WHERE code=$1`, livre)
	if out, err := aprovar.Execute(ctx, po.Code); err != nil || !out.Approved {
		t.Fatalf("bloqueio só de pagamento não impede aprovar: out=%+v err=%v", out, err)
	}
}
