//go:build integration

package structure_test

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/structure/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/structure"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/structure_query"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// TestStructureIsIsolatedByTenant: a estrutura (BOM) é da empresa do item pai.
// Antes, a criação só conferia se o item existia no banco: a empresa B criava
// componente na estrutura do item da A e lia/alterava/removia a dela.
func TestStructureIsIsolatedByTenant(t *testing.T) {
	pool := testutil.Pool(t)
	base := context.Background()
	pai := int64(1_750_000_000 + testutil.UniqueCode()%10_000_000)
	filho := pai + 1
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		_, _ = pool.Exec(base, `DELETE FROM item_structure_history WHERE parent_code=$1`, pai)
		_, _ = pool.Exec(base, `DELETE FROM item_structures WHERE parent_code=$1`, pai)
		_, _ = pool.Exec(base, `DELETE FROM items WHERE code = ANY($1)`, []int64{pai, filho, filho + 1})
	})
	actor := testutil.Actor(t, pool)
	testutil.SeedItem(t, pool, a.Ctx, pai, actor)
	testutil.SeedItem(t, pool, a.Ctx, filho, actor)
	testutil.SeedItem(t, pool, b.Ctx, filho+1, actor)

	q := sqlc.New(pool)
	repo := structure.NewItemStructureRepository(q).WithHistory(pool)
	comp := &entity.ItemStructure{ParentCode: pai, ChildCode: filho, Quantity: decimal.NewFromFloat(2), UnitOfMeasurement: "UN", Health: "ATIVO", Sequence: 10, CreatedBy: actor}

	if _, err := repo.Create(b.Ctx, comp); err == nil {
		t.Fatal("empresa B criou componente na estrutura do item da A")
	}
	if ok, err := repo.ItemExists(b.Ctx, pai); err != nil || ok {
		t.Fatalf("empresa B enxergou o item da A (%v)", err)
	}
	if _, err := repo.Create(a.Ctx, &entity.ItemStructure{ParentCode: pai, ChildCode: filho + 1, Quantity: decimal.NewFromFloat(1), UnitOfMeasurement: "UN", Health: "ATIVO", Sequence: 20, CreatedBy: actor}); err == nil {
		t.Fatal("empresa A pôs item da B na própria estrutura")
	}
	criado, err := repo.Create(a.Ctx, comp)
	if err != nil {
		t.Fatalf("empresa A não criou o componente: %v", err)
	}
	// QA-026: a árvore pré-carregada do MRP também é só da empresa.
	if arvore, err := repo.LoadBOMForRoots(b.Ctx, []int64{pai}); err != nil || len(arvore) != 0 {
		t.Fatalf("empresa B carregou a árvore da A: %d pai(s) (%v)", len(arvore), err)
	}
	if arvore, err := repo.LoadBOMForRoots(a.Ctx, []int64{pai}); err != nil || len(arvore[pai]) != 1 {
		t.Fatalf("empresa A não carregou a própria árvore: %v (%v)", arvore, err)
	}
	if l, err := repo.GetAllDirectChildren(b.Ctx, pai); err != nil || len(l) != 0 {
		t.Fatalf("empresa B leu %d componente(s) da A (%v)", len(l), err)
	}
	if _, err := repo.GetByID(b.Ctx, criado.ID); err == nil {
		t.Fatal("empresa B leu o componente da A pelo id")
	}
	comp.Quantity = decimal.NewFromFloat(99)
	if _, err := repo.Update(b.Ctx, comp); err == nil {
		t.Fatal("empresa B alterou a estrutura da A")
	}
	if err := repo.Delete(b.Ctx, criado.ID); err == nil {
		t.Fatal("empresa B removeu componente da A")
	}
	if err := repo.DeleteByCodes(b.Ctx, pai, filho, nil); err == nil {
		t.Fatal("empresa B removeu componente da A pelos códigos")
	}
	if h, err := repo.ListByParent(b.Ctx, pai, 50); err != nil || len(h) != 0 {
		t.Fatalf("empresa B leu %d registro(s) do histórico da A (%v)", len(h), err)
	}
	consulta := structure_query.NewStructureQueryRepository(q)
	if l, err := consulta.GetWhereUsed(b.Ctx, filho, 0); err != nil || len(l) != 0 {
		t.Fatalf("empresa B viu onde o item da A é usado: %d (%v)", len(l), err)
	}
	if l, err := consulta.ConsultChildren(b.Ctx, pai, "", nil); err != nil || len(l) != 0 {
		t.Fatalf("empresa B consultou a estrutura da A: %d (%v)", len(l), err)
	}
	if l, err := repo.GetAllDirectChildren(a.Ctx, pai); err != nil || len(l) != 1 || !l[0].Quantity.Equal(decimal.NewFromFloat(2)) {
		t.Fatalf("a estrutura da A mudou: %+v (%v)", l, err)
	}
	if l, err := consulta.GetWhereUsed(a.Ctx, filho, 0); err != nil || len(l) != 1 {
		t.Fatalf("empresa A não achou onde o próprio item é usado: %d (%v)", len(l), err)
	}

	// Update preserva Inherit e permanece isolado por empresa.
	comp.Inherit = true
	comp.Quantity = decimal.NewFromFloat(5)
	comp.Sequence = 10
	if _, err := repo.Update(a.Ctx, comp); err != nil {
		t.Fatalf("empresa A não atualizou o componente: %v", err)
	}
	if l, err := repo.GetAllDirectChildren(a.Ctx, pai); err != nil || len(l) != 1 || !l[0].Inherit {
		t.Fatalf("Update não persistiu Inherit=true: %+v (%v)", l, err)
	}

	// SequenceExists isola por máscara e por empresa.
	m1, m2 := "MASC-A", "MASC-B"
	filhoM := pai + 10
	testutil.SeedItem(t, pool, a.Ctx, filhoM, actor)
	defer func() { _, _ = pool.Exec(base, `DELETE FROM items WHERE code=$1`, filhoM) }()
	if _, err := repo.Create(a.Ctx, &entity.ItemStructure{
		ParentCode: pai, ChildCode: filhoM, ParentMask: &m1,
		Quantity: decimal.NewFromFloat(1), UnitOfMeasurement: "UN", Health: "ATIVO", Sequence: 15, CreatedBy: actor,
	}); err != nil {
		t.Fatalf("criando componente com máscara A: %v", err)
	}
	if ok, err := repo.SequenceExists(a.Ctx, pai, 15, &m1); err != nil || !ok {
		t.Fatalf("SequenceExists deveria detectar sequência 15 na mesma máscara A: ok=%v err=%v", ok, err)
	}
	if ok, err := repo.SequenceExists(a.Ctx, pai, 15, &m2); err != nil || ok {
		t.Fatalf("SequenceExists não deve bloquear sequência 15 em outra máscara B: ok=%v err=%v", ok, err)
	}
	if ok, err := repo.SequenceExists(b.Ctx, pai, 15, &m1); err != nil || ok {
		t.Fatalf("empresa B enxergou sequência da empresa A: ok=%v err=%v", ok, err)
	}
}
