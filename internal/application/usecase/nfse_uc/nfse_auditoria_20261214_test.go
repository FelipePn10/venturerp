package nfse_uc

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	nfseentity "github.com/FelipePn10/panossoerp/internal/domain/nfse/entity"
)

func ptr(s string) *string { return &s }

// QA-072: CPF com máscara vai no campo do CPF, na DPS e no payload municipal.
func TestCPFComMascaraVaiComoCPF(t *testing.T) {
	n := &nfseentity.NFSe{ID: 1, ItemListaServico: "7.02", ValorServicos: decimal.NewFromInt(10), TomadorCnpjCpf: ptr("123.456.789-01")}
	d, err := dpsDaNFSe(n, &fiscalentity.FiscalConfig{RegimeTributario: "1"})
	if err != nil || d.TomadorCPF != "12345678901" || d.TomadorCNPJ != "" {
		t.Fatalf("DPS: CPF %q CNPJ %q %v", d.TomadorCPF, d.TomadorCNPJ, err)
	}
	p := payloadDaNFSe(n, &fiscalentity.FiscalConfig{})
	if p.Tomador.CPF != "12345678901" || p.Tomador.CNPJ != "" {
		t.Fatalf("municipal: CPF %q CNPJ %q", p.Tomador.CPF, p.Tomador.CNPJ)
	}
}

// QA-071: CST e cClassTrib coerentes.
func TestCSTECClassTribCoerentes(t *testing.T) {
	casos := []struct {
		cst, class *string
		quer       string // CST resultante, ou "erro"
	}{
		{nil, ptr("200001"), "200"},
		{ptr("200"), ptr("200001"), "200"},
		{ptr("000"), ptr("200001"), "erro"},
		{ptr("400"), nil, "erro"},
		{ptr("000"), nil, "000"},
		{nil, nil, ""},
	}
	for _, c := range casos {
		cst := c.cst
		err := cstECClassTribCoerentes(&cst, c.class)
		got := ""
		if err != nil {
			got = "erro"
		} else if cst != nil {
			got = *cst
		}
		if got != c.quer {
			t.Errorf("CST %v cClassTrib %v: %q, quer %q", c.cst, c.class, got, c.quer)
		}
	}
}

type reformaSomenteAtual struct {
	repository.ReformaTributariaRepository
}

func (reformaSomenteAtual) Parametros(context.Context) (reforma.Parametros, error) {
	return reforma.Parametros{Modo: reforma.ModoSomenteAtual}, nil
}

// QA-071: com a reforma desligada a DPS não leva o grupo IBS/CBS — só até 2026:
// em 2027 a válvula não vale mais (reforma.Modo.DesligaGrupoEm).
func TestSomenteAtualTiraOGrupoIBSCBSDaDPS(t *testing.T) {
	var corpo map[string]any
	uc, repo := novaTransmissao(t, nfseentity.NFSeStatusRascunho, nil, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &corpo)
		}
		_, _ = w.Write([]byte(`{"status":"autorizado","numero":"9"}`))
	})
	uc.Config = cfgPadrao{padrao: "NACIONAL", regime: "3"}
	uc.Reforma = reformaSomenteAtual{}
	repo.created.DataEmissao = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	repo.created.CodigoMunicipio = "4106902"
	if _, err := uc.Execute(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if _, ok := corpo["ibs_cbs_situacao_tributaria"]; ok || corpo == nil {
		t.Fatalf("DPS com IBS/CBS no modo somente atual: %v", corpo)
	}
}
