package supplier_uc

import (
	"context"
	"errors"
	"strings"
	"testing"

	cnpjentity "github.com/FelipePn10/panossoerp/internal/domain/cnpj/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/repository"
)

type receitaFalsa struct{ empresa *cnpjentity.Company }

func (r receitaFalsa) Lookup(_ context.Context, _ string) (*cnpjentity.Company, error) {
	if r.empresa == nil {
		return nil, errors.New("indisponível")
	}
	return r.empresa, nil
}

type receitaRepo struct {
	repository.SupplierRepository
	s          *entity.Supplier
	enderecos  []*entity.SupplierAddress
	status     string
	regime     entity.TaxRegime
	consultado bool
}

func (r *receitaRepo) GetSupplierByCode(_ context.Context, code int64) (*entity.Supplier, error) {
	if r.s == nil || r.s.Code != code {
		return nil, errors.New("no rows in result set")
	}
	c := *r.s
	return &c, nil
}
func (r *receitaRepo) GravarConsultaReceita(_ context.Context, _ int64, status string, regime entity.TaxRegime) error {
	r.status, r.regime, r.consultado = status, regime, true
	r.s.RegistrationStatus, r.s.TaxRegime = &status, regime
	return nil
}
func (r *receitaRepo) ListAddresses(_ context.Context, _ int64) ([]*entity.SupplierAddress, error) {
	return r.enderecos, nil
}
func (r *receitaRepo) AddAddress(_ context.Context, a *entity.SupplierAddress) (*entity.SupplierAddress, error) {
	r.enderecos = append(r.enderecos, a)
	return a, nil
}

func fornecedorCNPJ() *entity.Supplier {
	return &entity.Supplier{ID: 1, Code: 10, Name: "Nome que o usuário deu", DocumentType: entity.DocumentCNPJ, DocumentNumber: "52454668000102"}
}

func empresaReceita(status string, simples, mei bool) *cnpjentity.Company {
	return &cnpjentity.Company{CNPJ: "52454668000102", LegalName: "RAZÃO DA RECEITA", RegistrationStatus: status,
		SimplesOptant: simples, SimplesInformado: true, MEI: mei,
		Address: cnpjentity.Address{ZipCode: "95000000", Street: "Rua A", Number: "10", City: "Caxias do Sul", UF: "RS"}}
}

func TestAtualizarDaReceita_SimplesGravaRegimeEEndereco(t *testing.T) {
	repo := &receitaRepo{s: fornecedorCNPJ()}
	uc := NewSupplierUseCase(repo).WithReceita(receitaFalsa{empresaReceita("ATIVA", true, false)})
	res, err := uc.AtualizarDaReceita(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if repo.regime != entity.RegimeSimples || repo.status != "ATIVA" {
		t.Fatalf("gravou regime %q situação %q", repo.regime, repo.status)
	}
	if len(repo.enderecos) != 1 || *repo.enderecos[0].City != "Caxias do Sul" || !repo.enderecos[0].IsDefault {
		t.Fatalf("endereço não criado: %+v", repo.enderecos)
	}
	if res.Name != "Nome que o usuário deu" {
		t.Fatalf("a razão social do cadastro foi sobrescrita: %s", res.Name)
	}
	if len(res.Avisos) != 0 {
		t.Fatalf("ATIVA com avisos: %v", res.Avisos)
	}
}

func TestAtualizarDaReceita_EnderecoExistenteFica(t *testing.T) {
	rua := "Rua do cadastro"
	repo := &receitaRepo{s: fornecedorCNPJ(), enderecos: []*entity.SupplierAddress{{Street: &rua}}}
	uc := NewSupplierUseCase(repo).WithReceita(receitaFalsa{empresaReceita("ATIVA", false, true)})
	if _, err := uc.AtualizarDaReceita(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if len(repo.enderecos) != 1 || *repo.enderecos[0].Street != "Rua do cadastro" {
		t.Fatalf("endereço existente mudou: %+v", repo.enderecos)
	}
	if repo.regime != entity.RegimeMEI {
		t.Fatalf("MEI gravou regime %q", repo.regime)
	}
}

func TestAtualizarDaReceita_SituacaoIrregularAvisa(t *testing.T) {
	for _, st := range []string{"BAIXADA", "INAPTA"} {
		repo := &receitaRepo{s: fornecedorCNPJ()}
		uc := NewSupplierUseCase(repo).WithReceita(receitaFalsa{empresaReceita(st, false, false)})
		res, err := uc.AtualizarDaReceita(context.Background(), 10)
		if err != nil {
			t.Fatal(err)
		}
		if repo.regime != entity.RegimeNormal {
			t.Errorf("%s: regime %q, quer NORMAL", st, repo.regime)
		}
		if len(res.Avisos) == 0 || !strings.Contains(res.Avisos[0], st) || !strings.Contains(res.Avisos[0], "inidônea") {
			t.Errorf("%s: avisos %v", st, res.Avisos)
		}
	}
}

func TestAtualizarDaReceita_CPFRecusado(t *testing.T) {
	s := fornecedorCNPJ()
	s.DocumentType, s.DocumentNumber = entity.DocumentCPF, "12345678909"
	repo := &receitaRepo{s: s}
	uc := NewSupplierUseCase(repo).WithReceita(receitaFalsa{empresaReceita("ATIVA", false, false)})
	if _, err := uc.AtualizarDaReceita(context.Background(), 10); err == nil || !strings.Contains(err.Error(), "só para CNPJ") {
		t.Fatalf("CPF: %v", err)
	}
	if repo.consultado {
		t.Fatal("gravou consulta para CPF")
	}
}

// Provedor que não informa o Simples não troca o regime digitado à mão.
func TestAtualizarDaReceita_SemInformacaoDoSimplesMantemRegime(t *testing.T) {
	s := fornecedorCNPJ()
	s.TaxRegime = entity.RegimeSimples
	repo := &receitaRepo{s: s}
	c := empresaReceita("ATIVA", false, false)
	c.SimplesInformado = false
	uc := NewSupplierUseCase(repo).WithReceita(receitaFalsa{empresa: c})
	if _, err := uc.AtualizarDaReceita(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if repo.regime != "" {
		t.Fatalf("regime gravado %q, quer vazio (manter o SIMPLES do cadastro)", repo.regime)
	}
}
