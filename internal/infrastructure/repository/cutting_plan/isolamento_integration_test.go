//go:build integration

package cutting_plan

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/cutting_plan/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/enums/types"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	"github.com/google/uuid"
)

// A empresa B não lê, não lista, não altera e não apaga o plano de corte da A,
// nem as peças, barras e rateios por OP pendurados nele.
func TestPlanoDeCorteIsolaEmpresas(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {})
	repo := New(sqlc.New(pool), pool)

	code, err := repo.NextPlanCode(a.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	plano, err := repo.CreatePlan(a.Ctx, &entity.CuttingPlan{Code: code, CutType: entity.CutTypeLinear1D, Source: entity.SourceManual, MaterialItemCode: testutil.UniqueCode(), StockUoM: types.UN, UoMFactor: 1, CreatedBy: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	peca, err := repo.AddPart(a.Ctx, &entity.CuttingPlanPart{PlanID: plano.ID, Label: "Peça", LengthMM: 100, Quantity: 1})
	if err != nil {
		t.Fatal(err)
	}
	barra, err := repo.AddStockPiece(a.Ctx, &entity.CuttingStockPiece{PlanID: plano.ID, LengthMM: 6000, Quantity: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceOrderCosts(a.Ctx, plano.ID, []*entity.CuttingPlanOrderCost{{OrderRef: "OF-1", DemandMeasure: 100, AllocatedCost: 10}}); err != nil {
		t.Fatal(err)
	}

	if _, err := repo.GetPlanByID(b.Ctx, plano.ID); err == nil {
		t.Fatal("B leu o plano da A")
	}
	planos, err := repo.ListPlans(b.Ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range planos {
		if p.ID == plano.ID {
			t.Fatal("B listou o plano da A")
		}
	}
	if pecas, _ := repo.ListParts(b.Ctx, plano.ID); len(pecas) != 0 {
		t.Fatal("B listou as peças da A")
	}
	if barras, _ := repo.ListStockPieces(b.Ctx, plano.ID); len(barras) != 0 {
		t.Fatal("B listou as barras da A")
	}
	if custos, _ := repo.ListOrderCosts(b.Ctx, plano.ID); len(custos) != 0 {
		t.Fatal("B listou o rateio da A")
	}
	if _, err := repo.AddPart(b.Ctx, &entity.CuttingPlanPart{PlanID: plano.ID, Label: "Intrusa", LengthMM: 50, Quantity: 1}); err == nil {
		t.Fatal("B pendurou peça no plano da A")
	}
	if _, err := repo.AddStockPiece(b.Ctx, &entity.CuttingStockPiece{PlanID: plano.ID, LengthMM: 3000, Quantity: 1}); err == nil {
		t.Fatal("B pendurou barra no plano da A")
	}
	var intrusas int
	if err := pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM cutting_plan_parts WHERE plan_id=$1 AND enterprise_id=$2)
		+ (SELECT count(*) FROM cutting_stock_pieces WHERE plan_id=$1 AND enterprise_id=$2)`, plano.ID, b.ID).Scan(&intrusas); err != nil || intrusas != 0 {
		t.Fatalf("ficaram %d linha(s) da B no plano da A (%v)", intrusas, err)
	}
	if err := repo.ReplaceOrderCosts(b.Ctx, plano.ID, []*entity.CuttingPlanOrderCost{{OrderRef: "OF-B", DemandMeasure: 1, AllocatedCost: 1}}); err == nil {
		t.Fatal("B gravou rateio no plano da A")
	}

	_ = repo.RemovePart(b.Ctx, peca.ID)
	_ = repo.RemoveStockPiece(b.Ctx, barra.ID)
	_ = repo.UpdatePlanResult(b.Ctx, &entity.CuttingPlan{ID: plano.ID, Status: entity.PlanStatusReleased})
	_ = repo.DeletePlan(b.Ctx, plano.ID)

	depois, err := repo.GetPlanByID(a.Ctx, plano.ID)
	if err != nil {
		t.Fatalf("B apagou o plano da A: %v", err)
	}
	if depois.Status == entity.PlanStatusReleased {
		t.Fatal("B alterou o plano da A")
	}
	if pecas, _ := repo.ListParts(a.Ctx, plano.ID); len(pecas) != 1 {
		t.Fatalf("peças da A: %d", len(pecas))
	}
	if barras, _ := repo.ListStockPieces(a.Ctx, plano.ID); len(barras) != 1 {
		t.Fatalf("barras da A: %d", len(barras))
	}
	if custos, _ := repo.ListOrderCosts(a.Ctx, plano.ID); len(custos) != 1 || custos[0].OrderRef != "OF-1" {
		t.Fatalf("rateio da A: %+v", custos)
	}
}
