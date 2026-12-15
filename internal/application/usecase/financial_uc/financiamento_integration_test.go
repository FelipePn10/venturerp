//go:build integration

package financial_uc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/financial_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/entity"
	infraauth "github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	financialrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Um contrato de 140 parcelas vira 140 títulos a pagar numa operação só, com
// principal e juros separados no rateio. A outra empresa não lê, não lista, não
// cancela e não usa plano de contas da primeira.
func TestFinanciamentoGeraTitulosEIsolaEmpresas(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []int64{a.ID, b.ID} {
			testutil.Exec(t, pool, `DELETE FROM financiamento_parcelas WHERE enterprise_id=$1`, e)
			testutil.Exec(t, pool, `DELETE FROM financiamentos WHERE enterprise_id=$1`, e)
			testutil.Exec(t, pool, `DELETE FROM contas_pagar_rateios WHERE enterprise_id=$1`, e)
			testutil.Exec(t, pool, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, e)
			testutil.Exec(t, pool, `DELETE FROM plano_contas WHERE enterprise_id=$1`, e)
		}
	})
	fin := financialrepo.NewFinancialRepositoryPG(pool)
	uc := &financial_uc.FinanciamentoUseCase{Repo: fin, Financ: financialrepo.NewFinanciamentoRepositoryPG(pool), Auth: &infraauth.AuthService{}}

	principal, err := fin.CreatePlanoContas(a.Ctx, &entity.PlanoContas{Codigo: "2.1.5", Descricao: "Empréstimos e financiamentos", Tipo: "PASSIVO", Natureza: "CREDITO", Nivel: 3, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	juros, err := fin.CreatePlanoContas(a.Ctx, &entity.PlanoContas{Codigo: "4.3.1", Descricao: "Juros passivos", Tipo: "DESPESA", Natureza: "DEBITO", Nivel: 3, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	// Datas como parâmetro do processo (o banco roda em outro fuso).
	hoje := time.Now().UTC().Truncate(24 * time.Hour)
	credor := "Banco Exemplo S.A."
	jurosID := juros.ID
	dto := request.FinanciamentoDTO{
		NumeroContrato: "FIN-140", Descricao: "Centro de usinagem", Tipo: "FINANCIAMENTO", Sistema: "PRICE", Credor: &credor,
		DataContratacao: hoje.Format("2006-01-02"), PrimeiroVencimento: hoje.AddDate(0, 1, 0).Format("2006-01-02"),
		QuantidadeParcelas: 140, ValorFinanciado: decimal.NewFromInt(100000), TaxaMensal: decimal.NewFromInt(1),
		PlanoContasPrincipalID: principal.ID, PlanoContasJurosID: &jurosID,
	}

	sim, err := uc.Simular(a.Ctx, dto)
	if err != nil {
		t.Fatal(err)
	}
	if len(sim.Parcelas) != 140 || !sim.ValorParcela.Equal(decimal.RequireFromString("1330.35")) {
		t.Fatalf("simulação: %d parcelas de %s", len(sim.Parcelas), sim.ValorParcela)
	}
	var n int
	linha(t, pool, `SELECT count(*) FROM financiamentos WHERE enterprise_id=$1`, []any{a.ID}, &n)
	if n != 0 {
		t.Fatal("simular não pode gravar")
	}

	criado, err := uc.Criar(a.Ctx, dto)
	if err != nil {
		t.Fatal(err)
	}
	if len(criado.Parcelas) != 140 || criado.ParcelasEmAberto != 140 || !criado.SaldoDevedor.Equal(decimal.NewFromInt(100000)) {
		t.Fatalf("contrato: %d parcelas, %d em aberto, saldo %s", len(criado.Parcelas), criado.ParcelasEmAberto, criado.SaldoDevedor)
	}
	// A resposta da gravação traz o título e a situação de cada parcela, como a consulta.
	if p := criado.Parcelas[0]; p.ContaPagarID == nil || p.StatusTitulo == nil || *p.StatusTitulo != "PENDENTE" {
		t.Fatalf("parcela gravada sem título/situação: %+v", p)
	}
	var titulos, rateios int
	var soma decimal.Decimal
	linha(t, pool, `SELECT count(*), COALESCE(sum(valor_bruto),0) FROM contas_pagar WHERE enterprise_id=$1 AND tipo_documento='FINANCIAMENTO'`, []any{a.ID}, &titulos, &soma)
	if titulos != 140 || !soma.Equal(criado.TotalPagar) {
		t.Fatalf("títulos: %d somando %s (contrato %s)", titulos, soma, criado.TotalPagar)
	}
	linha(t, pool, `SELECT count(*) FROM contas_pagar_rateios r JOIN contas_pagar c ON c.id=r.conta_pagar_id
		WHERE c.enterprise_id=$1 AND r.plano_contas_id=$2`, []any{a.ID, juros.ID}, &rateios)
	if rateios != 140 {
		t.Fatalf("juros no rateio de %d títulos, quer 140", rateios)
	}
	var jurosRateio decimal.Decimal
	linha(t, pool, `SELECT COALESCE(sum(r.valor),0) FROM contas_pagar_rateios r JOIN contas_pagar c ON c.id=r.conta_pagar_id
		WHERE c.enterprise_id=$1 AND r.plano_contas_id=$2`, []any{a.ID, juros.ID}, &jurosRateio)
	if !jurosRateio.Equal(criado.TotalJuros) {
		t.Fatalf("juros no rateio %s ≠ juros do contrato %s", jurosRateio, criado.TotalJuros)
	}

	// Plano de contas do tipo errado: receita no principal, ativo nos juros.
	receita, err := fin.CreatePlanoContas(a.Ctx, &entity.PlanoContas{Codigo: "3.1.9", Descricao: "Receita qualquer", Tipo: "RECEITA", Natureza: "CREDITO", Nivel: 3, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	ativo, err := fin.CreatePlanoContas(a.Ctx, &entity.PlanoContas{Codigo: "1.2.9", Descricao: "Máquinas", Tipo: "ATIVO", Natureza: "DEBITO", Nivel: 3, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	errado := dto
	errado.NumeroContrato = "FIN-TIPO"
	errado.PlanoContasPrincipalID = receita.ID
	if _, err := uc.Criar(a.Ctx, errado); !errors.As(err, new(*errorsuc.ValidationError)) {
		t.Fatalf("principal em conta de receita: %v", err)
	}
	ativoID := ativo.ID
	errado.PlanoContasPrincipalID, errado.PlanoContasJurosID = principal.ID, &ativoID
	if _, err := uc.Criar(a.Ctx, errado); !errors.As(err, new(*errorsuc.ValidationError)) {
		t.Fatalf("juros em conta de ativo: %v", err)
	}

	// Mesmo contrato duas vezes na mesma empresa: recusado.
	if _, err := uc.Criar(a.Ctx, dto); !errors.As(err, new(*errorsuc.ConflictError)) {
		t.Fatalf("contrato repetido: %v", err)
	}

	// Empresa B: não lê, não lista, não cancela e não usa o plano de A.
	if _, err := uc.Detalhar(b.Ctx, criado.ID); !errors.As(err, new(*errorsuc.NotFoundError)) {
		t.Fatalf("B leu o contrato de A: %v", err)
	}
	if l, err := uc.Listar(b.Ctx, nil, nil); err != nil || len(l) != 0 {
		t.Fatalf("B listou %d contratos de A (%v)", len(l), err)
	}
	if _, err := uc.Cancelar(b.Ctx, criado.ID); !errors.As(err, new(*errorsuc.NotFoundError)) {
		t.Fatalf("B cancelou o contrato de A: %v", err)
	}
	dtoB := dto
	dtoB.NumeroContrato = "FIN-B"
	if _, err := uc.Criar(b.Ctx, dtoB); !errors.As(err, new(*errorsuc.ValidationError)) {
		t.Fatalf("B usou o plano de contas de A: %v", err)
	}

	// Parcela 1 paga; parcela 2 com adiantamento abatido em parte (continua em
	// aberto). Cancelá-la deixaria o adiantamento aplicado num título
	// cancelado, e encerrar o resto deixava o contrato QUITADO com dívida
	// aberta (QA-086): o cancelamento é recusado inteiro até o adiantamento
	// ser estornado ou a parcela quitada.
	testutil.Exec(t, pool, `UPDATE contas_pagar SET status='PAGO', valor_pago=valor_bruto, data_pagamento=$2::date WHERE id=$1`,
		*criado.Parcelas[0].ContaPagarID, hoje)
	testutil.Exec(t, pool, `UPDATE contas_pagar SET valor_adiantamento_abatido=100 WHERE id=$1`, *criado.Parcelas[1].ContaPagarID)
	if _, err := uc.Cancelar(a.Ctx, criado.ID); !errors.As(err, new(*errorsuc.ConflictError)) {
		t.Fatalf("cancelou com adiantamento parcial em aberto: %v", err)
	}
	var cancelados int
	linha(t, pool, `SELECT count(*) FROM contas_pagar c JOIN financiamento_parcelas p ON p.conta_pagar_id=c.id WHERE p.financiamento_id=$1 AND c.status='CANCELADO'`, []any{criado.ID}, &cancelados)
	if cancelados != 0 {
		t.Fatalf("cancelamento recusado cancelou %d título(s)", cancelados)
	}
	testutil.Exec(t, pool, `UPDATE contas_pagar SET valor_adiantamento_abatido=0 WHERE id=$1`, *criado.Parcelas[1].ContaPagarID)
	cancelado, err := uc.Cancelar(a.Ctx, criado.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cancelado.Status != "QUITADO" || cancelado.ParcelasPagas != 1 || cancelado.ParcelasCanceladas != 139 || cancelado.ParcelasEmAberto != 0 {
		t.Fatalf("depois do cancelamento: status %s, pagas %d, canceladas %d, em aberto %d",
			cancelado.Status, cancelado.ParcelasPagas, cancelado.ParcelasCanceladas, cancelado.ParcelasEmAberto)
	}
	if !cancelado.TotalPago.Equal(criado.Parcelas[0].Valor) {
		t.Fatalf("total pago %s, quer %s", cancelado.TotalPago, criado.Parcelas[0].Valor)
	}
	if _, err := uc.Cancelar(a.Ctx, criado.ID); !errors.As(err, new(*errorsuc.ConflictError)) {
		t.Fatalf("cancelar de novo: %v", err)
	}
	// Encerrado, o número do contrato pode ser usado de novo? Não: só o
	// CANCELADO libera; QUITADO continua ocupando.
	if _, err := uc.Criar(a.Ctx, dto); !errors.As(err, new(*errorsuc.ConflictError)) {
		t.Fatalf("contrato quitado liberou o número: %v", err)
	}
}

// Auditoria QA 07/12: a conta bancária do contrato vai para os títulos; campo
// maior que a coluna do título é recusado antes de gravar (não 500); o filtro
// "Quitados" e a busca pelo fornecedor cadastrado batem com o que a tela mostra;
// o saldo devedor abate o pagamento parcial.
func TestFinanciamentoContaLimitesFiltroESaldo(t *testing.T) {
	pool := testutil.Pool(t)
	fornecedor := testutil.UniqueCode() % 900_000_000
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `DELETE FROM financiamento_parcelas WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `DELETE FROM financiamentos WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `DELETE FROM contas_pagar_rateios WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `DELETE FROM contas_bancarias WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `DELETE FROM plano_contas WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `DELETE FROM suppliers WHERE code=$1`, fornecedor)
	})
	fin := financialrepo.NewFinancialRepositoryPG(pool)
	uc := &financial_uc.FinanciamentoUseCase{Repo: fin, Financ: financialrepo.NewFinanciamentoRepositoryPG(pool), Auth: &infraauth.AuthService{}}
	principal, err := fin.CreatePlanoContas(a.Ctx, &entity.PlanoContas{Codigo: "2.1.5", Descricao: "Empréstimos", Tipo: "PASSIVO", Natureza: "CREDITO", Nivel: 3, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	var conta int64
	linha(t, pool, `INSERT INTO contas_bancarias(banco,agencia,conta,descricao,created_by,enterprise_id) VALUES('341','1','2','Itaú',$1,$2) RETURNING id`,
		[]any{testutil.Actor(t, pool), a.ID}, &conta)
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'Financeira Cadastrada','11444777000161',$2,$3)`,
		fornecedor, testutil.Actor(t, pool), a.ID)

	hoje := time.Now().UTC().Truncate(24 * time.Hour)
	dto := request.FinanciamentoDTO{
		NumeroContrato: "FIN-QA", Descricao: "Empilhadeira", Tipo: "FINANCIAMENTO", Sistema: "PRICE", FornecedorID: &fornecedor, ContaBancariaID: &conta,
		DataContratacao: hoje.Format("2006-01-02"), PrimeiroVencimento: hoje.AddDate(0, 1, 0).Format("2006-01-02"),
		QuantidadeParcelas: 2, ValorFinanciado: decimal.NewFromInt(1000), TaxaMensal: decimal.NewFromInt(1),
		PlanoContasPrincipalID: principal.ID,
	}

	longo := dto
	longo.NumeroContrato = "N123456789012345678901234567890123456789012345678901"
	if _, err := uc.Criar(a.Ctx, longo); !errors.As(err, new(*errorsuc.ValidationError)) {
		t.Fatalf("número de 52 caracteres: %v", err)
	}
	forma := "TRANSFERENCIA BANCARIA"
	longo = dto
	longo.FormaPagamento = &forma
	if _, err := uc.Criar(a.Ctx, longo); !errors.As(err, new(*errorsuc.ValidationError)) {
		t.Fatalf("forma de pagamento de 22 caracteres: %v", err)
	}
	limite := dto
	limite.NumeroContrato = "12345678901234567890123456789012345678901234567890"
	limite.QuantidadeParcelas = 600
	if _, err := uc.Criar(a.Ctx, limite); err != nil {
		t.Fatalf("número de 50 caracteres com 600 parcelas: %v", err)
	}

	criado, err := uc.Criar(a.Ctx, dto)
	if err != nil {
		t.Fatal(err)
	}
	var semConta int
	linha(t, pool, `SELECT count(*) FROM contas_pagar c JOIN financiamento_parcelas p ON p.conta_pagar_id=c.id
		WHERE p.financiamento_id=$1 AND c.conta_bancaria_id IS DISTINCT FROM $2`, []any{criado.ID, conta}, &semConta)
	if semConta != 0 {
		t.Fatalf("%d título(s) sem a conta bancária do contrato", semConta)
	}

	if l, err := uc.Listar(a.Ctx, nil, strPtr("Cadastrada")); err != nil || len(l) != 2 {
		t.Fatalf("busca pelo fornecedor cadastrado: %d contrato(s), %v", len(l), err)
	}

	// Parcela 1 com R$ 100 pagos: primeiro os juros, o resto amortiza o principal.
	p1 := criado.Parcelas[0]
	testutil.Exec(t, pool, `UPDATE contas_pagar SET valor_pago=100 WHERE id=$1`, *p1.ContaPagarID)
	det, err := uc.Detalhar(a.Ctx, criado.ID)
	if err != nil {
		t.Fatal(err)
	}
	quer := decimal.NewFromInt(1000).Sub(decimal.NewFromInt(100).Sub(p1.Juros))
	if !det.SaldoDevedor.Equal(quer) {
		t.Fatalf("saldo devedor %s, quer %s", det.SaldoDevedor, quer)
	}

	testutil.Exec(t, pool, `UPDATE contas_pagar c SET status='PAGO', valor_pago=valor_bruto, data_pagamento=$2::date
		FROM financiamento_parcelas p WHERE p.conta_pagar_id=c.id AND p.financiamento_id=$1`, criado.ID, hoje)
	quitados, err := uc.Listar(a.Ctx, strPtr("QUITADO"), nil)
	if err != nil || len(quitados) != 1 || quitados[0].ID != criado.ID {
		t.Fatalf("filtro Quitados: %d contrato(s), %v", len(quitados), err)
	}
	ativos, err := uc.Listar(a.Ctx, strPtr("ATIVO"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range ativos {
		if f.ID == criado.ID {
			t.Fatal("contrato quitado continua no filtro Ativos")
		}
	}
}

func strPtr(s string) *string { return &s }

func linha(t *testing.T, pool *pgxpool.Pool, sql string, args []any, dest ...any) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(dest...); err != nil {
		t.Fatal(err)
	}
}

// QA-086: a baixa parcial deixa o residual "/P" em aberto — a parcela segue
// em aberto e o contrato não é quitado; o cancelamento leva o "/P" junto; e
// adiantamento abatido em parte impede cancelar (antes virava QUITADO).
func TestFinanciamentoSegueOResidualDaBaixaParcial(t *testing.T) {
	pool := testutil.Pool(t)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `DELETE FROM financiamento_parcelas WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `DELETE FROM financiamentos WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `DELETE FROM contas_pagar_rateios WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `UPDATE contas_pagar SET parcela_pai_id=NULL WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, a.ID)
		testutil.Exec(t, pool, `DELETE FROM plano_contas WHERE enterprise_id=$1`, a.ID)
	})
	fin := financialrepo.NewFinancialRepositoryPG(pool)
	uc := &financial_uc.FinanciamentoUseCase{Repo: fin, Financ: financialrepo.NewFinanciamentoRepositoryPG(pool), Auth: &infraauth.AuthService{}}
	plano, err := fin.CreatePlanoContas(a.Ctx, &entity.PlanoContas{Codigo: "2.1.5", Descricao: "Empréstimos", Tipo: "PASSIVO", Natureza: "CREDITO", Nivel: 3, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	hoje := time.Now().UTC().Truncate(24 * time.Hour)
	credor := "Banco"
	novo := func(numero string) *response.FinanciamentoResponse {
		t.Helper()
		f, err := uc.Criar(a.Ctx, request.FinanciamentoDTO{NumeroContrato: numero, Descricao: "Máquina", Tipo: "PARCELAMENTO", Sistema: "PRICE", Credor: &credor,
			DataContratacao: hoje.Format("2006-01-02"), PrimeiroVencimento: hoje.AddDate(0, 1, 0).Format("2006-01-02"),
			QuantidadeParcelas: 2, ValorFinanciado: decimal.NewFromInt(2000), TaxaMensal: decimal.NewFromInt(1), PlanoContasPrincipalID: plano.ID})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := novo("FIN-P")
	// Parcela 1 paga em parte: o original fecha e o saldo vai num residual "/P".
	p1 := *f.Parcelas[0].ContaPagarID
	testutil.Exec(t, pool, `UPDATE contas_pagar SET status='PAGO', valor_pago=100, data_pagamento=$2::date WHERE id=$1`, p1, hoje)
	testutil.Exec(t, pool, `INSERT INTO contas_pagar(numero_documento,data_emissao,data_vencimento,valor_bruto,status,plano_contas_id,criado_por,enterprise_id,parcela_pai_id,is_active)
		SELECT numero_documento||'/P',data_emissao,data_vencimento,valor_bruto-100,'PENDENTE',plano_contas_id,criado_por,enterprise_id,id,TRUE FROM contas_pagar WHERE id=$1`, p1)
	// A parcela 2 paga inteira.
	testutil.Exec(t, pool, `UPDATE contas_pagar SET status='PAGO', valor_pago=valor_bruto, data_pagamento=$2::date WHERE id=$1`, *f.Parcelas[1].ContaPagarID, hoje)
	det, err := uc.Detalhar(a.Ctx, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if det.Status != "ATIVO" || det.ParcelasEmAberto != 1 || *det.Parcelas[0].StatusTitulo != "PENDENTE" {
		t.Fatalf("residual em aberto e o contrato saiu %s com %d em aberto", det.Status, det.ParcelasEmAberto)
	}
	if q, _ := uc.Listar(a.Ctx, strPtr("QUITADO"), nil); len(q) != 0 {
		t.Fatal("contrato com residual em aberto no filtro Quitados")
	}
	if _, err := uc.Cancelar(a.Ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	var abertos int
	linha(t, pool, `SELECT count(*) FROM contas_pagar WHERE parcela_pai_id=$1 AND numero_documento LIKE '%/P' AND status<>'CANCELADO'`, []any{p1}, &abertos)
	if abertos != 0 {
		t.Fatal("o cancelamento deixou o residual /P em aberto")
	}

	g := novo("FIN-ADT")
	testutil.Exec(t, pool, `UPDATE contas_pagar SET valor_adiantamento_abatido=50 WHERE id=$1`, *g.Parcelas[0].ContaPagarID)
	if _, err := uc.Cancelar(a.Ctx, g.ID); !errors.As(err, new(*errorsuc.ConflictError)) {
		t.Fatalf("cancelou contrato com adiantamento parcial em aberto: %v", err)
	}
}
