//go:build integration

package aps

import (
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Responsável novo do serviço da máquina tem de estar ativo e ser da empresa;
// quem já era responsável passa mesmo desligado.
func TestResponsavelDesligadoNaoEntraNoServicoDaMaquina(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	ator := testutil.Actor(t, pool)
	cod := 1_692_000_000 + testutil.UniqueCode()%10_000_000
	var ativo, desligado int64
	if err := pool.QueryRow(a.Ctx, `INSERT INTO employees(code,name,created_by,enterprise_id,situation) VALUES($1,'Mecânico ativo',$3,$2,'ACTIVE') RETURNING id`, cod, a.ID, ator).Scan(&ativo); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(a.Ctx, `INSERT INTO employees(code,name,created_by,enterprise_id,situation) VALUES($1,'Mecânico desligado',$3,$2,'INACTIVE') RETURNING id`, cod+1, a.ID, ator).Scan(&desligado); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(a.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(a.Ctx)
	// Serviço inexistente: a conferência do funcionário vem antes da gravação.
	if err := incluirResponsavel(a.Ctx, tx, -1, desligado, a.ID, false); err == nil || !strings.Contains(err.Error(), "desligado") {
		t.Fatalf("desligado aceito como responsável novo: %v", err)
	}
	if err := incluirResponsavel(a.Ctx, tx, -1, ativo, b.ID, false); err == nil || !strings.Contains(err.Error(), "não encontrado nesta empresa") {
		t.Fatalf("a empresa B usou o funcionário da A: %v", err)
	}
	// Ativo e "já era" passam da conferência (a gravação falha só pelo serviço -1).
	for _, c := range []struct {
		id    int64
		jaEra bool
	}{{ativo, false}, {desligado, true}} {
		sp, _ := tx.Begin(a.Ctx)
		if err := incluirResponsavel(a.Ctx, sp, -1, c.id, a.ID, c.jaEra); err != nil && (strings.Contains(err.Error(), "desligado") || strings.Contains(err.Error(), "não encontrado")) {
			t.Fatalf("funcionário %d (jaEra=%v) barrado na conferência: %v", c.id, c.jaEra, err)
		}
		_ = sp.Rollback(a.Ctx)
	}
}
