package procurement

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// IndicesRepository: catálogo público dos índices, valores oficiais (sem
// empresa) e os lançados à mão por empresa (enterprise_id).
type IndicesRepository struct{ pool *pgxpool.Pool }

func NewIndices(pool *pgxpool.Pool) *IndicesRepository { return &IndicesRepository{pool: pool} }

func (r *IndicesRepository) Catalogo(ctx context.Context) ([]procurement_uc.IndiceEconomico, error) {
	rows, err := r.pool.Query(ctx, `SELECT code, name, bcb_series, COALESCE(description, '') FROM economic_indices WHERE is_active ORDER BY sort_order, code`)
	if err != nil {
		return nil, fmt.Errorf("lendo os índices: %w", err)
	}
	defer rows.Close()
	var out []procurement_uc.IndiceEconomico
	for rows.Next() {
		var i procurement_uc.IndiceEconomico
		if err := rows.Scan(&i.Codigo, &i.Nome, &i.SerieBCB, &i.Descricao); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (r *IndicesRepository) Valores(ctx context.Context, indice string, de, ate time.Time) ([]procurement_uc.ValorDoIndice, error) {
	id, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT competence,
		       MAX(percent) FILTER (WHERE enterprise_id IS NULL), MAX(percent) FILTER (WHERE enterprise_id = $2)
		  FROM economic_index_values
		 WHERE index_code = $1 AND (enterprise_id IS NULL OR enterprise_id = $2) AND competence BETWEEN $3::date AND $4::date
		 GROUP BY competence ORDER BY competence DESC`, indice, id, de, ate)
	if err != nil {
		return nil, fmt.Errorf("lendo os valores do %s: %w", indice, err)
	}
	defer rows.Close()
	var out []procurement_uc.ValorDoIndice
	for rows.Next() {
		var v procurement_uc.ValorDoIndice
		if err := rows.Scan(&v.Competencia, &v.Oficial, &v.Manual); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *IndicesRepository) SalvarManual(ctx context.Context, indice string, competencia time.Time, pct decimal.Decimal, ator uuid.UUID) error {
	id, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO economic_index_values (index_code, enterprise_id, competence, percent, source, created_by)
		VALUES ($1,$2,$3,$4,'MANUAL',$5)
		ON CONFLICT (index_code, COALESCE(enterprise_id, 0), competence) DO UPDATE SET percent = EXCLUDED.percent, created_by = EXCLUDED.created_by, updated_at = now()`,
		indice, id, competencia, pct, ator)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return errorsuc.NewValidationError(fmt.Sprintf("índice %q não existe", indice))
	}
	return err
}

func (r *IndicesRepository) RemoverManual(ctx context.Context, indice string, competencia time.Time) error {
	id, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `DELETE FROM economic_index_values WHERE index_code = $1 AND enterprise_id = $2 AND competence = $3`, indice, id, competencia)
	return err
}

func (r *IndicesRepository) GravarOficiais(ctx context.Context, indice string, valores []procurement_uc.ValorOficial) (int, error) {
	n := 0
	for _, v := range valores {
		tag, err := r.pool.Exec(ctx, `INSERT INTO economic_index_values (index_code, enterprise_id, competence, percent, source)
			VALUES ($1, NULL, $2, $3, 'BCB')
			ON CONFLICT (index_code, COALESCE(enterprise_id, 0), competence) DO UPDATE SET percent = EXCLUDED.percent, updated_at = now()
			 WHERE economic_index_values.percent <> EXCLUDED.percent`, indice, v.Competencia, v.Percentual)
		if err != nil {
			return n, fmt.Errorf("gravando o %s de %s: %w", indice, v.Competencia.Format("01/2006"), err)
		}
		n += int(tag.RowsAffected())
	}
	return n, nil
}
