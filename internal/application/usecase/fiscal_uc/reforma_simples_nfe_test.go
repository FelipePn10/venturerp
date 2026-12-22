package fiscal_uc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

// notaDoSimples: venda de R$ 1.000 de empresa do Simples (CSOSN 102, sem ICMS
// destacado) na data dada.
func notaDoSimples(emissao time.Time) (*fiscalentity.FiscalExit, []*fiscalentity.FiscalExitItem, *fiscalentity.FiscalConfig) {
	nota, itens := notaDaTransicao(emissao)
	nota.ValorICMS = decimal.Zero
	csosn := "102"
	itens[0].CstICMS, itens[0].BaseICMS, itens[0].AliqICMS, itens[0].ValorICMS = &csosn, decimal.Zero, decimal.Zero, decimal.Zero
	cfg := configBase()
	cfg.RegimeTributario = "1"
	return nota, itens, cfg
}

func simplesDoDAS(regular bool) reforma.ParametrosSimples {
	ibs, cbs := decimal.RequireFromString("0.42"), decimal.RequireFromString("1.93")
	return reforma.ParametrosSimples{AliqIBS: &ibs, AliqCBS: &cbs, RegimeRegular: regular}
}

// NT 2026.005, CRT 1 sem regime regular: cAtivSN e gTribSN no item, sem o
// gIBSCBS e sem tpRegimeIBSCBS; o IBS/CBS do DAS não soma no total da nota.
func TestSimplesSemRegimeRegularLevaGTribSN(t *testing.T) {
	ctx := context.Background()
	nota, itens, cfg := notaDoSimples(time.Date(2027, 3, 2, 0, 0, 0, 0, time.UTC))
	repo := &reformaFake{tabela: tabelaTeste(), simples: simplesDoDAS(false)}
	rt, err := resolverReformaDaNota(ctx, repo, nota, itens, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if ibs, cbs := tributosPorForaDaNota(rt, nota, itens, cfg); !ibs.IsZero() || !cbs.IsZero() {
		t.Fatalf("o IBS/CBS do DAS já está no preço: não cobra a mais (%s/%s)", ibs, cbs)
	}
	plano, err := resolverPlanoDaNota(ctx, nota, itens, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, retrato := montarPayloadNFe(nota, itens, cfg, plano, rt)
	if ibs, cbs := totaisDoRetrato(retrato); !ibs.IsZero() || !cbs.IsZero() {
		t.Fatalf("o DAS não entra na apuração do IBS/CBS: %s/%s", ibs, cbs)
	}
	m := payloadMapa(t, p)
	it := m["items"].([]any)[0].(map[string]any)
	want := map[string]any{
		"codigo_atividade_simples_nacional": "01", "ibs_cbs_situacao_tributaria": "000", "ibs_cbs_classificacao_tributaria": "000001",
		"ibs_aliquota_simples_nacional": 0.42, "ibs_valor_simples_nacional": 4.2, "cbs_aliquota_simples_nacional": 1.93, "cbs_valor_simples_nacional": 19.3,
		"valor_total_item": 1000.0,
	}
	for k, v := range want {
		if it[k] != v {
			t.Fatalf("%s = %v, esperado %v", k, it[k], v)
		}
	}
	for _, k := range []string{"ibs_cbs_base_calculo", "ibs_uf_aliquota", "cbs_aliquota", "cbs_valor"} {
		if _, ok := it[k]; ok {
			t.Fatalf("o gIBSCBS não vai no Simples sem regime regular: %s", k)
		}
	}
	for _, k := range []string{"regime_apuracao_ibs_cbs_emitente", "ibs_cbs_is_valor_total", "cbs_valor_total"} {
		if _, ok := m[k]; ok {
			t.Fatalf("cabeçalho do Simples sem regime regular não leva %s (a Focus totaliza o gTribSN)", k)
		}
	}
	xml := string(focusnfe.XMLDaPrevia(p, focusnfe.DadosDaPrevia{Serie: "1", Numero: 1}))
	for _, want := range []string{"<cAtivSN>01</cAtivSN>", "<gTribSN><gIBSSN><pIBSSN>0.4200</pIBSSN><vIBSSN>4.20</vIBSSN></gIBSSN><gCBSSN><pCBSSN>1.9300</pCBSSN><vCBSSN>19.30</vCBSSN></gCBSSN></gTribSN>"} {
		if !strings.Contains(xml, want) {
			t.Fatalf("prévia do XML sem %s", want)
		}
	}
	if strings.Contains(xml, "<gIBSCBS>") || strings.Contains(xml, "<tpRegimeIBSCBS>") {
		t.Fatal("prévia do XML do Simples sem regime regular com gIBSCBS ou tpRegimeIBSCBS")
	}
}

// Com a opção pelo regime regular: tpRegimeIBSCBS = 1, cAtivSN e os grupos
// normais, cobrados à parte como no regime normal.
func TestSimplesComRegimeRegularLevaGruposNormais(t *testing.T) {
	ctx := context.Background()
	nota, itens, cfg := notaDoSimples(time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC))
	repo := &reformaFake{tabela: tabelaTeste(), simples: simplesDoDAS(true)}
	rt, err := resolverReformaDaNota(ctx, repo, nota, itens, cfg)
	if err != nil {
		t.Fatal(err)
	}
	plano, _ := resolverPlanoDaNota(ctx, nota, itens, nil, nil)
	p, _ := montarPayloadNFe(nota, itens, cfg, plano, rt)
	m := payloadMapa(t, p)
	it := m["items"].([]any)[0].(map[string]any)
	if m["regime_apuracao_ibs_cbs_emitente"] != 1.0 || it["codigo_atividade_simples_nacional"] != "01" || it["cbs_aliquota"] != 10.4 {
		t.Fatalf("regime regular: tpRegime %v cAtivSN %v pCBS %v", m["regime_apuracao_ibs_cbs_emitente"], it["codigo_atividade_simples_nacional"], it["cbs_aliquota"])
	}
	if _, ok := it["cbs_aliquota_simples_nacional"]; ok {
		t.Fatal("com regime regular o gTribSN não vai")
	}
	if xml := string(focusnfe.XMLDaPrevia(p, focusnfe.DadosDaPrevia{Serie: "1", Numero: 1})); !strings.Contains(xml, "<CRT>1</CRT><tpRegimeIBSCBS>1</tpRegimeIBSCBS>") {
		t.Fatal("prévia do XML sem tpRegimeIBSCBS logo depois do CRT")
	}
}

// Sem alíquota efetiva: até 28/02/2027 sai como em 2026 (opcional); de
// 01/03/2027 em diante a nota é recusada antes da SEFAZ.
func TestSimplesSemAliquotaEfetiva(t *testing.T) {
	ctx := context.Background()
	repo := &reformaFake{tabela: tabelaTeste()}
	nota, itens, cfg := notaDoSimples(time.Date(2027, 2, 26, 0, 0, 0, 0, time.UTC))
	rt, err := resolverReformaDaNota(ctx, repo, nota, itens, cfg)
	if err != nil || rt.Aplica {
		t.Fatalf("fevereiro de 2027 sem alíquota: sai sem o grupo (%+v %v)", rt, err)
	}
	if av := avisoSimples2027(nota, cfg, rt); len(av) != 1 || !strings.Contains(av[0].Mensagem, "01/03/2027") {
		t.Fatalf("aviso: %+v", av)
	}
	nota.DataEmissao = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	if _, err := resolverReformaDaNota(ctx, repo, nota, itens, cfg); err == nil || !strings.Contains(err.Error(), "VFIS0670") {
		t.Fatalf("março de 2027 sem alíquota deveria ser recusado: %v", err)
	}
	// 2026: nada muda para o Simples.
	nota.DataEmissao = time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	if rt, err := resolverReformaDaNota(ctx, repo, nota, itens, cfg); err != nil || rt.Aplica {
		t.Fatalf("2026: %+v %v", rt, err)
	}
}
