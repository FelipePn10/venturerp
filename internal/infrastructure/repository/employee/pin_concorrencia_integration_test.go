//go:build integration

package employee_test

import (
	"sync"
	"testing"

	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-100: tentativas erradas ao mesmo tempo não destravam o crachá (a 6ª
// falha não pode apagar a trava gravada pela 5ª), e a empresa B não mexe.
func TestPINErradoEmRajadaTerminaTravado(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	var id int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO employees(code,name,created_by,enterprise_id) VALUES($1,'ANA',$2,$3) RETURNING id`,
		testutil.UniqueCode(), actor, a.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	sf := repo.NewShopFloor(pool)
	if err := sf.SetPIN(a.Ctx, id, "4321"); err != nil {
		t.Fatal(err)
	}
	if err := sf.VerifyPIN(b.Ctx, id, "4321"); err == nil {
		t.Fatal("a empresa B conferiu o PIN de funcionário da A")
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() { defer wg.Done(); _ = sf.VerifyPIN(a.Ctx, id, "0000") }()
	}
	wg.Wait()
	var travado bool
	if err := pool.QueryRow(t.Context(), `SELECT pin_locked_until > NOW() FROM employees WHERE id=$1`, id).Scan(&travado); err != nil {
		t.Fatal(err)
	}
	if !travado {
		t.Fatal("12 PINs errados ao mesmo tempo e o crachá terminou destravado")
	}
	if err := sf.VerifyPIN(a.Ctx, id, "4321"); err == nil {
		t.Fatal("PIN certo aceito com o crachá travado")
	}
}
