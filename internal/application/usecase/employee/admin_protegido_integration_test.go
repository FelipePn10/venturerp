//go:build integration

package employee_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-111: usuário comum não desliga, não inativa e não troca o login do
// funcionário ligado a um administrador (bloquearia o login dele). Há outro
// administrador: a trava do último administrador não entra aqui.
func TestUsuarioComumNaoDesligaAdministrador(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	uAdm, uRH, uVice := uuid.New(), uuid.New(), uuid.New()
	t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1)`, []uuid.UUID{uAdm, uRH, uVice}) })
	a, _ := testutil.DuasEmpresas(t, pool, nil)
	for u, papel := range map[uuid.UUID]string{uAdm: "ADMIN", uRH: "USER", uVice: "ADMIN"} {
		testutil.Exec(t, pool, `INSERT INTO users(id,name,email,password,role,auth_version,is_active) VALUES($1,$2,$3,'x',$4,1,true)`, u, "u"+u.String()[:6], u.String()+"@teste.local", papel)
		testutil.Exec(t, pool, `INSERT INTO user_enterprises(user_id,enterprise_id,role) VALUES($1,$2,$3)`, u, a.ID, papel)
	}
	code := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO employees(code,name,created_by,enterprise_id,user_id) VALUES($1,'ADM',$2,$3,$4)`, code, actor, a.ID, uAdm)

	rh := fakeAuth{user: uRH}
	if err := (&employee.DeactivateEmployeeUseCase{Repo: repo.NewRepository(pool), Auth: rh}).Execute(a.Ctx, code); err == nil || !strings.Contains(err.Error(), "administrador") {
		t.Fatalf("usuário comum inativou o administrador: %v", err)
	}
	data, motivo := "2027-01-10", "PEDIDO_DEMISSAO"
	upd := &employee.UpdateEmployeeUseCase{Repo: repo.NewRepository(pool), Auth: rh}
	if _, err := upd.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{TerminationDate: &data, TerminationReason: &motivo}}); err == nil || !strings.Contains(err.Error(), "administrador") {
		t.Fatalf("usuário comum desligou o administrador: %v", err)
	}
	fone := "4133334444"
	if _, err := upd.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{WorkPhone: &fone}}); err != nil {
		t.Fatalf("o RH altera o telefone do administrador normalmente: %v", err)
	}
	adm := &employee.UpdateEmployeeUseCase{Repo: repo.NewRepository(pool), Auth: fakeAuth{user: actor, admin: true}}
	if _, err := adm.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: code, EmployeeFieldsDTO: request.EmployeeFieldsDTO{TerminationDate: &data, TerminationReason: &motivo}}); err != nil {
		t.Fatalf("o administrador desliga outro administrador: %v", err)
	}
}
