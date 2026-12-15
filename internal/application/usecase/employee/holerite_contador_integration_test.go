//go:build integration

// Fase 5 (migração 545): holerite por pessoa cortado do PDF da folha e o
// arquivo de variáveis no layout do contador. Sempre com duas empresas.
package employee_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/ponto"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/export/pdfcorte"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/export/pdfkit"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// pdfDaFolha: um PDF de 3 páginas (o serviço de arquivos devolve sempre ele).
type pdfDaFolha struct{ b []byte }

func (p pdfDaFolha) Abrir(_ context.Context, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	return &arquivo.Arquivo{ID: id}, nopSeekCloser{strings.NewReader(string(p.b))}, nil
}

func TestHoleriteEPlanilhaDoContador(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{`DELETE FROM payroll_runs WHERE enterprise_id=$1`, `DELETE FROM contas_pagar WHERE enterprise_id=$1`,
				`DELETE FROM employee_personal_data WHERE enterprise_id=$1`, `DELETE FROM arquivos WHERE enterprise_id=$1`,
				`DELETE FROM time_bank_closings WHERE enterprise_id=$1`} {
				if _, err := pool.Exec(bg, q, e.ID); err != nil {
					t.Logf("limpeza %s: %v", q, err)
				}
			}
		}
	})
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
		return id(`INSERT INTO employees(code,name,created_by,enterprise_id,contract_type,admission_date) VALUES($1,$2,$3,$4,'CLT','2025-01-01') RETURNING id`,
			code, nome, actor, empresa), code
	}
	ana, anaCode := pessoa(a.ID, "ANA")
	beto, betoCode := pessoa(a.ID, "BETO")
	outra, outraCode := pessoa(b.ID, "DA OUTRA")
	conta := id(`INSERT INTO plano_contas(enterprise_id,codigo,descricao,tipo,natureza) VALUES($1,$2,'Salários','DESPESA','DEBITO') RETURNING id`,
		a.ID, fmt.Sprintf("9.%d", testutil.UniqueCode()%1_000_000))
	var arq uuid.UUID
	if err := pool.QueryRow(bg, `INSERT INTO arquivos(enterprise_id,nome,tipo_conteudo,formato,tamanho,sha256,created_by)
		VALUES($1,'holerites-02-2027.pdf','application/pdf','PDF',10,$2,$3) RETURNING id`, a.ID, strings.Repeat("ab", 32), actor).Scan(&arq); err != nil {
		t.Fatal(err)
	}

	// ── Holerite por pessoa ─────────────────────────────────────────────────
	doc := pdfkit.New()
	for i := 1; i <= 3; i++ {
		doc.AddPage().Text(40, 60, pdfkit.FontRegular, 12, pdfkit.Black, fmt.Sprintf("RECIBO %d", i))
	}
	uc := &employee.PayrollUseCase{Store: repo.NewSafety(pool), Auth: fakeFinanceiro{fakeAuth{user: actor}}, Acesso: fakeRH{pode: true},
		Employees: repo.NewRepository(pool), PDF: pdfcorte.Cortador{}, Arquivos: pdfDaFolha{doc.Render()}}
	semRH := &employee.PayrollUseCase{Store: repo.NewSafety(pool), Auth: fakeFinanceiro{fakeAuth{user: actor}}, Acesso: fakeRH{pode: false},
		Employees: repo.NewRepository(pool), PDF: pdfcorte.Cortador{}, Arquivos: pdfDaFolha{doc.Render()}}
	folha := func(holerites ...entity.Payslip) employee.PayrollDTO {
		return employee.PayrollDTO{Competence: "2027-02", SalaryAccountID: &conta, Lines: []employee.PayrollLineDTO{
			{Kind: "LIQUIDO", EmployeeID: &ana, Amount: decimal.RequireFromString("3000.00")},
			{Kind: "LIQUIDO", EmployeeID: &beto, Amount: decimal.RequireFromString("2500.00")},
		}, Files: []employee.PayrollFileDTO{{ArquivoID: arq.String(), Kind: "LIQUIDOS", Payslips: holerites}}}
	}
	if _, err := uc.Post(a.Ctx, folha(entity.Payslip{EmployeeID: outra, Pages: []int{1}})); err == nil {
		t.Fatal("holerite de funcionário da empresa B na folha da A")
	}
	if _, err := uc.Post(a.Ctx, folha(entity.Payslip{EmployeeID: ana, Pages: []int{1}}, entity.Payslip{EmployeeID: ana, Pages: []int{2}})); err == nil {
		t.Fatal("dois holerites da mesma pessoa")
	}
	if _, err := uc.Post(a.Ctx, folha(entity.Payslip{EmployeeID: ana, Pages: []int{4}})); err == nil || !strings.Contains(err.Error(), "tem 3 página") {
		t.Fatalf("holerite numa página que o PDF não tem: %v", err)
	}
	run, err := uc.Post(a.Ctx, folha(entity.Payslip{EmployeeID: ana, Pages: []int{2}}, entity.Payslip{EmployeeID: beto, Pages: []int{1, 3}}))
	if err != nil {
		t.Fatal(err)
	}
	lista, err := uc.Payslips(a.Ctx, anaCode)
	if err != nil || len(lista) != 1 || lista[0].RunID != run.ID || lista[0].Competence.Format("2006-01") != "2027-02" {
		t.Fatalf("holerites da Ana: %+v %v", lista, err)
	}
	nome, pdf, err := uc.Payslip(a.Ctx, betoCode, run.ID)
	if err != nil || nome != fmt.Sprintf("holerite-%d-2027-02.pdf", betoCode) {
		t.Fatalf("holerite do Beto: %s %v", nome, err)
	}
	if n, err := api.PageCount(bytes.NewReader(pdf), nil); err != nil || n != 2 {
		t.Fatalf("o holerite do Beto tem %d páginas (%v)", n, err)
	}
	if _, err := uc.Payslips(b.Ctx, anaCode); err == nil {
		t.Fatal("a empresa B lista os holerites da Ana")
	}
	if _, _, err := uc.Payslip(b.Ctx, anaCode, run.ID); err == nil {
		t.Fatal("a empresa B baixa o holerite da Ana")
	}
	if _, _, err := semRH.Payslip(a.Ctx, anaCode, run.ID); err == nil {
		t.Fatal("sem RH baixa o holerite")
	}
	if l, _ := uc.Payslips(b.Ctx, outraCode); len(l) != 0 {
		t.Fatal("a pessoa da B ganhou holerite")
	}
	if _, _, err := uc.Payslip(a.Ctx, anaCode, run.ID+999); err == nil {
		t.Fatal("holerite de folha que não é da pessoa")
	}
	t.Log("✓ holerite: cada pessoa baixa só as páginas dela; pessoa da outra empresa não entra; sem RH não abre")

	// ── Layout do contador e arquivo de variáveis ───────────────────────────
	ptA := &employee.PontoUseCase{Store: repo.NewPonto(pool), Auth: fakeAuth{user: actor}, Acesso: fakeRH{pode: true}, Now: func() time.Time { return time.Date(2027, 3, 5, 9, 0, 0, 0, time.UTC) }}
	fech := id(`INSERT INTO time_bank_closings(enterprise_id,month,created_by) VALUES($1,'2027-02-01',$2) RETURNING id`, a.ID, actor)
	for _, l := range []struct {
		emp              int64
		pagar, desc, flt int
	}{{ana, 90, 0, 1}, {beto, 0, 25, 0}} {
		if _, err := pool.Exec(bg, `INSERT INTO time_bank_closing_lines(enterprise_id,closing_id,employee_id,prior_balance,credits,debits,to_pay,to_discount,final_balance,absences)
			VALUES($1,$2,$3,0,0,0,$4,$5,0,$6)`, a.ID, fech, l.emp, l.pagar, l.desc, l.flt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(bg, `INSERT INTO employee_personal_data(employee_id,enterprise_id,payroll_registration) VALUES($1,$2,'000077')`, beto, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ptA.VariaveisParaContador(a.Ctx, fech); err == nil || !strings.Contains(err.Error(), "configure o layout") {
		t.Fatalf("arquivo sem layout: %v", err)
	}
	if _, err := ptA.SalvarLayoutContador(a.Ctx, ponto.LayoutContador{Separador: ";", FormatoHoras: "DECIMAL"}); err == nil {
		t.Fatal("layout sem nenhuma verba")
	}
	l, err := ptA.SalvarLayoutContador(a.Ctx, ponto.LayoutContador{CodigoEmpresa: "45", Separador: "|", FormatoHoras: "HHMM",
		VerbaExtra: "150", VerbaDesconto: "8069", VerbaFalta: "8792"})
	if err != nil || !l.Configurado {
		t.Fatalf("layout: %+v %v", l, err)
	}
	if lb, _ := ptA.LayoutContador(b.Ctx); lb.Configurado {
		t.Fatal("a empresa B vê o layout da A")
	}
	nome, arqv, err := ptA.VariaveisParaContador(a.Ctx, fech)
	quer := fmt.Sprintf("45|%d|150|02/2027|01:30\r\n45|%d|8792|02/2027|1\r\n45|000077|8069|02/2027|00:25\r\n", anaCode, anaCode)
	if err != nil || nome != "variaveis-folha-2027-02.txt" || string(arqv) != quer {
		t.Fatalf("variáveis: %s %v\n%q\nquer\n%q", nome, err, arqv, quer)
	}
	if _, _, err := ptA.VariaveisParaContador(b.Ctx, fech); err == nil {
		t.Fatal("a empresa B baixa as variáveis da A")
	}
	t.Log("✓ contador: layout por empresa; matrícula do contador (ou o código); horas no formato do sistema dele")
}
