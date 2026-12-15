//go:build integration

package ordemservico

import (
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Técnico novo da OS tem de estar ativo e ser da empresa.
func TestTecnicoDesligadoNaoEntraNaOS(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	ator := testutil.Actor(t, pool)
	cod := 1_691_000_000 + testutil.UniqueCode()%10_000_000
	testutil.Exec(t, pool, `INSERT INTO employees(code,name,created_by,enterprise_id,situation) VALUES($1,'Técnico ativo',$3,$2,'ACTIVE'),($1+1,'Técnico desligado',$3,$2,'INACTIVE')`, cod, a.ID, ator)
	tx, err := pool.Begin(a.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(a.Ctx)
	if err := conferirTecnico(a.Ctx, tx, a.ID, cod, 0); err != nil {
		t.Fatalf("ativo recusado: %v", err)
	}
	if err := conferirTecnico(a.Ctx, tx, a.ID, cod+1, 0); err == nil || !strings.Contains(err.Error(), "desligado") {
		t.Fatalf("desligado aceito: %v", err)
	}
	if err := conferirTecnico(a.Ctx, tx, b.ID, cod, 0); err == nil || strings.Contains(err.Error(), "desligado") {
		t.Fatalf("a empresa B usou o técnico da A: %v", err)
	}
}
