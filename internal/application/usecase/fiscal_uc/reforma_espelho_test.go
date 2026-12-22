package fiscal_uc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
)

// NT 2026.005, 2.4: na devolução (finNFe 4) o grupo IBS/CBS do item é espelho
// do item da nota devolvida. Devolução emitida em 2027 de uma venda de 2026
// leva o cClassTrib que a venda transmitiu e as alíquotas de 2026 (CBS 0,9%,
// IBS 0,1% UF) — não a CBS de 2027 sobre a base da devolução.
func TestDevolucaoEspelhaOGrupoDaNotaDevolvida(t *testing.T) {
	repo := &reformaFake{
		candidatos: map[int64]reforma.Candidatos{
			11: {DaClassificacao: "000001", Espelho: "200030", AnoOrigem: 2026},
			12: {DaClassificacao: "000001"}, // linha sem nota de origem: regra normal
		},
		tabela: tabelaTeste(),
	}
	nota, itens := notaBase(), duasLinhas()
	nota.DataEmissao, nota.Finalidade = time.Date(2027, 3, 12, 0, 0, 0, 0, time.UTC), 4
	rt, err := resolverReformaDaNota(context.Background(), repo, nota, itens, configBase())
	if err != nil {
		t.Fatal(err)
	}
	if rt.PorItem[11].Origem != reforma.OrigemEspelho || rt.PorItem[11].Classificacao.ClassTrib != "200030" {
		t.Fatalf("linha devolvida: %+v", rt.PorItem[11])
	}
	p, _ := montarPayloadNFe(nota, itens, configBase(), PlanoDaNota{}, rt)
	g := p.Items[0].IBSCBS
	// 2026: CBS 0,9% com 60% de redução = 0,36%; IBS UF 0,1% → 0,04%.
	if g.CST != "200" || g.AliqCBS != 0.9 || g.EfetCBS != 0.36 || g.ValorCBS != 3.6 || g.AliqIBSUF != 0.1 {
		t.Fatalf("grupo espelhado da venda de 2026: %+v", g)
	}

	// Nota devolvida sem o grupo (fornecedor de 2026 que não o mandou): a regra
	// normal escolhe o cClassTrib, mas as alíquotas seguem o ano da nota devolvida.
	repo.candidatos = map[int64]reforma.Candidatos{11: {DaClassificacao: "000001", AnoOrigem: 2026}, 12: {DaClassificacao: "000001"}}
	rt, err = resolverReformaDaNota(context.Background(), repo, nota, itens, configBase())
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := montarPayloadNFe(nota, itens, configBase(), PlanoDaNota{}, rt); p.Items[0].IBSCBS.ClassTrib != "000001" || p.Items[0].IBSCBS.AliqCBS != 0.9 {
		t.Fatalf("origem sem grupo: %+v", p.Items[0].IBSCBS)
	}

	// Devolução sem nota de origem informada segue o ano da própria nota.
	repo.candidatos = map[int64]reforma.Candidatos{11: {DaClassificacao: "000001"}, 12: {DaClassificacao: "000001"}}
	rt, err = resolverReformaDaNota(context.Background(), repo, nota, itens, configBase())
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := montarPayloadNFe(nota, itens, configBase(), PlanoDaNota{}, rt); p.Items[0].IBSCBS.AliqCBS == 0.9 {
		t.Fatalf("sem origem: alíquota de 2027, veio %+v", p.Items[0].IBSCBS)
	}
}

