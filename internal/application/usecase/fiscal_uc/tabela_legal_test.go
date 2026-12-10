package fiscal_uc

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
)

type authTabela struct {
	ports.AuthService
	escreve, admin bool
}

func (a authTabela) CanManageFiscalConfig(context.Context) bool { return a.escreve }
func (a authTabela) IsAdmin(context.Context) bool               { return a.admin }

// As tabelas legais da VFIS0110 valem para todas as empresas: só o
// administrador as altera; o usuário fiscal comum apenas consulta.
func TestTabelaLegalSoAdministradorEdita(t *testing.T) {
	ctx := context.Background()
	if podeEditarTabelaLegal(ctx, authTabela{escreve: true}) {
		t.Fatal("usuário comum não pode alterar a tabela legal de todas as empresas")
	}
	if !podeEditarTabelaLegal(ctx, authTabela{escreve: true, admin: true}) {
		t.Fatal("administrador deveria editar")
	}
	if err := (&UpsertICMSInternalUseCase{Auth: authTabela{escreve: true}}).Execute(ctx, request.UpsertICMSInternalDTO{UF: "SP", AliqICMS: decimal.NewFromFloat(18)}); err == nil {
		t.Fatal("o use case deveria recusar o usuário comum")
	}
}

type ncmRepoFake struct {
	repository.FiscalRepository
	gravado *entity.NcmTaxTable
}

func (r *ncmRepoFake) GetNcmTax(context.Context, string) (*entity.NcmTaxTable, error) {
	if r.gravado == nil {
		return nil, errorsuc.NewNotFoundError("sem NCM")
	}
	return r.gravado, nil
}

func (r *ncmRepoFake) UpsertNcmTax(_ context.Context, n *entity.NcmTaxTable) (*entity.NcmTaxTable, error) {
	r.gravado = n
	return n, nil
}

// O desktop anterior não manda ipi_mantido_zfm: salvar o NCM por ele não pode
// desmarcar a Zona Franca (o IPI voltaria a zero em 2027).
func TestNCMSemCampoZFMMantemOGravado(t *testing.T) {
	ctx := context.Background()
	repo := &ncmRepoFake{}
	uc := &UpsertNcmTaxUseCase{Repo: repo, Auth: authTabela{escreve: true, admin: true}}
	sim := true
	if _, err := uc.Execute(ctx, request.UpsertNcmTaxDTO{Ncm: "85176259", IPIMantidoZFM: &sim}); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Execute(ctx, request.UpsertNcmTaxDTO{Ncm: "85176259"}); err != nil {
		t.Fatal(err)
	}
	if !repo.gravado.IPIMantidoZFM {
		t.Fatal("salvar sem o campo desmarcou a Zona Franca")
	}
	nao := false
	if _, err := uc.Execute(ctx, request.UpsertNcmTaxDTO{Ncm: "85176259", IPIMantidoZFM: &nao}); err != nil || repo.gravado.IPIMantidoZFM {
		t.Fatalf("desmarcar explicitamente não funcionou (%v)", err)
	}
}
