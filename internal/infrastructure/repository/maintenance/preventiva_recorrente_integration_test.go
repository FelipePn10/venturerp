//go:build integration

package maintenance_test

import (
	"context"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/maintenance_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	maintenance "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/maintenance"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-077: concluída a 1ª ordem, o plano anda e a próxima é gerada; transição
// inválida e conclusão sem horas são recusadas; duas gerações ao mesmo tempo
// não duplicam a ordem.
func TestPreventivaRecorrente(t *testing.T) {
	pool := testutil.Pool(t)
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(context.Background(), `DELETE FROM maintenance_orders WHERE plan_id IN (SELECT p.id FROM maintenance_plans p JOIN machines m ON m.id=p.machine_id WHERE m.enterprise_id=$1)`, a.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM maintenance_plans WHERE machine_id IN (SELECT id FROM machines WHERE enterprise_id=$1)`, a.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM machines WHERE enterprise_id=$1`, a.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM machine_types WHERE enterprise_id=$1`, a.ID)
	})
	ctx := a.Ctx
	var tipo, maquina int64
	tipo = testutil.UniqueCode()
	if _, err := pool.Exec(ctx, `INSERT INTO machine_types(code,name,type,created_by,enterprise_id) VALUES($1,'CT','CUT',$2,$3)`, tipo, ator, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO machines(code,name,machine_type_code,efficiency_rate,created_by,enterprise_id) VALUES($1,'Torno',$2,1,$3,$4) RETURNING id`,
		testutil.UniqueCode(), tipo, ator, a.ID).Scan(&maquina); err != nil {
		t.Fatal(err)
	}
	uc := maintenance_uc.New(maintenance.New(sqlc.New(pool), pool), &auth.AuthService{})
	plano, err := uc.CreatePlan(ctx, maintenance_uc.CreatePlanDTO{MachineID: maquina, Description: "Lubrificar", Frequency: "WEEKLY", FrequencyDays: 7, EstimatedHours: 2})
	if err != nil {
		t.Fatal(err)
	}
	// O plano nasce com a próxima em 7 dias: gera a 1ª.
	if n, err := uc.GenerateOrders(ctx, 30); err != nil || n != 1 {
		t.Fatalf("1ª geração: %d %v", n, err)
	}
	if n, _ := uc.GenerateOrders(ctx, 30); n != 0 {
		t.Fatalf("gerou de novo a mesma ordem: %d", n)
	}
	ordens, _ := uc.ListOrdersByPlan(ctx, plano.ID)
	ordem := ordens[0].ID
	if _, err := uc.AdvanceOrder(ctx, maintenance_uc.AdvanceOrderDTO{OrderID: ordem, Status: "DONE"}); err == nil {
		t.Fatal("concluiu sem horas")
	}
	if _, err := uc.AdvanceOrder(ctx, maintenance_uc.AdvanceOrderDTO{OrderID: ordem, Status: "XYZ"}); err == nil {
		t.Fatal("aceitou situação inexistente")
	}
	h := 2.5
	nota := "troca do óleo"
	if _, err := uc.AdvanceOrder(ctx, maintenance_uc.AdvanceOrderDTO{OrderID: ordem, Status: "DONE", ActualHours: &h, Notes: &nota}); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.AdvanceOrder(ctx, maintenance_uc.AdvanceOrderDTO{OrderID: ordem, Status: "PLANNED"}); err == nil {
		t.Fatal("reabriu ordem concluída")
	}
	var proxima time.Time
	_ = pool.QueryRow(ctx, `SELECT next_scheduled_at FROM maintenance_plans WHERE id=$1`, plano.ID).Scan(&proxima)
	if d := time.Until(proxima); d < 13*24*time.Hour || d > 15*24*time.Hour {
		t.Fatalf("próxima preventiva em %s, quer ~14 dias (programada + 7)", d)
	}
	if n, err := uc.GenerateOrders(ctx, 30); err != nil || n != 1 {
		t.Fatalf("2ª ocorrência não foi gerada: %d %v", n, err)
	}
}
