//go:build integration

package cost_uc_test

import (
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/cost_uc"
	scentity "github.com/FelipePn10/panossoerp/internal/domain/standard_cost/entity"
	standardCostRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/standard_cost"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Rolls up a parent whose BOM has a normal input, a by-product (credit) and a
// fixed-quantity component (amortized over the reference lot):
//
//	material = A(10)×2  +  C(5)×(10÷lot 10)  −  B(8)×1  = 20 + 5 − 8 = 17
func TestIntegration_CostRollup_CoproductAndFixedQty(t *testing.T) {
	q, pool := testutil.Queries(t)
	scRepo := standardCostRepo.New(q, pool)
	uc := cost_uc.New(scRepo)
	ctx := testutil.TenantContext(t, pool)
	uid := uuid.New()

	p := testutil.UniqueCode() // parent (manufactured)
	a := testutil.UniqueCode() // normal input
	b := testutil.UniqueCode() // by-product (output)
	c := testutil.UniqueCode() // fixed-qty component
	for _, code := range []int64{p, a, b, c} {
		testutil.SeedItem(t, pool, ctx, code, uid)
	}
	defer testutil.Exec(t, pool, "DELETE FROM items WHERE code IN ($1,$2,$3,$4)", p, a, b, c)

	// BOM: P → A (2, normal), B (1, co-product), C (10, fixed).
	testutil.Exec(t, pool, "INSERT INTO item_structures (parent_code, child_code, quantity, sequence, created_by) VALUES ($1,$2,2,1,$3)", p, a, uid)
	testutil.Exec(t, pool, "INSERT INTO item_structures (parent_code, child_code, quantity, sequence, is_coproduct, created_by) VALUES ($1,$2,1,2,TRUE,$3)", p, b, uid)
	testutil.Exec(t, pool, "INSERT INTO item_structures (parent_code, child_code, quantity, sequence, is_fixed_qty, created_by) VALUES ($1,$2,10,3,TRUE,$3)", p, c, uid)
	defer testutil.Exec(t, pool, "DELETE FROM item_structures WHERE parent_code = $1", p)

	// Purchase costs for the leaves.
	for code, cost := range map[int64]float64{a: 10, b: 8, c: 5} {
		if _, err := scRepo.UpsertItemPurchaseCost(ctx, &scentity.ItemPurchaseCost{ItemCode: code, UnitCost: decimal.NewFromFloat(cost), Currency: "BRL", UpdatedBy: uid}); err != nil {
			t.Fatalf("UpsertItemPurchaseCost(%d): %v", code, err)
		}
	}
	defer testutil.Exec(t, pool, "DELETE FROM item_purchase_costs WHERE item_code IN ($1,$2,$3)", a, b, c)
	defer testutil.Exec(t, pool, "DELETE FROM item_standard_costs WHERE item_code = $1", p)
	defer testutil.Exec(t, pool, "DELETE FROM cost_rollup_log WHERE item_code = $1", p)

	res, err := uc.RollUp(ctx, request.CostRollupDTO{ItemCode: p, LotSize: decimal.NewFromFloat(10), CalculatedBy: uid.String()})
	if err != nil {
		t.Fatalf("RollUp: %v", err)
	}
	if math.Abs(res.MaterialCost-17) > 0.01 {
		t.Fatalf("material_cost = %.4f, want 17 (20 + 5 − 8 by-product credit)", res.MaterialCost)
	}
	t.Logf("material_cost=%.2f — by-product credit + fixed-qty amortization OK", res.MaterialCost)
}

// QA-034: a linha da máscara substitui a genérica do mesmo componente, e linha
// vencida não entra no custo.
func TestIntegration_FilhosDoCustoRespeitamMascaraEVigencia(t *testing.T) {
	q, pool := testutil.Queries(t)
	scRepo := standardCostRepo.New(q, pool)
	ctx := testutil.TenantContext(t, pool)
	uid := uuid.New()
	p, a, b, c := testutil.UniqueCode(), testutil.UniqueCode(), testutil.UniqueCode(), testutil.UniqueCode()
	for _, code := range []int64{p, a, b, c} {
		testutil.SeedItem(t, pool, ctx, code, uid)
	}
	defer testutil.Exec(t, pool, "DELETE FROM items WHERE code IN ($1,$2,$3,$4)", p, a, b, c)
	testutil.Exec(t, pool, "INSERT INTO item_structures (parent_code, child_code, quantity, sequence, created_by) VALUES ($1,$2,2,1,$3)", p, a, uid)
	testutil.Exec(t, pool, "INSERT INTO item_structures (parent_code, child_code, quantity, sequence, parent_mask, created_by) VALUES ($1,$2,3,2,'M',$3)", p, a, uid)
	testutil.Exec(t, pool, "INSERT INTO item_structures (parent_code, child_code, quantity, sequence, start_date, end_date, created_by) VALUES ($1,$2,1,3,'2020-01-01','2020-12-31',$3)", p, b, uid)
	// C tem linha genérica (vale) e linha da máscara vencida: a genérica continua.
	testutil.Exec(t, pool, "INSERT INTO item_structures (parent_code, child_code, quantity, sequence, created_by) VALUES ($1,$2,4,4,$3)", p, c, uid)
	testutil.Exec(t, pool, "INSERT INTO item_structures (parent_code, child_code, quantity, sequence, parent_mask, start_date, end_date, created_by) VALUES ($1,$2,9,5,'M','2020-01-01','2020-12-31',$3)", p, c, uid)
	defer testutil.Exec(t, pool, "DELETE FROM item_structures WHERE parent_code = $1", p)

	filhos, err := scRepo.GetDirectChildren(ctx, p, "M")
	if err != nil {
		t.Fatal(err)
	}
	qtd := map[int64]string{}
	for _, f := range filhos {
		qtd[f.ChildCode] += f.Quantity.String() + " "
	}
	if len(filhos) != 2 || qtd[a] != "3 " || qtd[c] != "4 " {
		t.Fatalf("esperava A com 3 (linha da máscara) e C com 4 (genérica; a da máscara venceu), veio %v", qtd)
	}
}
