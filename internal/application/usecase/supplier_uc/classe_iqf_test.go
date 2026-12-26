package supplier_uc

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
)

type authEmpresa struct{ ports.AuthService }

func (authEmpresa) EnterpriseCode(context.Context) (int64, error) { return 0, nil }

type repoDefaults struct{ blockRepo }

func (repoDefaults) ListDueDates(context.Context, int64) ([]*entity.SupplierDueDate, error) {
	return nil, nil
}

type classeFixa struct {
	e   ports.EfeitoIQF
	err error
}

func (c classeFixa) EfeitoIQF(context.Context, int64) (ports.EfeitoIQF, error) { return c.e, c.err }

// Os padrões de compra do fornecedor trazem a classe do IQF e o efeito dela:
// a classe D com o bloqueio ligado vira impedimento de compra.
func TestPadroesDeCompraTrazemAClasseDoIQF(t *testing.T) {
	repo := &repoDefaults{blockRepo{suppliers: map[int64]*entity.Supplier{10: {Code: 10, Name: "MetalFix", IsActive: true}}}}
	uc := NewSupplierUseCase(repo, authEmpresa{})
	iqf := 42.5
	uc.ClasseIQF = classeFixa{e: ports.EfeitoIQF{Classe: "D", IQF: &iqf, BloqueiaPedido: true}}

	d, err := uc.GetPurchasingDefaults(context.Background(), 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.ClasseIQF != "D" || d.IQF == nil || *d.IQF != 42.5 || !d.BloqueadoPeloIQF || !strings.Contains(d.ImpedimentoParaCompra(), "classe D") {
		t.Fatalf("padrões: %+v", d)
	}

	uc.ClasseIQF = classeFixa{err: errors.New("banco fora")}
	if _, err := uc.GetPurchasingDefaults(context.Background(), 10, 0); err == nil {
		t.Fatal("falha no IQF engolida: a compra seguiria sem conferir a classe")
	}
}

type authEmpresa7 struct{ ports.AuthService }

func (authEmpresa7) EnterpriseCode(context.Context) (int64, error) { return 7, nil }

type repoConta struct {
	repoDefaults
	vinculo *string
	padrao  *string
}

func (r *repoConta) ListEnterprises(context.Context, int64) ([]*entity.SupplierEnterprise, error) {
	return []*entity.SupplierEnterprise{{EnterpriseCode: 7, IsActive: true, FinancialAccount: r.vinculo}}, nil
}

func (r *repoConta) GetParameters(_ context.Context, empresa int64) (*entity.SupplierParameters, error) {
	return &entity.SupplierParameters{EnterpriseCode: empresa, DefaultFinancialAccount: r.padrao}, nil
}

// A conta financeira do vínculo do fornecedor com a empresa vale para o pedido;
// sem ela, vale a conta financeira padrão dos parâmetros de fornecedor.
func TestPadroesDeCompraUsamAContaFinanceiraPadrao(t *testing.T) {
	s := func(v string) *string { return &v }
	base := repoDefaults{blockRepo{suppliers: map[int64]*entity.Supplier{10: {Code: 10, Name: "MetalFix", IsActive: true}}}}
	for _, c := range []struct {
		nome            string
		vinculo, padrao *string
		quer            string
	}{
		{"sem conta no vínculo vale a padrão", nil, s("2.1.01"), "2.1.01"},
		{"conta em branco no vínculo vale a padrão", s(" "), s("2.1.01"), "2.1.01"},
		{"conta do vínculo prevalece", s("3.1.05"), s("2.1.01"), "3.1.05"},
		{"sem nenhuma, fica vazia", nil, nil, ""},
	} {
		uc := NewSupplierUseCase(&repoConta{base, c.vinculo, c.padrao}, authEmpresa7{})
		d, err := uc.GetPurchasingDefaults(context.Background(), 10, 7)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if d.FinancialAccount != nil {
			got = *d.FinancialAccount
		}
		if got != c.quer {
			t.Errorf("%s: conta %q, quer %q", c.nome, got, c.quer)
		}
	}
}
