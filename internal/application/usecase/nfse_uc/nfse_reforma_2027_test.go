package nfse_uc

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	ibptentity "github.com/FelipePn10/panossoerp/internal/domain/ibpt/entity"
	nfseentity "github.com/FelipePn10/panossoerp/internal/domain/nfse/entity"
)

// repoComIBSCBS guarda o IBS/CBS gravado antes da transmissão.
type repoComIBSCBS struct {
	*repoTransmissao
	gravou bool
}

func (r *repoComIBSCBS) GravarIBSCBS(_ context.Context, _ int64, ibs, cbs decimal.Decimal) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.created.ValorIBS, r.created.ValorCBS, r.gravou = ibs, cbs, true
	return nil
}

// Serviço de 100 com ISS de 3: base do IBS/CBS 97 (art. 12). Em 2027 o
// tomador paga 100 + IBS + CBS; em 2026 o IBS/CBS é só informativo.
func TestNFSeGravaIBSCBSECobraPorForaSoEm2027(t *testing.T) {
	d := decimal.RequireFromString
	casos := []struct {
		nome            string
		emissao         time.Time
		ibs, cbs, conta string
	}{
		{"2026", time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), "0.1", "0.87", "100"},
		{"2027", time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC), "0.1", "10.09", "110.19"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			uc, base := novaTransmissao(t, nfseentity.NFSeStatusRascunho, nil, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"status":"autorizado","numero":"9"}`))
			})
			repo := &repoComIBSCBS{repoTransmissao: base}
			base.created.DataEmissao = c.emissao
			base.created.ValorISS, base.created.ValorLiquido = d("3"), d("100")
			base.created.CustomerCode = codigo(1)
			tit := &titulosFake{}
			uc.Repo, uc.Titulos = repo, tit

			if _, err := uc.Execute(context.Background(), 7); err != nil {
				t.Fatal(err)
			}
			if !repo.gravou || !base.created.ValorIBS.Equal(d(c.ibs)) || !base.created.ValorCBS.Equal(d(c.cbs)) {
				t.Fatalf("IBS %s CBS %s gravou=%v", base.created.ValorIBS, base.created.ValorCBS, repo.gravou)
			}
			if tit.gerado == nil || !tit.gerado.ValorBruto.Equal(d(c.conta)) {
				t.Fatalf("título: %+v", tit.gerado)
			}
		})
	}
}

// Simples Nacional: sem IBS/CBS do regime regular, título pelo líquido.
func TestNFSeDoSimplesNaoCalculaIBSCBS(t *testing.T) {
	uc, base := novaTransmissao(t, nfseentity.NFSeStatusRascunho, nil, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"autorizado","numero":"9"}`))
	})
	repo := &repoComIBSCBS{repoTransmissao: base}
	base.created.DataEmissao = time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC)
	base.created.OptanteSimples = true
	base.created.ValorLiquido, base.created.CustomerCode = decimal.NewFromInt(100), codigo(1)
	tit := &titulosFake{}
	uc.Repo, uc.Titulos = repo, tit
	if _, err := uc.Execute(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if !base.created.ValorIBS.IsZero() || !base.created.ValorCBS.IsZero() || !tit.gerado.ValorBruto.Equal(decimal.NewFromInt(100)) {
		t.Fatalf("simples: IBS %s CBS %s título %s", base.created.ValorIBS, base.created.ValorCBS, tit.gerado.ValorBruto)
	}
}

type ibptServicoFake map[string]*ibptentity.IBPTRate

func (f ibptServicoFake) GetByNCM(_ context.Context, codigo, _ string) (*ibptentity.IBPTRate, error) {
	if r, ok := f[codigo]; ok {
		return r, nil
	}
	return nil, errorsuc.NewNotFoundError("sem IBPT")
}

// Tributos aproximados: IBPT da NBS, senão do item da lista; sem a tabela, o ISS.
func TestNFSeTributosAproximadosPelaIBPTDoServico(t *testing.T) {
	cfg := &fiscalentity.FiscalConfig{UFEmpresa: "PR"}
	nbs := "118040000"
	n := &nfseentity.NFSe{ItemListaServico: "14.05", CodigoNBS: &nbs, ValorServicos: decimal.NewFromInt(1000), ValorISS: decimal.NewFromInt(30)}
	uc := &AuthorizeNFSeUseCase{}
	if got, _ := uc.tributosAproximados(context.Background(), n, cfg); got.Municipal != 30 || got.Federal != 0 {
		t.Fatalf("sem IBPT: %+v", got)
	}
	uc.IBPT = ibptServicoFake{"1405": {NacionalFederal: 13.45, Municipal: 2}}
	if got, _ := uc.tributosAproximados(context.Background(), n, cfg); got.Federal != 134.5 || got.Municipal != 20 {
		t.Fatalf("pelo item: %+v", got)
	}
	uc.IBPT = ibptServicoFake{"1405": {NacionalFederal: 13.45}, nbs: {NacionalFederal: 15, Estadual: 0, Municipal: 3}}
	if got, _ := uc.tributosAproximados(context.Background(), n, cfg); got.Federal != 150 || got.Municipal != 30 {
		t.Fatalf("pela NBS: %+v", got)
	}
}

type cfgMunicipal struct{}

func (cfgMunicipal) GetFiscalConfig(context.Context) (*fiscalentity.FiscalConfig, error) {
	tok := "tok"
	return &fiscalentity.FiscalConfig{FocusNfeToken: &tok, FocusNfeAmbiente: "homologacao", NFSePadrao: "MUNICIPAL"}, nil
}

// Padrão MUNICIPAL (ABRASF): o RPS não leva o grupo IBS/CBS, então o título
// de 2027 não cobra o tributo do tomador — mas ele fica gravado para a apuração.
func TestNFSeMunicipalNaoCobraIBSCBSNoTitulo(t *testing.T) {
	uc, base := novaTransmissao(t, nfseentity.NFSeStatusRascunho, nil, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"autorizado","numero":"9"}`))
	})
	repo := &repoComIBSCBS{repoTransmissao: base}
	base.created.DataEmissao = time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC)
	base.created.ValorISS, base.created.ValorLiquido = decimal.NewFromInt(3), decimal.NewFromInt(100)
	base.created.CustomerCode = codigo(1)
	tit := &titulosFake{}
	uc.Repo, uc.Titulos, uc.Config = repo, tit, cfgMunicipal{}
	if _, err := uc.Execute(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if !base.created.ValorCBS.Equal(decimal.RequireFromString("10.09")) {
		t.Fatalf("CBS gravada: %s", base.created.ValorCBS)
	}
	if !tit.gerado.ValorBruto.Equal(decimal.NewFromInt(100)) {
		t.Fatalf("título municipal: %s", tit.gerado.ValorBruto)
	}
}
