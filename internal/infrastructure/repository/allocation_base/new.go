package allocation_base

import (
	"context"
	"fmt"

	"github.com/FelipePn10/panossoerp/internal/domain/allocation_base/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AllocationBaseRepositorySQLC struct {
	q    *sqlc.Queries
	pool *pgxpool.Pool
}

func NewAllocationBaseRepositorySQLC(q *sqlc.Queries) *AllocationBaseRepositorySQLC {
	return &AllocationBaseRepositorySQLC{q: q}
}

// ComPool liga a transação usada por CriarComItens.
func (r *AllocationBaseRepositorySQLC) ComPool(p *pgxpool.Pool) *AllocationBaseRepositorySQLC {
	r.pool = p
	return r
}

// CriarComItens grava a base e as linhas juntas: uma linha recusada (centro de
// custo de outra empresa, por exemplo) deixava a base gravada pela metade (QA-037).
func (r *AllocationBaseRepositorySQLC) CriarComItens(ctx context.Context, ab *entity.AllocationBase, itens []*entity.AllocationBaseItem) (*entity.AllocationBase, error) {
	if r.pool == nil {
		return nil, fmt.Errorf("transação da base de rateio não configurada")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rt := &AllocationBaseRepositorySQLC{q: r.q.WithTx(tx)}
	criada, err := rt.Create(ctx, ab)
	if err != nil {
		return nil, err
	}
	for _, it := range itens {
		it.AllocationBaseCode = criada.Code
		if _, err := rt.AddItem(ctx, it); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return criada, nil
}
