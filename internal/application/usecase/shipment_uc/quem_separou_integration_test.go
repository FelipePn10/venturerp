//go:build integration

// Quem separou e quem conferiu o romaneio (função Conferente / separador): o
// funcionário tem de ser desta empresa e ativo; funcionário da outra empresa é
// recusado e a etapa inteira volta atrás (nada de romaneio separado sem reserva).
//
//	TEST_DATABASE_URL=... go test -tags=integration -run QuemSeparou ./internal/application/usecase/shipment_uc/
package shipment_uc_test

import (
	"context"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/shipment_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/shipment/repository"
	shipmentpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/shipment"
	stockpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func TestQuemSeparouEConferiuORomaneio(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	u := testutil.UniqueCode()
	var deposito int64
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, q := range []string{
			`DELETE FROM stock_reservations WHERE enterprise_id=$1`, `DELETE FROM stock_balances WHERE enterprise_id=$1`,
			`DELETE FROM shipment_events WHERE shipment_id IN (SELECT id FROM shipments WHERE enterprise_id=$1)`,
			`DELETE FROM shipment_items WHERE shipment_id IN (SELECT id FROM shipments WHERE enterprise_id=$1)`,
			`DELETE FROM shipments WHERE enterprise_id=$1`, `DELETE FROM employees WHERE enterprise_id=$1`,
		} {
			for _, e := range []int64{a.ID, b.ID} {
				_, _ = pool.Exec(bg, q, e)
			}
		}
		_, _ = pool.Exec(bg, `DELETE FROM items WHERE code=$1`, u)
		_, _ = pool.Exec(bg, `DELETE FROM warehouse WHERE id=$1`, deposito)
	})
	deposito = testutil.NovoAlmoxarifado(t, pool, a.ID)
	testutil.Exec(t, pool, `INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id) VALUES($1,($1::bigint)::text,$4,$2,$3)`, u, ator, a.ID, deposito)
	testutil.Exec(t, pool, `INSERT INTO stock_balances(item_code,warehouse_id,quantity,reserved_qty,enterprise_id) VALUES($1,$3,50,0,$2)`, u, a.ID, deposito)
	pessoa := func(empresa int64, situacao string) int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO employees(code,name,created_by,enterprise_id,situation) VALUES($1,'CONFERENTE',$2,$3,$4) RETURNING id`,
			testutil.UniqueCode(), ator, empresa, situacao).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	separador, conferente, inativo, daOutra := pessoa(a.ID, "ACTIVE"), pessoa(a.ID, "ACTIVE"), pessoa(a.ID, "INACTIVE"), pessoa(b.ID, "ACTIVE")

	uc := &shipment_uc.ShipmentUseCase{
		Repo:  shipmentpg.NewShipmentRepositoryPG(pool),
		Stock: stockpg.NewStockRepositorySQLC(pool),
		Transacao: func(ctx context.Context, fn func(shipment_uc.RomaneioRepos) error) error {
			tx, err := pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback(ctx) }()
			var romaneios repository.ShipmentRepository = shipmentpg.NewShipmentRepositoryTx(tx)
			if err := fn(shipment_uc.RomaneioRepos{Romaneios: romaneios, Estoque: stockpg.NewStockRepositoryTx(tx)}); err != nil {
				return err
			}
			return tx.Commit(ctx)
		},
	}
	criado, err := uc.Create(a.Ctx, shipment_uc.CreateShipmentInput{CreatedBy: ator})
	if err != nil {
		t.Fatal(err)
	}
	item, err := uc.AddItem(a.Ctx, shipment_uc.AddShipmentItemInput{ShipmentCode: criado.Code, Sequence: 1, ItemCode: u, WarehouseID: &deposito, Quantity: decimal.NewFromFloat(4)})
	if err != nil {
		t.Fatal(err)
	}
	estado := func() (status string, sep, conf *int64, reservas int) {
		t.Helper()
		if err := pool.QueryRow(bg, `SELECT status, separator_employee_id, checker_employee_id,
		       (SELECT count(*) FROM stock_reservations r WHERE r.enterprise_id=s.enterprise_id AND r.reference_type='SHIPMENT' AND r.reference_code=s.code AND r.status='ACTIVE')
		  FROM shipments s WHERE code=$1 AND enterprise_id=$2`, criado.Code, a.ID).Scan(&status, &sep, &conf, &reservas); err != nil {
			t.Fatal(err)
		}
		return
	}

	for nome, quem := range map[string]int64{"da outra empresa": daOutra, "inativo": inativo} {
		if err := uc.SeparateBy(a.Ctx, criado.Code, ator, &quem); err == nil || !strings.Contains(err.Error(), "não encontrado entre os ativos") {
			t.Fatalf("separador %s: %v", nome, err)
		}
		if st, sep, _, res := estado(); st != "OPEN" || sep != nil || res != 0 {
			t.Fatalf("separador %s recusado tem de desfazer tudo: %s %v reservas=%d", nome, st, sep, res)
		}
	}
	if err := uc.SeparateBy(a.Ctx, criado.Code, ator, &separador); err != nil {
		t.Fatal(err)
	}
	if err := uc.ConferItem(a.Ctx, criado.Code, item.ID, decimal.NewFromFloat(4)); err != nil {
		t.Fatal(err)
	}
	if err := uc.ConferBy(a.Ctx, criado.Code, ator, &conferente); err != nil {
		t.Fatal(err)
	}
	st, sep, conf, res := estado()
	if st != "CONFERRED" || sep == nil || *sep != separador || conf == nil || *conf != conferente || res != 1 {
		t.Fatalf("esperado conferido com separador %d e conferente %d: %s %v %v reservas=%d", separador, conferente, st, sep, conf, res)
	}
	r, err := uc.Get(a.Ctx, criado.Code)
	if err != nil {
		t.Fatal(err)
	}
	if r.SeparatorEmployeeID == nil || *r.SeparatorEmployeeID != separador || r.CheckerEmployeeID == nil || *r.CheckerEmployeeID != conferente {
		t.Fatalf("resposta sem quem separou/conferiu: %+v %+v", r.SeparatorEmployeeID, r.CheckerEmployeeID)
	}
	// B não enxerga nem mexe no romaneio de A.
	if _, err := uc.Get(b.Ctx, criado.Code); err == nil {
		t.Fatal("empresa B leu o romaneio de A")
	}
}
