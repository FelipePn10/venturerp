//go:build integration

package item_uc_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/mrp_calculation/entity"
	mrprepo "github.com/FelipePn10/panossoerp/internal/domain/mrp_calculation/repository"
	mrpservice "github.com/FelipePn10/panossoerp/internal/domain/mrp_calculation/service"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	independentDemand "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/independent_demand"
	industrialCalendar "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/industrial_calendar"
	itemrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item"
	mrpCalculation "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/mrp_calculation"
	planned "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/planned_order"
	productionPlan "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/production_plan"
	restrictionRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/restriction"
	routingRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/routing"
	salesForecastRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/sales_forecast"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/structure"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/structure_query"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// saldoQueFalha simula a falha de leitura do saldo.
type saldoQueFalha struct {
	mrprepo.MRPCalculationRepository
}

func (saldoQueFalha) ListAllStockSnapshots(context.Context) (map[int64]*entity.StockSnapshot, error) {
	return nil, errors.New("conexão perdida")
}

// O estoque de segurança e o estoque mínimo do CADASTRO do item entram no MRP,
// inclusive para item que nunca teve saldo; item que não aceita fração sai
// inteiro; reposição de fabricado pede produção; falha de leitura do saldo
// encerra com ERRO. A outra empresa não enxerga nada disso.
func TestMRPReposicaoPeloCadastroDoItem(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	u := testutil.UniqueCode() % 700_000
	a, b := testutil.DuasEmpresas(t, pool, nil)
	almoxA := testutil.NovoAlmoxarifado(t, pool, a.ID)
	almoxB := testutil.NovoAlmoxarifado(t, pool, b.ID)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	q := sqlc.New(pool)
	itens := itemrepo.NewRepositoryItemSQLC(q).ComPool(pool)
	n := int64(0)
	item := func(emp testutil.Empresa, almox int64, tipo int, set string) int64 {
		t.Helper()
		n++
		code := 81_000_000 + u + n*1_000_000
		exec(`INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id,name,engineering_type,engineering_weight) VALUES($1,$2,$3,$4,$5,'REPOSICAO',$6,'{"gross":1,"net":1,"unit":"KG"}'::jsonb)`,
			code, fmt.Sprintf("REP%d-%d", n, u), almox, actor, emp.ID, tipo)
		if set != "" {
			exec(`UPDATE items SET `+set+` WHERE code=$1`, code)
		}
		return code
	}
	semSaldo := item(a, almoxA, 1, "planning_safety_stock=200")
	comSaldo := item(a, almoxA, 1, "planning_safety_stock=100")
	exec(`INSERT INTO stock_balances(item_code,mask,warehouse_id,quantity,enterprise_id) VALUES($1,'',$2,250,$3)`, comSaldo, almoxA, a.ID)
	chapa := item(a, almoxA, 1, "accepts_fractional_quantity=FALSE")
	minimoComprado := item(a, almoxA, 1, "warehouse_minimum_stock=10")
	minimoFabricado := item(a, almoxA, 0, "warehouse_minimum_stock=5")
	daOutra := item(b, almoxB, 1, "planning_safety_stock=50, warehouse_minimum_stock=7")

	mrpRepo := mrpCalculation.NewMRPCalculationRepositorySQLC(q, pool)
	servico := func(repo mrprepo.MRPCalculationRepository) mrpservice.MRPService {
		return mrpservice.NewMRPService(repo, structure.NewItemStructureRepository(q).WithHistory(pool), independentDemand.NewIndependentDemandRepositorySQLC(q).ComDB(pool),
			industrialCalendar.NewIndustrialCalendarRepositorySQLC(q), itens, planned.NewPlannedOrderSupplyAdapter(q), productionPlan.NewProductionPlanRepositorySQLC(q),
			salesForecastRepo.NewSalesForecastRepositorySQLC(q, pool), restrictionRepo.NewRestrictionRepositorySQLC(q), routingRepo.New(q), structure_query.NewStructureQueryRepository(q))
	}

	t.Run("saldo do MRP lê o cadastro e isola a empresa", func(t *testing.T) {
		snapA, err := mrpRepo.ListAllStockSnapshots(a.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		if s := snapA[semSaldo]; s == nil || !s.SafetyStock.Equal(decimal.NewFromInt(200)) || !s.Quantity.IsZero() {
			t.Fatalf("item sem saldo com segurança 200: %+v", s)
		}
		if s := snapA[comSaldo]; s == nil || !s.SafetyStock.Equal(decimal.NewFromInt(100)) || !s.Quantity.Equal(decimal.NewFromInt(250)) {
			t.Fatalf("item com saldo: %+v", s)
		}
		if s := snapA[minimoComprado]; s == nil || !s.MinimumStock.Equal(decimal.NewFromInt(10)) {
			t.Fatalf("estoque mínimo do cadastro: %+v", s)
		}
		if _, ok := snapA[daOutra]; ok {
			t.Fatal("A leu o item de B")
		}
		snapB, err := mrpRepo.ListAllStockSnapshots(b.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		if s := snapB[daOutra]; s == nil || !s.SafetyStock.Equal(decimal.NewFromInt(50)) {
			t.Fatalf("B: %+v", s)
		}
		for _, c := range []int64{semSaldo, comSaldo, chapa, minimoComprado, minimoFabricado} {
			if _, ok := snapB[c]; ok {
				t.Fatalf("B leu o item %d de A", c)
			}
		}
	})

	sugestoes := func(t *testing.T, plano int64) map[int64][2]string {
		t.Helper()
		rows, err := pool.Query(bg, `SELECT item_code, SUM(quantity)::text, MIN(order_type) FROM mrp_planned_suggestions WHERE plan_code=$1 GROUP BY item_code`, plano)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[int64][2]string{}
		for rows.Next() {
			var c int64
			var qtd, tipo string
			if err := rows.Scan(&c, &qtd, &tipo); err != nil {
				t.Fatal(err)
			}
			out[c] = [2]string{qtd, tipo}
		}
		return out
	}
	qtd := func(t *testing.T, got map[int64][2]string, c int64, quer string) {
		t.Helper()
		v, ok := got[c]
		if !ok {
			t.Fatalf("item %d sem sugestão (%v)", c, got)
		}
		if !decimal.RequireFromString(v[0]).Equal(decimal.RequireFromString(quer)) {
			t.Fatalf("item %d: sugestão %s, quer %s", c, v[0], quer)
		}
	}

	t.Run("MRP: segurança sem saldo e quantidade inteira", func(t *testing.T) {
		plano := 71_000_000 + u
		exec(`INSERT INTO production_plans(code,name,created_by,enterprise_id,independent_demands) VALUES($1,'REP',$2,$3,TRUE)`, plano, actor, a.ID)
		exec(`INSERT INTO independent_demands(code,item_code,quantity,demand_date,created_by,enterprise_id) VALUES($1,$2,0.042,$3::date,$4,$5)`,
			plano+1, chapa, time.Now().AddDate(0, 0, 30), actor, a.ID)
		log, err := servico(mrpRepo).Calculate(a.Ctx, plano, 1, false)
		if err != nil {
			t.Fatal(err)
		}
		got := sugestoes(t, plano)
		qtd(t, got, semSaldo, "200")
		qtd(t, got, chapa, "1")
		if _, ok := got[comSaldo]; ok {
			t.Fatalf("saldo 250 cobre a segurança 100: %v (log %+v)", got[comSaldo], log)
		}
		if _, ok := got[daOutra]; ok {
			t.Fatal("o plano de A repôs o item de B")
		}
	})

	t.Run("MRP só com estoque de segurança, sem demanda", func(t *testing.T) {
		plano := 72_000_000 + u
		exec(`INSERT INTO production_plans(code,name,created_by,enterprise_id,independent_demands) VALUES($1,'REP SEG',$2,$3,TRUE)`, plano, actor, b.ID)
		if _, err := servico(mrpRepo).Calculate(b.Ctx, plano, 1, false); err != nil {
			t.Fatal(err)
		}
		got := sugestoes(t, plano)
		qtd(t, got, daOutra, "50")
		if len(got) != 1 {
			t.Fatalf("B só repõe o próprio item: %v", got)
		}
	})

	t.Run("mínimo-máximo usa o estoque mínimo do cadastro", func(t *testing.T) {
		plano := 73_000_000 + u
		exec(`INSERT INTO production_plans(code,name,created_by,enterprise_id,independent_demands,planning_types) VALUES($1,'REP MM',$2,$3,TRUE,ARRAY['MIN_MAX'])`, plano, actor, a.ID)
		if _, err := servico(mrpRepo).Calculate(a.Ctx, plano, 1, false); err != nil {
			t.Fatal(err)
		}
		got := sugestoes(t, plano)
		qtd(t, got, minimoComprado, "30")
		qtd(t, got, minimoFabricado, "15")
		if got[minimoComprado][1] != "COMPRA" || got[minimoFabricado][1] != "FABRICACAO" {
			t.Fatalf("tipo da ordem: comprado %s, fabricado %s", got[minimoComprado][1], got[minimoFabricado][1])
		}
		if _, ok := got[daOutra]; ok {
			t.Fatal("mínimo-máximo de A repôs o item de B")
		}
	})

	t.Run("falha ao ler o saldo encerra com ERRO", func(t *testing.T) {
		plano := 74_000_000 + u
		exec(`INSERT INTO production_plans(code,name,created_by,enterprise_id,independent_demands) VALUES($1,'REP ERRO',$2,$3,TRUE)`, plano, actor, a.ID)
		log, err := servico(saldoQueFalha{mrpRepo}).Calculate(a.Ctx, plano, 1, false)
		if err != nil {
			t.Fatal(err)
		}
		if log.Status != "ERROR" || log.Errors["load_stock"] == nil {
			t.Fatalf("status %s, erros %v", log.Status, log.Errors)
		}
		if got := sugestoes(t, plano); len(got) != 0 {
			t.Fatalf("plano com erro gravou sugestões: %v", got)
		}
	})
}
