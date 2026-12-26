package fiscal_uc

import (
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/shopspring/decimal"
)

// A parcela da nota sem forma de pagamento herda a forma padrão do fornecedor;
// a que veio com forma (do XML ou digitada) fica com a dela.
func TestMontarTitulosHerdaFormaPadraoDoFornecedor(t *testing.T) {
	boleto := "BOLETO"
	fornecedor := int64(7)
	doc := &entity.FiscalEntry{NumeroNF: 10, Serie: "1", SupplierCode: &fornecedor, DataEmissao: time.Now(),
		Parcelas: []*entity.FiscalEntryInstallment{
			{Numero: 1, Valor: decimal.NewFromInt(100), DataVencimento: time.Now()},
			{Numero: 2, Valor: decimal.NewFromInt(100), DataVencimento: time.Now(), FormaPagamento: &boleto},
		}}
	titulos := montarTitulos(doc, "PIX")
	if titulos[0].FormaPagamento == nil || *titulos[0].FormaPagamento != "PIX" {
		t.Fatalf("parcela sem forma: %v, quer PIX do fornecedor", titulos[0].FormaPagamento)
	}
	if *titulos[1].FormaPagamento != "BOLETO" {
		t.Fatalf("parcela com forma própria virou %s", *titulos[1].FormaPagamento)
	}
	if semPadrao := montarTitulos(doc, ""); semPadrao[0].FormaPagamento != nil {
		t.Fatalf("sem forma padrão o título ficou com %q", *semPadrao[0].FormaPagamento)
	}
}
