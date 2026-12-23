//go:build integration

// Ausência x chão de fábrica: quem está de férias ou afastado no dia não entra
// no apontamento; atestado, falta e folga só avisam. Duas empresas.
package employee_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func TestApontamentoRespeitaAusencia(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	pessoa := func(empresa int64, nome string) (int64, int64) {
		code := testutil.UniqueCode()
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO employees(code,name,created_by,enterprise_id,contract_type,admission_date) VALUES($1,$2,$3,$4,'CLT','2025-01-01') RETURNING id`,
			code, nome, actor, empresa).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id, code
	}
	ana, anaCode := pessoa(a.ID, "ANA FERIAS")
	_, outraCode := pessoa(b.ID, "DA OUTRA")
	dia := time.Date(2027, 3, 10, 0, 0, 0, 0, time.UTC)
	ausencia := func(kind string) {
		t.Helper()
		if _, err := pool.Exec(bg, `DELETE FROM employee_absences WHERE employee_id=$1`, ana); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(bg, `INSERT INTO employee_absences(enterprise_id,employee_id,kind,starts_on,ends_on,notes,created_by) VALUES($1,$2,$3,$4::date,$5::date,'teste',$6)`,
			a.ID, ana, kind, dia.AddDate(0, 0, -2), dia.AddDate(0, 0, 2), actor); err != nil {
			t.Fatal(err)
		}
	}
	uc := &employee.ShopFloorUseCase{Repo: repo.NewShopFloor(pool), Employees: repo.NewRepository(pool), Auth: fakeAuth{user: actor}}
	equipe := func(ctx context.Context, code int64, d time.Time) (*employee.Crew, error) {
		return uc.PrepareCrew(ctx, employee.CrewInput{Members: []employee.CrewMemberInput{{CodeOrID: &code}}, Day: d})
	}

	for _, k := range []string{"FERIAS", "AFASTAMENTO_INSS", "ACIDENTE_TRABALHO", "LICENCA_MATERNIDADE"} {
		ausencia(k)
		if _, err := equipe(a.Ctx, anaCode, dia); err == nil || !strings.Contains(err.Error(), "ANA FERIAS") {
			t.Fatalf("%s: apontou por quem estava ausente (%v)", k, err)
		}
	}
	// Fora do período, aponta normalmente.
	if c, err := equipe(a.Ctx, anaCode, dia.AddDate(0, 0, 3)); err != nil || len(c.Warnings) != 0 {
		t.Fatalf("depois das férias: %v %+v", err, c)
	}
	ausencia("ATESTADO")
	if c, err := equipe(a.Ctx, anaCode, dia); err != nil || len(c.Warnings) != 1 || !strings.Contains(c.Warnings[0], "atestado") {
		t.Fatalf("atestado devia só avisar: %v %+v", err, c)
	}
	// QA-122: o dia do desligamento ainda é trabalhado; o seguinte, não.
	if _, err := pool.Exec(bg, `DELETE FROM employee_absences WHERE employee_id=$1`, ana); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(bg, `UPDATE employees SET termination_date = $2::date, termination_reason = 'ACORDO' WHERE id = $1`, ana, dia); err != nil {
		t.Fatal(err)
	}
	meioDia := dia.Add(12 * time.Hour) // meia-noite UTC viraria a véspera no fuso do banco
	if _, err := equipe(a.Ctx, anaCode, meioDia); err != nil {
		t.Fatalf("apontamento no último dia trabalhado: %v", err)
	}
	if _, err := equipe(a.Ctx, anaCode, meioDia.AddDate(0, 0, 1)); err == nil {
		t.Fatal("apontou no dia seguinte ao desligamento")
	}
	if _, err := pool.Exec(bg, `UPDATE employees SET termination_date = NULL, termination_reason = NULL WHERE id = $1`, ana); err != nil {
		t.Fatal(err)
	}
	ausencia("ATESTADO")
	// A empresa B não aponta com a pessoa da A, e a ausência da A não pesa na B.
	if _, err := equipe(b.Ctx, anaCode, dia); err == nil {
		t.Fatal("a empresa B apontou com funcionário da A")
	}
	if c, err := equipe(b.Ctx, outraCode, dia); err != nil || len(c.Warnings) != 0 {
		t.Fatalf("pessoa da B: %v %+v", err, c)
	}
}
