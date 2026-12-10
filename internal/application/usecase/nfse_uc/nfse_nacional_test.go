package nfse_uc

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	nfseentity "github.com/FelipePn10/panossoerp/internal/domain/nfse/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

type cfgPadrao struct {
	padrao, regime string
}

func (c cfgPadrao) GetFiscalConfig(context.Context) (*fiscalentity.FiscalConfig, error) {
	tok := "tok"
	return &fiscalentity.FiscalConfig{FocusNfeToken: &tok, FocusNfeAmbiente: "homologacao", NFSePadrao: c.padrao,
		RegimeTributario: c.regime, CnpjEmpresa: "12345678000123", CodigoMunicipio: "4106902"}, nil
}

// Padrão nacional: a DPS vai para /v2/nfsen com o grupo IBS/CBS (códigos) e a
// referência guarda o prefixo; padrão municipal continua em /v2/nfse.
func TestNFSeNacionalRotaECampos(t *testing.T) {
	var rota string
	var corpo map[string]any
	uc, repo := novaTransmissao(t, nfseentity.NFSeStatusRascunho, nil, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			rota = r.URL.Path
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &corpo)
		}
		_, _ = w.Write([]byte(`{"status":"autorizado","numero":"9"}`))
	})
	uc.Config = cfgPadrao{padrao: "NACIONAL", regime: "3"}
	doc := "98765432000198"
	repo.created.TomadorCnpjCpf = &doc
	repo.created.Discriminacao = "Usinagem"
	repo.created.CodigoMunicipio = "4106902"
	nbs := "118040000"
	repo.created.CodigoNBS = &nbs
	repo.created.DataEmissao = time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC)
	if _, err := uc.Execute(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(rota, "/nfsen") || !focusnfe.RefNFSeNacional(*repo.created.FocusRef) {
		t.Fatalf("rota %s ref %s", rota, *repo.created.FocusRef)
	}
	for k, v := range map[string]string{"codigo_tributacao_nacional_iss": "140101", "cnpj_tomador": "98765432000198",
		"ibs_cbs_situacao_tributaria": "000", "ibs_cbs_classificacao_tributaria": "000001", "codigo_indicador_operacao": "100301",
		"codigo_opcao_simples_nacional": "1", "valor_servico": "100.00", "data_competencia": "2027-02-03", "numero_dps": "7", "tipo_retencao_iss": "1"} {
		if corpo[k] != v {
			t.Errorf("%s = %v, esperado %s", k, corpo[k], v)
		}
	}

	// Simples: sem grupo IBS/CBS, opção 3.
	d, err := dpsDaNFSe(&nfseentity.NFSe{ID: 1, ItemListaServico: "7.02", ValorServicos: decimal.NewFromInt(10)}, &fiscalentity.FiscalConfig{RegimeTributario: "1"})
	if err != nil || d.IBSCBS != nil || d.OpcaoSimples != 3 || d.CodigoTributacao != "070201" {
		t.Fatalf("Simples: %+v %v", d, err)
	}
	// Regime normal sem NBS: recusa antes da prefeitura.
	if _, err := dpsDaNFSe(&nfseentity.NFSe{ItemListaServico: "14.05"}, &fiscalentity.FiscalConfig{RegimeTributario: "3"}); err == nil || !strings.Contains(err.Error(), "NBS") {
		t.Fatalf("esperava recusa sem NBS: %v", err)
	}
	// Item fora do formato sem código nacional: recusa clara.
	if _, err := dpsDaNFSe(&nfseentity.NFSe{ItemListaServico: "x"}, &fiscalentity.FiscalConfig{}); err == nil {
		t.Fatal("esperava recusa do código de tributação nacional")
	}
}

func TestNFSeMunicipalContinuaNoABRASF(t *testing.T) {
	var rota string
	uc, repo := novaTransmissao(t, nfseentity.NFSeStatusRascunho, nil, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			rota = r.URL.Path
		}
		_, _ = w.Write([]byte(`{"status":"autorizado","numero":"9"}`))
	})
	uc.Config = cfgPadrao{padrao: "MUNICIPAL"}
	if _, err := uc.Execute(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(rota, "/nfse") || focusnfe.RefNFSeNacional(*repo.created.FocusRef) {
		t.Fatalf("rota %s ref %s", rota, *repo.created.FocusRef)
	}
}

// Fora do Simples a alíquota do ISS não vai na DPS (o município parametriza);
// o ME/EPP do Simples informa.
func TestNFSeNacionalAliquotaSoNoSimples(t *testing.T) {
	normal := focusnfe.NFSeNacional{OpcaoSimples: 1, ISSRetido: true, AliquotaISS: 3}.Campos()
	if normal["tipo_retencao_iss"] != "2" {
		t.Fatalf("retenção: %v", normal["tipo_retencao_iss"])
	}
	if _, ok := normal["percentual_aliquota_relativa_municipio"]; ok {
		t.Fatal("não optante não informa alíquota")
	}
	simples := focusnfe.NFSeNacional{OpcaoSimples: 3, AliquotaISS: 2.5}.Campos()
	if simples["percentual_aliquota_relativa_municipio"] != "2.50" {
		t.Fatalf("simples: %v", simples["percentual_aliquota_relativa_municipio"])
	}
}

func TestNFSeNacionalTributosAproximadosForaDoSimples(t *testing.T) {
	m := focusnfe.NFSeNacional{OpcaoSimples: 1, TributosAproximados: &focusnfe.NFSeTributosAproximados{Municipal: 3}}.Campos()
	if m["valor_total_tributos_municipais"] != "3.00" || m["valor_total_tributos_federais"] != "0.00" {
		t.Fatalf("totTrib: %v", m)
	}
	if _, ok := m["indicador_total_tributacao"]; ok {
		t.Fatal("não optante não manda o indicador")
	}
}
