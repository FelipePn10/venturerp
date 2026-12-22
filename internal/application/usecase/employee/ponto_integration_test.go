//go:build integration

// Fase 3 (migração 543): AFD do relógio, tratamento com motivo, apuração,
// fechamento e validade do banco de horas — sempre com duas empresas.
package employee_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// afd671 monta um AFD com marcações "AAAA-MM-DD HH:MM" por CPF, no fuso -0300.
func afd671(cnpj string, marcas map[string][]string) string {
	var b strings.Builder
	b.WriteString("000000000" + "1" + "1" + cnpj + strings.Repeat(" ", 100) + "\r\n")
	nsr := 1
	for cpf, ms := range marcas {
		for _, m := range ms {
			t, _ := time.Parse("2006-01-02 15:04", m)
			fmt.Fprintf(&b, "%09d3%s0%s%s\r\n", nsr, t.Format("2006-01-02T15:04:05")+"-0300", cpf, "ABCD")
			nsr++
		}
	}
	b.WriteString("999999999" + "9" + "\r\n")
	return b.String()
}

func dia(d string, hs ...string) []string {
	out := make([]string, len(hs))
	for i, h := range hs {
		out[i] = d + " " + h
	}
	return out
}

func TestPontoEBancoDeHoras(t *testing.T) {
	pool := testutil.Pool(t)
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	pessoa := func(empresa int64, nome, cpf, pis string, horas int, deslig string) (int64, int64) {
		code := testutil.UniqueCode()
		e := id(`INSERT INTO employees(code,name,created_by,enterprise_id,contract_type,admission_date,termination_date,weekly_hours)
			VALUES($1,$2,$3,$4,'CLT','2020-01-01',NULLIF($5,'')::date,$6) RETURNING id`, code, nome, actor, empresa, deslig, horas)
		exec(`INSERT INTO employee_personal_data(employee_id,enterprise_id,cpf,pis) VALUES($1,$2,$3,NULLIF($4,''))`, e, empresa, cpf, pis)
		return e, code
	}
	anaID, ana := pessoa(a.ID, "ANA PONTO", "11144477735", "", 40, "")
	_, bia := pessoa(a.ID, "BIA PONTO", "52998224725", "12345678901", 40, "2026-09-01") // saiu em 01/09
	_, elis := pessoa(b.ID, "ELIS PONTO", "39053344705", "", 40, "")
	exec(`INSERT INTO industrial_calendar(enterprise_id,year,month,day,is_workday,description) VALUES($1,2026,9,7,FALSE,'Independência'),($1,2026,9,12,FALSE,'Fim de semana')`, a.ID)

	store := repo.NewPonto(pool)
	hoje := func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC) }
	uc := &employee.PontoUseCase{Store: store, Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: true}, Now: hoje}
	semRH := &employee.PontoUseCase{Store: store, Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: false}, Now: hoje}
	ctx := a.Ctx

	// ── Configuração e jornada ─────────────────────────────────────────────
	if _, err := uc.SalvarConfiguracao(ctx, employee.ConfiguracaoPontoDTO{ValidadeMeses: 3, Tolerancia: 10, Inicio: "2026-09-01"}); err == nil {
		t.Fatal("validade de 3 meses aceita")
	}
	if _, err := uc.SalvarConfiguracao(ctx, employee.ConfiguracaoPontoDTO{ValidadeMeses: 6, Tolerancia: 15, Inicio: "2026-09-01"}); err == nil {
		t.Fatal("tolerância de 15 min aceita")
	}
	if _, err := uc.SalvarConfiguracao(ctx, employee.ConfiguracaoPontoDTO{ValidadeMeses: 6, Tolerancia: 10, Inicio: "2026-09-01"}); err != nil {
		t.Fatal(err)
	}
	// QA-108: a tela devolve o que leu (start_date em RFC 3339) trocando só a tolerância.
	lida, err := uc.Configuracao(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bruto, _ := json.Marshal(lida)
	var devolvida employee.ConfiguracaoPontoDTO
	if err := json.Unmarshal(bruto, &devolvida); err != nil {
		t.Fatal(err)
	}
	devolvida.Tolerancia = 5
	if _, err := uc.SalvarConfiguracao(ctx, devolvida); err != nil {
		t.Fatalf("gravar de volta a configuração lida (%s): %v", devolvida.Inicio, err)
	}
	if _, err := uc.SalvarConfiguracao(ctx, employee.ConfiguracaoPontoDTO{ValidadeMeses: 6, Tolerancia: 10, Inicio: "2026-09-01"}); err != nil {
		t.Fatal(err)
	}
	jornada, err := uc.SalvarJornada(ctx, 0, employee.JornadaDTO{Nome: "8h seg-sex", Ciclo: []int{480, 480, 480, 480, 480, 0, 0}, Ancora: "2026-09-07"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.SalvarJornada(ctx, 0, employee.JornadaDTO{Nome: "8h seg-sex", Ciclo: []int{480}, Ancora: "2026-09-07"}); err == nil || !strings.Contains(err.Error(), "já existe") {
		t.Fatalf("nome repetido: %v", err)
	}
	if err := uc.AtribuirJornada(ctx, ana, &jornada); err != nil {
		t.Fatal(err)
	}
	if err := uc.AtribuirJornada(b.Ctx, elis, &jornada); err == nil {
		t.Fatal("B usou a jornada da A")
	}
	if err := uc.ExcluirJornada(b.Ctx, jornada); err == nil {
		t.Fatal("B excluiu a jornada da A")
	}
	if err := uc.ExcluirJornada(ctx, jornada); err == nil || !strings.Contains(err.Error(), "em uso") {
		t.Fatalf("excluiu jornada em uso: %v", err)
	}
	if _, err := semRH.Jornadas(ctx); err == nil {
		t.Fatal("sem o módulo RH vê as jornadas")
	}
	t.Log("✓ configuração (6/12 meses, até 10 min), jornada por ciclo, B não usa nem exclui a da A")

	// ── AFD de setembro ─────────────────────────────────────────────────────
	marcas := map[string][]string{"11144477735": nil, "52998224725": dia("2026-09-01", "08:00", "12:00", "13:00", "17:00"), "99999999999": dia("2026-09-01", "08:00")}
	for d := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC); d.Month() == 9; d = d.AddDate(0, 0, 1) {
		ds := d.Format("2006-01-02")
		switch {
		case d.Weekday() == time.Saturday || d.Weekday() == time.Sunday || ds == "2026-09-07" || ds == "2026-09-11" || ds == "2026-09-14":
			// fim de semana, feriado, sem marcação (atestado) e folga
		case ds == "2026-09-08":
			marcas["11144477735"] = append(marcas["11144477735"], dia(ds, "08:00", "12:00", "13:00", "19:00")...) // +2h
		case ds == "2026-09-09":
			marcas["11144477735"] = append(marcas["11144477735"], dia(ds, "08:00", "12:00", "13:00")...) // esqueceu a saída
		case ds == "2026-09-10":
			marcas["11144477735"] = append(marcas["11144477735"], dia(ds, "08:00", "08:02", "12:00", "13:00", "17:00")...) // batida a mais
		case ds == "2026-09-15":
			marcas["11144477735"] = append(marcas["11144477735"], dia(ds, "08:00", "12:00", "13:00", "17:08")...) // 8 min: tolerância
		default:
			marcas["11144477735"] = append(marcas["11144477735"], dia(ds, "08:00", "12:00", "13:00", "17:00")...)
		}
	}
	arq := afd671("12345678000195", marcas)
	if _, err := uc.Importar(b.Ctx, "afd-b.txt", afd671("98765432000110", map[string][]string{"11144477735": dia("2026-09-01", "08:00")})); err != nil {
		t.Fatal(err)
	}
	imp, err := uc.Importar(ctx, "afd-set.txt", arq)
	if err != nil {
		t.Fatal(err)
	}
	total := len(marcas["11144477735"]) + 5
	if imp.Marcacoes != total || imp.Importadas != total-1 || imp.SemCadastro != 1 || imp.Repetidas != 0 || len(imp.Desconhecidos) != 1 || imp.Desconhecidos[0] != "99999999999" {
		t.Fatalf("importação: %+v", imp)
	}
	if _, err := uc.Importar(ctx, "afd-set.txt", arq); err == nil || !strings.Contains(err.Error(), "já foi importado") {
		t.Fatalf("o mesmo arquivo duas vezes: %v", err)
	}
	// AFD acumulado: a exportação seguinte traz tudo de novo e mais o 1510 da Bia não muda nada
	marcas["11144477735"] = append(marcas["11144477735"], dia("2026-10-01", "08:00", "12:00")...)
	imp2, err := uc.Importar(ctx, "afd-set-out.txt", afd671("12345678000195", marcas))
	if err != nil || imp2.Importadas != 2 || imp2.Repetidas != total-1 {
		t.Fatalf("AFD acumulado: %v %+v", err, imp2)
	}
	if imp, err := uc.Importar(ctx, "relogio-antigo.txt", "000000001"+"3"+"01092026"+"0800"+"012345678901"); err != nil || imp.Formato != "1510" || imp.Importadas != 0 || imp.Repetidas != 1 {
		t.Fatalf("1510 pelo PIS: a mesma batida da Bia (hora local) não entra de novo: %v %+v", err, imp)
	}
	var utc string
	_ = pool.QueryRow(t.Context(), `SELECT to_char(MIN(punched_at) AT TIME ZONE 'UTC','HH24:MI') FROM time_punches WHERE enterprise_id=$1 AND employee_id=$2`, a.ID, anaID).Scan(&utc)
	if utc != "11:00" {
		t.Fatalf("08:00 -0300 gravado como %s UTC", utc)
	}
	var naB int
	_ = pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM time_punches WHERE enterprise_id=$1`, b.ID).Scan(&naB)
	if naB != 0 {
		t.Fatal("o CPF da Ana no relógio da B virou marcação")
	}
	t.Logf("✓ AFD 671: %d marcações, 1 CPF sem cadastro; repetido recusado; acumulado só soma o novo; 1510 pelo PIS", total)

	// ── Apuração e pendências ───────────────────────────────────────────────
	mes, err := uc.Mes(ctx, "2026-09")
	if err != nil {
		t.Fatal(err)
	}
	linha := func(r *employee.ResumoDoMes, code int64) *employee.LinhaMes {
		for i := range r.Linhas {
			if r.Linhas[i].Codigo == code {
				return &r.Linhas[i]
			}
		}
		return nil
	}
	la, lb := linha(mes, ana), linha(mes, bia)
	if la == nil || lb == nil || la.Pendentes != 4 || la.SemJornada || !lb.SemJornada || lb.Pendentes != 0 || lb.SaldoFinal != 0 {
		t.Fatalf("setembro: ana %+v bia %+v", la, lb)
	}
	if mb, _ := uc.Mes(b.Ctx, "2026-09"); linha(mb, ana) != nil {
		t.Fatal("B vê a Ana no ponto")
	}
	if _, err := uc.Espelho(b.Ctx, ana, "2026-09"); err == nil {
		t.Fatal("B abriu o espelho da Ana")
	}
	if _, err := uc.Fechar(ctx, "2026-09"); err == nil || !strings.Contains(err.Error(), "ANA PONTO (4 dia(s))") {
		t.Fatalf("fechou com pendência: %v", err)
	}
	// Tratar: inclui a saída do dia 9, desconsidera a batida a mais do dia 10, lança atestado (11) e folga (14).
	if _, err := uc.IncluirBatida(ctx, employee.IncluirBatidaDTO{Codigo: ana, Em: "2026-09-09T17:00", Motivo: "ok"}); err == nil {
		t.Fatal("tratamento sem motivo")
	}
	if _, err := uc.IncluirBatida(b.Ctx, employee.IncluirBatidaDTO{Codigo: ana, Em: "2026-09-09T17:00", Motivo: "esqueceu a saída"}); err == nil {
		t.Fatal("B incluiu marcação na Ana")
	}
	if _, err := uc.IncluirBatida(ctx, employee.IncluirBatidaDTO{Codigo: ana, Em: "2026-09-09T17:00", Motivo: "esqueceu de marcar a saída"}); err != nil {
		t.Fatal(err)
	}
	esp, err := uc.Espelho(ctx, ana, "2026-09")
	if err != nil {
		t.Fatal(err)
	}
	var errada int64
	for _, d := range esp.Dias {
		for _, x := range d.Batidas {
			if x.Momento.Format("2006-01-02 15:04") == "2026-09-10 08:02" {
				errada = x.ID
			}
		}
	}
	if err := uc.DesconsiderarBatida(b.Ctx, errada, "batida dupla no relógio"); err == nil {
		t.Fatal("B desconsiderou marcação da A")
	}
	if err := uc.DesconsiderarBatida(ctx, errada, "batida dupla no relógio"); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO employee_absences(enterprise_id,employee_id,kind,starts_on,ends_on,created_by) VALUES($1,$2,'ATESTADO','2026-09-11','2026-09-11',$3),($1,$2,'FOLGA','2026-09-14','2026-09-14',$3)`, a.ID, anaID, actor)
	esp, err = uc.Espelho(ctx, ana, "2026-09")
	if err != nil {
		t.Fatal(err)
	}
	if esp.Banco.Pendentes != 0 || esp.Banco.Creditos != 120 || esp.Banco.Debitos != 480 || esp.Banco.SaldoFinal != -360 || len(esp.Ignoradas) != 1 || esp.Ignoradas[0].Motivo != "batida dupla no relógio" {
		t.Fatalf("espelho tratado: %+v ignoradas %+v", esp.Banco, esp.Ignoradas)
	}
	for _, d := range esp.Dias {
		if s := d.Data.Format("02"); (s == "07" && !strings.Contains(d.Abono, "Independência")) || (s == "15" && d.Saldo != 0) || (s == "09" && d.Batidas[3].Origem != "MANUAL") {
			t.Fatalf("dia %s: %+v", s, d)
		}
	}
	t.Log("✓ apuração: +2h no dia 8, 8 min na tolerância, feriado abonado; marcação ímpar e dia sem batida ficam pendentes até tratar com motivo")

	// ── Fechamento ──────────────────────────────────────────────────────────
	if _, err := uc.Fechar(ctx, "2026-12"); err == nil || !strings.Contains(err.Error(), "não terminou") {
		t.Fatalf("fechou mês corrente: %v", err)
	}
	f, err := uc.Fechar(ctx, "2026-09")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Linhas) != 2 || f.Status != "FECHADO" {
		t.Fatalf("fechamento: %+v", f)
	}
	if _, err := uc.Fechar(ctx, "2026-09"); err == nil {
		t.Fatal("fechou duas vezes")
	}
	if _, err := uc.IncluirBatida(ctx, employee.IncluirBatidaDTO{Codigo: ana, Em: "2026-09-21T18:00", Motivo: "hora extra esquecida"}); err == nil || !strings.Contains(err.Error(), "fechado") {
		t.Fatalf("tratou mês fechado: %v", err)
	}
	marcas["11144477735"] = append(marcas["11144477735"], dia("2026-09-30", "18:00", "20:00")...)
	if imp, err := uc.Importar(ctx, "afd-tardio.txt", afd671("12345678000195", marcas)); err != nil || imp.MesFechado != 2 || imp.Importadas != 0 {
		t.Fatalf("AFD com batida em mês fechado: %v %+v", err, imp)
	}
	nome, csv, err := uc.CSVParaContador(ctx, f.ID)
	if err != nil || nome != "banco-de-horas-2026-09.csv" || !strings.Contains(string(csv), "ANA PONTO;11144477735;0,00;0:00;0,00;0:00;0;+0:00;+2:00;-8:00;-6:00") {
		t.Fatalf("CSV: %v %s\n%s", err, nome, csv)
	}
	if _, err := uc.Fechamento(b.Ctx, f.ID); err == nil {
		t.Fatal("B abriu o fechamento da A")
	}
	if err := uc.Reabrir(b.Ctx, f.ID); err == nil {
		t.Fatal("B reabriu o fechamento da A")
	}
	outubro := id(`INSERT INTO time_bank_closings(enterprise_id,month,created_by) VALUES($1,'2026-10-01',$2) RETURNING id`, a.ID, actor)
	if err := uc.Reabrir(ctx, f.ID); err == nil || !strings.Contains(err.Error(), "meses seguintes") {
		t.Fatalf("reabriu setembro com outubro fechado: %v", err)
	}
	if err := uc.Reabrir(ctx, outubro); err != nil {
		t.Fatal(err)
	}
	if err := uc.Reabrir(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := uc.CSVParaContador(ctx, f.ID); err == nil {
		t.Fatal("CSV de fechamento reaberto")
	}
	if _, err := uc.IncluirBatida(ctx, employee.IncluirBatidaDTO{Codigo: ana, Em: "2026-09-21T17:00", Motivo: "saída real conferida"}); err == nil {
		t.Fatal("marcação repetida no mesmo horário")
	}
	if _, err := uc.Fechar(ctx, "2026-09"); err != nil {
		t.Fatalf("fechar de novo depois de reabrir: %v", err)
	}
	t.Log("✓ fechamento: só mês terminado e sem pendência; trava tratamento e importação; CSV para o contador; reabre só o último")

	// ── Validade: o débito de setembro vence em março (6 meses) ─────────────
	exec(`UPDATE employees SET work_schedule_id = NULL WHERE id = $1`, anaID) // sem jornada e sem marcação em março: o saldo vencido aparece mesmo assim
	mar, err := uc.Mes(ctx, "2027-03")
	if err != nil {
		t.Fatal(err)
	}
	if l := linha(mar, ana); l == nil || l.VencidoDesc != 360 || l.SaldoFinal != -240 || l.SaldoAnterior != -600 {
		t.Fatalf("março/2027: %+v", l)
	}
	if _, err := uc.SalvarConfiguracao(ctx, employee.ConfiguracaoPontoDTO{ValidadeMeses: 12, Tolerancia: 10, Inicio: "2026-09-01"}); err != nil {
		t.Fatal(err)
	}
	if mar, _ = uc.Mes(ctx, "2027-03"); linha(mar, ana).VencidoDesc != 0 || linha(mar, ana).SaldoFinal != -600 {
		t.Fatalf("12 meses: %+v", linha(mar, ana))
	}
	t.Log("✓ validade: com 6 meses o débito de 14/09 vai a desconto em 14/03 e o de 01/10 fica; com 12 meses tudo continua no banco")
}
