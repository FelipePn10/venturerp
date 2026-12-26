//go:build integration

package financial_uc_test

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/financial_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/pagamento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	employeepg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/employee"
	financialpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Fase 2b: remessa CNAB 240 de pagamento (folha e fornecedores) e baixa pelo
// retorno, com duas empresas.
func TestPagamentoPeloBanco(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []int64{a.ID, b.ID} {
			for _, q := range []string{`DELETE FROM payment_remittance_items WHERE enterprise_id=$1`, `DELETE FROM payment_remittances WHERE enterprise_id=$1`,
				`DELETE FROM fluxo_caixa WHERE enterprise_id=$1`, `DELETE FROM payroll_lines WHERE enterprise_id=$1`, `DELETE FROM payroll_runs WHERE enterprise_id=$1`,
				`DELETE FROM contas_pagar WHERE enterprise_id=$1`, `DELETE FROM contas_bancarias WHERE enterprise_id=$1`, `DELETE FROM suppliers WHERE enterprise_id=$1`,
				`DELETE FROM fiscal_configs WHERE enterprise_id=$1`} {
				if _, err := pool.Exec(bg, q, e); err != nil {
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`INSERT INTO fiscal_configs(cnpj_empresa, razao_social, updated_by, enterprise_id) VALUES('12345678000195','Indústria A',$1,$2)`, ator, a.ID)
	conta := id(`INSERT INTO contas_bancarias(banco,agencia,conta,digito,descricao,saldo_inicial,is_active,created_by,enterprise_id) VALUES('341','1234','56789','0','Itaú',0,TRUE,$1,$2) RETURNING id`, ator, a.ID)
	contaB := id(`INSERT INTO contas_bancarias(banco,agencia,conta,descricao,saldo_inicial,is_active,created_by,enterprise_id) VALUES('341','1','1','Itaú B',0,TRUE,$1,$2) RETURNING id`, ator, b.ID)
	hoje := time.Now()
	titulo := func(empresa int64, doc, valor string, aprovado bool) int64 {
		ap := "PENDENTE"
		if aprovado {
			ap = "APROVADO"
		}
		return id(`INSERT INTO contas_pagar(numero_documento,data_emissao,data_vencimento,valor_bruto,status,status_aprovacao,criado_por,enterprise_id,is_active)
			VALUES($1,$2::date,$2::date + 5,$3::numeric,'PENDENTE',$4,$5,$6,TRUE) RETURNING id`, doc, hoje, valor, ap, ator, empresa)
	}
	run := id(`INSERT INTO payroll_runs(enterprise_id, competence, created_by) VALUES($1, '2026-11-01', $2) RETURNING id`, a.ID, ator)
	liquido := func(nome, cpf, banco, ag, cc, pix, valor string) int64 {
		e := id(`INSERT INTO employees(code,name,created_by,enterprise_id,contract_type) VALUES($1,$2,$3,$4,'CLT') RETURNING id`, testutil.UniqueCode(), nome, ator, a.ID)
		exec(`INSERT INTO employee_personal_data(employee_id,enterprise_id,cpf,bank_code,bank_agency,bank_account,pix_key) VALUES($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),NULLIF($7,''))`,
			e, a.ID, cpf, banco, ag, cc, pix)
		cp := titulo(a.ID, "FOLHA 11/2026 · "+nome, valor, true)
		exec(`INSERT INTO payroll_lines(enterprise_id,run_id,kind,employee_id,amount,due_date,conta_pagar_id) VALUES($1,$2,'LIQUIDO',$3,$4::numeric,$5::date,$6)`,
			a.ID, run, e, valor, hoje, cp)
		return cp
	}
	ana := liquido("ANA CONTA", "11144477735", "341", "0450", "12345-6", "", "3000.10")
	beto := liquido("BETO PIX", "52998224725", "", "", "", "beto@x.com", "500.50")
	semCPF := liquido("CAIO SEM CPF", "", "237", "2201", "7788-9", "", "800")
	forn := titulo(a.ID, "NF 77 Aço Forte", "1500.75", true)
	exec(`UPDATE contas_pagar SET fornecedor_id = $1 WHERE id = $2`,
		id(`INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'Aço Forte','12345678000195',$2,$3) RETURNING code`, testutil.UniqueCode(), ator, a.ID), forn)
	guia := titulo(a.ID, "INSS 11/2026", "15558.82", true)
	naoAprovado := titulo(a.ID, "NF 99", "10", false)
	titulo(b.ID, "NF B", "10", true)

	fin := financialpg.NewFinancialRepositoryPG(pool)
	uc := &financial_uc.PagamentoBancoUseCase{Store: financialpg.NewPagamentosBanco(pool), Auth: &auth.AuthService{},
		Baixa: &financial_uc.BaixarContaPagarUseCase{Repo: fin, Auth: &auth.AuthService{}, FiscalRepo: fiscalpg.NewFiscalRepositoryPG(pool)}}
	porID := func(ts []pagamento.Titulo) map[int64]pagamento.Titulo {
		m := map[int64]pagamento.Titulo{}
		for _, x := range ts {
			m[x.ContaPagarID] = x
		}
		return m
	}

	// ── Candidatos: meio de pagamento resolvido, e o que falta ──────────────
	ts, err := uc.Titulos(a.Ctx, conta, "")
	if err != nil {
		t.Fatal(err)
	}
	m := porID(ts)
	if m[ana].Meio != pagamento.CreditoEmConta || m[beto].Meio != pagamento.PIX || !strings.Contains(m[semCPF].Problema, "CPF") ||
		!strings.Contains(m[forn].Problema, "linha digitável") || !strings.Contains(m[naoAprovado].Problema, "não aprovado") || m[ana].Favorecido != "ANA CONTA" {
		t.Fatalf("candidatos: %+v", ts)
	}
	if _, err := uc.Titulos(b.Ctx, conta, ""); err == nil {
		t.Fatal("a empresa B usou a conta bancária da A")
	}
	if tb, _ := uc.Titulos(b.Ctx, contaB, ""); len(tb) != 1 {
		t.Fatalf("a empresa B vê %d títulos", len(tb))
	}
	// Linha digitável: boleto do fornecedor e guia de tributo.
	semDV := "237" + "9" + "10000000150075" + "1090000000000123456789012"
	boleto := linhaDeBoleto(semDV)
	if _, err := uc.CodigoBarras(a.Ctx, forn, boleto[:40]+"0"+boleto[41:]); err == nil && boleto[40] != '0' {
		t.Fatal("linha adulterada passou")
	}
	if _, err := uc.CodigoBarras(b.Ctx, forn, boleto); err == nil {
		t.Fatal("a empresa B gravou código no título da A")
	}
	if _, err := uc.CodigoBarras(a.Ctx, forn, boleto); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.CodigoBarras(a.Ctx, guia, linhaDeTributo("858"+"00001555882"+"38500000000000000000000000000")); err != nil {
		t.Fatal(err)
	}
	// Código de barras incluído depois da aprovação devolve o título à
	// aprovação: o aprovador não tinha visto este boleto.
	m = porID(must(uc.Titulos(a.Ctx, conta, "")))
	if !strings.Contains(m[forn].Problema, "não aprovado") || !strings.Contains(m[guia].Problema, "não aprovado") {
		t.Fatalf("título aprovado continuou aprovado depois de ganhar o código de barras: %+v / %+v", m[forn], m[guia])
	}
	for _, id := range []int64{forn, guia} {
		if _, err := pool.Exec(bg, `UPDATE contas_pagar SET status='APROVADO', status_aprovacao='APROVADO', aprovado_por=$2, data_aprovacao=NOW() WHERE id=$1`, id, ator); err != nil {
			t.Fatal(err)
		}
	}
	m = porID(must(uc.Titulos(a.Ctx, conta, "")))
	if m[forn].Meio != pagamento.Boleto || m[guia].Meio != pagamento.Tributo || m[forn].Problema != "" {
		t.Fatalf("depois da linha digitável: %+v / %+v", m[forn], m[guia])
	}
	t.Log("✓ meio resolvido por título (conta, PIX, boleto, tributo); o que falta aparece; B não usa a conta nem o título da A")

	// ── Remessa ─────────────────────────────────────────────────────────────
	amanha := hoje.AddDate(0, 0, 1).Format("2006-01-02")
	dto := financial_uc.GerarRemessaDTO{ContaBancariaID: conta, Convenio: "CONV1", DataPagamento: amanha, Titulos: []int64{ana, beto, forn, guia, semCPF}}
	if _, err := uc.Gerar(a.Ctx, dto); err == nil || !strings.Contains(err.Error(), "CPF") {
		t.Fatalf("título sem CPF entrou: %v", err)
	}
	dto.Titulos = []int64{ana, beto, forn, guia}
	if _, err := uc.Gerar(b.Ctx, dto); err == nil {
		t.Fatal("a empresa B gerou remessa com a conta da A")
	}
	ontem := dto
	ontem.DataPagamento = hoje.AddDate(0, 0, -2).Format("2006-01-02")
	if _, err := uc.Gerar(a.Ctx, ontem); err == nil {
		t.Fatal("remessa com data passada")
	}
	rem, err := uc.Gerar(a.Ctx, dto)
	if err != nil {
		t.Fatal(err)
	}
	if rem.NSA != 1 || len(rem.Itens) != 4 || !rem.Total.Equal(decimal.RequireFromString("20560.17")) {
		t.Fatalf("remessa: nsa %d, %d itens, total %s", rem.NSA, len(rem.Itens), rem.Total)
	}
	linhas := strings.Split(strings.TrimSuffix(rem.Conteudo, "\r\n"), "\r\n")
	for _, l := range linhas {
		if len(l) != 240 {
			t.Fatalf("linha com %d posições", len(l))
		}
	}
	if !strings.Contains(linhas[0], "12345678000195") || linhas[0][157:163] != "000001" {
		t.Fatalf("header: %q", linhas[0])
	}
	if _, err := uc.Gerar(a.Ctx, financial_uc.GerarRemessaDTO{ContaBancariaID: conta, DataPagamento: amanha, Titulos: []int64{ana}}); err == nil {
		t.Fatal("título entrou em duas remessas")
	}
	if fora := porID(must(uc.Titulos(a.Ctx, conta, ""))); fora[ana].ContaPagarID != 0 {
		t.Fatal("título em remessa continua na lista de candidatos")
	}
	if _, err := uc.Remessa(b.Ctx, rem.ID, true); err == nil {
		t.Fatal("a empresa B leu a remessa da A")
	}
	t.Log("✓ remessa nº 1 com 4 títulos em lotes de 240 posições; título repetido, data passada e empresa B recusados")

	// ── Retorno ─────────────────────────────────────────────────────────────
	item := map[int64]string{}
	for _, it := range rem.Itens {
		item[it.ContaPagarID] = strconv.FormatInt(it.ID, 10)
	}
	dataBanco := hoje.AddDate(0, 0, 1).Format("02012006")
	ret := make([]string, len(linhas))
	for i, l := range linhas {
		if l[7] == '3' {
			switch {
			case l[13] == 'A' && strings.TrimSpace(l[73:93]) == item[ana]:
				l = l[:154] + dataBanco + "000000000300010" + l[177:230] + "00        "
			case l[13] == 'A':
				l = l[:230] + "PA        " // PIX com chave que não existe
			case l[13] == 'J' && l[17:19] != "52":
				l = l[:230] + "BD        "
			case l[13] == 'O':
				l = l[:230] + "00        "
			}
		}
		ret[i] = l
	}
	arq := strings.Join(ret, "\r\n")
	if r, err := uc.Retorno(b.Ctx, arq); err != nil || len(r.NaoEncontrados) != 4 {
		t.Fatalf("retorno na empresa B: %+v %v", r, err)
	}
	r, err := uc.Retorno(a.Ctx, arq)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Pagos) != 2 || len(r.Agendados) != 1 || len(r.Rejeitados) != 1 || len(r.Falhas) != 0 || !strings.Contains(r.Rejeitados[0], "chave não cadastrada") {
		t.Fatalf("retorno: %+v", r)
	}
	status := func(cp int64) (string, decimal.Decimal) {
		var s string
		var v decimal.Decimal
		if err := pool.QueryRow(bg, `SELECT UPPER(status), COALESCE(valor_pago,0) FROM contas_pagar WHERE id=$1`, cp).Scan(&s, &v); err != nil {
			t.Fatal(err)
		}
		return s, v
	}
	if s, v := status(ana); s != "PAGO" || !v.Equal(decimal.RequireFromString("3000.10")) {
		t.Fatalf("crédito em conta: %s %s", s, v)
	}
	if s, _ := status(guia); s != "PAGO" {
		t.Fatalf("guia: %s", s)
	}
	if s, _ := status(forn); s == "PAGO" {
		t.Fatal("boleto só agendado foi baixado")
	}
	if r2, err := uc.Retorno(a.Ctx, arq); err != nil || len(r2.JaBaixados) != 2 || len(r2.Pagos) != 0 {
		t.Fatalf("repetir o retorno: %+v %v", r2, err)
	}
	if _, v := status(ana); !v.Equal(decimal.RequireFromString("3000.10")) {
		t.Fatalf("repetir o retorno pagou de novo: %s", v)
	}
	if err := uc.Cancelar(a.Ctx, rem.ID); err == nil {
		t.Fatal("cancelou remessa já paga pelo banco")
	}
	t.Log("✓ retorno: crédito e guia baixados com data e valor do banco, boleto agendado, PIX rejeitado com o motivo; repetir não paga de novo")

	// O PIX rejeitado volta para a lista e entra numa nova remessa (nº 2).
	if m := porID(must(uc.Titulos(a.Ctx, conta, ""))); m[beto].Meio != pagamento.PIX {
		t.Fatal("o PIX rejeitado não voltou para pagar")
	}
	rem2, err := uc.Gerar(a.Ctx, financial_uc.GerarRemessaDTO{ContaBancariaID: conta, DataPagamento: amanha, Titulos: []int64{beto}})
	if err != nil || rem2.NSA != 2 {
		t.Fatalf("segunda remessa: %v %+v", err, rem2)
	}
	if err := uc.Cancelar(b.Ctx, rem2.ID); err == nil {
		t.Fatal("a empresa B cancelou a remessa da A")
	}
	if err := uc.Cancelar(a.Ctx, rem2.ID); err != nil {
		t.Fatal(err)
	}
	if m := porID(must(uc.Titulos(a.Ctx, conta, ""))); m[beto].ContaPagarID == 0 {
		t.Fatal("cancelar a remessa não liberou o título")
	}
	// QA-104: retorno atrasado da remessa cancelada não ressuscita o item nem trava o título.
	var ret2 []string
	for _, l := range strings.Split(strings.TrimSuffix(rem2.Conteudo, "\r\n"), "\r\n") {
		if l[7] == '3' && l[13] == 'A' {
			l = l[:230] + "BD        "
		}
		ret2 = append(ret2, l)
	}
	if r3, err := uc.Retorno(a.Ctx, strings.Join(ret2, "\r\n")); err != nil || len(r3.Agendados) != 0 || len(r3.Falhas) != 1 {
		t.Fatalf("retorno da remessa cancelada: %+v %v", r3, err)
	}
	if m := porID(must(uc.Titulos(a.Ctx, conta, ""))); m[beto].ContaPagarID == 0 {
		t.Fatal("o retorno da remessa cancelada travou o título")
	}
	// Título em remessa ativa (o boleto está agendado no banco): não troca o
	// código de barras nem cancela a folha que o gerou.
	if _, err := uc.CodigoBarras(a.Ctx, forn, boleto); err == nil || !strings.Contains(err.Error(), "remessa") {
		t.Fatalf("trocou o código de barras de título já enviado ao banco: %v", err)
	}
	rem3, err := uc.Gerar(a.Ctx, financial_uc.GerarRemessaDTO{ContaBancariaID: conta, DataPagamento: amanha, Titulos: []int64{beto}})
	if err != nil {
		t.Fatal(err)
	}
	if err := employeepg.NewSafety(pool).CancelPayroll(a.Ctx, run, ator); err == nil || !strings.Contains(err.Error(), "remessa") {
		t.Fatalf("cancelou a folha com título na remessa ativa: %v", err)
	}
	if err := uc.Cancelar(a.Ctx, rem3.ID); err != nil {
		t.Fatal(err)
	}
	// Revisão do PR #337: a remessa gerada junto trava o título e grava o item
	// sem commit; o cancelamento da folha espera a trava e confere de novo.
	gerando, err := pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gerando.Exec(bg, `SELECT id FROM contas_pagar WHERE id = $1 FOR UPDATE`, beto); err != nil {
		t.Fatal(err)
	}
	if _, err := gerando.Exec(bg, `UPDATE payment_remittance_items SET status = 'ENVIADO' WHERE remittance_id = $1`, rem3.ID); err != nil {
		t.Fatal(err)
	}
	cancelou := make(chan error, 1)
	go func() { cancelou <- employeepg.NewSafety(pool).CancelPayroll(a.Ctx, run, ator) }()
	time.Sleep(500 * time.Millisecond) // o cancelamento chega à trava do título
	if err := gerando.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-cancelou; err == nil || !strings.Contains(err.Error(), "remessa") {
		t.Fatalf("cancelou a folha com a remessa gravada durante o cancelamento: %v", err)
	}
	if _, err := pool.Exec(bg, `UPDATE payment_remittance_items SET status = 'CANCELADO' WHERE remittance_id = $1`, rem3.ID); err != nil {
		t.Fatal(err)
	}
	t.Log("✓ rejeitado volta para pagar (remessa nº 2); cancelar libera os títulos; B não cancela")

	// ── Configuração CNAB da conta (migração 547) ───────────────────────────
	cfg, err := uc.ConfigCNAB(a.Ctx, conta)
	if err != nil || cfg.Convenio != "CONV1" || cfg.ProximoNSACobranca != 1 {
		t.Fatalf("a remessa de pagamento devia lembrar o convênio: %v %+v", err, cfg)
	}
	if cfg, err = uc.SalvarConfigCNAB(a.Ctx, conta, pagamento.ConfigCNAB{Convenio: "998877", AgenciaDV: "5", Carteira: "17", Especie: "04", UltimoNSACobranca: 41}); err != nil ||
		cfg.Convenio != "998877" || cfg.Carteira != "17" || cfg.Especie != "04" || cfg.ProximoNSACobranca != 42 {
		t.Fatalf("gravar a configuração: %v %+v", err, cfg)
	}
	if _, err := uc.SalvarConfigCNAB(a.Ctx, conta, pagamento.ConfigCNAB{Especie: "99"}); err == nil {
		t.Fatal("aceitou espécie inválida")
	}
	if _, err := uc.ConfigCNAB(b.Ctx, conta); err == nil {
		t.Fatal("a empresa B leu a configuração da conta da A")
	}
	if _, err := uc.SalvarConfigCNAB(b.Ctx, conta, pagamento.ConfigCNAB{Convenio: "X"}); err == nil {
		t.Fatal("a empresa B gravou na conta da A")
	}
	if cb, err := uc.ConfigCNAB(b.Ctx, contaB); err != nil || cb.Convenio != "" || cb.ProximoNSACobranca != 1 {
		t.Fatalf("a configuração da A vazou para a conta da B: %v %+v", err, cb)
	}
	// Reserva do número: sempre o seguinte, ou o pedido se maior; gravar a configuração não volta o número.
	if n, err := uc.ReservarNSACobranca(a.Ctx, conta, 0); err != nil || n != 42 {
		t.Fatalf("reserva: %d %v", n, err)
	}
	if n, _ := uc.ReservarNSACobranca(a.Ctx, conta, 100); n != 100 {
		t.Fatalf("reserva com mínimo 100: %d", n)
	}
	if cfg, _ := uc.SalvarConfigCNAB(a.Ctx, conta, pagamento.ConfigCNAB{Convenio: "998877", Especie: "04", UltimoNSACobranca: 50}); cfg.ProximoNSACobranca != 101 {
		t.Fatalf("gravar a configuração voltou o número: próximo %d", cfg.ProximoNSACobranca)
	}
	// Dez pessoas gerando ao mesmo tempo: dez números diferentes.
	var mu sync.Mutex
	var wg sync.WaitGroup
	vistos := map[int]bool{}
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := uc.ReservarNSACobranca(a.Ctx, conta, 0)
			mu.Lock()
			defer mu.Unlock()
			if err != nil || vistos[n] {
				t.Errorf("reserva concorrente repetiu %d: %v", n, err)
			}
			vistos[n] = true
		}()
	}
	wg.Wait()
	if _, err := uc.ReservarNSACobranca(b.Ctx, conta, 0); err == nil {
		t.Fatal("a empresa B reservou número na conta da A")
	}
	t.Log("✓ configuração CNAB por conta: lembra o convênio, guarda o nº da remessa de cobrança, isolada por empresa")
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func mod10(s string) int {
	soma, peso := 0, 2
	for i := len(s) - 1; i >= 0; i-- {
		p := int(s[i]-'0') * peso
		soma += p/10 + p%10
		peso = 3 - peso
	}
	return (10 - soma%10) % 10
}

