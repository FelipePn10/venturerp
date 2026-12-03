package repository

import (
	"context"

	"github.com/FelipePn10/panossoerp/internal/domain/financial/entity"
)

// FinanciamentoFilter é a consulta da carteira de contratos.
type FinanciamentoFilter struct {
	Status *string
	Busca  *string
}

// FinanciamentoRepository guarda o contrato com as parcelas e os títulos a
// pagar que ele gera — tudo numa transação: contrato com metade dos títulos
// faria a dívida sumir do contas a pagar sem ninguém ver.
type FinanciamentoRepository interface {
	// CriarFinanciamento grava o contrato, as parcelas e um título por parcela
	// (titulos[i] é o da parcela i). Devolve o contrato com os ids.
	CriarFinanciamento(ctx context.Context, f *entity.Financiamento, titulos []*entity.ContaPagar) (*entity.Financiamento, error)
	ListFinanciamentos(ctx context.Context, f FinanciamentoFilter) ([]*entity.Financiamento, error)
	// GetFinanciamento traz o contrato com as parcelas e a situação de cada título.
	GetFinanciamento(ctx context.Context, id int64) (*entity.Financiamento, error)
	// CancelarFinanciamento cancela os títulos ainda em aberto e sem baixa e
	// marca o contrato como cancelado (sem parcela paga) ou quitado (com
	// alguma paga: a dívida restante foi renegociada ou liquidada por fora).
	// Devolve quantos títulos foram cancelados.
	CancelarFinanciamento(ctx context.Context, id int64) (int, error)
	// FornecedorExiste confere o código do fornecedor na empresa.
	FornecedorExiste(ctx context.Context, codigo int64) (bool, error)
	// ContaBancariaExiste confere a conta bancária ativa na empresa.
	ContaBancariaExiste(ctx context.Context, id int64) (bool, error)
}
