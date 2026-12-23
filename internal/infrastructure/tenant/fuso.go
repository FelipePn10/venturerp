package tenant

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Fuso da empresa da sessão (enterprise_notification_settings; padrão America/Sao_Paulo).
func Fuso(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (*time.Location, error) {
	empresa, err := ID(ctx)
	if err != nil {
		return nil, err
	}
	var tz string
	if err := q.QueryRow(ctx, `SELECT COALESCE((SELECT NULLIF(timezone,'') FROM enterprise_notification_settings WHERE enterprise_id=$1),'America/Sao_Paulo')`, empresa).Scan(&tz); err != nil {
		return nil, fmt.Errorf("lendo o fuso da empresa: %w", err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("fuso da empresa %q inválido: %w", tz, err)
	}
	return loc, nil
}
