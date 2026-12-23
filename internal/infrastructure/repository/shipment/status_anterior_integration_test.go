//go:build integration

package shipment_test

import (
	"context"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/shipment/entity"
	shipmentrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/shipment"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-041: a troca de status confere o status anterior na própria gravação —
// romaneio já expedido não volta a cancelado, mesmo sem a trava do chamador.
func TestUpdateStatusConfereOStatusAnterior(t *testing.T) {
	pool := testutil.Pool(t)
	base := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		ids := []int64{a.ID, b.ID}
		pool.Exec(base, `DELETE FROM shipment_events WHERE shipment_id IN (SELECT id FROM shipments WHERE enterprise_id = ANY($1))`, ids)
		pool.Exec(base, `DELETE FROM shipments WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM shipment_sequences WHERE id = ANY($1)`, ids)
	})
	repo := shipmentrepo.NewShipmentRepositoryPG(pool)
	s, err := repo.Create(a.Ctx, &entity.Shipment{Code: 1, Status: entity.ShipmentStatusConferred, CreatedBy: ator})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateStatus(b.Ctx, s.Code, entity.ShipmentStatusShipped, &ator, "outra empresa"); err == nil {
		t.Fatal("a empresa B expediu o romaneio da A")
	}
	if err := repo.UpdateStatus(a.Ctx, s.Code, entity.ShipmentStatusShipped, &ator, "embarque"); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateStatus(a.Ctx, s.Code, entity.ShipmentStatusCancelled, &ator, "tarde demais"); err == nil || !strings.Contains(err.Error(), "não passa") {
		t.Fatalf("romaneio expedido foi cancelado: %v", err)
	}
	var st string
	_ = pool.QueryRow(base, `SELECT status FROM shipments WHERE id = $1`, s.ID).Scan(&st)
	if st != string(entity.ShipmentStatusShipped) {
		t.Fatalf("status mudou para %s", st)
	}
}
