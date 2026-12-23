//go:build integration

// QA-096: alçada, aprovações pendentes e subordinados só passam pelas mãos do
// administrador; subordinados não fecham ciclo de gestão; a manutenção conta
// tudo o que passou.
package employee_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func TestHandoverGovernancaSoAdministrador(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	uDir, uEu := uuid.New(), uuid.New()
	t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1)`, []uuid.UUID{uDir, uEu}) })
	a, _ := testutil.DuasEmpresas(t, pool, nil)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	for _, u := range []uuid.UUID{uDir, uEu} {
		exec(`INSERT INTO users(id,name,email,password,role,auth_version,is_active) VALUES($1,$2,$3,'x','USER',1,true)`, u, "u"+u.String()[:6], u.String()+"@teste.local")
		exec(`INSERT INTO user_enterprises(user_id,enterprise_id,role) VALUES($1,$2,'USER')`, u, a.ID)
	}
	type pessoa struct{ id, code int64 }
	nova := func(nome string, user *uuid.UUID, gestor int64) pessoa {
		code := testutil.UniqueCode()
		var g *int64
		if gestor > 0 {
			g = &gestor
		}
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO employees(code,name,created_by,enterprise_id,user_id,manager_employee_id,situation) VALUES($1,$2,$3,$4,$5,$6,'ACTIVE') RETURNING id`,
			code, nome, actor, a.ID, user, g).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return pessoa{id, code}
	}
	dir := nova("DIRETOR", &uDir, 0)
	eu := nova("EU", &uEu, 0)
	sub := nova("SUB", nil, dir.id)
	neto := nova("NETO", nil, sub.id)
	var politica int64
	if err := pool.QueryRow(bg, `INSERT INTO aprovacao_politicas(enterprise_id,tipo,updated_by) VALUES($1,'REQUISICAO_MATERIAL',$2) RETURNING id`, a.ID, actor).Scan(&politica); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO aprovacao_niveis(politica_id,enterprise_id,ordem,user_id) VALUES($1,$2,1,$3)`, politica, a.ID, uDir)

	store := repo.NewHandover(pool)
	comum := &employee.HandoverUseCase{Store: store, Employees: repo.NewRepository(pool), Auth: fakeAuth{user: uEu}}
	for _, k := range []string{"ALCADA", "APROVACAO_PENDENTE", "SUBORDINADOS"} {
		if _, err := comum.Transfer(a.Ctx, dir.code, employee.HandoverDTO{ToCode: eu.code, Kinds: []string{k}}); err == nil || !strings.Contains(err.Error(), "administrador") {
			t.Fatalf("usuário comum passou %s do diretor para si: %v", k, err)
		}
	}
	if _, err := comum.Transfer(a.Ctx, dir.code, employee.HandoverDTO{ToCode: eu.code}); err == nil || !strings.Contains(err.Error(), "administrador") {
		t.Fatalf("usuário comum passou tudo (alçada inclusa) para si: %v", err)
	}
	var aprovador uuid.UUID
	if err := pool.QueryRow(bg, `SELECT user_id FROM aprovacao_niveis WHERE politica_id=$1`, politica).Scan(&aprovador); err != nil || aprovador != uDir {
		t.Fatalf("alçada saiu do diretor: %s %v", aprovador, err)
	}

	admin := &employee.HandoverUseCase{Store: store, Employees: repo.NewRepository(pool), Auth: fakeAuth{user: actor, admin: true}}
	// O NETO responde ao SUB, que responde ao DIRETOR: passar os subordinados
	// do DIRETOR ao NETO faria SUB → NETO → SUB.
	if _, err := admin.Transfer(a.Ctx, dir.code, employee.HandoverDTO{ToCode: neto.code, Kinds: []string{"SUBORDINADOS"}}); err == nil || !strings.Contains(err.Error(), "ciclo") {
		t.Fatalf("fechou ciclo de gestão: %v", err)
	}
	if _, err := admin.Transfer(a.Ctx, dir.code, employee.HandoverDTO{ToCode: eu.code, Kinds: []string{"ALCADA", "SUBORDINADOS"}}); err != nil {
		t.Fatalf("administrador não passou: %v", err)
	}

	// Máquina: o último comando (serviços) não move nada e não pode zerar a conta.
	tipo := testutil.UniqueCode()
	exec(`INSERT INTO machine_types(code,name,type,created_by,enterprise_id) VALUES($1,'Corte','CUT',$2,$3)`, tipo, actor, a.ID)
	exec(`INSERT INTO machines(code,name,created_by,machine_type_code,enterprise_id,maintenance_responsible_employee_id,efficiency_rate) VALUES($1,'Serra',$2,$3,$4,$5,1)`,
		testutil.UniqueCode(), actor, tipo, a.ID, sub.id)
	exec(`INSERT INTO employee_roles(enterprise_id,employee_id,role) VALUES($1,$2,'MANUTENTOR')`, a.ID, neto.id)
	feito, err := comum.Transfer(a.Ctx, sub.code, employee.HandoverDTO{ToCode: neto.code, Kinds: []string{"MANUTENCAO_MAQUINA"}})
	if err != nil {
		t.Fatal(err)
	}
	if feito.Moved["MANUTENCAO_MAQUINA"] != 1 {
		t.Fatalf("máquinas movidas = %v, esperado 1", feito.Moved)
	}
}
