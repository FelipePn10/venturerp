//go:build integration

package mrp_calculation

import (
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	"github.com/shopspring/decimal"
)

// A reserva da demanda independente guarda o código da DEMANDA. Casada com
// sales_orders, ela sumia (ou pegava um pedido qualquer de mesmo número) e o MRP
// descontava do estoque o que já planejava pela demanda: compra em dobro.
func TestReservaDaDemandaIndependenteNaoTiraEstoqueDoMRP(t *testing.T) {
	pool := testutil.Pool(t)
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{
			`DELETE FROM stock_reservations WHERE enterprise_id=$1`, `DELETE FROM independent_demands WHERE enterprise_id=$1`,
			`DELETE FROM stock_balances WHERE enterprise_id=$1`, `DELETE FROM items WHERE enterprise_id=$1`,
			`DELETE FROM warehouse WHERE enterprise_id=$1`,
		} {
			testutil.Exec(t, pool, q, a.ID)
		}
	})
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	item := testutil.UniqueCode()
	demanda := testutil.UniqueCode() // código que não existe em sales_orders
	testutil.Exec(t, pool, `INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id) VALUES($1,($1::bigint)::text,$2,$3,$4)`, item, almox, ator, a.ID)
	testutil.Exec(t, pool, `INSERT INTO stock_balances(enterprise_id,item_code,warehouse_id,mask,quantity,reserved_qty) VALUES($1,$2,$3,'',50,50)`, a.ID, item, almox)
	testutil.Exec(t, pool, `INSERT INTO independent_demands(code,item_code,quantity,demand_date,created_by,enterprise_id) VALUES($1,$2,50,$3::date,$4,$5)`,
		demanda, item, time.Now().AddDate(0, 0, 10), ator, a.ID)
	testutil.Exec(t, pool, `INSERT INTO stock_reservations(enterprise_id,item_code,warehouse_id,quantity,reference_type,reference_code,created_by)
		VALUES($1,$2,$3,50,'DEMANDA_INDEPENDENTE',$4,$5)`, a.ID, item, almox, demanda, ator)

	repo := NewMRPCalculationRepositorySQLC(sqlc.New(pool), pool)
	todos, err := repo.ListAllStockSnapshots(a.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := todos[item]
	if s == nil || !s.SalesReservedQty.Equal(decimal.NewFromInt(50)) || !s.DisponivelParaNecessidade().Equal(decimal.NewFromInt(50)) {
		t.Fatalf("a reserva da demanda é a própria necessidade: os 50 cobrem a demanda. %+v", s)
	}
}
