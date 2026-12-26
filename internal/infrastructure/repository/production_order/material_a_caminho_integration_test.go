//go:build integration

package production_order_test

import (
	"context"
	"testing"
	"time"

	productionrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/production_order"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	"github.com/shopspring/decimal"
)

// Quem espera o material na produção vê o que está a caminho: o saldo dos
// pedidos de compra aprovados (na unidade de estoque) com a primeira chegada
// prevista, e o que já chegou mas está parado na inspeção. Pedido de outra
// empresa, cancelado ou ainda não aprovado não conta.
func TestMaterialACaminhoDaOF(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{
				`DELETE FROM quality_inspection_lots WHERE enterprise_id=$1`,
				`DELETE FROM production_order_materials WHERE enterprise_id=$1`,
				`DELETE FROM production_orders WHERE enterprise_id=$1`,
				`DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1))`,
				`DELETE FROM purchase_orders WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM suppliers WHERE enterprise_id=$1`,
			} {
				_, _ = pool.Exec(bg, q, e.ID)
			}
		}
	})
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	hoje := time.Now()
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	forn := testutil.UniqueCode() % 1_000_000
	must(`INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F CAMINHO','12345678000195',$2,$3)`, forn, uid, a.ID)
	testutil.FonteDeSuprimento(t, pool, item, forn)
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)

	var of int64
	if err := pool.QueryRow(bg, `INSERT INTO production_orders(order_number,item_code,planned_qty,status,start_date,created_by,enterprise_id)
		VALUES($1,$2,1,'RELEASED',$3::date + 10,$4,$5) RETURNING id`, testutil.UniqueCode(), item, hoje, uid, a.ID).Scan(&of); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO production_order_materials(production_order_id,enterprise_id,material_kind,item_code,mask,quantity,attended_quantity,warehouse_id,created_by)
		VALUES($1,$2,'DEMAND',$3,'',20,0,$4,$5)`, of, a.ID, item, almox, uid)

	pedido := func(status string) int64 {
		t.Helper()
		var code int64
		if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,$3,$4,$5) RETURNING code`,
			testutil.UniqueCode()%1_000_000, a.Code, status, forn, uid).Scan(&code); err != nil {
			t.Fatal(err)
		}
		return code
	}
	linha := func(po int64, seq int, pedida, interna, recebida, cancelada int64, dias int, status string) {
		t.Helper()
		must(`INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,internal_qty,received_qty,cancelled_qty,unit_price,total_price,status,delivery_date)
			VALUES($1,$2,$3,$4,$5,$6,$7,1,1,$8,$9::date + $10::int)`, po, seq, item, pedida, interna, recebida, cancelada, status, hoje, dias)
	}
	aprovado := pedido("APPROVED")
	// Caixas de 2: 4 cx pedidas, 1 recebida → 3 cx a caminho = 6 un, daqui a 3 dias.
	linha(aprovado, 1, 4, 8, 1, 0, 3, "PARTIAL")
	// 5 un daqui a 7 dias, 1 cancelada → 4 a caminho.
	linha(aprovado, 2, 5, 5, 0, 1, 7, "OPEN")
	// Outro pedido aprovado, 2 un daqui a 5 dias: soma, mas não é o primeiro.
	linha(pedido("APPROVED"), 1, 2, 2, 0, 0, 5, "OPEN")
	// Não aprovado e cancelado não contam.
	linha(pedido("REQUESTED"), 1, 100, 100, 0, 0, 1, "OPEN")
	linha(pedido("CANCELLED"), 1, 100, 100, 0, 0, 1, "CANCELLED")

	// Já chegou: 3 un no lote de inspeção aberto; o decidido não conta.
	must(`INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,status) VALUES($1,$2,'RECEBIMENTO',$3,3,'ABERTO'),($1,$4,'RECEBIMENTO',$3,9,'CANCELADO')`,
		a.ID, testutil.UniqueCode()%1_000_000, item, testutil.UniqueCode()%1_000_000)
	// A outra empresa com lote do mesmo item é legado cruzado: não vaza.
	testutil.DadoLegadoCruzado(t, pool, "quality_inspection_lots", `INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,status) VALUES($1,$2,'RECEBIMENTO',$3,50,'ABERTO')`,
		b.ID, testutil.UniqueCode()%1_000_000, item)

	repo := productionrepo.NewProductionOrderRepositoryPGX(pool)
	linhas, err := repo.MaterialAvailability(a.Ctx, []int64{of})
	if err != nil {
		t.Fatal(err)
	}
	if len(linhas) != 1 {
		t.Fatalf("linhas = %d", len(linhas))
	}
	l := linhas[0]
	if !l.IncomingPurchase.Equal(decimal.NewFromInt(12)) {
		t.Errorf("a caminho = %s, quer 12 (6 da linha em caixas + 4 da outra + 2 do segundo pedido)", l.IncomingPurchase)
	}
	// A produção sabe de quem cobrar: o número do pedido da primeira chegada.
	var numero int64
	if err := pool.QueryRow(bg, `SELECT order_number FROM purchase_orders WHERE code=$1`, aprovado).Scan(&numero); err != nil {
		t.Fatal(err)
	}
	if l.NextArrivalOrder == nil || *l.NextArrivalOrder != numero {
		t.Errorf("pedido da próxima chegada = %v, quer %d", l.NextArrivalOrder, numero)
	}
	if l.NextArrival == nil || l.NextArrival.Format("2006-01-02") != hoje.AddDate(0, 0, 3).Format("2006-01-02") {
		t.Errorf("próxima chegada = %v, quer daqui a 3 dias", l.NextArrival)
	}
	if !l.InInspection.Equal(decimal.NewFromInt(3)) {
		t.Errorf("na inspeção = %s, quer 3", l.InInspection)
	}
}
