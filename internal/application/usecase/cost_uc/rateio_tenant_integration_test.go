//go:build integration

package cost_uc_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	abentity "github.com/FelipePn10/panossoerp/internal/domain/allocation_base/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	scentity "github.com/FelipePn10/panossoerp/internal/domain/standard_cost/entity"
	allocationpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/allocation_base"
	standardCostRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/standard_cost"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-037: a empresa B não grava base de rateio, regra de rateio nem tarifa de
// centro de trabalho apontando cadastro da empresa A — e a base recusada não
// fica gravada pela metade.
func TestRateioNaoApontaCadastroDeOutraEmpresa(t *testing.T) {
	q, pool := testutil.Queries(t)
	actor := testutil.Actor(t, pool)
	baseCode := int32(testutil.UniqueCode() % 2_000_000_000)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `DELETE FROM allocation_bases WHERE code=$1`, baseCode)
		for _, e := range []int64{a.ID, b.ID} {
			testutil.Exec(t, pool, `DELETE FROM cost_overhead_rules WHERE enterprise_id=$1`, e)
			testutil.Exec(t, pool, `DELETE FROM work_center_costs WHERE enterprise_id=$1`, e)
			testutil.Exec(t, pool, `DELETE FROM cost_centers WHERE enterprise_id=$1`, e)
			testutil.Exec(t, pool, `DELETE FROM plano_contas WHERE enterprise_id=$1`, e)
			testutil.Exec(t, pool, `DELETE FROM machine_types WHERE enterprise_id=$1`, e)
		}
	})
	var ccA, contaA, ctA int64
	ccCode := int32(testutil.UniqueCode() % 2_000_000_000)
	if err := pool.QueryRow(a.Ctx, `INSERT INTO cost_centers (code, description, type, start_date, created_by, enterprise_id) VALUES ($1,'CC A','PRODUCTIVE',CURRENT_DATE,$2,$3) RETURNING id`, ccCode, actor, a.ID).Scan(&ccA); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(a.Ctx, `INSERT INTO plano_contas(codigo,descricao,tipo,natureza,enterprise_id) VALUES($1,'CONTA A','A','D',$2) RETURNING id`, uuid.NewString()[:12], a.ID).Scan(&contaA); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(a.Ctx, `INSERT INTO machine_types (code,name,type,requires_operator,created_by,enterprise_id) VALUES ($1,'CT A','CUT',false,$2,$3) RETURNING id`, testutil.UniqueCode(), actor, a.ID).Scan(&ctA); err != nil {
		t.Fatal(err)
	}
	naoAchou := func(err error) bool { return errors.As(err, new(*domainerr.NotFoundError)) }

	ab := allocationpg.NewAllocationBaseRepositorySQLC(q).ComPool(pool)
	_, err := ab.CriarComItens(b.Ctx, &abentity.AllocationBase{Code: baseCode, Description: "Base B", Period: "2026-12", CreatedBy: actor},
		[]*abentity.AllocationBaseItem{{CostCenterCode: ccCode, Percentage: decimal.NewFromInt(100)}})
	if !naoAchou(err) {
		t.Fatalf("base de B com centro de custo de A: quer não encontrado, veio %v", err)
	}
	var sobrou int
	if err := pool.QueryRow(b.Ctx, `SELECT count(*) FROM allocation_bases WHERE code=$1`, baseCode).Scan(&sobrou); err != nil || sobrou != 0 {
		t.Fatalf("a base recusada ficou gravada pela metade: %d %v", sobrou, err)
	}

	sc := standardCostRepo.New(q, pool).(*standardCostRepo.StandardCostRepositorySQLC)
	for nome, regra := range map[string]scentity.RegraDeRateio{
		"centro de trabalho": {WorkCenterID: &ctA},
		"conta contábil":     {PlanoContasID: &contaA},
		"centro de custo":    {CentroCustoID: &ccA},
	} {
		regra.Code, regra.Description, regra.Base, regra.Method = uuid.NewString()[:8], "Regra B", scentity.BaseMaquina, scentity.MetodoPercentual
		regra.Rate, regra.ValidFrom, regra.IsActive, regra.CreatedBy = decimal.NewFromInt(10), time.Now(), true, actor
		if _, err := sc.CriarRegraDeRateio(b.Ctx, &regra); !naoAchou(err) {
			t.Errorf("regra de B com %s de A: quer não encontrado, veio %v", nome, err)
		}
	}
	if _, err := sc.UpsertWorkCenterCost(b.Ctx, &scentity.WorkCenterCost{WorkCenterID: ctA, CostPerHour: decimal.NewFromInt(50), UpdatedBy: actor}); !naoAchou(err) {
		t.Fatalf("tarifa de B no centro de trabalho de A: quer não encontrado, veio %v", err)
	}
	// Controle: A grava no que é dela.
	if _, err := sc.UpsertWorkCenterCost(a.Ctx, &scentity.WorkCenterCost{WorkCenterID: ctA, CostPerHour: decimal.NewFromInt(50), UpdatedBy: actor}); err != nil {
		t.Fatalf("A no próprio centro de trabalho: %v", err)
	}
}
