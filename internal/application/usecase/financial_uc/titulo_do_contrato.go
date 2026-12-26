package financial_uc

import (
	"context"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/contrato"
)

// TituloDoContrato lança o título a pagar de uma liberação do contrato de
// serviço (VCON0200), pelo mesmo caminho do título digitado (conferência do
// fornecedor, forma de pagamento padrão, plano de contas da empresa).
type TituloDoContrato struct {
	Criar *CreateContaPagarUseCase
}

func (g *TituloDoContrato) TituloDoContrato(ctx context.Context, l contrato.Liberacao) (int64, error) {
	obs := "Gerado pelo " + l.Rotulo() + "."
	c, err := g.Criar.Execute(ctx, request.CreateContaPagarDTO{
		NumeroDocumento: l.Numero + "-" + l.Competencia.Format("200601"),
		TipoDocumento:   "CONTRATO",
		FornecedorID:    &l.Fornecedor,
		DataEmissao:     l.Data.Format("2006-01-02"),
		DataVencimento:  l.Vencimento.Format("2006-01-02"),
		ValorBruto:      l.Valor(),
		ParcelaNumero:   1,
		ParcelaTotal:    1,
		PlanoContasID:   l.PlanoContas,
		Observacao:      &obs,
	})
	if err != nil {
		return 0, err
	}
	return c.ID, nil
}
