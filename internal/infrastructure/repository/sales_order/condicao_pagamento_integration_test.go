//go:build integration

package sales_order_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	salesorder "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/sales_order"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A troca da condição de pagamento é só da empresa do pedido, só em pedido
// aberto, e fica no histórico (o CHECK do evento aceita PAYMENT_TERM).
func TestTrocaDeCondicaoDoPedidoPorEmpresa(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		pool.Exec(bg, `DELETE FROM sales_order_events WHERE sales_order_code IN (SELECT code FROM sales_orders WHERE enterprise_code=$1)`, a.Code)
		pool.Exec(bg, `DELETE FROM sales_orders WHERE enterprise_code=$1`, a.Code)
		pool.Exec(bg, `DELETE FROM payment_conditions WHERE enterprise_id=$1`, a.ID)
	})
	cond := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO payment_conditions(code,description,enterprise_id) VALUES($1,'30 DIAS',$2)`, cond, a.ID)
	novo := func(status string) int64 {
		var code int64
		if err := pool.QueryRow(bg, `INSERT INTO sales_orders(order_number,enterprise_code,status,created_by,currency_code) VALUES($1,$2,$3,$4,'BRL') RETURNING code`,
			testutil.UniqueCode()%900_000, a.Code, status, ator).Scan(&code); err != nil {
			t.Fatal(err)
		}
		return code
	}
	aberto, faturado := novo("P"), novo("F")
	repo := salesorder.NewCondicaoPedidoRepo(pool)

	if _, _, _, err := repo.TravarCapa(b.Ctx, aberto); err == nil {
		t.Fatal("a empresa B leu a capa do pedido da A")
	}
	if err := repo.GravarCondicao(b.Ctx, aberto, cond, ator, "x"); err == nil {
		t.Fatal("a empresa B trocou a condição do pedido da A")
	}

	status, atual, bloqueado, err := repo.TravarCapa(a.Ctx, aberto)
	if err != nil || status != "P" || atual != nil || bloqueado {
		t.Fatalf("capa: %q %v %v", status, atual, err)
	}
	if err := repo.GravarCondicao(a.Ctx, aberto, cond, ator, fmt.Sprintf("de nenhuma para %d — 30 DIAS", cond)); err != nil {
		t.Fatal(err)
	}
	var gravada int64
	var complemento string
	if err := pool.QueryRow(bg, `SELECT payment_term_code FROM sales_orders WHERE code=$1`, aberto).Scan(&gravada); err != nil || gravada != cond {
		t.Fatalf("condição gravada %d (%v)", gravada, err)
	}
	if err := pool.QueryRow(bg, `SELECT complement FROM sales_order_events WHERE sales_order_code=$1 AND event_type='PAYMENT_TERM'`, aberto).Scan(&complemento); err != nil || !strings.Contains(complemento, fmt.Sprintf("para %d", cond)) {
		t.Fatalf("histórico %q (%v)", complemento, err)
	}

	if err := repo.GravarCondicao(a.Ctx, faturado, cond, ator, "x"); err == nil || !strings.Contains(err.Error(), "faturado/cancelado") {
		t.Fatalf("pedido faturado não pode trocar a condição: %v", err)
	}
}
