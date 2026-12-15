//go:build integration

// Revisão de 14/12/2026 do cadastro de funcionário: estrangeiro, custo-hora
// calculado (e escondido de quem não é do RH), EPI sem escolher almoxarifado,
// certificado do treinamento, setor sincronizado com o login, desligados com
// pendências (planejador, inspetor, motorista) e o alerta de habilitação
// exigida pelo setor. Sempre com duas empresas.
package employee_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	stockentity "github.com/FelipePn10/panossoerp/internal/domain/stock/entity"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	notificationrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/notification"
	stockrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func TestRevisaoDoCadastroDeFuncionario(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{`DELETE FROM notification_alerts WHERE enterprise_id=$1`, `DELETE FROM notification_outbox WHERE enterprise_id=$1`,
				`DELETE FROM enterprise_notification_subscriptions WHERE enterprise_id=$1`} {
				if _, err := pool.Exec(bg, q, e.ID); err != nil {
					t.Logf("limpeza %s: %v", q, err)
				}
			}
		}
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(bg, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	pessoa := func(empresa int64, nome string) (int64, int64) {
		code := testutil.UniqueCode()
		return id(`INSERT INTO employees(code,name,created_by,enterprise_id) VALUES($1,$2,$3,$4) RETURNING id`, code, nome, actor, empresa), code
	}
	emps := repo.NewRepository(pool)

	// ── 1. Estrangeiro e custo-hora calculado ──────────────────────────────
	exec(`INSERT INTO countries(sigla,name) VALUES('HTI','Haiti') ON CONFLICT (sigla) DO NOTHING`)
	_, anaCode := pessoa(a.ID, "ANA")
	exec(`UPDATE employees SET weekly_hours = 44 WHERE code = $1`, anaCode)
	rh := &employee.PersonalDataUseCase{Repo: emps, Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: true}}
	if _, err := rh.Save(a.Ctx, anaCode, request.EmployeePersonalDataDTO{BirthCountry: "HTI", BirthUF: "SP"}); err == nil ||
		!strings.Contains(err.Error(), "UF de nascimento") {
		t.Fatalf("estrangeira com UF de nascimento: %v", err)
	}
	if _, err := rh.Save(a.Ctx, anaCode, request.EmployeePersonalDataDTO{BirthCountry: "XYZ"}); err == nil || !strings.Contains(err.Error(), "país") {
		t.Fatalf("país inexistente: %v", err)
	}
	salario := decimal.NewFromInt(3300)
	p, err := rh.Save(a.Ctx, anaCode, request.EmployeePersonalDataDTO{NationalityCountry: "hti", BirthCountry: "HTI", BirthCity: "Porto Príncipe",
		Passport: "ab123456", RNM: "v1234567", ArrivalDate: "2024-03-10", Salary: &salario, SalaryType: "MENSAL"})
	if err != nil {
		t.Fatalf("estrangeira: %v", err)
	}
	if p.NationalityCountry != "HTI" || p.Passport != "AB123456" || p.RNM != "V1234567" || p.ArrivalDate != "2024-03-10" {
		t.Fatalf("dados do estrangeiro: %+v", p.EmployeePersonalDataDTO)
	}
	if p.HourlyCost != "15.0000" {
		t.Fatalf("custo-hora 3300 ÷ 220: %s", p.HourlyCost)
	}
	upd := &employee.UpdateEmployeeUseCase{Repo: emps, Auth: fakeAuth{user: actor}}
	quarenta := decimal.NewFromInt(40)
	digitado := decimal.NewFromInt(999)
	r, err := upd.Execute(a.Ctx, request.UpdateEmployeeDTO{Code: anaCode, EmployeeFieldsDTO: request.EmployeeFieldsDTO{WeeklyHours: &quarenta, HourlyCost: &digitado}})
	if err != nil {
		t.Fatal(err)
	}
	if r.HourlyCost != "" {
		t.Fatalf("o cadastro geral mostra o custo-hora (deixa deduzir o salário): %q", r.HourlyCost)
	}
	var custo decimal.Decimal
	_ = pool.QueryRow(bg, `SELECT hourly_cost FROM employees WHERE code=$1`, anaCode).Scan(&custo)
	if !custo.Equal(decimal.RequireFromString("16.5")) {
		t.Fatalf("custo-hora com 40 h (o digitado é ignorado): %s", custo)
	}
	if _, err := (&employee.PersonalDataUseCase{Repo: emps, Auth: fakeAuth{user: actor}, Acesso: fakeRH{}}).Get(a.Ctx, anaCode); err == nil {
		t.Fatal("quem não é do RH leu o custo-hora")
	}
	if _, err := rh.Get(b.Ctx, anaCode); err == nil {
		t.Fatal("a empresa B leu os dados pessoais da A")
	}
	hist, err := (&employee.EmployeeHistoryUseCase{Repo: emps, Auth: fakeAuth{user: actor}}).Execute(a.Ctx, anaCode)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hist {
		if h.HourlyCost != nil {
			t.Fatalf("o histórico mostra o custo-hora: %+v", h)
		}
	}
	t.Log("✓ estrangeiro e custo-hora calculado, só para o RH")

	// ── 2. EPI: o sistema acha o almoxarifado ─────────────────────────────
	bota := testutil.UniqueCode()
	almox := func(nome string) int64 {
		return id(`INSERT INTO warehouse(code,description,created_by,location,type,disposition,reservations_allowed,enterprise_id) VALUES($1,$2,$3,'INTERNO','NORMAL',TRUE,TRUE,$4) RETURNING id`,
			"W"+uuid.NewString()[:7], nome, actor, a.ID)
	}
	w1, w2 := almox("Almox do item"), almox("Almox grande")
	exec(`INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id,name) VALUES($1,$2,$3,$4,$5,'BOTA DE SEGURANCA')`,
		bota, strings.ToUpper(uuid.NewString()), w1, actor, a.ID)
	entrada := func(w int64, q int64) {
		tx, err := pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		if err := stockrepo.CreateMovementTx(bg, tx, a.ID, &stockentity.StockMovement{ItemCode: bota, WarehouseID: w, MovementType: stockentity.MovementTypeIn,
			Quantity: decimal.NewFromInt(q), UnitPrice: decimal.NewFromInt(50), CreatedBy: actor}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(bg); err != nil {
			t.Fatal(err)
		}
	}
	entrada(w1, 5)
	entrada(w2, 20)
	seg := &employee.SafetyUseCase{Store: repo.NewSafety(pool), Employees: emps, Auth: fakeAlmox{fakeAuth{user: actor}},
		Now: func() time.Time { return time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC) }}
	epi, err := seg.SaveEpiItem(a.Ctx, 0, employee.EpiItemDTO{ItemCode: bota, CANumber: "12345", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	d1, err := seg.Deliver(a.Ctx, anaCode, employee.EpiDeliveryDTO{EpiItemID: epi.ID, Quantity: decimal.NewFromInt(3), DeliveredOn: "2026-12-14"})
	if err != nil || d1.WarehouseID != w1 || d1.WarehouseName != "Almox do item" {
		t.Fatalf("1ª entrega sai do almoxarifado do item: %+v %v", d1, err)
	}
	d2, err := seg.Deliver(a.Ctx, anaCode, employee.EpiDeliveryDTO{EpiItemID: epi.ID, Quantity: decimal.NewFromInt(10), DeliveredOn: "2026-12-14"})
	if err != nil || d2.WarehouseID != w2 {
		t.Fatalf("sem saldo no do item, sai do de maior saldo: %+v %v", d2, err)
	}
	if _, err := seg.Deliver(a.Ctx, anaCode, employee.EpiDeliveryDTO{EpiItemID: epi.ID, Quantity: decimal.NewFromInt(50), DeliveredOn: "2026-12-14"}); err == nil ||
		!strings.Contains(err.Error(), "sem saldo livre") {
		t.Fatalf("sem saldo: %v", err)
	}
	var kardex int
	_ = pool.QueryRow(bg, `SELECT count(*) FROM stock_movements WHERE item_code=$1 AND reference_type='EPI' AND enterprise_id=$2`, bota, a.ID).Scan(&kardex)
	if kardex != 2 {
		t.Fatalf("as entregas no kardex: %d", kardex)
	}
	lista, _ := seg.Deliveries(a.Ctx, anaCode)
	if len(lista) != 2 || lista[0].WarehouseName == "" {
		t.Fatalf("entregas com o almoxarifado: %+v", lista)
	}
	if _, err := seg.Deliver(b.Ctx, anaCode, employee.EpiDeliveryDTO{EpiItemID: epi.ID, Quantity: decimal.NewFromInt(1)}); err == nil {
		t.Fatal("a empresa B entregou EPI da A")
	}
	t.Log("✓ EPI sai do almoxarifado certo e vai ao kardex")

	// ── 3. Certificado do treinamento ──────────────────────────────────────
	arquivo := func(empresa int64) uuid.UUID {
		var u uuid.UUID
		if err := pool.QueryRow(bg, `INSERT INTO arquivos(enterprise_id,nome,tipo_conteudo,formato,tamanho,sha256,created_by)
			VALUES($1,'nr12.pdf','application/pdf','PDF',10,$2,$3) RETURNING id`, empresa, strings.Repeat("ab", 32), actor).Scan(&u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	pdfA, pdfB := arquivo(a.ID), arquivo(b.ID)
	curso, err := seg.SaveCourse(a.Ctx, 0, employee.TrainingCourseDTO{Code: "NR12" + uuid.NewString()[:4], Name: "NR-12", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	sa := pdfA.String()
	tr, err := seg.RecordTraining(a.Ctx, anaCode, employee.TrainingRecordDTO{CourseID: curso.ID, CompletedOn: "2026-12-01", CertificateFileID: &sa})
	if err != nil {
		t.Fatal(err)
	}
	sb := pdfB.String()
	if err := seg.SetTrainingCertificate(a.Ctx, anaCode, tr.ID, &sb); err == nil {
		t.Fatal("aceitou certificado de arquivo da empresa B")
	}
	if err := seg.SetTrainingCertificate(b.Ctx, anaCode, tr.ID, &sb); err == nil {
		t.Fatal("a empresa B trocou o certificado da A")
	}
	trs, _ := seg.Trainings(a.Ctx, anaCode)
	if len(trs) != 1 || trs[0].CertificateFileID == nil || *trs[0].CertificateFileID != pdfA || trs[0].CertificateName != "nr12.pdf" {
		t.Fatalf("treinamento com certificado: %+v", trs)
	}
	var emUso bool
	_ = pool.QueryRow(bg, `SELECT arquivo_em_uso($1)`, pdfA).Scan(&emUso)
	if !emUso {
		t.Fatal("a varredura apagaria o certificado (arquivo_em_uso = false)")
	}
	if err := seg.SetTrainingCertificate(a.Ctx, anaCode, tr.ID, nil); err != nil {
		t.Fatal(err)
	}
	t.Log("✓ certificado anexado, só da própria empresa")

	// ── 4. Setor sincroniza o login ────────────────────────────────────────
	login := uuid.New()
	exec(`INSERT INTO users (id, name, email, password, role) VALUES ($1, 'Login setor', $2, 'x', 'USER')`, login, fmt.Sprintf("setor-%s@teste.local", login.String()[:8]))
	exec(`INSERT INTO user_enterprises (user_id, enterprise_id, role) VALUES ($1, $2, 'USER')`, login, a.ID)
	t.Cleanup(func() {
		_, _ = pool.Exec(bg, `UPDATE employees SET user_id = NULL WHERE user_id = $1`, login)
		_, _ = pool.Exec(bg, `DELETE FROM user_enterprises WHERE user_id = $1`, login)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1`, login)
	})
	setor := func(cod string) string {
		var u string
		if err := pool.QueryRow(bg, `INSERT INTO enterprise_departments(enterprise_id,code,name) VALUES($1,$2,$2) RETURNING id::text`, a.ID, cod).Scan(&u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	s1, s2 := setor("S1"+uuid.NewString()[:5]), setor("S2"+uuid.NewString()[:5])
	membros := func(dep string) int {
		var n int
		_ = pool.QueryRow(bg, `SELECT count(*) FROM enterprise_department_users WHERE department_id=$1::uuid AND user_id=$2`, dep, login).Scan(&n)
		return n
	}
	exec(`UPDATE employees SET user_id=$2, department_id=$3::uuid WHERE code=$1`, anaCode, login, s1)
	if membros(s1) != 1 {
		t.Fatal("o login não entrou no setor do funcionário")
	}
	exec(`UPDATE employees SET department_id=$2::uuid WHERE code=$1`, anaCode, s2)
	if membros(s1) != 0 || membros(s2) != 1 {
		t.Fatalf("mudança de setor: s1=%d s2=%d", membros(s1), membros(s2))
	}
	t.Log("✓ setor do funcionário leva o login junto")

	// ── 5. Alerta: habilitação exigida pelo setor ──────────────────────────
	hab := id(`INSERT INTO qualifications(enterprise_id,code,name) VALUES($1,$2,'NR-35') RETURNING id`, a.ID, "NR35"+uuid.NewString()[:4])
	exec(`INSERT INTO department_qualifications(enterprise_id,department_id,qualification_id) VALUES($1,$2::uuid,$3)`, a.ID, s2, hab)
	exec(`INSERT INTO enterprise_notification_subscriptions(enterprise_id,event_key,cadence,created_by) VALUES($1,'RH_HABILITACAO_EXIGIDA_IRREGULAR','RESUMO_DIARIO',$2)`, a.ID, actor)
	notif := notificationrepo.New(pool)
	if err := notif.ScheduleOperationalAlerts(bg); err != nil {
		t.Fatal(err)
	}
	var chave string
	if err := pool.QueryRow(bg, `SELECT deduplication_key FROM notification_outbox WHERE enterprise_id=$1 AND event_key='RH_HABILITACAO_EXIGIDA_IRREGULAR'`, a.ID).Scan(&chave); err != nil ||
		!strings.HasSuffix(chave, ":falta") {
		t.Fatalf("alerta da habilitação em falta: %q %v", chave, err)
	}
	var outraEmpresa int
	_ = pool.QueryRow(bg, `SELECT count(*) FROM notification_outbox WHERE enterprise_id=$1 AND event_key='RH_HABILITACAO_EXIGIDA_IRREGULAR'`, b.ID).Scan(&outraEmpresa)
	if outraEmpresa != 0 {
		t.Fatal("alerta na empresa B")
	}
	anaID := id(`SELECT id FROM employees WHERE code=$1`, anaCode)
	exec(`INSERT INTO notification_alerts(enterprise_id,event_key,aggregate_type,aggregate_internal_id,deduplication_key,severity,summary)
		VALUES($1,'RH_HABILITACAO_EXIGIDA_IRREGULAR','FUNCIONARIO_HABILITACAO',$2,$3,'ATENCAO','falta NR-35')`, a.ID, fmt.Sprintf("%d:%d", anaID, hab), chave)
	exec(`INSERT INTO employee_qualifications(enterprise_id,employee_id,qualification_id,obtained_on,valid_until,created_by) VALUES($1,$2,$3,'2026-12-01','2028-12-01',$4)`,
		a.ID, anaID, hab, actor)
	if err := notif.ScheduleOperationalAlerts(bg); err != nil {
		t.Fatal(err)
	}
	var estado string
	_ = pool.QueryRow(bg, `SELECT state FROM notification_alerts WHERE enterprise_id=$1 AND deduplication_key=$2`, a.ID, chave).Scan(&estado)
	if estado != "RESOLVIDO" {
		t.Fatalf("alerta não resolveu com a habilitação válida: %s", estado)
	}
	t.Log("✓ alerta da habilitação exigida abre e resolve")

	// ── 6. Desligado com pendências: planejador, inspetor, motorista ───────
	sai, saiCode := pessoa(a.ID, "SAINDO DA SILVA")
	recebe, recebeCode := pessoa(a.ID, "RECEBE")
	for _, r := range []string{"PLANEJADOR", "INSPETOR", "MOTORISTA"} {
		exec(`INSERT INTO employee_roles(enterprise_id,employee_id,role) VALUES($1,$2,$3)`, a.ID, recebe, r)
	}
	exec(`INSERT INTO employee_personal_data(employee_id,enterprise_id,cpf) VALUES($1,$2,'52998224725')`, recebe, a.ID)
	item := testutil.UniqueCode()
	exec(`INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id,name,planner_employee_code) VALUES($1,$2,$6,$3,$4,'CHAPA',$5)`,
		item, strings.ToUpper(uuid.NewString()), actor, a.ID, saiCode, w1)
	exec(`INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,inspector_employee_id) VALUES($1,$2,'MANUAL',$3,10,$4)`,
		a.ID, testutil.UniqueCode(), item, sai)
	exec(`INSERT INTO shipments(code,created_by,enterprise_id,driver_employee_id,driver_name) VALUES($1,$2,$3,$4,'SAINDO DA SILVA')`, testutil.UniqueCode(), actor, a.ID, sai)
	exec(`UPDATE employees SET termination_date = '2026-12-01', situation = 'INACTIVE' WHERE id = $1`, sai)
	hand := &employee.HandoverUseCase{Store: repo.NewHandover(pool), Employees: emps, Auth: fakeAuth{user: actor}}
	saidos, err := hand.Leavers(a.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	var dele *employee.LeaverResponse
	for i := range saidos {
		if saidos[i].Code == saiCode {
			dele = &saidos[i]
		}
	}
	if dele == nil || dele.Total != 3 || len(dele.Pendencies) != 3 {
		t.Fatalf("desligado com 3 pendências: %+v", dele)
	}
	if outros, _ := hand.Leavers(b.Ctx); len(outros) != 0 {
		t.Fatalf("a empresa B vê desligados da A: %+v", outros)
	}
	mov, err := hand.Transfer(a.Ctx, saiCode, employee.HandoverDTO{ToCode: recebeCode, Kinds: []string{"PLANEJADOR_ITEM", "LOTE_INSPECAO", "ROMANEIO"}})
	if err != nil || mov.Moved["ROMANEIO"] != 1 || mov.Moved["PLANEJADOR_ITEM"] != 1 || mov.Moved["LOTE_INSPECAO"] != 1 {
		t.Fatalf("passagem depois do desligamento: %+v %v", mov, err)
	}
	var motorista, doc string
	_ = pool.QueryRow(bg, `SELECT driver_name, COALESCE(driver_document,'') FROM shipments WHERE driver_employee_id=$1`, recebe).Scan(&motorista, &doc)
	if motorista != "RECEBE" || doc != "52998224725" {
		t.Fatalf("romaneio com o novo motorista: %q %q", motorista, doc)
	}
	if saidos, _ = hand.Leavers(a.Ctx); len(saidos) > 0 {
		for _, s := range saidos {
			if s.Code == saiCode {
				t.Fatalf("continua na lista depois de passar tudo: %+v", s)
			}
		}
	}
	t.Log("✓ desligado aparece ao RH até passar as pendências")
}
