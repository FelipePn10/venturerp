package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
)

// NotaAjusteRepository: nota de crédito (finNFe 5) e de débito (finNFe 6) da
// reforma tributária sobre uma NF-e de venda autorizada. Tudo da empresa do
// contexto.
type NotaAjusteRepository interface {
	// AjustadoPorLinha soma, por linha da venda, o valor já ajustado por notas
	// da finalidade dada que não foram canceladas (rascunhos inclusive).
	AjustadoPorLinha(ctx context.Context, vendaID int64, finalidade int) (map[int64]decimal.Decimal, error)
	// DevolvidoPorLinha: valor já devolvido de cada linha da venda (devoluções
	// não canceladas, proporcional à quantidade) — sai do saldo creditável.
	DevolvidoPorLinha(ctx context.Context, vendaID int64) (map[int64]decimal.Decimal, error)
	// GravarNotaDeAjuste numera e grava capa, linhas e o cClassTrib de cada
	// linha numa transação só.
	GravarNotaDeAjuste(ctx context.Context, nota *entity.FiscalExit, itens []*entity.FiscalExitItem) (*entity.FiscalExit, error)
	// AbaterNotaDeCredito abate o valor da nota de crédito autorizada nos
	// títulos em aberto da venda; o que sobrar vira crédito do cliente. Repetir
	// não abate de novo.
	AbaterNotaDeCredito(ctx context.Context, notaID int64, data time.Time, por uuid.UUID) (entity.AbatimentoDaNota, error)
	// TemAbatimento: a nota de crédito já mexeu no financeiro.
	TemAbatimento(ctx context.Context, notaID int64) (bool, error)
}
