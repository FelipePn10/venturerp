//go:build integration

package sales_goal_test

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/sales_goal/entity"
	goalrepo "github.com/FelipePn10/panossoerp/internal/domain/sales_goal/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/sales_goal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-043 (09/12/2026): o realizado somava o total do pedido uma vez por
// linha, contava pedido cancelado, rascunho e orçamento, e a meta de
// faturamento era apurada pelos pedidos em vez das notas autorizadas.
func TestRelatorioDeMetasContaCadaPedidoUmaVez(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		codes := []int64{a.Code, b.Code}
		pool.Exec(bg, `DELETE FROM fiscal_exits WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
		pool.Exec(bg, `DELETE FROM sales_order_items WHERE sales_order_code IN (SELECT code FROM sales_orders WHERE enterprise_code = ANY($1))`, codes)
		pool.Exec(bg, `DELETE FROM sales_orders WHERE enterprise_code = ANY($1)`, codes)
		pool.Exec(bg, `DELETE FROM sales_goal_items WHERE goal_code IN (SELECT code FROM sales_goals WHERE enterprise_code = ANY($1))`, codes)
		pool.Exec(bg, `DELETE FROM sales_goals WHERE enterprise_code = ANY($1)`, codes)
		pool.Exec(bg, `DELETE FROM sales_goal_periods WHERE enterprise_code = ANY($1)`, codes)
		pool.Exec(bg, `DELETE FROM representatives WHERE enterprise_code = ANY($1)`, codes)
	})
	item, itemB := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.NovosItens(t, pool, a.ID, ator, item)
	testutil.NovosItens(t, pool, b.ID, ator, itemB)

	var rep, periodo int64
	if err := pool.QueryRow(bg, `INSERT INTO representatives(name,document_number,enterprise_code) VALUES('REP','12345678000195',$1) RETURNING code`, a.Code).Scan(&rep); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO sales_goal_periods(description,start_date,end_date,enterprise_code) VALUES('2020','2020-01-01','2020-12-31',$1) RETURNING code`, a.Code).Scan(&periodo); err != nil {
		t.Fatal(err)
	}
	for _, base := range []string{"SALES", "INVOICING"} {
		var meta int64
		if err := pool.QueryRow(bg, `INSERT INTO sales_goals(representative_code,period_code,analysis_base,enterprise_code) VALUES($1,$2,$3,$4) RETURNING code`, rep, periodo, base, a.Code).Scan(&meta); err != nil {
			t.Fatal(err)
		}
		testutil.Exec(t, pool, `INSERT INTO sales_goal_items(goal_code,target_type,item_code,target_value) VALUES($1,'ITEM',$2,20000)`, meta, item)
	}
	pedido := func(status string, total int) int64 {
		var code int64
		if err := pool.QueryRow(bg, `INSERT INTO sales_orders(order_number,enterprise_code,created_by,status,total_net,representative_code,sale_date,is_active)
			VALUES($1,$2,$3,$4,$5,$6,'2020-06-01',TRUE) RETURNING code`, testutil.UniqueCode()%1_000_000, a.Code, ator, status, total, rep).Scan(&code); err != nil {
			t.Fatal(err)
		}
		for q := 1; q <= 3; q++ {
			testutil.Exec(t, pool, `INSERT INTO sales_order_items(sales_order_code,item_code,requested_qty,is_active,status) VALUES($1,$2,$3,TRUE,'OPEN')`, code, item, q)
		}
		return code
	}
	// QA-055: a meta da A não aceita item da empresa B.
	var metaA int64
	if err := pool.QueryRow(bg, `SELECT min(code) FROM sales_goals WHERE enterprise_code=$1`, a.Code).Scan(&metaA); err != nil {
		t.Fatal(err)
	}
	if _, err := sales_goal.New(pool).AddGoalItem(a.Ctx, &entity.GoalItem{GoalCode: metaA, TargetType: "ITEM", ItemCode: &itemB, IsActive: true}); err == nil {
		t.Fatal("a meta da A aceitou item da empresa B")
	}
	confirmado := pedido("P", 10000)
	pedido("CANCELLED", 25000)
	pedido("R", 5000)
	nota := func(status string, valor int) {
		testutil.Exec(t, pool, `INSERT INTO fiscal_exits(numero_nf,data_emissao,cfop,natureza_operacao,created_by,enterprise_id,status,sales_order_code,valor_produtos,valor_desconto)
			VALUES($1,'2020-06-02','5102','Venda',$2,$3,$4,$5,$6,0)`, testutil.UniqueCode()%1_000_000, ator, a.ID, status, confirmado, valor)
	}
	nota("AUTHORIZED", 8000)
	nota("CANCELLED", 9999)

	repo := sales_goal.New(pool)
	linhas, err := repo.Report(a.Ctx, goalrepo.ReportFilter{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range linhas {
		if l.RepresentativeCode != nil && *l.RepresentativeCode == rep {
			got[l.AnalysisBase] = l.RealizedValue.String() + "/" + l.RealizedQuantity.String()
		}
	}
	if got["SALES"] != "10000/6" || got["INVOICING"] != "8000/0" {
		t.Fatalf("realizado: venda (pedido confirmado, 1×) devia ser 10000/6 e faturamento (nota autorizada) 8000/0; veio %v", got)
	}
	if outras, err := repo.Report(b.Ctx, goalrepo.ReportFilter{}); err != nil || len(outras) != 0 {
		t.Fatalf("a empresa B viu %d linha(s) de meta da A (%v)", len(outras), err)
	}
}
