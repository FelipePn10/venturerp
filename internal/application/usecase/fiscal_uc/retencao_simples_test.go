package fiscal_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
)

type docsDoFornecedor struct {
	repository.FiscalEntryDocumentRepository
	ref *repository.SupplierRef
}

func (d docsDoFornecedor) SupplierByCode(context.Context, int64) (*repository.SupplierRef, error) {
	return d.ref, nil
}

// A conferência da nota (tela e aprovação) avisa retenção de PIS/COFINS/CSLL/IR
// de fornecedor optante do Simples, sem impedir a aprovação.
func TestConferenciaAvisaRetencaoDeOptanteDoSimples(t *testing.T) {
	code := int64(9)
	e := &entity.FiscalEntry{Status: entity.EntryStatusPending, SupplierCode: &code, ValorRetCSLL: decimal.NewFromInt(10)}
	s := &EntradaServico{Docs: docsDoFornecedor{ref: &repository.SupplierRef{Code: 9, Name: "MEI", IsActive: true, TaxRegime: "MEI"}}}
	pend, err := s.Fornecedor(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	if len(pend) != 1 || pend[0].Nivel != "ATENCAO" || !strings.Contains(pend[0].Mensagem, "Simples Nacional") {
		t.Fatalf("pendências: %+v", pend)
	}
	s.Docs = docsDoFornecedor{ref: &repository.SupplierRef{Code: 9, Name: "LTDA", IsActive: true, TaxRegime: "NORMAL"}}
	if pend, _ := s.Fornecedor(context.Background(), e); len(pend) != 0 {
		t.Fatalf("regime normal: %+v", pend)
	}
}
