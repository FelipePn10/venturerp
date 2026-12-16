//go:build integration

package supplier_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	domainrepo "github.com/FelipePn10/panossoerp/internal/domain/supplier/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	supplierrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/supplier"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

func newSupplierRepo(t *testing.T) (domainrepo.SupplierRepository, func(code int64)) {
	q, pool := testutil.Queries(t)
	repo := supplierrepo.New(q, pool)
	cleanup := func(code int64) {
		testutil.Exec(t, pool, "DELETE FROM suppliers WHERE code = $1", code)
	}
	return repo, cleanup
}

func makeSupplier(t *testing.T, code int64, doc string) *entity.Supplier {
	t.Helper()
	ie := "1234567890"
	// DocumentEstrangeiro bypasses CNPJ/CPF check-digit validation so each test can
	// use a unique document and avoid cross-package collisions on GetByDocument.
	s, err := entity.NewSupplier(code, entity.SupplierInput{
		Name:              "Fornecedor Integração",
		PersonType:        entity.PersonJuridica,
		DocumentType:      entity.DocumentEstrangeiro,
		DocumentNumber:    doc,
		StateRegistration: &ie,
	}, uuid.New())
	if err != nil {
		t.Fatalf("NewSupplier: %v", err)
	}
	return s
}

func TestIntegration_Supplier_CRUD(t *testing.T) {
	repo, cleanup := newSupplierRepo(t)
	ctx := testutil.TenantContext(t, testutil.Pool(t))
	code := testutil.UniqueCode()
	doc := fmt.Sprintf("EXT%d", code)
	defer cleanup(code)

	created, err := repo.CreateSupplier(ctx, makeSupplier(t, code, doc))
	if err != nil {
		t.Fatalf("CreateSupplier: %v", err)
	}
	if created.ID == 0 || created.Code != code {
		t.Fatalf("unexpected created supplier: %+v", created)
	}

	got, err := repo.GetSupplierByCode(ctx, code)
	if err != nil {
		t.Fatalf("GetSupplierByCode: %v", err)
	}
	if got.Name != "Fornecedor Integração" || !got.IsActive {
		t.Errorf("unexpected supplier read: %+v", got)
	}

	byDoc, err := repo.GetSupplierByDocument(ctx, doc)
	if err != nil {
		t.Fatalf("GetSupplierByDocument: %v", err)
	}
	if byDoc.Code != code {
		t.Errorf("GetSupplierByDocument returned code %d, want %d", byDoc.Code, code)
	}

	// Folders: address + phone.
	city := "Curitiba"
	uf := "PR"
	if _, err := repo.AddAddress(ctx, &entity.SupplierAddress{
		SupplierID: created.ID, AddressType: entity.AddressComercial,
		City: &city, UF: &uf, Country: "Brasil", IsDefault: true,
	}); err != nil {
		t.Fatalf("AddAddress: %v", err)
	}
	addrs, err := repo.ListAddresses(ctx, created.ID)
	if err != nil || len(addrs) != 1 || addrs[0].UF == nil || *addrs[0].UF != "PR" {
		t.Fatalf("ListAddresses unexpected: %+v err=%v", addrs, err)
	}
	if _, err := repo.AddPhone(ctx, &entity.SupplierPhone{SupplierID: created.ID, Number: "4133221100", Ranking: 1}); err != nil {
		t.Fatalf("AddPhone: %v", err)
	}
	if ph, err := repo.ListPhones(ctx, created.ID); err != nil || len(ph) != 1 {
		t.Fatalf("ListPhones unexpected: %+v err=%v", ph, err)
	}

	// SEFAZ snapshot.
	if err := repo.UpdateSefazSnapshot(ctx, code, "LIBERADO", "tester"); err != nil {
		t.Fatalf("UpdateSefazSnapshot: %v", err)
	}
	got, _ = repo.GetSupplierByCode(ctx, code)
	if got.BillingReceiptStatus == nil || *got.BillingReceiptStatus != "LIBERADO" {
		t.Errorf("SEFAZ snapshot not persisted: %+v", got.BillingReceiptStatus)
	}

	// Block / unblock.
	if err := repo.BlockSupplier(ctx, code, "inadimplência", entity.BloqueiaTudo); err != nil {
		t.Fatalf("BlockSupplier: %v", err)
	}
	got, _ = repo.GetSupplierByCode(ctx, code)
	if !got.Blocked {
		t.Error("expected supplier blocked")
	}
	if err := repo.UnblockSupplier(ctx, code); err != nil {
		t.Fatalf("UnblockSupplier: %v", err)
	}
	got, _ = repo.GetSupplierByCode(ctx, code)
	if got.Blocked {
		t.Error("expected supplier unblocked")
	}

	// Delete (no purchase orders reference it → should succeed).
	if err := repo.DeleteSupplier(ctx, code); err != nil {
		t.Fatalf("DeleteSupplier: %v", err)
	}
	if _, err := repo.GetSupplierByCode(ctx, code); err == nil {
		t.Error("expected supplier to be gone after delete")
	}
}

