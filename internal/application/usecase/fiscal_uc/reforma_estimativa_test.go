package fiscal_uc

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
)

func TestEstimativaDoPedidoPorDataECobranca(t *testing.T) {
	d := decimal.RequireFromString
	ctx := context.Background()
	linhas := []linhaEstimativa{
		{NCM: "73269000", CFOP: "6101", Base: reforma.ComposicaoBase{Produto: d("1000"), ICMS: d("120")}},
		{NCM: "84382000", CFOP: "6101", Base: reforma.ComposicaoBase{Produto: d("500")}},
	}
	jan2027 := time.Date(2027, 3, 15, 0, 0, 0, 0, time.UTC)

	// POR_FORA, linha 2 com redução de 60% pela classificação fiscal.
	repo := &reformaFake{tabela: tabelaTeste(), linhas: []reforma.Candidatos{{}, {DaClassificacao: "200030"}}}
	est, err := estimarReforma(ctx, repo, false, jan2027, linhas)
	if err != nil {
		t.Fatal(err)
	}
	// Linha 1: 880 × 10,4% = 91,52 + IBS 0,88. Linha 2: 500 × 4,16% = 20,80 + IBS 0,10 (0,04%).
	if !est.CBS.Equal(d("112.32")) || !est.IBS.Equal(d("1.08")) || est.Grupos[1].ClassTrib != "200030" {
		t.Fatalf("CBS %s IBS %s cClassTrib %s", est.CBS, est.IBS, est.Grupos[1].ClassTrib)
	}
	if !est.Cobrado().Equal(d("113.4")) || est.Embutida() {
		t.Fatalf("POR_FORA cobra o IBS/CBS por fora: %s embutida %v", est.Cobrado(), est.Embutida())
	}

	// EMBUTIDO em 2027.
	repo.cobranca = reforma.CobrancaEmbutida
	if est, _ = estimarReforma(ctx, repo, false, jan2027, linhas); !est.Embutida() {
		t.Fatal("EMBUTIDO em 2027 deveria tirar o tributo do preço")
	}

	// 2026: informativo, nada cobrado e nada embutido.
	est, err = estimarReforma(ctx, repo, false, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), linhas)
	if err != nil || !est.Aplica || !est.Cobrado().IsZero() || est.Embutida() {
		t.Fatalf("2026: %+v %v", est, err)
	}

	// Simples Nacional: sem grupo.
	if est, _ = estimarReforma(ctx, repo, true, jan2027, linhas); est.Aplica {
		t.Fatal("Simples não leva IBS/CBS do regime normal")
	}
	// Simples que optou pelo regime regular do IBS/CBS: a nota leva os grupos
	// normais (tpRegimeIBSCBS 1), então a estimativa também.
	repo.cobranca, repo.simples = reforma.CobrancaPorFora, reforma.ParametrosSimples{RegimeRegular: true}
	if est, _ = estimarReforma(ctx, repo, true, jan2027, linhas); !est.Aplica || !est.CBS.Equal(d("112.32")) {
		t.Fatalf("Simples no regime regular estima como o normal: %+v", est)
	}
}

func TestEstimativaComModoSomenteAtualSoDesligaEm2026(t *testing.T) {
	d := decimal.RequireFromString
	ctx := context.Background()
	linhas := []linhaEstimativa{{NCM: "73269000", CFOP: "5101", Base: reforma.ComposicaoBase{Produto: d("1000")}}}
	repo := &reformaFake{tabela: tabelaTeste(), linhas: []reforma.Candidatos{{}}, modo: reforma.ModoSomenteAtual}

	if est, err := estimarReforma(ctx, repo, false, time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), linhas); err != nil || est.Aplica {
		t.Fatalf("2026 em SOMENTE_ATUAL fica sem IBS/CBS: %+v %v", est, err)
	}
	est, err := estimarReforma(ctx, repo, false, time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC), linhas)
	if err != nil || !est.Aplica || !est.CBS.Equal(d("104")) {
		t.Fatalf("2027 em SOMENTE_ATUAL calcula a CBS de 10,4%%: %+v %v", est, err)
	}
}
