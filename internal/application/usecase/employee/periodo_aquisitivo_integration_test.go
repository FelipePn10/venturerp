//go:build integration

// Período aquisitivo (migração 551): as férias saem do período, com o direito
// reduzido por faltas, em até 3 partes (uma de 14+), sem estourar o saldo
// nem em gravações simultâneas; a ausência pode levar a delegação das
// aprovações; tudo por empresa.
package employee_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	notificationrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/notification"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func TestPeriodoAquisitivoDeFerias(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{`DELETE FROM notification_alerts WHERE enterprise_id=$1`, `DELETE FROM notification_outbox WHERE enterprise_id=$1`,
				`DELETE FROM enterprise_notification_subscriptions WHERE enterprise_id=$1`, `DELETE FROM aprovacao_delegacoes WHERE enterprise_id=$1`} {
				_, _ = pool.Exec(t.Context(), q, e.ID)
			}
		}
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	pessoa := func(empresa int64, nome, admissao string) (int64, int64) {
		code := testutil.UniqueCode()
		var id int64
		if err := pool.QueryRow(t.Context(), `INSERT INTO employees(code,name,created_by,enterprise_id,admission_date) VALUES($1,$2,$3,$4,$5::date) RETURNING id`,
			code, nome, actor, empresa, admissao).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id, code
	}
	hoje := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	uc := &employee.HealthUseCase{Store: repo.NewHealth(pool), Employees: repo.NewRepository(pool), Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: true},
		Now: func() time.Time { return hoje }}
	ferias := func(code int64, ini, fim string) (*entity.Absence, error) {
		return uc.AddAbsence(a.Ctx, code, employee.AbsenceDTO{Kind: "FERIAS", StartsOn: ini, EndsOn: fim})
	}

	// ── 1. Faltas reduzem o direito; partes de 14+ e 5+ ────────────────────
	anaID, ana := pessoa(a.ID, "ANA", "2024-03-01")
	exec(`INSERT INTO employee_absences(enterprise_id,employee_id,kind,starts_on,ends_on,created_by) VALUES($1,$2,'FALTA','2024-06-03','2024-06-09',$3)`, a.ID, anaID, actor)
	if _, err := ferias(ana, "2025-02-20", "2025-03-01"); err == nil || !strings.Contains(err.Error(), "nenhum período") {
		t.Fatalf("férias antes de completar o 1º período: %v", err)
	}
	p1, err := ferias(ana, "2025-06-02", "2025-06-11")
	if err != nil || p1.AcquisitionStart == nil || !p1.AcquisitionStart.Equal(time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("1ª parte (10 dias): %v %+v", err, p1)
	}
	if _, err := ferias(ana, "2025-07-01", "2025-07-10"); err == nil || !strings.Contains(err.Error(), "14 dias") {
		t.Fatalf("10 + 10 sem parte de 14: %v", err)
	}
	if _, err := ferias(ana, "2025-07-01", "2025-07-14"); err != nil {
		t.Fatalf("10 + 14 com direito 24 (7 faltas): %v", err)
	}
	// O 1º período está quitado: a próxima vai para o 2º, que só se completa em 01/03/2026.
	if _, err := ferias(ana, "2026-02-02", "2026-02-11"); err == nil || !strings.Contains(err.Error(), "nenhum período") {
		t.Fatalf("férias com o 1º quitado e o 2º incompleto: %v", err)
	}
	// Informando um período que não existe.
	if _, err := uc.AddAbsence(a.Ctx, ana, employee.AbsenceDTO{Kind: "FERIAS", StartsOn: "2026-04-01", EndsOn: "2026-04-30", AcquisitionStart: "2024-03-02"}); err == nil {
		t.Fatal("aceitou período aquisitivo inexistente")
	}
	aviso, err := ferias(ana, "2027-02-15", "2027-03-16")
	if err != nil || !strings.Contains(aviso.Warning, "dobro") {
		t.Fatalf("30 dias passando do prazo para gozo: %v %+v", err, aviso)
	}
	ps, err := uc.AcquisitionPeriods(a.Ctx, ana)
	if err != nil || len(ps) != 3 {
		t.Fatalf("períodos: %v %+v", err, ps)
	}
	if ps[0].Right != 24 || ps[0].Absences != 7 || ps[0].Status != entity.PeriodDone || len(ps[0].Fractions) != 2 ||
		ps[1].Status != entity.PeriodDone || ps[2].Status != entity.PeriodAcquiring {
		t.Fatalf("situação dos períodos: %+v", ps)
	}
	t.Log("✓ direito pelas faltas, partes e períodos")

	// ── 2. Duas gravações ao mesmo tempo não estouram o saldo ──────────────
	_, bruno := pessoa(a.ID, "BRUNO", "2025-01-01")
	var wg sync.WaitGroup
	erros := make([]error, 2)
	for i, ini := range []string{"2026-02-02", "2026-03-02"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fim, _ := time.Parse("2006-01-02", ini)
			_, erros[i] = ferias(bruno, ini, fim.AddDate(0, 0, 19).Format("2006-01-02"))
		}()
	}
	wg.Wait()
	if (erros[0] == nil) == (erros[1] == nil) {
		t.Fatalf("20 + 20 dias no mesmo período: %v / %v", erros[0], erros[1])
	}

	// ── 3. Isolamento ──────────────────────────────────────────────────────
	if _, err := uc.AcquisitionPeriods(b.Ctx, ana); err == nil {
		t.Fatal("a empresa B leu os períodos da A")
	}
	if _, err := uc.AddAbsence(b.Ctx, ana, employee.AbsenceDTO{Kind: "FERIAS", StartsOn: "2026-04-01", EndsOn: "2026-04-30"}); err == nil {
		t.Fatal("a empresa B lançou férias na pessoa da A")
	}

	// ── 4. Substituto nas aprovações durante a ausência ────────────────────
	sufixo := testutil.UniqueCode()
	login := func(nome string) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO users (id, name, email, password, role) VALUES ($1, $2, $3, 'x', 'USER')`, id, nome, fmt.Sprintf("ferias-%s-%d@teste.local", strings.ToLower(nome), sufixo))
		exec(`INSERT INTO user_enterprises(user_id, enterprise_id, role) VALUES ($1, $2, 'USER')`, id, a.ID)
		t.Cleanup(func() {
			_, _ = pool.Exec(t.Context(), `DELETE FROM aprovacao_delegacoes WHERE titular = $1 OR substituto = $1`, id)
			_, _ = pool.Exec(t.Context(), `DELETE FROM user_enterprises WHERE user_id = $1`, id)
			_, _ = pool.Exec(t.Context(), `DELETE FROM users WHERE id = $1`, id)
		})
		return id
	}
	carlaID, carla := pessoa(a.ID, "CARLA", "2024-01-01")
	daviID, davi := pessoa(a.ID, "DAVI", "2024-01-01")
	_, outra := pessoa(b.ID, "EVA", "2024-01-01")
	sub := func(c int64) *int64 { return &c }
	if _, err := uc.AddAbsence(a.Ctx, carla, employee.AbsenceDTO{Kind: "FERIAS", StartsOn: "2027-01-04", EndsOn: "2027-01-23", ApprovalSubstituteCode: sub(davi)}); err == nil ||
		!strings.Contains(err.Error(), "não tem login") {
		t.Fatalf("delegação de quem não tem login: %v", err)
	}
	exec(`UPDATE employees SET user_id = $1 WHERE id = $2`, login("Carla"), carlaID)
	if _, err := uc.AddAbsence(a.Ctx, carla, employee.AbsenceDTO{Kind: "FERIAS", StartsOn: "2027-01-04", EndsOn: "2027-01-23", ApprovalSubstituteCode: sub(outra)}); err == nil {
		t.Fatal("substituto de outra empresa aceito")
	}
	daviUser := login("Davi")
	exec(`UPDATE employees SET user_id = $1 WHERE id = $2`, daviUser, daviID)
	// QA-097: quem não é administrador não delega as aprovações de outra
	// pessoa pela ausência (nem para si).
	rh := *uc
	rh.Auth = fakeAuth{user: daviUser}
	if _, err := rh.AddAbsence(a.Ctx, carla, employee.AbsenceDTO{Kind: "FOLGA", StartsOn: "2027-01-04", EndsOn: "2027-01-04", ApprovalSubstituteCode: sub(davi)}); err == nil ||
		!strings.Contains(err.Error(), "administrador") {
		t.Fatalf("usuário comum se fez substituto da CARLA pela ausência: %v", err)
	}
	uc.Auth = fakeAuth{user: actor, admin: true}
	fer, err := uc.AddAbsence(a.Ctx, carla, employee.AbsenceDTO{Kind: "FERIAS", StartsOn: "2027-01-04", EndsOn: "2027-01-23", ApprovalSubstituteCode: sub(davi)})
	if err != nil || fer.SubstituteName != "DAVI" {
		t.Fatalf("férias com substituto: %v %+v", err, fer)
	}
	var n int
	_ = pool.QueryRow(t.Context(), `SELECT count(*) FROM aprovacao_delegacoes WHERE enterprise_id=$1 AND absence_id=$2 AND inicio='2027-01-04' AND fim='2027-01-23'`, a.ID, fer.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("delegação da ausência: %d", n)
	}
	if l, _ := uc.Absences(a.Ctx, carla); len(l) != 1 || l[0].SubstituteName != "DAVI" {
		t.Fatalf("lista sem o substituto: %+v", l)
	}
	if err := uc.DeleteAbsence(a.Ctx, carla, fer.ID); err != nil {
		t.Fatal(err)
	}
	_ = pool.QueryRow(t.Context(), `SELECT count(*) FROM aprovacao_delegacoes WHERE absence_id=$1`, fer.ID).Scan(&n)
	if n != 0 {
		t.Fatal("a delegação ficou depois de apagar a ausência")
	}
	// QA-115: delegação já existente no período é conflito (409), não erro 500.
	testutil.Exec(t, pool, `INSERT INTO aprovacao_delegacoes (enterprise_id, titular, substituto, inicio, fim, motivo, created_by)
		SELECT $1, c.user_id, d.user_id, '2027-02-01', '2027-02-05', 'viagem', $2 FROM employees c, employees d
		 WHERE c.enterprise_id = $1 AND c.code = $3 AND d.enterprise_id = $1 AND d.code = $4`, a.ID, actor, carla, davi)
	_, err = uc.AddAbsence(a.Ctx, carla, employee.AbsenceDTO{Kind: "FOLGA", StartsOn: "2027-02-02", EndsOn: "2027-02-02", ApprovalSubstituteCode: sub(davi)})
	var conflito *errorsuc.ConflictError
	if !errors.As(err, &conflito) || !strings.Contains(err.Error(), "já há delegação") {
		t.Fatalf("delegação sobreposta deveria ser conflito com a mensagem do banco: %T %v", err, err)
	}
	t.Log("✓ substituto nas aprovações junto com a ausência")

	// ── 5. Alerta de férias a vencer (prazo pelo CURRENT_DATE do banco) ─────
	var dbHoje time.Time
	_ = pool.QueryRow(t.Context(), `SELECT CURRENT_DATE`).Scan(&dbHoje)
	// Admitida há 2 anos menos 30 dias: o 1º período vence para gozo em 30 dias.
	fabiID, _ := pessoa(a.ID, "FABI", dbHoje.AddDate(-2, 0, 30).Format("2006-01-02"))
	gutoID, _ := pessoa(b.ID, "GUTO", dbHoje.AddDate(-2, 0, 30).Format("2006-01-02"))
	for _, e := range []testutil.Empresa{a, b} {
		exec(`INSERT INTO enterprise_notification_subscriptions(enterprise_id,event_key,cadence,created_by) VALUES($1,'RH_FERIAS_A_VENCER','RESUMO_DIARIO',$2)`, e.ID, actor)
	}
	if err := notificationrepo.New(pool).ScheduleOperationalAlerts(t.Context()); err != nil {
		t.Fatal(err)
	}
	var naA, naB int
	_ = pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_outbox WHERE enterprise_id=$1 AND event_key='RH_FERIAS_A_VENCER' AND aggregate_internal_id LIKE $2`,
		a.ID, fmt.Sprintf("%d:%%", fabiID)).Scan(&naA)
	_ = pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_outbox WHERE enterprise_id=$1 AND event_key='RH_FERIAS_A_VENCER' AND aggregate_internal_id LIKE $2`,
		b.ID, fmt.Sprintf("%d:%%", gutoID)).Scan(&naB)
	if naA != 1 || naB != 1 {
		t.Fatalf("alerta de férias a vencer: A=%d B=%d (cada empresa o seu)", naA, naB)
	}
	var semVazar int
	_ = pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_outbox o JOIN employees e ON e.id::text = split_part(o.aggregate_internal_id, ':', 1)
		WHERE o.event_key='RH_FERIAS_A_VENCER' AND o.enterprise_id = ANY($1) AND e.enterprise_id <> o.enterprise_id`, []int64{a.ID, b.ID}).Scan(&semVazar)
	if semVazar != 0 {
		t.Fatal("alerta de férias na empresa errada")
	}
	t.Log("✓ alerta de férias a vencer por empresa")
}
