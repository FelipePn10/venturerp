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
	// aberto). O encerramento cancela o resto e não toca na que tem adiantamento:
	// cancelá-la deixaria o adiantamento aplicado num título cancelado.
	testutil.Exec(t, pool, `UPDATE contas_pagar SET status='PAGO', valor_pago=valor_bruto, data_pagamento=$2::date WHERE id=$1`,
		*criado.Parcelas[0].ContaPagarID, hoje)
	testutil.Exec(t, pool, `UPDATE contas_pagar SET valor_adiantamento_abatido=100 WHERE id=$1`, *criado.Parcelas[1].ContaPagarID)
	cancelado, err := uc.Cancelar(a.Ctx, criado.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cancelado.Status != "QUITADO" || cancelado.ParcelasPagas != 1 || cancelado.ParcelasCanceladas != 138 || cancelado.ParcelasEmAberto != 1 {
		t.Fatalf("depois do cancelamento: status %s, pagas %d, canceladas %d, em aberto %d",
			cancelado.Status, cancelado.ParcelasPagas, cancelado.ParcelasCanceladas, cancelado.ParcelasEmAberto)
	}
	pagoEsperado := criado.Parcelas[0].Valor.Add(decimal.NewFromInt(100))
	if !cancelado.TotalPago.Equal(pagoEsperado) {
		t.Fatalf("total pago %s, quer %s (baixa + adiantamento abatido)", cancelado.TotalPago, pagoEsperado)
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

func linha(t *testing.T, pool *pgxpool.Pool, sql string, args []any, dest ...any) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(dest...); err != nil {
		t.Fatal(err)
	}
}
