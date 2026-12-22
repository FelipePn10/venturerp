package fiscal_uc

import (
	"context"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
)

type prontidaoFake struct {
	reformaFake
	fatos reforma.FatosDaEmpresa
	desde time.Time
}

func (f *prontidaoFake) FatosDaProntidao(_ context.Context, desde time.Time) (reforma.FatosDaEmpresa, error) {
	f.desde = desde
	return f.fatos, nil
}

type authSemLeitura struct{ ports.AuthService }

func (authSemLeitura) CanListFiscalExits(context.Context) bool { return false }

func TestProntidaoListaAsPendenciasDosUltimos12Meses(t *testing.T) {
	repo := &prontidaoFake{fatos: reforma.FatosDaEmpresa{ParametrosGravados: true, Modo: reforma.ModoAutomatico, CFOPsSemClassTrib: []string{"5910"}}}
	uc := &ReformaTributariaUseCase{Repo: repo, Auth: authReforma{}}
	ps, err := uc.Prontidao(context.Background())
	if err != nil || len(ps) != 1 || ps[0].Assunto != reforma.AssuntoCFOP {
		t.Fatalf("pendências: %+v %v", ps, err)
	}
	if d := time.Since(repo.desde); d < 364*24*time.Hour || d > 367*24*time.Hour {
		t.Fatalf("janela dos CFOPs deveria ser de 12 meses: desde %s", repo.desde)
	}
}

func TestProntidaoExigeLeituraFiscal(t *testing.T) {
	uc := &ReformaTributariaUseCase{Repo: &prontidaoFake{}, Auth: authSemLeitura{}}
	if _, err := uc.Prontidao(context.Background()); err == nil {
		t.Fatal("sem permissão de leitura fiscal a prontidão é recusada")
	}
}
