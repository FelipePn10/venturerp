//go:build integration

package purchase_order

import (
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Comprador novo tem de estar ativo e ser da empresa; o desligado é recusado.
func TestCompradorDesligadoNaoEntraNoPedido(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	ator := testutil.Actor(t, pool)
	cod := 1_690_000_000 + testutil.UniqueCode()%10_000_000
	testutil.Exec(t, pool, `INSERT INTO employees(code,name,created_by,enterprise_id,situation) VALUES($1,'Comprador ativo',$3,$2,'ACTIVE'),($1+1,'Comprador desligado',$3,$2,'INACTIVE')`, cod, a.ID, ator)
	ativo, desligado := cod, cod+1
	if err := conferirComprador(a.Ctx, pool, &ativo, 0); err != nil {
		t.Fatalf("ativo recusado: %v", err)
	}
	if err := conferirComprador(a.Ctx, pool, &desligado, 0); err == nil || !strings.Contains(err.Error(), "desligado") {
		t.Fatalf("desligado aceito: %v", err)
	}
	if err := conferirComprador(b.Ctx, pool, &ativo, 0); err == nil || !strings.Contains(err.Error(), "não é funcionário desta empresa") {
		t.Fatalf("a empresa B usou o comprador da A: %v", err)
	}
}