func somaMod11(s string) int {
	soma, peso := 0, 2
	for i := len(s) - 1; i >= 0; i-- {
		soma += int(s[i]-'0') * peso
		if peso++; peso > 9 {
			peso = 2
		}
	}
	return soma % 11
}

// linhaDeBoleto: a linha digitável (47) de um código sem o DV geral (43 dígitos).
func linhaDeBoleto(semDV string) string {
	dv := 11 - somaMod11(semDV)
	if dv == 0 || dv >= 10 {
		dv = 1
	}
	cb := semDV[:4] + strconv.Itoa(dv) + semDV[4:]
	campo := func(s string) string { return s + strconv.Itoa(mod10(s)) }
	return campo(cb[0:4]+cb[19:24]) + campo(cb[24:34]) + campo(cb[34:44]) + cb[4:5] + cb[5:19]
}

// linhaDeTributo: linha (48) de um código de arrecadação sem o DV geral (43), valor real (mod 11).
func linhaDeTributo(semDV string) string {
	dv := 0
	switch r := somaMod11(semDV); r {
	case 0, 1:
	case 10:
		dv = 1
	default:
		dv = 11 - r
	}
	cb := semDV[:3] + strconv.Itoa(dv) + semDV[3:]
	var l string
	for i := 0; i < 44; i += 11 {
		l += cb[i:i+11] + "0"
	}
	return l
}
