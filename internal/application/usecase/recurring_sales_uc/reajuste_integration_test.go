//go:build integration

package recurring_sales_uc

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/recurring_sales"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

type authDaEmpresa struct {
	ports.AuthService
	codigo int64
	ator   uuid.UUID
}

func (authDaEmpresa) CanCreateSalesOrder(context.Context) bool        { return true }
func (a authDaEmpresa) UserID(context.Context) (uuid.UUID, error)     { return a.ator, nil }
func (a authDaEmpresa) EnterpriseCode(context.Context) (int64, error) { return a.codigo, nil }

// QA-044 (09/12/2026): o reajuste confirmado falhava SEMPRE no PostgreSQL
// (NOT NULL/CHECK da 000323); os testes só usavam repositório em memória.
func TestReajusteConfirmadoGravaNoBanco(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		codes := []int64{a.Code, b.Code}
		pool.Exec(bg, `DELETE FROM recurring_sales_operations WHERE enterprise_code = ANY($1)`, codes)
		pool.Exec(bg, `DELETE FROM recurring_sales_adjustment_links WHERE adjustment_code IN (SELECT code FROM recurring_sales WHERE enterprise_code = ANY($1))`, codes)
		pool.Exec(bg, `DELETE FROM recurring_sales_events WHERE enterprise_code = ANY($1)`, codes)
		pool.Exec(bg, `DELETE FROM recurring_sales WHERE enterprise_code = ANY($1)`, codes)
	})
	testutil.Exec(t, pool, `INSERT INTO recurring_sales(enterprise_code,customer_code,item_code,movement_type,term_type,sale_date,next_adjustment_date,quantity,unit_value,created_by,frequency,currency_code,generated_order_code)
		VALUES($1,77,20,'SALE','INDEFINITE','2025-07-01','2026-07-01',2,100,$2,'MENSAL','BRL',999)`, a.Code, ator)

	uc := &UseCase{Repo: recurring_sales.New(pool), Auth: authDaEmpresa{codigo: a.Code, ator: ator}}
	res, err := uc.CalculateAdjustment(a.Ctx, request.CalculateRecurringSalesAdjustmentDTO{
		AdjustmentDate: "2026-07-01", AdjustmentPercent: decimal.NewFromInt(5), Reason: "IPCA", Confirm: true, IdempotencyKey: "reajuste-qa044"})
	if err != nil {
		t.Fatalf("o reajuste confirmado falhou no banco: %v", err)
	}
	if len(res.Rows) != 1 || res.Rows[0].Code == 0 {
		t.Fatalf("reajuste não gravado: %+v", res.Rows)
	}
	var status, freq string
	if err := pool.QueryRow(bg, `SELECT lifecycle_status, frequency FROM recurring_sales WHERE code=$1`, res.Rows[0].Code).Scan(&status, &freq); err != nil || status != "ATIVA" || freq != "MENSAL" {
		t.Fatalf("reajuste gravado com %s/%s (%v)", status, freq, err)
	}
}
