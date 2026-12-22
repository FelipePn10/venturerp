//go:build integration

package employee_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-113: turno 31/01 22:00 → 01/02 06:00. A saída da madrugada pertence à
// jornada de janeiro: o espelho de fevereiro não a cobra como pendente, e com
// janeiro fechado ela não é incluída nem desconsiderada.
func TestTurnoNoturnoNaViradaDoMesFechado(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, nil)
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	code := testutil.UniqueCode()
	e := id(`INSERT INTO employees(code,name,created_by,enterprise_id,contract_type,admission_date,weekly_hours) VALUES($1,'NOE NOTURNO',$2,$3,'CLT','2020-01-01',40) RETURNING id`, code, actor, a.ID)
	batida := func(em string) int64 {
		return id(`INSERT INTO time_punches(enterprise_id,employee_id,punched_at,source,reason,created_by) VALUES($1,$2,$3::timestamptz,'MANUAL','teste',$4) RETURNING id`, a.ID, e, em, actor)
	}
	batida("2027-01-31 22:00-03")
	saida := batida("2027-02-01 06:00-03")

	uc := &employee.PontoUseCase{Store: repo.NewPonto(pool), Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: true},
		Now: func() time.Time { return time.Date(2027, 3, 10, 10, 0, 0, 0, time.UTC) }}
	ctx := a.Ctx
	if _, err := uc.SalvarConfiguracao(ctx, employee.ConfiguracaoPontoDTO{ValidadeMeses: 6, Tolerancia: 10, Inicio: "2027-02-01"}); err != nil {
		t.Fatal(err)
	}
	esp, err := uc.Espelho(ctx, code, "2027-02")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range esp.Dias {
		if d.Data.Format("2006-01-02") == "2027-02-01" && len(d.Batidas) != 0 {
			t.Fatalf("a saída de 01/02 06:00 é da jornada de 31/01, não batida ímpar de fevereiro: %+v", d)
		}
	}

	testutil.Exec(t, pool, `INSERT INTO time_bank_closings(enterprise_id,month,created_by) VALUES($1,'2027-01-01',$2)`, a.ID, actor)
	if err := uc.DesconsiderarBatida(ctx, saida, "batida errada"); err == nil || !strings.Contains(err.Error(), "fechado") {
		t.Fatalf("desconsiderou a saída de um turno de janeiro fechado: %v", err)
	}
	if _, err := uc.IncluirBatida(ctx, employee.IncluirBatidaDTO{Codigo: code, Em: "2027-02-01T03:00", Motivo: "pausa"}); err == nil || !strings.Contains(err.Error(), "fechado") {
		t.Fatalf("incluiu batida num turno de janeiro fechado: %v", err)
	}
	// QA-114: 28/02 23:30 em Brasília (01/03 02:30 UTC) — fevereiro ainda não terminou.
	noite := *uc
	noite.Now = func() time.Time { return time.Date(2027, 3, 1, 2, 30, 0, 0, time.UTC) }
	if _, err := noite.Fechar(ctx, "2027-02"); err == nil || !strings.Contains(err.Error(), "não terminou") {
		t.Fatalf("fechou fevereiro às 23:30 do dia 28 (hora de Brasília): %v", err)
	}
	// Fechamento calculado antes de uma batida nova não grava (QA-113, atomicidade).
	lido := time.Now().Add(-time.Minute)
	if _, err := repo.NewPonto(pool).Fechar(ctx, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), nil, lido, actor); err == nil || !strings.Contains(err.Error(), "mudou") {
		t.Fatalf("fechou fevereiro com batida gravada depois da leitura: %v", err)
	}
	// O turno de fevereiro (começa 14:00, 8 h depois da saída) segue tratável.
	if _, err := uc.IncluirBatida(ctx, employee.IncluirBatidaDTO{Codigo: code, Em: "2027-02-01T14:00", Motivo: "entrada esquecida"}); err != nil {
		t.Fatalf("turno de fevereiro: %v", err)
	}
}

// QA-113: no AFD 1510 vale só o PIS (não o CPF de outra pessoa com os mesmos
// dígitos) e, com o PIS em dois cadastros (recontratação), a batida vai uma vez
// só, para o cadastro ativo.
func TestAFD1510CasaSoPeloPISEUmaVez(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, nil)
	pis := "1" + strconv.FormatInt(testutil.UniqueCode()%10_000_000_000, 10)
	for len(pis) < 11 {
		pis += "0"
	}
	pessoa := func(nome, cpf, pisDele, deslig string) int64 {
		var e int64
		if err := pool.QueryRow(t.Context(), `INSERT INTO employees(code,name,created_by,enterprise_id,contract_type,admission_date,termination_date,situation)
			VALUES($1,$2,$3,$4,'CLT','2020-01-01',NULLIF($5,'')::date,(CASE WHEN $5 = '' THEN 'ACTIVE' ELSE 'INACTIVE' END)::situation_enum) RETURNING id`,
			testutil.UniqueCode(), nome, actor, a.ID, deslig).Scan(&e); err != nil {
			t.Fatal(err)
		}
		testutil.Exec(t, pool, `INSERT INTO employee_personal_data(employee_id,enterprise_id,cpf,pis) VALUES($1,$2,$3,NULLIF($4,''))`, e, a.ID, cpf, pisDele)
		return e
	}
	antigo := pessoa("RUI ANTIGO", "39053344705", pis, "2024-01-31")
	atual := pessoa("RUI ATUAL", "52998224725", pis, "")
	outro := pessoa("CPF IGUAL AO PIS", pis, "", "")

	uc := &employee.PontoUseCase{Store: repo.NewPonto(pool), Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: true}}
	imp, err := uc.Importar(a.Ctx, "rel.txt", "000000001"+"3"+"05042027"+"0800"+"0"+pis+"\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if imp.Importadas != 1 || imp.Repetidas != 0 {
		t.Fatalf("uma batida, uma pessoa: %+v", imp)
	}
	var quem []int64
	rows, _ := pool.Query(t.Context(), `SELECT employee_id FROM time_punches WHERE import_id = $1`, imp.ID)
	for rows.Next() {
		var x int64
		_ = rows.Scan(&x)
		quem = append(quem, x)
	}
	rows.Close()
	if len(quem) != 1 || quem[0] != atual {
		t.Fatalf("a batida foi para %v (atual %d, antigo %d, CPF igual %d)", quem, atual, antigo, outro)
	}
}
