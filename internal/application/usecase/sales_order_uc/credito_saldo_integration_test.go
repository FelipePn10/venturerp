//go:build integration

package sales_order_uc_test

import (
	"context"
	"testing"

	appsecurity "github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/sales_order_uc"
	customerpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/customer"
	financialpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	salesorderpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/sales_order"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

// QA-035: pedido de 40 com metade já faturada deve 20 ao limite, não 40. Com
// limite 25 ele passa; antes a capa inteira contava e o pedido era bloqueado.
func TestCreditoDoPedidoContaSoOSaldoAFaturar(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	bg := context.Background()
	empresaCode := testutil.UniqueCode() % 1_000_000
	var empresaID, pedido int64
	if err := pool.QueryRow(bg, `INSERT INTO enterprise(code,name) VALUES($1,'Crédito pelo saldo') RETURNING id`, empresaCode).Scan(&empresaID); err != nil {
		t.Fatal(err)
	}
	cliente, item := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO customers(code,name,document_number,credit_limit,created_by,enterprise_id) VALUES($1,'CLIENTE','12345678000195',25,$2,$3)`, cliente, actor, empresaID)
	testutil.Exec(t, pool, `INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id) VALUES($1,($1::bigint)::text,5,$2,$3)`, item, actor, empresaID)
	if err := pool.QueryRow(bg, `INSERT INTO sales_orders(order_number,enterprise_code,status,customer_code,total_net,created_by) VALUES(1,$1,'P',$2,40,$3) RETURNING code`, empresaCode, cliente, actor).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO sales_order_items(sales_order_code,sequence,item_code,requested_qty,attended_qty,unit_price,total_net,warehouse_code) VALUES($1,1,$2,4,2,10,40,5)`, pedido, item)
	t.Cleanup(func() {
		testutil.Exec(t, pool, `DELETE FROM sales_order_events WHERE sales_order_code=$1`, pedido)
		testutil.Exec(t, pool, `DELETE FROM sales_order_items WHERE sales_order_code=$1`, pedido)
		testutil.Exec(t, pool, `DELETE FROM sales_orders WHERE code=$1`, pedido)
		testutil.Exec(t, pool, `DELETE FROM customers WHERE enterprise_id=$1`, empresaID)
		testutil.Exec(t, pool, `DELETE FROM items WHERE code=$1`, item)
		testutil.Exec(t, pool, `DELETE FROM enterprise WHERE id=$1`, empresaID)
	})
	ctx := context.WithValue(bg, contextkey.UserKey, &appsecurity.AuthUser{ID: actor.String(), Role: "ADMIN", EnterpriseID: empresaID, EnterpriseCode: empresaCode})
	q, _ := testutil.Queries(t)
	repo := salesorderpg.NewSalesOrderRepositorySQLC(q)
	c := &sales_order_uc.CreditChecker{SalesRepo: repo, CustomerRepo: customerpg.New(q, pool), FinancialRepo: financialpg.NewFinancialRepositoryPG(pool)}
	ok, err := c.Check(ctx, pedido, repo)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("saldo de 20 cabe no limite de 25, mas o pedido foi bloqueado")
	}
}
