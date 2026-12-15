package employee

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// Photo devolve a foto do funcionário (nil quando não há).
func (r *Repository) Photo(ctx context.Context, employeeID int64) ([]byte, string, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, "", err
	}
	var conteudo []byte
	var tipo string
	err = r.pool.QueryRow(ctx, `SELECT content, content_type FROM employee_photos WHERE enterprise_id = $1 AND employee_id = $2`, empresa, employeeID).
		Scan(&conteudo, &tipo)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", nil
	}
	return conteudo, tipo, err
}

func (r *Repository) SavePhoto(ctx context.Context, employeeID int64, content []byte, contentType string, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO employee_photos (employee_id, enterprise_id, content, content_type, updated_by)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (employee_id) DO UPDATE SET content = EXCLUDED.content, content_type = EXCLUDED.content_type,
		       updated_by = EXCLUDED.updated_by, updated_at = NOW()
		 WHERE employee_photos.enterprise_id = EXCLUDED.enterprise_id`, employeeID, empresa, content, contentType, by)
	return err
}

func (r *Repository) DeletePhoto(ctx context.Context, employeeID int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `DELETE FROM employee_photos WHERE enterprise_id = $1 AND employee_id = $2`, empresa, employeeID)
	return err
}
