//go:build integration

package shipment_test

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/shipment/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/shipment/repository"
	shipmentrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/shipment"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// QA-040/042/052 (09/12/2026): as linhas filhas da expedição não têm empresa
// própria; item, almoxarifado, NF-e e cliente de outra empresa eram aceitos.
// O monitor de separação escondia romaneio sem carga, e a carga expedida
// ficava presa em SHIPPED depois de a nota dela ser cancelada.
func TestExpedicaoConfereEmpresaDasReferencias(t *testing.T) {
	pool := testutil.Pool(t)
	base := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		ids := []int64{a.ID, b.ID}
		pool.Exec(base, `DELETE FROM shipment_delivery_instructions WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM shipment_loads WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM shipment_events WHERE shipment_id IN (SELECT id FROM shipments WHERE enterprise_id = ANY($1))`, ids)
		pool.Exec(base, `DELETE FROM shipments WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM shipment_sequences WHERE id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM fiscal_exits WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM customers WHERE enterprise_id = ANY($1)`, ids)
	})
	itemA, itemB := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.NovosItens(t, pool, a.ID, ator, itemA)
	testutil.NovosItens(t, pool, b.ID, ator, itemB)
	almoxA := testutil.NovoAlmoxarifado(t, pool, a.ID)
	var notaA, clienteA int64
	if err := pool.QueryRow(base, `INSERT INTO fiscal_exits(numero_nf,data_emissao,cfop,natureza_operacao,created_by,enterprise_id,status)
		VALUES($1,CURRENT_DATE,'5102','Venda',$2,$3,'AUTHORIZED') RETURNING id`, testutil.UniqueCode()%1_000_000, ator, a.ID).Scan(&notaA); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(base, `INSERT INTO customers(code,name,document_number,created_by,enterprise_id) VALUES($1,'CLIENTE A','12345678000195',$2,$3) RETURNING id`,
		testutil.UniqueCode()%1_000_000, ator, a.ID).Scan(&clienteA); err != nil {
		t.Fatal(err)
	}

	repo := shipmentrepo.NewShipmentRepositoryPG(pool)
	romB, err := repo.Create(b.Ctx, &entity.Shipment{Code: 1, Status: entity.ShipmentStatusOpen, CreatedBy: ator})
	if err != nil {
		t.Fatal(err)
	}
	um := decimal.NewFromInt(1)
	if _, err := repo.AddItem(b.Ctx, &entity.ShipmentItem{ShipmentID: romB.ID, Sequence: 1, ItemCode: itemA, Quantity: um}); err == nil {
		t.Fatal("B pôs no romaneio dela o item da A")
	}
	if _, err := repo.AddItem(b.Ctx, &entity.ShipmentItem{ShipmentID: romB.ID, Sequence: 1, ItemCode: itemB, WarehouseID: &almoxA, Quantity: um}); err == nil {
		t.Fatal("B usou o almoxarifado da A")
	}
	if _, err := repo.AddItem(b.Ctx, &entity.ShipmentItem{ShipmentID: romB.ID, Sequence: 1, ItemCode: itemB, Quantity: decimal.Zero}); err == nil {
		t.Fatal("aceitou linha com quantidade zero")
	}
	if _, err := repo.AddItem(b.Ctx, &entity.ShipmentItem{ShipmentID: romB.ID, Sequence: 1, ItemCode: itemB, Quantity: um}); err != nil {
		t.Fatalf("o item da própria empresa devia entrar: %v", err)
	}

	cargaB, err := repo.CreateLoad(b.Ctx, repository.CreateLoadInput{CreatedBy: ator})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddFiscalNoteToLoad(b.Ctx, repository.AddFiscalNoteToLoadInput{LoadCode: cargaB.Code, FiscalExitID: notaA, Sequence: 1}); err == nil {
		t.Fatal("B ligou à carga dela a NF-e da A")
	}
	if _, err := repo.CreateDeliveryInstruction(b.Ctx, &entity.DeliveryInstruction{LoadCode: &cargaB.Code, CustomerID: &clienteA, Title: "x", Instruction: "y", Priority: 1, Active: true}); err == nil {
		t.Fatal("B criou instrução de entrega para o cliente da A")
	}

	// Monitor de separação: o romaneio sem carga aparece.
	linhas, err := repo.SeparationMonitor(b.Ctx, repository.LoadFilter{})
	if err != nil {
		t.Fatal(err)
	}
	achou := false
	for _, l := range linhas {
		achou = achou || l.ShipmentCode == romB.Code
	}
	if !achou {
		t.Fatal("o romaneio sem carga não aparece no monitor de separação")
	}

	// Carga expedida com a nota da A: cancelada a nota, a carga volta a carregada.
	cargaA, err := repo.CreateLoad(a.Ctx, repository.CreateLoadInput{CreatedBy: ator})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddFiscalNoteToLoad(a.Ctx, repository.AddFiscalNoteToLoadInput{LoadCode: cargaA.Code, FiscalExitID: notaA, Sequence: 1}); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecalcLoadTotals(a.Ctx, cargaA.Code); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `UPDATE shipment_loads SET status='SHIPPED', shipped_at=NOW() WHERE code=$1 AND enterprise_id=$2`, cargaA.Code, a.ID)
	if err := repo.ReabrirPelaNotaCancelada(a.Ctx, notaA); err != nil {
		t.Fatal(err)
	}
	carga, err := repo.GetLoadByCode(a.Ctx, cargaA.Code)
	if err != nil {
		t.Fatal(err)
	}
	if carga.Status != entity.LoadStatusLoaded || len(carga.FiscalNotes) != 0 || carga.TotalFiscalNotes != 0 {
		t.Fatalf("carga depois do cancelamento: status=%s notas=%d total=%d", carga.Status, len(carga.FiscalNotes), carga.TotalFiscalNotes)
	}
}
