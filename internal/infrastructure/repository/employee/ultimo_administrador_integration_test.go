//go:build integration

package employee_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O funcionário ligado ao último administrador ativo da empresa não é
// desligado nem inativado (o login seria bloqueado e a empresa ficaria sem
// quem libere o acesso). Vale só na empresa dele: na B o mesmo login não conta.
func TestUltimoAdministradorNaoEDesligado(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	ator := testutil.Actor(t, pool)
	novoUsuario := func(nome string) uuid.UUID {
		id := uuid.New()
		testutil.Exec(t, pool, `INSERT INTO users (id, name, email, password, role) VALUES ($1, $2, $3, 'x', 'ADMIN')`, id, nome, fmt.Sprintf("%s.%s@teste.local", nome, id.String()[:8]))
		t.Cleanup(func() {
			_, _ = pool.Exec(t.Context(), `DELETE FROM employees WHERE user_id = $1`, id)
			_, _ = pool.Exec(t.Context(), `DELETE FROM user_enterprises WHERE user_id = $1`, id)
			_, _ = pool.Exec(t.Context(), `DELETE FROM users WHERE id = $1`, id)
		})
		return id
	}
	chefe := novoUsuario("chefe")
	testutil.Exec(t, pool, `INSERT INTO user_enterprises (user_id, enterprise_id, role) VALUES ($1, $2, 'ADMIN'), ($1, $3, 'USER')`, chefe, a.ID, b.ID)
	cod := 1_694_000_000 + testutil.UniqueCode()%10_000_000
	testutil.Exec(t, pool, `INSERT INTO employees (code, name, created_by, enterprise_id, user_id) VALUES ($1, 'CHEFE A', $3, $2, $4), ($1 + 1, 'CHEFE B', $3, $5, $4)`, cod, a.ID, ator, chefe, b.ID)

	desligar := func(empresa, codigo int64, sql string) error {
		_, err := pool.Exec(t.Context(), `UPDATE employees SET `+sql+` WHERE enterprise_id = $1 AND code = $2`, empresa, codigo)
		return err
	}
	for _, sql := range []string{`situation = 'INACTIVE'`, `termination_date = DATE '2099-01-31', termination_reason = 'ACORDO'`} {
		if err := desligar(a.ID, cod, sql); err == nil || !strings.Contains(err.Error(), "último administrador") {
			t.Fatalf("%s no último administrador da A: %v", sql, err)
		}
	}
	// Na B o login é USER: o funcionário de lá é desligado normalmente.
	if err := desligar(b.ID, cod+1, `situation = 'INACTIVE'`); err != nil {
		t.Fatalf("na B o mesmo login não é o último administrador: %v", err)
	}
	// Com outro administrador ativo na A, o desligamento passa.
	vice := novoUsuario("vice")
	testutil.Exec(t, pool, `INSERT INTO user_enterprises (user_id, enterprise_id, role) VALUES ($1, $2, 'ADMIN')`, vice, a.ID)
	if err := desligar(a.ID, cod, `situation = 'INACTIVE'`); err != nil {
		t.Fatalf("com outro administrador ativo: %v", err)
	}
}
