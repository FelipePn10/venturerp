//go:build integration

// Fase D do cadastro de funcionário: EPI com CA (sai e volta pelo estoque),
// ferramenta em posse, treinamento que gera/renova a habilitação, matriz de
// competências por setor e as pendências de devolução no desligamento.
package employee_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	stockentity "github.com/FelipePn10/panossoerp/internal/domain/stock/entity"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	notificationrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/notification"
	stockrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

type fakeAlmox struct{ fakeAuth }

func (fakeAlmox) CanCreateStockMovement(context.Context) bool { return true }

func TestEpiFerramentaTreinamentoEMatriz(t *testing.T) {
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
	setor := "PRD" + strings.ToUpper(uuid.NewString()[:5])
	exec(`INSERT INTO enterprise_departments(enterprise_id,code,name) VALUES($1,$2,'Produção')`, a.ID, setor)
	pessoa := func(empresa int64, nome string) (int64, int64) {
		code := testutil.UniqueCode()
		return id(`INSERT INTO employees(code,name,created_by,enterprise_id,department_id) VALUES($1,$2,$3,$4,
			(SELECT id FROM enterprise_departments WHERE enterprise_id=$4 AND code=$5)) RETURNING id`, code, nome, actor, empresa, setor), code
	}
	anaID, anaCode := pessoa(a.ID, "ANA")
	_, betoCode := pessoa(a.ID, "BETO")
	_, outraCode := pessoa(b.ID, "DA OUTRA")

	// Luva com CA, troca em 30 dias, 10 no almoxarifado a R$ 4,00.
	luva := testutil.UniqueCode()
	exec(`INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id,name) VALUES($1,$2,$1,$3,$4,'LUVA NITRILICA')`,
		luva, strings.ToUpper(uuid.NewString()), actor, a.ID)
	almox := id(`INSERT INTO warehouse(code,description,created_by,location,type,disposition,reservations_allowed,enterprise_id) VALUES($1,'Almox',$2,'INTERNO','NORMAL',TRUE,TRUE,$3) RETURNING id`,
		"EPI"+uuid.NewString()[:6], actor, a.ID)
	tx, err := pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if err := stockrepo.CreateMovementTx(bg, tx, a.ID, &stockentity.StockMovement{ItemCode: luva, WarehouseID: almox, MovementType: stockentity.MovementTypeIn,
		Quantity: decimal.NewFromInt(10), UnitPrice: decimal.NewFromInt(4), CreatedBy: actor}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	saldo := func() decimal.Decimal {
		var q decimal.Decimal
		_ = pool.QueryRow(bg, `SELECT COALESCE(SUM(quantity),0) FROM stock_balances WHERE item_code=$1 AND warehouse_id=$2`, luva, almox).Scan(&q)
		return q
	}

	hoje := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	uc := &employee.SafetyUseCase{Store: repo.NewSafety(pool), Employees: repo.NewRepository(pool), Auth: fakeAlmox{fakeAuth{user: actor}},
		Now: func() time.Time { return hoje }, PIN: repo.NewShopFloor(pool)}
	dias := 30
	epi, err := uc.SaveEpiItem(a.Ctx, 0, employee.EpiItemDTO{ItemCode: luva, CANumber: "41503", CAValidUntil: strp("2027-06-30"), ReplaceDays: &dias, Active: true})
	if err != nil || epi.ItemName != "LUVA NITRILICA" {
		t.Fatalf("EPI: %+v %v", epi, err)
	}
	if _, err := uc.SaveEpiItem(b.Ctx, 0, employee.EpiItemDTO{ItemCode: luva, CANumber: "1", Active: true}); err == nil {
		t.Fatal("a empresa B cadastrou como EPI o item da A")
	}

	// Entrega de 2 pares em 01/11: sai do estoque com a referência, troca em 01/12.
	d, err := uc.Deliver(a.Ctx, anaCode, employee.EpiDeliveryDTO{EpiItemID: epi.ID, Quantity: decimal.NewFromInt(2), WarehouseID: almox, DeliveredOn: "2026-11-01"})
	if err != nil {
		t.Fatalf("entrega: %v", err)
	}
	if !saldo().Equal(decimal.NewFromInt(8)) {
		t.Fatalf("saldo após a entrega: %s", saldo())
	}
	var ref string
	var refCode int64
	if err := pool.QueryRow(bg, `SELECT m.reference_type, m.reference_code FROM epi_deliveries d JOIN stock_movements m ON m.id=d.stock_movement_id WHERE d.id=$1`, d.ID).
		Scan(&ref, &refCode); err != nil || ref != "EPI" || refCode != d.ID {
		t.Fatalf("movimento da entrega: %s %d %v", ref, refCode, err)
	}
	// Assinatura do recebimento com o PIN do crachá (NR-6: registro eletrônico).
	if _, err := uc.SignEpi(a.Ctx, d.ID, employee.EpiSignDTO{PIN: "1234"}); err == nil || !strings.Contains(err.Error(), "ainda não tem PIN") {
		t.Fatalf("assinou sem PIN cadastrado: %v", err)
	}
	if err := repo.NewShopFloor(pool).SetPIN(a.Ctx, anaID, "4321"); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.SignEpi(a.Ctx, d.ID, employee.EpiSignDTO{PIN: "1111"}); err == nil {
		t.Fatal("assinou com o PIN errado")
	}
	if _, err := uc.SignEpi(b.Ctx, d.ID, employee.EpiSignDTO{PIN: "4321"}); err == nil {
		t.Fatal("a empresa B assinou a entrega da A")
	}
	assinada, err := uc.SignEpi(a.Ctx, d.ID, employee.EpiSignDTO{PIN: "4321"})
	if err != nil || assinada.SignedAt == nil || assinada.SignatureCode != entity.CodigoDaAssinatura(*assinada, *assinada.SignedAt) {
		t.Fatalf("assinatura: %+v %v", assinada, err)
	}
	if _, err := uc.SignEpi(a.Ctx, d.ID, employee.EpiSignDTO{PIN: "4321"}); err == nil || !strings.Contains(err.Error(), "já foi assinada") {
		t.Fatalf("assinou duas vezes: %v", err)
	}
	if lista, _ := uc.Deliveries(a.Ctx, anaCode); len(lista) != 1 || lista[0].SignatureCode != assinada.SignatureCode {
		t.Fatalf("a ficha não traz a assinatura: %+v", lista)
	}
	if venc, err := uc.Overdue(a.Ctx); err != nil || len(venc) != 1 || venc[0].ID != d.ID || venc[0].Status(hoje) != entity.EpiOverdue {
		t.Fatalf("troca vencida: %+v %v", venc, err)
	}
	if venc, _ := uc.Overdue(b.Ctx); len(venc) != 0 {
		t.Fatal("a empresa B vê a troca vencida da A")
	}
	if _, err := uc.Deliver(b.Ctx, outraCode, employee.EpiDeliveryDTO{EpiItemID: epi.ID, Quantity: decimal.NewFromInt(1), WarehouseID: almox}); err == nil {
		t.Fatal("a empresa B entregou o EPI da A")
	}
	if _, err := uc.Deliver(a.Ctx, anaCode, employee.EpiDeliveryDTO{EpiItemID: epi.ID, Quantity: decimal.NewFromInt(50), WarehouseID: almox}); err == nil {
		t.Fatal("entregou mais do que há no estoque")
	}
	if !saldo().Equal(decimal.NewFromInt(8)) {
		t.Fatalf("entrega recusada mexeu no estoque: %s", saldo())
	}
	// CA vencido: NR-6 proíbe.
	if _, err := uc.Deliver(a.Ctx, anaCode, employee.EpiDeliveryDTO{EpiItemID: epi.ID, Quantity: decimal.NewFromInt(1), WarehouseID: almox, DeliveredOn: "2027-07-01"}); err == nil {
		t.Fatal("entregou com CA vencido")
	}
	// Ferramenta em posse.
	ferr := id(`INSERT INTO tools(code,name,created_by,enterprise_id) VALUES($1,'TORQUIMETRO',$2,$3) RETURNING id`, testutil.UniqueCode(), actor, a.ID)
	serie := id(`INSERT INTO tool_serials(tool_id,serial_number,created_by) VALUES($1,'TQ-01',$2) RETURNING id`, ferr, actor)
	if livres, err := uc.AvailableTools(a.Ctx); err != nil || len(livres) != 1 {
		t.Fatalf("disponíveis: %+v %v", livres, err)
	}
	if _, err := uc.CheckOut(b.Ctx, outraCode, employee.CheckOutDTO{ToolSerialID: serie}); err == nil {
		t.Fatal("a empresa B retirou a ferramenta da A")
	}
	posse, err := uc.CheckOut(a.Ctx, anaCode, employee.CheckOutDTO{ToolSerialID: serie, DueBackOn: strp("2026-12-20")})
	if err != nil {
		t.Fatalf("retirada: %v", err)
	}
	if _, err := uc.CheckOut(a.Ctx, betoCode, employee.CheckOutDTO{ToolSerialID: serie}); err == nil {
		t.Fatal("a mesma ferramenta ficou com duas pessoas")
	}
	if livres, _ := uc.AvailableTools(a.Ctx); len(livres) != 0 {
		t.Fatal("ferramenta em posse aparece como disponível")
	}

	// Desligamento: EPI e ferramenta aparecem, mas não passam para outra pessoa.
	ho := &employee.HandoverUseCase{Store: repo.NewHandover(pool), Employees: repo.NewRepository(pool), Auth: fakeAuth{user: actor}}
	pend, err := ho.Pendencies(a.Ctx, anaCode)
	if err != nil {
		t.Fatal(err)
	}
	tipos := map[string]employee.PendencyResponse{}
	for _, p := range pend {
		tipos[p.Kind] = p
	}
	if !tipos["EPI"].ReturnOnly || tipos["EPI"].Count != 1 || !tipos["FERRAMENTA"].ReturnOnly || tipos["FERRAMENTA"].Count != 1 {
		t.Fatalf("pendências de devolução: %+v", pend)
	}
	if _, err := ho.Transfer(a.Ctx, anaCode, employee.HandoverDTO{ToCode: betoCode, Kinds: []string{"EPI"}}); err == nil {
		t.Fatal("EPI passou para outra pessoa")
	}

	// Devoluções: o EPI volta ao estoque pelo custo da saída.
	if err := uc.ReturnEpi(b.Ctx, d.ID, employee.EpiReturnDTO{Reason: "TROCA", ToStock: true}); err == nil {
		t.Fatal("a empresa B devolveu a entrega da A")
	}
	if err := uc.ReturnEpi(a.Ctx, d.ID, employee.EpiReturnDTO{Reason: "DESLIGAMENTO", ToStock: true}); err != nil {
		t.Fatalf("devolução: %v", err)
	}
	if err := uc.ReturnEpi(a.Ctx, d.ID, employee.EpiReturnDTO{Reason: "TROCA"}); err == nil {
		t.Fatal("devolveu duas vezes")
	}
	var custo decimal.Decimal
	if err := pool.QueryRow(bg, `SELECT unit_price FROM stock_movements WHERE reference_type='EPI' AND reference_code=$1 AND movement_type='IN'`, d.ID).Scan(&custo); err != nil ||
		!custo.Equal(decimal.NewFromInt(4)) || !saldo().Equal(decimal.NewFromInt(10)) {
		t.Fatalf("volta ao estoque: custo %s saldo %s %v", custo, saldo(), err)
	}
	if err := uc.ReturnTool(b.Ctx, posse.ID, ""); err == nil {
		t.Fatal("a empresa B devolveu a ferramenta da A")
	}
	if err := uc.ReturnTool(a.Ctx, posse.ID, "ok"); err != nil {
		t.Fatal(err)
	}
	if pend, _ := ho.Pendencies(a.Ctx, anaCode); len(pend) != 0 {
		t.Fatalf("sobrou pendência: %+v", pend)
	}

	// Treinamento que gera a habilitação NR-12, com validade de 12 meses.
	hab := id(`INSERT INTO qualifications(enterprise_id,code,name) VALUES($1,'NR12','Máquinas NR-12') RETURNING id`, a.ID)
	meses := 12
	curso, err := uc.SaveCourse(a.Ctx, 0, employee.TrainingCourseDTO{Code: "nr12-op", Name: "Operação segura", ValidityMonths: &meses, QualificationID: &hab, Active: true})
	if err != nil || curso.Code != "NR12-OP" || curso.QualificationName == "" {
		t.Fatalf("curso: %+v %v", curso, err)
	}
	if _, err := uc.SaveCourse(b.Ctx, 0, employee.TrainingCourseDTO{Code: "X", Name: "X", QualificationID: &hab, Active: true}); err == nil {
		t.Fatal("a empresa B ligou o curso à habilitação da A")
	}
	if _, err := uc.RecordTraining(b.Ctx, outraCode, employee.TrainingRecordDTO{CourseID: curso.ID}); err == nil {
		t.Fatal("a empresa B registrou o treinamento da A")
	}
	habDaAna := func() (time.Time, time.Time) {
		var obtida, ate time.Time
		if err := pool.QueryRow(bg, `SELECT eq.obtained_on, eq.valid_until FROM employee_qualifications eq JOIN employees e ON e.id=eq.employee_id
			WHERE e.code=$1 AND eq.qualification_id=$2`, anaCode, hab).Scan(&obtida, &ate); err != nil {
			t.Fatalf("habilitação: %v", err)
		}
		return obtida, ate
	}
	if _, err := uc.RecordTraining(a.Ctx, anaCode, employee.TrainingRecordDTO{CourseID: curso.ID, CompletedOn: "2025-12-01"}); err != nil {
		t.Fatal(err)
	}
	if _, ate := habDaAna(); ate.Format("2006-01-02") != "2026-12-01" {
		t.Fatalf("validade da habilitação: %s", ate)
	}
	// Renovação; um registro antigo lançado depois não encurta a validade.
	if _, err := uc.RecordTraining(a.Ctx, anaCode, employee.TrainingRecordDTO{CourseID: curso.ID, CompletedOn: "2026-12-05"}); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.RecordTraining(a.Ctx, anaCode, employee.TrainingRecordDTO{CourseID: curso.ID, CompletedOn: "2025-06-01"}); err != nil {
		t.Fatal(err)
	}
	if obtida, ate := habDaAna(); obtida.Format("2006-01-02") != "2026-12-05" || ate.Format("2006-01-02") != "2027-12-05" {
		t.Fatalf("renovação: %s até %s", obtida, ate)
	}
	if hist, err := uc.Trainings(a.Ctx, anaCode); err != nil || len(hist) != 3 {
		t.Fatalf("histórico de treinamentos: %d %v", len(hist), err)
	}

	// Matriz: o setor exige NR-12; ANA tem, BETO falta.
	if err := uc.SetDepartmentQualifications(b.Ctx, setor, []int64{hab}); err == nil {
		t.Fatal("a empresa B mexeu no setor da A")
	}
	if err := uc.SetDepartmentQualifications(a.Ctx, setor, []int64{hab}); err != nil {
		t.Fatal(err)
	}
	m, err := uc.Matrix(a.Ctx, setor)
	if err != nil || len(m.Qualifications) != 1 || len(m.Required) != 1 || len(m.Rows) != 2 {
		t.Fatalf("matriz: %+v %v", m, err)
	}
	situacao := map[string]string{}
	for _, r := range m.Rows {
		situacao[r.EmployeeName] = r.Cells[0].Status
	}
	if situacao["ANA"] != entity.CompetencyValid || situacao["BETO"] != entity.CompetencyMissing {
		t.Fatalf("células: %+v", situacao)
	}
	if mb, err := uc.Matrix(b.Ctx, ""); err != nil || len(mb.Qualifications) != 0 || len(mb.Rows) != 1 {
		t.Fatalf("matriz da B mistura a A: %+v %v", mb, err)
	}
	// Visão "todos": a exigência é do setor de cada pessoa — quem é de outro
	// setor não aparece como "falta".
	outro := "MNT" + strings.ToUpper(uuid.NewString()[:5])
	exec(`INSERT INTO enterprise_departments(enterprise_id,code,name) VALUES($1,$2,'Manutenção')`, a.ID, outro)
	caioCode := testutil.UniqueCode()
	exec(`INSERT INTO employees(code,name,created_by,enterprise_id,department_id) VALUES($1,'CAIO',$2,$3,(SELECT id FROM enterprise_departments WHERE enterprise_id=$3 AND code=$4))`,
		caioCode, actor, a.ID, outro)
	todos, err := uc.Matrix(a.Ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	exigido := map[string]bool{}
	for _, r := range todos.Rows {
		exigido[r.EmployeeName] = r.Cells[0].Required
	}
	if !exigido["BETO"] || exigido["CAIO"] {
		t.Fatalf("exigência por setor na visão geral: %+v", exigido)
	}

	// Central de Alertas: troca vencida vira pendência só com assinatura, não
	// duplica e se resolve na devolução.
	velha, err := uc.Deliver(a.Ctx, betoCode, employee.EpiDeliveryDTO{EpiItemID: epi.ID, Quantity: decimal.NewFromInt(1), WarehouseID: almox, DeliveredOn: "2026-09-01"})
	if err != nil {
		t.Fatal(err)
	}
	notif := notificationrepo.New(pool)
	alertas := func() []string {
		var k []string
		rows, _ := pool.Query(bg, `SELECT deduplication_key FROM notification_outbox WHERE enterprise_id=$1 AND event_key='RH_EPI_TROCA_VENCIDA'`, a.ID)
		for rows.Next() {
			var x string
			_ = rows.Scan(&x)
			k = append(k, x)
		}
		rows.Close()
		return k
	}
	if err := notif.ScheduleOperationalAlerts(bg); err != nil || len(alertas()) != 0 {
		t.Fatalf("sem assinatura não alerta: %v %v", alertas(), err)
	}
	exec(`INSERT INTO enterprise_notification_subscriptions(enterprise_id,event_key,cadence,created_by) VALUES($1,'RH_EPI_TROCA_VENCIDA','RESUMO_DIARIO',$2)`, a.ID, actor)
	for i := 0; i < 2; i++ {
		if err := notif.ScheduleOperationalAlerts(bg); err != nil {
			t.Fatal(err)
		}
	}
	chaves := alertas()
	if len(chaves) != 1 || !strings.HasPrefix(chaves[0], fmt.Sprintf("epi:%d:", velha.ID)) {
		t.Fatalf("alerta da troca vencida: %v", chaves)
	}
	exec(`INSERT INTO notification_alerts(enterprise_id,event_key,aggregate_type,aggregate_internal_id,deduplication_key,severity,summary)
		VALUES($1,'RH_EPI_TROCA_VENCIDA','EPI_ENTREGA',$2,$3,'ATENCAO','troca vencida')`, a.ID, fmt.Sprint(velha.ID), chaves[0])
	if err := uc.ReturnEpi(a.Ctx, velha.ID, employee.EpiReturnDTO{Reason: "TROCA", ToStock: false}); err != nil {
		t.Fatal(err)
	}
	if err := notif.ScheduleOperationalAlerts(bg); err != nil {
		t.Fatal(err)
	}
	var estado, motivo string
	if err := pool.QueryRow(bg, `SELECT state, resolution_reason FROM notification_alerts WHERE enterprise_id=$1 AND deduplication_key=$2`, a.ID, chaves[0]).
		Scan(&estado, &motivo); err != nil || estado != "RESOLVIDO" || motivo != "EPI devolvido" {
		t.Fatalf("resolução do alerta: %s %s %v", estado, motivo, err)
	}

	// Foto: só imagem de verdade, até 256 KB; a outra empresa não lê nem troca.
	foto := &employee.PhotoUseCase{Store: repo.NewRepository(pool), Employees: repo.NewRepository(pool), Auth: fakeAuth{user: actor}}
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0, 1}
	if err := foto.Save(a.Ctx, anaCode, []byte("GIF89a...")); err == nil {
		t.Fatal("aceitou GIF disfarçado")
	}
	if err := foto.Save(a.Ctx, anaCode, append(jpeg, make([]byte, employee.MaxPhotoBytes)...)); err == nil {
		t.Fatal("aceitou foto acima do limite")
	}
	if err := foto.Save(a.Ctx, anaCode, jpeg); err != nil {
		t.Fatal(err)
	}
	if got, tipo, err := foto.Get(a.Ctx, anaCode); err != nil || tipo != "image/jpeg" || len(got) != len(jpeg) {
		t.Fatalf("foto lida: %s %d %v", tipo, len(got), err)
	}
	if _, _, err := foto.Get(b.Ctx, anaCode); err == nil {
		t.Fatal("a empresa B leu a foto da A")
	}
	if err := foto.Save(b.Ctx, anaCode, jpeg); err == nil {
		t.Fatal("a empresa B trocou a foto da A")
	}
	if err := foto.Delete(a.Ctx, anaCode); err != nil {
		t.Fatal(err)
	}
	if got, _, err := foto.Get(a.Ctx, anaCode); err != nil || got != nil {
		t.Fatalf("foto apagada ainda volta: %d %v", len(got), err)
	}
}

func strp(v string) *string { return &v }
