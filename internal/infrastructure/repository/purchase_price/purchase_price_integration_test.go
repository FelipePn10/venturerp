//go:build integration

package purchase_price_test

import (
	"context"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/purchase_price/entity"
	priceRepo "github.com/FelipePn10/panossoerp/internal/domain/purchase_price/repository"
	pprepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_price"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	"github.com/shopspring/decimal"
)

func TestIntegrationPurchasePriceTenantResolutionAndAdjustments(t *testing.T) {
	q, pool := testutil.Queries(t)
	repo := pprepo.New(q, pool)
	ctx := context.Background()
	var enterpriseID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM enterprise ORDER BY id LIMIT 1").Scan(&enterpriseID); err != nil {
		t.Skip("integration database has no enterprise")
	}
	code, err := repo.NextTableCode(ctx, enterpriseID)
	if err != nil {
		t.Fatal(err)
	}
	// O fornecedor é da empresa do teste: pegar o primeiro do banco, de qualquer
	// empresa, faz a conferência de empresa recusar a tabela de preço.
	supplier := testutil.UniqueCode() % 900_000_000
	if _, err := pool.Exec(ctx, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'FORNECEDOR PRECO','11444777000161',$2,$3)`, supplier, testutil.Actor(t, pool), enterpriseID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, pool, "DELETE FROM suppliers WHERE code=$1", supplier) })
	tbl, err := entity.NewPurchasePriceTable(enterpriseID, code, &supplier, "Tabela integração", "BRL", testutil.Actor(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	created, err := repo.CreateTable(ctx, tbl)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, pool, "DELETE FROM purchase_price_tables WHERE id=$1", created.ID) })

	item, err := entity.NewPurchasePriceTableItem(created.ID, testutil.UniqueCode(), decimal.RequireFromString("8.500001"))
	if err != nil {
		t.Fatal(err)
	}
	item.SupplierCode = &supplier
	item.Adjustments = []*entity.PriceAdjustment{{Sequence: 1, Kind: "DISCOUNT", CalculationType: "PERCENT", Value: decimal.RequireFromString("2.5")}}
	saved, err := repo.AddItem(ctx, enterpriseID, item)
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetItemPrice(ctx, enterpriseID, code, item.ItemCode, &supplier)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Price.Equal(item.Price) {
		t.Fatalf("price=%s want=%s", got.Price, item.Price)
	}
	// O pedido usa o preço líquido: os ajustes vêm junto (8,500001 − 2,5 %).
	if len(got.Adjustments) != 1 || !got.PrecoLiquido().Equal(decimal.RequireFromString("8.287501")) {
		t.Fatalf("preço líquido %s com %d ajuste(s), esperado 8,287501", got.PrecoLiquido(), len(got.Adjustments))
	}
	// Sem linha não é erro (nil, nil) — nem de outra empresa.
	if x, err := repo.GetItemPrice(ctx, enterpriseID, code, item.ItemCode+1, &supplier); err != nil || x != nil {
		t.Fatalf("item sem preço: %+v %v", x, err)
	}
	if x, err := repo.GetItemPrice(ctx, enterpriseID+987654, code, item.ItemCode, &supplier); err != nil || x != nil {
		t.Fatalf("outra empresa leu o preço: %+v %v", x, err)
	}
	items, err := repo.ListItems(ctx, enterpriseID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || len(items[0].Adjustments) != 1 || items[0].ID != saved.ID {
		t.Fatalf("unexpected items: %+v", items)
	}
	if _, err = repo.GetTableByCode(ctx, enterpriseID+987654, code); err == nil {
		t.Fatal("cross-tenant lookup unexpectedly succeeded")
	}

	var enterpriseCode int64
	if err = pool.QueryRow(ctx, "SELECT code FROM enterprise WHERE id=$1", enterpriseID).Scan(&enterpriseCode); err != nil {
		t.Fatal(err)
	}
	var orderID, lineID int64
	if err = pool.QueryRow(ctx, `INSERT INTO purchase_orders(order_number,enterprise_code,supplier_code,created_by) VALUES($1,$2,$3,$4) RETURNING code`, testutil.UniqueCode(), enterpriseCode, supplier, testutil.Actor(t, pool)).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, pool, "DELETE FROM purchase_order_items WHERE purchase_order_code=$1", orderID)
		testutil.Exec(t, pool, "DELETE FROM purchase_orders WHERE code=$1", orderID)
	})
	sourceItem := testutil.UniqueCode()
	if err = pool.QueryRow(ctx, `INSERT INTO purchase_order_items(purchase_order_code,item_code,purchase_uom,unit_price) VALUES($1,$2,'CX',12.345678) RETURNING code`, orderID, sourceItem).Scan(&lineID); err != nil {
		t.Fatal(err)
	}
	today := time.Now().Truncate(24 * time.Hour)
	sources, err := repo.ListSourcePrices(ctx, priceRepo.SourceFilter{EnterpriseID: enterpriseID, SupplierCode: &supplier, Start: today.AddDate(0, 0, -1), End: today.AddDate(0, 0, 1), Source: "PURCHASE_ORDER"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, source := range sources {
		if source.SourceID == lineID {
			found = true
		}
	}
	if !found {
		t.Fatalf("purchase order source %d not listed", lineID)
	}
	applied, err := repo.ApplySourcePrices(ctx, enterpriseID, code, false, []priceRepo.ApplySourceSelection{{SourceType: "PURCHASE_ORDER", SourceID: lineID}})
	if err != nil {
		t.Fatal(err)
	}
	if applied != 1 {
		t.Fatalf("applied=%d want=1", applied)
	}
	imported, err := repo.GetItemPrice(ctx, enterpriseID, code, sourceItem, &supplier)
	if err != nil {
		t.Fatal(err)
	}
	if imported.UOM == nil || *imported.UOM != "CX" || !imported.Price.Equal(decimal.RequireFromString("12.345678")) {
		t.Fatalf("unexpected imported price: %+v", imported)
	}
	var entryID, entryItemID int64
	if err = pool.QueryRow(ctx, `INSERT INTO fiscal_entries(numero_nf,serie,modelo,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,tipo_documento,created_by,supplier_code,enterprise_id) VALUES($1,'1','55',CURRENT_DATE,CURRENT_DATE,'00000000000000','Fornecedor','NFE',$2,$3,$4) RETURNING id`, testutil.UniqueCode(), testutil.Actor(t, pool), supplier, enterpriseID).Scan(&entryID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, pool, "DELETE FROM fiscal_entries WHERE id=$1", entryID) })
	if err = pool.QueryRow(ctx, `INSERT INTO fiscal_entry_items(fiscal_entry_id,item_code,cfop,quantity,unit_price,total_price,uom) VALUES($1,$2,'1102',1,13.500001,13.500001,'UN') RETURNING id`, entryID, sourceItem).Scan(&entryItemID); err != nil {
		t.Fatal(err)
	}
	both, err := repo.ListSourcePrices(ctx, priceRepo.SourceFilter{EnterpriseID: enterpriseID, TableCode: &code, Start: today.AddDate(0, 0, -1), End: today.AddDate(0, 0, 1), Source: "BOTH"})
	if err != nil {
		t.Fatal(err)
	}
	duplicates := 0
	for _, source := range both {
		if source.ItemCode == sourceItem {
			duplicates++
		}
	}
	if duplicates < 2 {
		t.Fatalf("BOTH should list order and invoice separately, got %d", duplicates)
	}
	applied, err = repo.ApplySourcePrices(ctx, enterpriseID, code, true, []priceRepo.ApplySourceSelection{{SourceType: "ENTRY_INVOICE", SourceID: entryItemID}})
	if err != nil || applied != 1 {
		t.Fatalf("invoice apply=%d err=%v", applied, err)
	}
	imported, err = repo.GetItemPrice(ctx, enterpriseID, code, sourceItem, &supplier)
	if err != nil {
		t.Fatal(err)
	}
	if imported.UOM == nil || *imported.UOM != "UN" || !imported.Price.Equal(decimal.RequireFromString("13.500001")) {
		t.Fatalf("unexpected invoice overwrite: %+v", imported)
	}

	// Tabela genérica (sem fornecedor): a busca não pode quebrar e vale para todos os fornecedores.
	genericCode := testutil.UniqueCode()
	generic, err := entity.NewPurchasePriceTable(enterpriseID, genericCode, nil, "Tabela genérica", "BRL", testutil.Actor(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	createdGeneric, err := repo.CreateTable(ctx, generic)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, pool, "DELETE FROM purchase_price_tables WHERE id=$1", createdGeneric.ID) })
	fromGeneric, err := repo.ListSourcePrices(ctx, priceRepo.SourceFilter{EnterpriseID: enterpriseID, TableCode: &genericCode, Start: today.AddDate(0, 0, -1), End: today.AddDate(0, 0, 1), Source: "BOTH"})
	if err != nil {
		t.Fatalf("generic table sources: %v", err)
	}
	found = false
	for _, source := range fromGeneric {
		found = found || source.ItemCode == sourceItem
	}
	if !found {
		t.Fatal("generic table should list purchases of any supplier")
	}
	// Na tabela genérica, o preço aplicado fica com o fornecedor do pedido.
	if applied, err = repo.ApplySourcePrices(ctx, enterpriseID, genericCode, false, []priceRepo.ApplySourceSelection{{SourceType: "PURCHASE_ORDER", SourceID: lineID}}); err != nil || applied != 1 {
		t.Fatalf("generic apply=%d err=%v", applied, err)
	}
	if _, err = repo.GetItemPrice(ctx, enterpriseID, genericCode, sourceItem, &supplier); err != nil {
		t.Fatalf("generic table price should carry the order supplier: %v", err)
	}
}

// Os itens candidatos da tabela da empresa B são só os itens da B: a junção
// com items sem a empresa trazia o cadastro de todas as empresas do banco.
func TestIntegrationCandidatosDaTabelaSaoDaEmpresa(t *testing.T) {
	q, pool := testutil.Queries(t)
	repo := pprepo.New(q, pool)
	itemA, itemB := testutil.UniqueCode(), testutil.UniqueCode()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, "DELETE FROM purchase_price_tables WHERE enterprise_id = ANY($1)", []int64{a.ID, b.ID})
		testutil.Exec(t, pool, "DELETE FROM items WHERE code = ANY($1)", []int64{itemA, itemB})
	})
	actor := testutil.Actor(t, pool)
	testutil.SeedItem(t, pool, a.Ctx, itemA, actor)
	testutil.SeedItem(t, pool, b.Ctx, itemB, actor)
	code, err := repo.NextTableCode(b.Ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := entity.NewPurchasePriceTable(b.ID, code, nil, "Tabela da B", "BRL", actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateTable(b.Ctx, tbl); err != nil {
		t.Fatal(err)
	}
	candidatos, err := repo.ListItemCandidates(b.Ctx, b.ID, code, "ALL", "CODE", nil)
	if err != nil {
		t.Fatal(err)
	}
	achouB := false
	for _, c := range candidatos {
		if c.ItemCode == itemA {
			t.Fatal("a tabela da B ofereceu item da A")
		}
		achouB = achouB || c.ItemCode == itemB
	}
	if !achouB {
		t.Fatal("o item da própria B não veio")
	}
}
