//go:build integration

package technical_assistance_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/technical_assistance/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/technical_assistance"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-053/055 (09/12/2026): a linha do chamado aceitava item de outra
// empresa, e a transição do RMA gravava sobre um estado já mudado.
func TestChamadoRecusaItemDeOutraEmpresaERMAMudadoDaConflito(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		pool.Exec(bg, `DELETE FROM technical_assistance_rma_events WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
		pool.Exec(bg, `DELETE FROM technical_assistance_rma_items WHERE rma_code IN (SELECT code FROM technical_assistance_rmas WHERE enterprise_id = ANY($1))`, []int64{a.ID, b.ID})
		pool.Exec(bg, `DELETE FROM technical_assistance_rmas WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
		pool.Exec(bg, `DELETE FROM technical_assistance_call_items WHERE call_code IN (SELECT code FROM technical_assistance_calls WHERE enterprise_code = ANY($1))`, []int64{a.Code, b.Code})
		pool.Exec(bg, `DELETE FROM technical_assistance_calls WHERE enterprise_code = ANY($1)`, []int64{a.Code, b.Code})
	})
	itemA, itemB := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.NovosItens(t, pool, a.ID, ator, itemA)
	testutil.NovosItens(t, pool, b.ID, ator, itemB)
	var chamado int64
	if err := pool.QueryRow(bg, `INSERT INTO technical_assistance_calls(call_number,enterprise_code,customer_code,subject,created_by) VALUES(1,$1,$2,'QA',$3) RETURNING code`,
		a.Code, testutil.UniqueCode(), ator).Scan(&chamado); err != nil {
		t.Fatal(err)
	}
	repo := technical_assistance.New(pool)
	linha := func(item int64) (*entity.CallItem, error) {
		return repo.AddCallItem(a.Ctx, a.ID, &entity.CallItem{CallCode: chamado, Sequence: int(item % 1000), ItemCode: item, Quantity: decimal.NewFromInt(1), Status: "OPEN", RequestedAction: "REPAIR"})
	}
	if _, err := linha(itemB); err == nil {
		t.Fatal("o chamado da A aceitou um item da empresa B")
	}
	ok, err := linha(itemA)
	if err != nil {
		t.Fatal(err)
	}
	// Melhoria 1 do QA (mig 525): o banco recusa mesmo sem passar pelo repositório.
	var pgErr *pgconn.PgError
	_, err = pool.Exec(bg, `INSERT INTO technical_assistance_call_items(call_code, sequence, item_code) VALUES ($1, 999, $2)`, chamado, itemB)
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("o banco aceitou item da B no chamado da A: %v", err)
	}

	rma, err := repo.CreateRMA(bg, a.ID, &entity.RMA{CallCode: chamado, Status: "SOLICITADO", ReasonCode: "DEFEITO", EligibilityStatus: "ELEGIVEL",
		SLADueAt: time.Now().Add(48 * time.Hour), IdempotencyKey: "qa053", CreatedBy: uuid.UUID(ator),
		Items: []*entity.RMAItem{{CallItemCode: ok.Code, ItemCode: itemA, Quantity: decimal.NewFromInt(1)}}})
	if err != nil {
		t.Fatal(err)
	}
	lido, err := repo.GetRMA(bg, a.ID, rma.Code)
	if err != nil {
		t.Fatal(err)
	}
	// Outro usuário cancela entre a leitura e a gravação.
	testutil.Exec(t, pool, `UPDATE technical_assistance_rmas SET status='CANCELADO', updated_at=NOW() WHERE code=$1`, rma.Code)
	if _, err := repo.TransitionRMA(bg, a.ID, rma.Code, "AUTORIZADO", nil, nil, uuid.UUID(ator), lido); err == nil {
		t.Fatal("autorizou um RMA que outro usuário já tinha cancelado")
	}
}
