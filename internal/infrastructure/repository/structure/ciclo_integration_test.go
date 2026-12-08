//go:build integration

package structure_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-038: com um ciclo já gravado (A → B → A), a implosão com todos os níveis
// e has_cycle() terminavam só no tempo limite. Agora respondem.
func TestImplosaoEHasCycleTerminamComCicloGravado(t *testing.T) {
	q, pool := testutil.Queries(t)
	ctx := testutil.TenantContext(t, pool)
	uid := uuid.New()
	a, b := testutil.UniqueCode(), testutil.UniqueCode()
	for _, c := range []int64{a, b} {
		testutil.SeedItem(t, pool, ctx, c, uid)
	}
	t.Cleanup(func() {
		testutil.Exec(t, pool, `DELETE FROM item_structures WHERE parent_code IN ($1,$2)`, a, b)
		testutil.Exec(t, pool, `DELETE FROM items WHERE code IN ($1,$2)`, a, b)
	})
	testutil.Exec(t, pool, `INSERT INTO item_structures (parent_code, child_code, quantity, sequence, created_by) VALUES ($1,$2,1,1,$3),($2,$1,1,1,$3)`, a, b, uid)
	var empresa int64
	if err := pool.QueryRow(ctx, `SELECT enterprise_id FROM items WHERE code=$1`, a).Scan(&empresa); err != nil {
		t.Fatal(err)
	}

	limite, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	linhas, err := q.GetWhereUsed(limite, sqlc.GetWhereUsedParams{ChildCode: a, Column2: 0, EnterpriseID: empresa})
	if err != nil {
		t.Fatalf("implosão com ciclo: %v", err)
	}
	if len(linhas) != 1 || linhas[0].ParentCode != b {
		t.Fatalf("implosão de A: quer só B (o caminho não volta a A), veio %+v", linhas)
	}
	var ciclo bool
	if err := pool.QueryRow(limite, `SELECT has_cycle($1, $2)`, a, testutil.UniqueCode()).Scan(&ciclo); err != nil {
		t.Fatalf("has_cycle com ciclo gravado: %v", err)
	}
	if ciclo {
		t.Fatal("item fora da estrutura apontado como ciclo")
	}
}