func TestIntegration_Supplier_PropagateStateRegistration(t *testing.T) {
	repo, cleanup := newSupplierRepo(t)
	ctx := testutil.TenantContext(t, testutil.Pool(t))
	c1 := testutil.UniqueCode()
	c2 := testutil.UniqueCode() + 1
	doc := fmt.Sprintf("EXT%d", c1) // shared, unique to this test
	defer cleanup(c1)
	defer cleanup(c2)

	// Two establishments sharing the same document.
	if _, err := repo.CreateSupplier(ctx, makeSupplier(t, c1, doc)); err != nil {
		t.Fatalf("create c1: %v", err)
	}
	if _, err := repo.CreateSupplier(ctx, makeSupplier(t, c2, doc)); err != nil {
		t.Fatalf("create c2: %v", err)
	}

	newIE := "9998887776"
	if err := repo.PropagateStateRegistration(ctx, doc, &newIE, c1); err != nil {
		t.Fatalf("PropagateStateRegistration: %v", err)
	}
	// c2 (same doc, not the excepted code) must receive the new IE.
	got2, _ := repo.GetSupplierByCode(ctx, c2)
	if got2.StateRegistration == nil || *got2.StateRegistration != newIE {
		t.Errorf("c2 IE not propagated: %v", got2.StateRegistration)
	}
}

// A IE propagada acha o outro cadastro do mesmo CNPJ mesmo gravado com máscara
// (legado), e a alteração entra no histórico dele com autor e motivo.
func TestIntegration_Supplier_PropagaIEComMascaraEAutor(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	ator := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	repo := supplierrepo.New(sqlc.New(pool), pool)
	origem, outro := testutil.UniqueCode(), testutil.UniqueCode()
	for _, x := range []struct {
		code  int64
		doc   string
		ativo bool
	}{{origem, "52454668000102", true}, {outro, "52.454.668/0001-02", false}} {
		if _, err := pool.Exec(bg, `INSERT INTO suppliers(code,name,document_type,document_number,created_by,enterprise_id,is_active)
			VALUES($1,'F','CNPJ',$2,$3,$4,$5)`, x.code, x.doc, ator, a.ID, x.ativo); err != nil {
			t.Fatal(err)
		}
	}
	ie := "9998887776"
	if err := repo.PropagateStateRegistration(a.Ctx, "52454668000102", &ie, origem); err != nil {
		t.Fatal(err)
	}
	var got *string
	if err := pool.QueryRow(bg, `SELECT state_registration FROM suppliers WHERE code=$1`, outro).Scan(&got); err != nil || got == nil || *got != ie {
		t.Fatalf("IE não chegou ao cadastro com máscara: %v (%v)", got, err)
	}
	var semAutor, semMotivo bool
	if err := pool.QueryRow(bg, `SELECT por IS NULL, motivo IS NULL FROM supplier_history
		WHERE enterprise_id=$1 AND supplier_code=$2 AND campo='state_registration' ORDER BY id DESC LIMIT 1`, a.ID, outro).Scan(&semAutor, &semMotivo); err != nil {
		t.Fatal(err)
	}
	if semAutor || semMotivo {
		t.Fatalf("propagação no histórico sem autor (%v) ou sem motivo (%v)", semAutor, semMotivo)
	}
}
