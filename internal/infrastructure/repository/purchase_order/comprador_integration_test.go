//go:build integration

package purchase_order

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O comprador do pedido é gravado, lido e regravado, e só vale funcionário da
// própria empresa (employees é por enterprise_id, o pedido por enterprise_code).
func TestCompradorDoPedidoDeCompra(t *testing.T) {
	_, pool := testutil.Queries(t)
	base := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, id := range []int64{a.ID, b.ID} {
			pool.Exec(base, `DELETE FROM purchase_orders WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`, id)
			pool.Exec(base, `DELETE FROM purchase_order_sequences WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`, id)
			pool.Exec(base, `DELETE FROM suppliers WHERE enterprise_id=$1`, id)
		}
	})
	r := NewPurchaseOrderRepositorySQLC(pool)
	forn := 1_820_000_000 + testutil.UniqueCode()%100_000_000
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,$2,$3,$4,$5)`,
		forn, fmt.Sprintf("FORN %d", forn), fmt.Sprintf("%014d", forn), ator, a.ID)
	comprador, daOutra := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO employees(code,name,created_by,enterprise_id) VALUES($1,'COMPRADORA',$2,$3)`, comprador, ator, a.ID)
	testutil.Exec(t, pool, `INSERT INTO employees(code,name,created_by,enterprise_id) VALUES($1,'DA OUTRA',$2,$3)`, daOutra, ator, b.ID)

	pedido := &entity.PurchaseOrder{EnterpriseCode: a.Code, Status: entity.PurchaseOrderStatusDRAFT, Origin: entity.PurchaseOrderOriginNORMAL,
		EmissionDate: time.Now(), SupplierCode: &forn, CurrencyCode: "BRL", CreatedBy: ator, BuyerEmployeeCode: &daOutra}
	if _, err := r.Create(a.Ctx, pedido); err == nil || !strings.Contains(err.Error(), "não é funcionário desta empresa") {
		t.Fatalf("comprador da empresa B aceito: %v", err)
	}
	pedido.BuyerEmployeeCode = &comprador
	p, err := r.Create(a.Ctx, pedido)
	if err != nil {
		t.Fatal(err)
	}
	lido, err := r.GetByCode(a.Ctx, p.Code)
	if err != nil || lido.BuyerEmployeeCode == nil || *lido.BuyerEmployeeCode != comprador {
		t.Fatalf("comprador não gravado: %+v %v", lido, err)
	}
	lido.BuyerEmployeeCode = nil
	if up, err := r.Update(a.Ctx, lido); err != nil || up.BuyerEmployeeCode != nil {
		t.Fatalf("tirar o comprador: %+v %v", up, err)
	}
	lido.BuyerEmployeeCode = &daOutra
	if _, err := r.Update(a.Ctx, lido); err == nil {
		t.Fatal("update aceitou comprador da outra empresa")
	}
}
