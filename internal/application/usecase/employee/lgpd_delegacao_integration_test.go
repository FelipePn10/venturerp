//go:build integration

// QA-098: o relatório do titular gestor não leva a ficha dos subordinados.
// QA-099: ausência cuja delegação já aprovou algo sai (a delegação fica
// cancelada no histórico) e a anonimização não trava nela; custo-hora some.
package employee_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func TestLGPDGestorEDelegacaoUsada(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	uTit, uSub := uuid.New(), uuid.New()
	t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1)`, []uuid.UUID{uTit, uSub}) })
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		ids := []int64{a.ID, b.ID}
		tx, err := pool.Begin(bg)
		if err != nil {
			return
		}
		defer tx.Rollback(bg)
		_, _ = tx.Exec(bg, `ALTER TABLE aprovacao_eventos DISABLE TRIGGER trg_aprovacao_eventos_imutaveis`)
		_, _ = tx.Exec(bg, `DELETE FROM aprovacao_eventos WHERE enterprise_id = ANY($1)`, ids)
		_, _ = tx.Exec(bg, `ALTER TABLE aprovacao_eventos ENABLE TRIGGER trg_aprovacao_eventos_imutaveis`)
		_, _ = tx.Exec(bg, `DELETE FROM aprovacao_delegacoes WHERE enterprise_id = ANY($1)`, ids)
		_, _ = tx.Exec(bg, `DELETE FROM aprovacao_solicitacoes WHERE enterprise_id = ANY($1)`, ids)
		_, _ = tx.Exec(bg, `DELETE FROM aprovacao_politicas WHERE enterprise_id = ANY($1)`, ids)
		_ = tx.Commit(bg)
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	for _, u := range []uuid.UUID{uTit, uSub} {
		exec(`INSERT INTO users(id,name,email,password,role,auth_version,is_active) VALUES($1,$2,$3,'x','USER',1,true)`, u, "u"+u.String()[:6], u.String()+"@teste.local")
		exec(`INSERT INTO user_enterprises(user_id,enterprise_id,role) VALUES($1,$2,'USER')`, u, a.ID)
	}
	nova := func(nome string, user *uuid.UUID, gestor *int64, saida *string, email string) (int64, int64) {
		code := testutil.UniqueCode()
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO employees(code,name,created_by,enterprise_id,user_id,manager_employee_id,admission_date,termination_date,work_email,hourly_cost)
			VALUES($1,$2,$3,$4,$5,$6,'2014-01-02',$7::date,$8,42) RETURNING id`, code, nome, actor, a.ID, user, gestor, saida, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id, code
	}
	saida := "2015-06-30"
	gestorID, gestor := nova("GESTOR", &uTit, nil, &saida, "gestor@empresa.local")
	nova("SUBORDINADO", nil, &gestorID, nil, "segredo-do-subordinado@empresa.local")
	_, substituto := nova("SUBSTITUTO", &uSub, nil, nil, "")

	// QA-098
	lg := repo.NewLGPD(pool)
	tit, err := lg.Titular(a.Ctx, gestor)
	if err != nil {
		t.Fatal(err)
	}
	secoes, err := lg.Relatorio(a.Ctx, tit)
	if err != nil {
		t.Fatal(err)
	}
	if txt := fmt.Sprintf("%v", secoes); strings.Contains(txt, "segredo-do-subordinado") {
		t.Fatalf("o relatório do gestor trouxe a ficha do subordinado: %s", txt)
	}
	achou := false
	for _, s := range secoes {
		if s.Tabela == "employees" && s.Coluna == "manager_employee_id" {
			achou = s.Total == 1 && len(s.Linhas) == 0
		}
	}
	if !achou {
		t.Fatalf("subordinados deveriam sair só como contagem: %+v", secoes)
	}

	// QA-099: ausência com substituto que já aprovou em nome do gestor.
	uc := &employee.HealthUseCase{Store: repo.NewHealth(pool), Employees: repo.NewRepository(pool), Auth: fakeAuth{user: actor, admin: true}, Acesso: fakeRH{pode: true},
		Now: func() time.Time { return time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC) }}
	var politica int64
	if err := pool.QueryRow(bg, `INSERT INTO aprovacao_politicas(enterprise_id,tipo,updated_by) VALUES($1,'REQUISICAO_MATERIAL',$2) RETURNING id`, a.ID, actor).Scan(&politica); err != nil {
		t.Fatal(err)
	}
	usada := func(ini, fim string) int64 {
		t.Helper()
		aus, err := uc.AddAbsence(a.Ctx, gestor, employee.AbsenceDTO{Kind: "FOLGA", StartsOn: ini, EndsOn: fim, ApprovalSubstituteCode: &substituto})
		if err != nil {
			t.Fatal(err)
		}
		var sol, deleg int64
		if err := pool.QueryRow(bg, `INSERT INTO aprovacao_solicitacoes(enterprise_id,politica_id,tipo,documento_codigo,valor,descricao,solicitante,niveis_exigidos)
			VALUES($1,$2,'REQUISICAO_MATERIAL',$3,10,'teste',$4,1) RETURNING id`, a.ID, politica, testutil.UniqueCode(), actor).Scan(&sol); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(bg, `SELECT id FROM aprovacao_delegacoes WHERE absence_id=$1`, aus.ID).Scan(&deleg); err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO aprovacao_eventos(enterprise_id,solicitacao_id,evento,ator,em_nome_de,delegacao_id) VALUES($1,$2,'APROVADA',$3,$4,$5)`, a.ID, sol, uSub, uTit, deleg)
		return deleg
	}
	d1 := usada("2015-03-02", "2015-03-06")
	lista, _ := uc.Absences(a.Ctx, gestor)
	if err := uc.DeleteAbsence(a.Ctx, gestor, lista[0].ID); err != nil {
		t.Fatalf("excluir ausência cuja delegação já aprovou: %v", err)
	}
	var cancelada bool
	if err := pool.QueryRow(bg, `SELECT cancelada_at IS NOT NULL FROM aprovacao_delegacoes WHERE id=$1`, d1).Scan(&cancelada); err != nil || !cancelada {
		t.Fatalf("a delegação da ausência apagada tem de ficar cancelada no histórico: %v %v", cancelada, err)
	}
	usada("2015-04-06", "2015-04-10")
	if err := lg.Anonimizar(a.Ctx, gestor, "pedido do titular", time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), actor); err != nil {
		t.Fatalf("anonimizar com delegação usada: %v", err)
	}
	var custo float64
	var eventos int
	_ = pool.QueryRow(bg, `SELECT hourly_cost::float8 FROM employees WHERE id=$1`, gestorID).Scan(&custo)
	_ = pool.QueryRow(bg, `SELECT count(*) FROM aprovacao_eventos WHERE enterprise_id=$1 AND delegacao_id IS NOT NULL`, a.ID).Scan(&eventos)
	if custo != 0 || eventos != 2 {
		t.Fatalf("anonimizado: custo-hora %v (deriva do salário), eventos %d (histórico imutável)", custo, eventos)
	}
}
