//go:build integration

package quality_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Migração 550 (auditoria de QA de 14/12/2026): o banco recusa referência a
// cadastro de outra empresa onde não há chave estrangeira que confira.
// Tudo numa transação desfeita no fim; cada tentativa num savepoint.
func TestConferenciaDeEmpresa550(t *testing.T) {
	pool := testutil.Pool(t)
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {})
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := tx.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	tenta := func(nome, sql string, args ...any) error {
		t.Helper()
		sp, err := tx.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = sp.Exec(ctx, sql, args...)
		if err != nil {
			_ = sp.Rollback(ctx)
			return err
		}
		return sp.Commit(ctx)
	}
	recusa := func(nome, sql string, args ...any) {
		t.Helper()
		var pg *pgconn.PgError
		if err := tenta(nome, sql, args...); !errors.As(err, &pg) || pg.Code != "23503" {
			t.Errorf("%s: esperava recusa 23503, veio %v", nome, err)
		}
	}
	aceita := func(nome, sql string, args ...any) {
		t.Helper()
		if err := tenta(nome, sql, args...); err != nil {
			t.Errorf("%s: recusou o da própria empresa: %v", nome, err)
		}
	}
	maquina := func(e int64) int64 {
		tipo := id(`INSERT INTO machine_types(code,name,type,requires_operator,created_by,enterprise_id) VALUES($1,'CT','CUT',false,$2,$3) RETURNING code`, testutil.UniqueCode(), ator, e)
		return id(`INSERT INTO machines(code,name,created_by,machine_type_code,enterprise_id,efficiency_rate) VALUES($1,'Serra',$2,$3,$4,1) RETURNING id`, testutil.UniqueCode(), ator, tipo, e)
	}
	ordem := func(maq int64) int64 {
		plano := id(`INSERT INTO maintenance_plans(machine_id,description,created_by) VALUES($1,'Lubrificar',$2) RETURNING id`, maq, ator)
		return id(`INSERT INTO maintenance_orders(plan_id,scheduled_date) VALUES($1,$2::date) RETURNING id`, plano, time.Now())
	}
	maqA, maqB := maquina(a.ID), maquina(b.ID)
	ordemA, ordemB := ordem(maqA), ordem(maqB)
	parada := `INSERT INTO machine_downtimes(enterprise_id,machine_id,starts_at,downtime_type,reason,maintenance_order_id) VALUES($1,$2,now(),'MAINTENANCE','x',$3)`
	recusa("parada com ordem de manutenção de B", parada, a.ID, maqA, ordemB)
	aceita("parada com ordem da própria empresa", parada, a.ID, maqA, ordemA)
	recusa("ordem de manutenção com máquina de B no plano de A",
		`UPDATE maintenance_orders SET machine_id=$1 WHERE id=$2`, maqB, ordemA)

	planoB := id(`INSERT INTO plano_contas(codigo,descricao,tipo,natureza,enterprise_id) VALUES($1,'B','A','C',$2) RETURNING id`, uuid.NewString()[:12], b.ID)
	recusa("título a receber com plano de contas de B",
		`INSERT INTO contas_receber(data_emissao,data_vencimento,valor_bruto,criado_por,enterprise_id,plano_contas_id) VALUES(now(),now(),10,$1,$2,$3)`, ator, a.ID, planoB)

	deposito := func(e int64) int64 {
		return id(`INSERT INTO warehouse(code,description,created_by,location,type,disposition,reservations_allowed,enterprise_id) VALUES($1,'D',$2,'INTERNO','NORMAL',TRUE,TRUE,$3) RETURNING id`,
			uuid.NewString()[:8], ator, e)
	}
	depA, depB := deposito(a.ID), deposito(b.ID)
	roteiro := `INSERT INTO receiving_inspection_routes(enterprise_code,basis,classification_code,inspection_warehouse_id) VALUES($1,'CLASSIFICATION','99',$2)`
	recusa("roteiro de recebimento com depósito de B", roteiro, a.Code, depB)
	aceita("roteiro de recebimento com depósito da própria empresa", roteiro, a.Code, depA)
}
