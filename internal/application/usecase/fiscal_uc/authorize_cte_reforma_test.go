package fiscal_uc

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

func cteDeTeste(emissao time.Time) *entity.FiscalCTe {
	cst := "00"
	return &entity.FiscalCTe{ID: 7, DataEmissao: emissao, Cfop: "6353", ValorTotal: decimal.RequireFromString("1000"),
		BaseICMS: decimal.RequireFromString("1000"), AliqICMS: decimal.RequireFromString("0.12"), ValorICMS: decimal.RequireFromString("120"), CstICMS: &cst}
}

func detalheCTe() focusnfe.CTePayload {
	tomador := 3
	return focusnfe.CTePayload{
		MunicipioInicio: "Curitiba", MunicipioInicioUF: "PR", CodigoMunicipioInicio: "4106902",
		MunicipioFim: "Sorocaba", MunicipioFimUF: "SP", CodigoMunicipioFim: "3552205", TomadorServico: &tomador,
		Remetente:    focusnfe.CTeParte{CNPJ: "11.222.333/0001-81", Nome: "REMETENTE", UF: "PR", Municipio: "Curitiba"},
		Destinatario: focusnfe.CTeParte{CNPJ: "98765432000198", IE: "112223330001", Nome: "DESTINO", UF: "SP", Municipio: "Sorocaba"},
		ChavesNFe:    []string{"41261211222333000181550010000000011000000010"},
		Quantidades:  []focusnfe.CTeQuantidade{{CodigoUnidade: "01", TipoMedida: "peso bruto", Quantidade: 300}},
		RNTRC:        "12345678",
	}
}

// O CT-e vai à Focus no formato plano; em 2026 o IBS/CBS é informativo e o
// valor a receber é a prestação; em 2027 vTotDFe e o valor a receber somam
// o IBS/CBS.
func TestCTeFormatoFocusEIBSCBS(t *testing.T) {
	cfg := &entity.FiscalConfig{CnpjEmpresa: "12345678000123", RazaoSocial: "EMPRESA", Municipio: "Curitiba", CodigoMunicipio: "4106902", UFEmpresa: "PR", RegimeTributario: "3"}
	uc := &AuthorizeCTeUseCase{Reforma: &reformaFake{tabela: tabelaTeste(), linhas: []reforma.Candidatos{{}}}}

	p := detalheCTe()
	if err := uc.montarPayload(context.Background(), cteDeTeste(time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)), cfg, &p); err != nil {
		t.Fatal(err)
	}
	m := p.CamposFocus()
	for k, v := range map[string]string{"cfop": "6353", "cnpj_emitente": "12345678000123", "codigo_municipio_envio": "4106902",
		"cnpj_remetente": "11222333000181", "tomador": "3", "indicador_inscricao_estadual_tomador": "1", "tipo_documento": "0",
		"valor_total": "1000.00", "valor_receber": "1000.00", "icms_situacao_tributaria": "00", "icms_aliquota": "12.00",
		"ibs_cbs_situacao_tributaria": "000", "ibs_cbs_classificacao_tributaria": "000001", "ibs_cbs_base_calculo": "880.00",
		"cbs_aliquota": "0.9000", "cbs_valor": "7.92", "codigo_pais_destinatario": "1058"} {
		if m[k] != v {
			t.Errorf("2026 %s = %v, esperado %s", k, m[k], v)
		}
	}
	if _, ok := m["valor_total_dfe"]; ok {
		t.Error("2026 não leva vTotDFe")
	}
	if _, ok := m["emitente"]; ok {
		t.Error("o emitente não pode ir aninhado")
	}
	js, _ := json.Marshal(m)
	if !strings.Contains(string(js), `"modal_rodoviario":{"rntrc":"12345678"}`) || !strings.Contains(string(js), `"chave_nfe":"41261211222333000181550010000000011000000010"`) {
		t.Fatalf("modal/nfes: %s", js)
	}

	p = detalheCTe()
	cte27 := cteDeTeste(time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC))
	if err := uc.montarPayload(context.Background(), cte27, cfg, &p); err != nil {
		t.Fatal(err)
	}
	// O IBS/CBS vai para o CT-e (gravado antes da transmissão, base da apuração).
	if cte27.ValorCBS.String() != "91.52" || cte27.ValorIBS.String() != "0.88" {
		t.Errorf("IBS/CBS do CT-e: %s / %s", cte27.ValorIBS, cte27.ValorCBS)
	}
	m = p.CamposFocus()
	// 880 × 10,4% = 91,52; IBS 0,1% = 0,88 → vTotDFe 1.092,40. O vRec fica no
	// vTPrest: maior que ele é a rejeição 531 da SEFAZ (QA-070).
	for k, v := range map[string]string{"cbs_aliquota": "10.4000", "cbs_valor": "91.52", "ibs_valor_total": "0.88",
		"valor_total_dfe": "1092.40", "valor_receber": "1000.00", "valor_total": "1000.00"} {
		if m[k] != v {
			t.Errorf("2027 %s = %v, esperado %s", k, m[k], v)
		}
	}

	// Valor a receber digitado acima da prestação: recusa antes da Focus.
	p = detalheCTe()
	p.ValorReceber = 1092.40
	if err := uc.montarPayload(context.Background(), cteDeTeste(time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)), cfg, &p); err == nil {
		t.Error("vRec > vTPrest aceito")
	}

	// Simples Nacional: sem grupo.
	cfg.RegimeTributario = "1"
	p = detalheCTe()
	_ = uc.montarPayload(context.Background(), cteDeTeste(time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)), cfg, &p)
	if _, ok := p.CamposFocus()["ibs_cbs_situacao_tributaria"]; ok {
		t.Error("Simples não leva IBS/CBS do regime normal")
	}

	// Sem os dados mínimos, recusa antes da Focus.
	vazio := focusnfe.CTePayload{}
	if err := uc.montarPayload(context.Background(), cteDeTeste(time.Now()), cfg, &vazio); err == nil || !strings.Contains(err.Error(), "remetente") {
		t.Fatalf("esperava recusa: %v", err)
	}
}