// Nota de crédito/débito emitida em 2028 sobre venda de 2027: as alíquotas do
// ajuste são as da venda (o que foi debitado), não as do ano do ajuste.
func TestNotaDeAjusteUsaAsAliquotasDoAnoDaVenda(t *testing.T) {
	repo := &reformaFake{
		candidatos: map[int64]reforma.Candidatos{11: {DoItem: "000001", Espelho: "000001", AnoOrigem: 2026}, 12: {DoItem: "000001", Espelho: "000001", AnoOrigem: 2026}},
		tabela:     tabelaTeste(),
	}
	nota, itens := notaBase(), duasLinhas()
	nota.DataEmissao, nota.Finalidade = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC), 5
	rt, err := resolverReformaDaNota(context.Background(), repo, nota, itens, configBase())
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := montarPayloadNFe(nota, itens, configBase(), PlanoDaNota{}, rt); p.Items[0].IBSCBS.AliqCBS != 0.9 || rt.PorItem[11].Origem != reforma.OrigemEspelho {
		t.Fatalf("crédito sobre venda de 2026: %+v (%s)", p.Items[0].IBSCBS, rt.PorItem[11].Origem)
	}
}

// Revisão: a devolução de uma compra cujo fornecedor mandou um cClassTrib que a
// emissão não monta (CST 510, diferimento) não pode ficar presa ao espelho — cai
// na regra normal. E o cClassTrib trocado à mão na prévia (diferente do espelho)
// vence.
func TestEspelhoInvalidoOuTrocadoNaPreviaNaoPrendeADevolucao(t *testing.T) {
	tab := tabelaTeste()
	tab["510001"] = oficial("510001", true, "0")
	repo := &reformaFake{
		candidatos: map[int64]reforma.Candidatos{
			11: {DaClassificacao: "000001", Espelho: "510001", AnoOrigem: 2027},
			12: {DoItem: "200030", Espelho: "000001", AnoOrigem: 2027},
		},
		tabela: tab,
	}
	nota, itens := notaBase(), duasLinhas()
	nota.DataEmissao, nota.Finalidade = time.Date(2027, 3, 2, 0, 0, 0, 0, time.UTC), 4
	rt, err := resolverReformaDaNota(context.Background(), repo, nota, itens, configBase())
	if err != nil {
		t.Fatal(err)
	}
	if c := rt.PorItem[11]; c.Classificacao.ClassTrib != "000001" || c.Origem == reforma.OrigemEspelho {
		t.Fatalf("espelho de CST 510 devia cair na regra normal: %+v", c)
	}
	if c := rt.PorItem[12]; c.Classificacao.ClassTrib != "200030" || c.Origem != reforma.OrigemItem {
		t.Fatalf("escolha da prévia devia vencer o espelho: %+v", c)
	}
}

// Revisão: a devolução de compra que debita mais IBS/CBS do que a compra
// creditou (fornecedor do Simples, uso e consumo sem crédito) avisa na prévia.
func TestDevolucaoDeCompraAcimaDoCreditoAvisa(t *testing.T) {
	cred := func(s string) *decimal.Decimal { d := decimal.RequireFromString(s); return &d }
	repo := &reformaFake{
		candidatos: map[int64]reforma.Candidatos{
			11: {DaClassificacao: "000001", Espelho: "000001", AnoOrigem: 2027, CreditoOrigem: cred("2.50")},
			12: {DaClassificacao: "000001", Espelho: "000001", AnoOrigem: 2027, CreditoOrigem: cred("1000")},
		},
		tabela: tabelaTeste(),
	}
	nota, itens := notaBase(), duasLinhas()
	nota.DataEmissao, nota.Finalidade = time.Date(2027, 3, 2, 0, 0, 0, 0, time.UTC), 4
	rt, err := resolverReformaDaNota(context.Background(), repo, nota, itens, configBase())
	if err != nil {
		t.Fatal(err)
	}
	p, _ := montarPayloadNFe(nota, itens, configBase(), PlanoDaNota{}, rt)
	av := avisoDevolucaoAcimaDoCredito(nota, itens, p.Items, rt)
	if len(av) != 1 || av[0].Nivel != NivelAtencao || !strings.Contains(av[0].Mensagem, "linha 1") || !strings.Contains(av[0].Mensagem, "2,50") {
		t.Fatalf("aviso só da linha 1: %+v", av)
	}
	nota.Finalidade = 1
	if av := avisoDevolucaoAcimaDoCredito(nota, itens, p.Items, rt); len(av) != 0 {
		t.Fatalf("venda normal não avisa: %+v", av)
	}
}
