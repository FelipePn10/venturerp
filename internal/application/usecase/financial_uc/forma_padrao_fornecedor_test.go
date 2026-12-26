package financial_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/entity"
)

// fornecedorRepo conhece o fornecedor 34 (ativo, recebe por PIX) e o 35 (ativo,
// sem forma padrão); qualquer outro não é da empresa ou está inativo.
type fornecedorRepo struct {
	parceladaRepo
	unico *entity.ContaPagar
}

func (r *fornecedorRepo) FornecedorExiste(_ context.Context, codigo int64) (bool, error) {
	return codigo == 34 || codigo == 35, nil
}

func (r *fornecedorRepo) FormaPadraoDoFornecedor(_ context.Context, codigo int64) (string, error) {
	if codigo == 34 {
		return "PIX", nil
	}
	return "", nil
}

func (r *fornecedorRepo) CreateContaPagar(_ context.Context, c *entity.ContaPagar) (*entity.ContaPagar, error) {
	r.unico = c
	return c, nil
}

func forma(c *entity.ContaPagar) string {
	if c.FormaPagamento == nil {
		return ""
	}
	return *c.FormaPagamento
}

// Título lançado à mão sem forma de pagamento leva a forma padrão do
// fornecedor (VSUP0500 › Financeiro); a forma informada prevalece.
func TestTituloManualHerdaAFormaPadraoDoFornecedor(t *testing.T) {
	cod := func(c int64) *int64 { return &c }
	boleto := "BOLETO"
	base := request.CreateContaPagarDTO{NumeroDocumento: "NF-1", TipoDocumento: "OUTROS", DataEmissao: "2026-11-01",
		DataVencimento: "2026-12-01", ValorBruto: decimal.NewFromInt(100)}
	for _, c := range []struct {
		nome       string
		fornecedor *int64
		forma      *string
		quer       string
	}{
		{"sem forma, herda a do fornecedor", cod(34), nil, "PIX"},
		{"forma informada prevalece", cod(34), &boleto, "BOLETO"},
		{"fornecedor sem forma padrão", cod(35), nil, ""},
		{"sem fornecedor", nil, nil, ""},
	} {
		repo := &fornecedorRepo{}
		dto := base
		dto.FornecedorID, dto.FormaPagamento = c.fornecedor, c.forma
		if _, err := (&CreateContaPagarUseCase{Repo: repo, Auth: crudAuth{ok: true}}).Execute(context.Background(), dto); err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		if got := forma(repo.unico); got != c.quer {
			t.Errorf("%s (simples): forma %q, quer %q", c.nome, got, c.quer)
		}
		p := dtoParcelado("500", "500")
		p.FornecedorID, p.FormaPagamento = c.fornecedor, c.forma
		out, err := (&CreateContaPagarParceladaUseCase{Repo: repo, Auth: crudAuth{ok: true}}).Execute(context.Background(), p)
		if err != nil {
			t.Fatalf("%s (parcelado): %v", c.nome, err)
		}
		for _, o := range out {
			if got := forma(o); got != c.quer {
				t.Errorf("%s (parcela %d): forma %q, quer %q", c.nome, o.ParcelaNumero, got, c.quer)
			}
		}
	}
}

// O parcelado confere o fornecedor como o título simples: de outra empresa ou
// inativo não lança.
func TestTituloParceladoConfereOFornecedor(t *testing.T) {
	p := dtoParcelado("500", "500")
	outro := int64(99)
	p.FornecedorID = &outro
	_, err := (&CreateContaPagarParceladaUseCase{Repo: &fornecedorRepo{}, Auth: crudAuth{ok: true}}).Execute(context.Background(), p)
	if err == nil || !strings.Contains(err.Error(), "não existe nesta empresa") {
		t.Fatalf("parcelado aceitou fornecedor de outra empresa: %v", err)
	}
}
