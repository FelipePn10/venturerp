//go:build integration

package employee_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	repo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

type fakeFinanceiro struct{ fakeAuth }

func (fakeFinanceiro) CanCreateContaPagar(context.Context) bool { return true }
func (fakeFinanceiro) CanCancelContaPagar(context.Context) bool { return true }

func TestFolhaGeraContasAPagar(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{`DELETE FROM payroll_runs WHERE enterprise_id=$1`, `DELETE FROM contas_pagar WHERE enterprise_id=$1`,
				`DELETE FROM employee_personal_data WHERE enterprise_id=$1`, `DELETE FROM arquivos WHERE enterprise_id=$1`} {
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
	centro := func(nome string) int64 {
		return id(`INSERT INTO cost_centers(code,description,type,start_date,created_by,enterprise_id) VALUES($1,$2,'PRODUCTIVE','2020-01-01',$3,$4) RETURNING id`,
			testutil.UniqueCode()%2_000_000_000, nome, actor, a.ID)
	}
	solda, pintura := centro("Solda"), centro("Pintura")
	pessoa := func(empresa int64, nome, vinculo string, cc *int64) int64 {
		return id(`INSERT INTO employees(code,name,created_by,enterprise_id,contract_type,cost_center_id,admission_date) VALUES($1,$2,$3,$4,$5,$6,'2025-01-01') RETURNING id`,
			testutil.UniqueCode(), nome, actor, empresa, vinculo, cc)
	}
	ana := pessoa(a.ID, "ANA", "CLT", &solda)
	beto := pessoa(a.ID, "BETO", "CLT", &pintura)
	_ = pessoa(a.ID, "PJ FULANO", "PJ", &solda) // PJ emite nota: fora da folha
	outra := pessoa(b.ID, "DA OUTRA", "CLT", nil)
	if _, err := pool.Exec(bg, `INSERT INTO employee_personal_data(employee_id,enterprise_id,pix_key) VALUES($1,$2,'ana@pix')`, ana, a.ID); err != nil {
		t.Fatal(err)
	}
	conta := id(`INSERT INTO plano_contas(codigo,descricao,tipo,natureza,enterprise_id) VALUES($1,'Salários','DESPESA','DEBITO',$2) RETURNING id`,
		"9."+uuid.NewString()[:6], a.ID)

	uc := &employee.PayrollUseCase{Store: repo.NewSafety(pool), Auth: fakeFinanceiro{fakeAuth{user: actor}}, Acesso: fakeRH{pode: true}}
	semRH := &employee.PayrollUseCase{Store: repo.NewSafety(pool), Auth: fakeFinanceiro{fakeAuth{user: actor}}, Acesso: fakeRH{pode: false}}

	// Sugestão: só CLT da empresa A; PJ e a empresa B ficam fora.
	sug, err := uc.Suggestion(a.Ctx, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	nomes := []string{}
	for _, p := range sug.People {
		nomes = append(nomes, p.Name)
		if p.Name == "ANA" && !p.HasBankData {
			t.Error("Ana tem PIX")
		}
	}
	if strings.Join(nomes, ",") != "ANA,BETO" || sug.DueDates["LIQUIDO"] != "2026-12-05" || sug.DueDates["FGTS"] != "2026-12-18" {
		t.Fatalf("sugestão: %v %v", nomes, sug.DueDates)
	}
	if _, err := semRH.Suggestion(a.Ctx, "2026-11"); err == nil {
		t.Fatal("sem o módulo RH não vê salário")
	}

	dto := employee.PayrollDTO{Competence: "2026-11", SalaryAccountID: &conta, Lines: []employee.PayrollLineDTO{
		{Kind: "LIQUIDO", EmployeeID: &ana, Amount: decimal.RequireFromString("3000.00")},
		{Kind: "LIQUIDO", EmployeeID: &beto, Amount: decimal.RequireFromString("1000.00")},
		{Kind: "FGTS", Amount: decimal.RequireFromString("400.00")},
	}}
	// Funcionário de outra empresa não entra.
	bad := dto
	bad.Lines = append([]employee.PayrollLineDTO{{Kind: "LIQUIDO", EmployeeID: &outra, Amount: decimal.NewFromInt(1)}}, dto.Lines...)
	if _, err := uc.Post(a.Ctx, bad); err == nil {
		t.Fatal("funcionário da empresa B na folha da A")
	}
	run, err := uc.Post(a.Ctx, dto)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Lines) != 3 || !run.Total.Equal(decimal.NewFromInt(4400)) {
		t.Fatalf("folha: %+v", run)
	}
	// Títulos: líquido com o centro da pessoa e o PIX na observação; guia rateada 300/100.
	var doc, obs string
	var cc *int64
	var plano *int64
	if err := pool.QueryRow(bg, `SELECT numero_documento, observacao, centro_custo_id, plano_contas_id FROM contas_pagar
		WHERE enterprise_id=$1 AND tipo_documento='FOLHA' AND valor_bruto=3000`, a.ID).Scan(&doc, &obs, &cc, &plano); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc, "ANA") || !strings.Contains(obs, "PIX ana@pix") || cc == nil || *cc != solda || plano == nil || *plano != conta {
		t.Fatalf("título do líquido: %s | %s | %v | %v", doc, obs, cc, plano)
	}
	var rateio string
	if err := pool.QueryRow(bg, `SELECT string_agg(r.valor::text, ',' ORDER BY r.valor DESC) FROM contas_pagar_rateios r
		JOIN contas_pagar cp ON cp.id=r.conta_pagar_id WHERE cp.enterprise_id=$1 AND cp.numero_documento LIKE 'FGTS%'`, a.ID).Scan(&rateio); err != nil {
		t.Fatal(err)
	}
	if rateio != "300.00,100.00" {
		t.Fatalf("rateio do FGTS: %s", rateio)
	}
	// Mesma competência de novo: recusa.
	if _, err := uc.Post(a.Ctx, dto); err == nil || !strings.Contains(err.Error(), "já foi lançada") {
		t.Fatalf("folha repetida: %v", err)
	}
	// Empresa B não vê nem cancela a folha da A.
	if list, _ := uc.List(b.Ctx, 2026); len(list) != 0 {
		t.Fatalf("B vê a folha da A: %+v", list)
	}
	if _, err := uc.Get(b.Ctx, run.ID); err == nil {
		t.Fatal("B lê a folha da A")
	}
	if err := uc.Cancel(b.Ctx, run.ID); err == nil {
		t.Fatal("B cancela a folha da A")
	}
	// Título pago trava o cancelamento.
	if _, err := pool.Exec(bg, `UPDATE contas_pagar SET status='PAGO', valor_pago=valor_bruto WHERE id=$1`, *run.Lines[0].ContaPagarID); err != nil {
		t.Fatal(err)
	}
	if err := uc.Cancel(a.Ctx, run.ID); err == nil || !strings.Contains(err.Error(), "baixa") {
		t.Fatalf("cancelou com título pago: %v", err)
	}
	if _, err := pool.Exec(bg, `UPDATE contas_pagar SET status='PENDENTE', valor_pago=0 WHERE id=$1`, *run.Lines[0].ContaPagarID); err != nil {
		t.Fatal(err)
	}
	if err := uc.Cancel(a.Ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	var abertos int
	_ = pool.QueryRow(bg, `SELECT COUNT(*) FROM contas_pagar WHERE enterprise_id=$1 AND tipo_documento='FOLHA' AND status<>'CANCELADO'`, a.ID).Scan(&abertos)
	if abertos != 0 {
		t.Fatalf("%d título(s) ficaram abertos", abertos)
	}
	// Cancelada, a competência pode ser lançada de novo; e o líquido anterior vira sugestão.
	if _, err := uc.Post(a.Ctx, dto); err != nil {
		t.Fatal(err)
	}
	dez, _ := uc.Suggestion(a.Ctx, "2026-12")
	if dez.People[0].LastNet == nil || dez.People[0].LastNet.String() != "3000" {
		t.Fatalf("líquido anterior: %+v", dez.People[0])
	}
	// Importação do contador: código de barras da guia e os arquivos guardados com a folha.
	arquivo := func(empresa int64, nome string) uuid.UUID {
		var u uuid.UUID
		if err := pool.QueryRow(bg, `INSERT INTO arquivos(enterprise_id,nome,tipo_conteudo,formato,tamanho,sha256,created_by)
			VALUES($1,$2,'application/pdf','PDF',10,$3,$4) RETURNING id`, empresa, nome, strings.Repeat("cd", 32), actor).Scan(&u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	liquidos, daOutra := arquivo(a.ID, "liquidos-01-2027.pdf"), arquivo(b.ID, "alheio.pdf")
	linha := "85840000002 0 48000385202 0 70120000000 0 00000000000 0" // linha digitável com espaços (DV geral certo)
	jan := employee.PayrollDTO{Competence: "2027-01", SalaryAccountID: &conta, Lines: []employee.PayrollLineDTO{
		{Kind: "LIQUIDO", EmployeeID: &ana, Amount: decimal.RequireFromString("3100.00")},
		{Kind: "FGTS", Amount: decimal.RequireFromString("248.00"), Barcode: linha},
	}, Files: []employee.PayrollFileDTO{{ArquivoID: liquidos.String(), Kind: "LIQUIDOS"}}}
	comAlheio := jan
	comAlheio.Files = append([]employee.PayrollFileDTO{{ArquivoID: daOutra.String(), Kind: "GUIA"}}, jan.Files...)
	if _, err := uc.Post(a.Ctx, comAlheio); err == nil {
		t.Fatal("arquivo da empresa B anexado à folha da A")
	}
	curto := jan
	curto.Lines = []employee.PayrollLineDTO{{Kind: "FGTS", Amount: decimal.NewFromInt(1), Barcode: "123"}}
	if _, err := uc.Post(a.Ctx, curto); err == nil || !strings.Contains(err.Error(), "código de barras") {
		t.Fatalf("código de barras curto: %v", err)
	}
	dvErrado := jan
	dvErrado.Lines = []employee.PayrollLineDTO{{Kind: "FGTS", Amount: decimal.NewFromInt(1), Barcode: "85800000002 0 48000385202 0 70120000000 0 00000000000 0"}}
	if _, err := uc.Post(a.Ctx, dvErrado); err == nil || !strings.Contains(err.Error(), "dígito verificador") {
		t.Fatalf("código de barras com DV errado: %v", err)
	}
	jr, err := uc.Post(a.Ctx, jan)
	if err != nil {
		t.Fatal(err)
	}
	if len(jr.Files) != 1 || jr.Files[0].Name != "liquidos-01-2027.pdf" || jr.Lines[1].Barcode != strings.ReplaceAll(linha, " ", "") {
		t.Fatalf("anexos/código: %+v %+v", jr.Files, jr.Lines)
	}
	var cb string
	_ = pool.QueryRow(bg, `SELECT COALESCE(codigo_barras,'') FROM contas_pagar WHERE id=$1`, *jr.Lines[1].ContaPagarID).Scan(&cb)
	if cb != "85840000002480003852027012000000000000000000" {
		t.Fatalf("o título da guia sem os 44 dígitos para o pagamento pelo banco: %q", cb)
	}
	var obsGuia string
	_ = pool.QueryRow(bg, `SELECT observacao FROM contas_pagar WHERE id=$1`, *jr.Lines[1].ContaPagarID).Scan(&obsGuia)
	if !strings.Contains(obsGuia, "cód. barras 858400000020") {
		t.Fatalf("observação da guia sem o código: %s", obsGuia)
	}
	var emUso bool
	_ = pool.QueryRow(bg, `SELECT arquivo_em_uso($1)`, liquidos).Scan(&emUso)
	if !emUso {
		t.Fatal("arquivo da folha seria varrido")
	}
	uc.Arquivos, semRH.Arquivos = abreQualquer{}, abreQualquer{}
	if _, _, err := uc.OpenFile(b.Ctx, jr.ID, liquidos.String()); err == nil {
		t.Fatal("B abre o arquivo da folha da A")
	}
	if _, _, err := semRH.OpenFile(a.Ctx, jr.ID, liquidos.String()); err == nil {
		t.Fatal("sem RH abre o arquivo da folha")
	}
	if _, _, err := uc.OpenFile(a.Ctx, jr.ID, daOutra.String()); err == nil {
		t.Fatal("abre arquivo que não é da folha")
	}
	if _, c, err := uc.OpenFile(a.Ctx, jr.ID, liquidos.String()); err != nil {
		t.Fatal(err)
	} else {
		c.Close()
	}
}

// abreQualquer finge o serviço de arquivos: a trava testada é a da folha.
type abreQualquer struct{}

func (abreQualquer) Abrir(_ context.Context, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	return &arquivo.Arquivo{ID: id}, nopSeekCloser{strings.NewReader("pdf")}, nil
}

type nopSeekCloser struct{ *strings.Reader }

func (nopSeekCloser) Close() error { return nil }
