//go:build integration

package item_uc_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_governanca_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	itemrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item"
	govpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/itemgovernanca"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Travas da troca de nome, contra o banco: item em uso não vira outro produto,
// nome repetido de outro item ativo da empresa é recusado, nota de saída em
// andamento impede a troca e a troca segura de item em uso exige motivo, que
// fica no histórico. Tudo por empresa: o uso e o homônimo da B não contam na A.
func TestTravasDaTrocaDeNome(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	u := testutil.UniqueCode()
	base := 92_000_000 + (u%90_000)*10
	emUso, livre, homonimo, comNota, daB := base+1, base+2, base+3, base+4, base+5
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{
				`DELETE FROM fiscal_exit_items fi USING fiscal_exits f WHERE f.id=fi.fiscal_exit_id AND f.enterprise_id=$1`,
				`DELETE FROM fiscal_exits WHERE enterprise_id=$1`, `DELETE FROM customers WHERE enterprise_id=$1`,
				`DELETE FROM stock_balances WHERE enterprise_id=$1`, `DELETE FROM items WHERE enterprise_id=$1`,
			} {
				if _, err := pool.Exec(bg, q, e.ID); err != nil {
					t.Logf("limpeza %s: %v", q, err)
				}
			}
		}
	})
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	almoxB := testutil.NovoAlmoxarifado(t, pool, b.ID)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	novoItem := func(code int64, almox, empresa int64, nome string) string {
		negocio := fmt.Sprintf("TN%d", code)
		exec(`INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id,name,engineering_type,engineering_weight)
		      VALUES($1,$2,$3,$4,$5,$6,1,'{"gross":1,"net":1,"unit":"KG"}'::jsonb)`, code, negocio, almox, actor, empresa, nome)
		return negocio
	}
	codEmUso := novoItem(emUso, almox, a.ID, "PARAFUSO SEXTAVADO M8")
	codLivre := novoItem(livre, almox, a.ID, "ARRUELA LISA")
	novoItem(homonimo, almox, a.ID, "Porca M10")
	codNota := novoItem(comNota, almox, a.ID, "BUCHA NYLON 8")
	codB := novoItem(daB, almoxB, b.ID, "ARRUELA PRESSAO")
	exec(`INSERT INTO stock_balances(item_code,mask,warehouse_id,quantity,enterprise_id) VALUES($1,'',$2,12,$3)`, emUso, almox, a.ID)
	// A empresa B tem saldo e uma nota em rascunho — nada disso é uso na A.
	exec(`INSERT INTO stock_balances(item_code,mask,warehouse_id,quantity,enterprise_id) VALUES($1,'',$2,7,$3)`, daB, almoxB, b.ID)
	notaDe := func(e testutil.Empresa, item int64) {
		id := nota(t, bg, pool, e, actor)
		exec(`INSERT INTO fiscal_exit_items(fiscal_exit_id,item_code,cfop,quantity,unit_price,total_price) VALUES($1,$2,'5102',1,10,10)`, id, item)
	}
	notaDe(a, comNota)

	repo := itemrepo.NewRepositoryItemSQLC(sqlc.New(pool)).ComPool(pool)
	auth := permissaoTotal{ator: actor}
	uc := item_uc.NewUpdateItemUseCase(repo, auth)
	uc.Uso = &item_governanca_uc.UseCase{Repo: govpg.New(pool), Auth: auth, Items: repo}
	nomeDe := func(code int64) string {
		var n string
		if err := pool.QueryRow(bg, `SELECT name FROM items WHERE code=$1`, code).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	recusa := func(e testutil.Empresa, codigo, corpo, trecho string) {
		t.Helper()
		if _, err := uc.ExecuteBusinessCode(e.Ctx, codigo, atualizacao(t, corpo)); err == nil || !strings.Contains(err.Error(), trecho) {
			t.Fatalf("%s %s: queria recusa com %q, veio %v", codigo, corpo, trecho, err)
		}
	}
	aceita := func(e testutil.Empresa, codigo, corpo string) {
		t.Helper()
		if _, err := uc.ExecuteBusinessCode(e.Ctx, codigo, atualizacao(t, corpo)); err != nil {
			t.Fatalf("%s %s: %v", codigo, corpo, err)
		}
	}

	// 1. Item com saldo não vira outro produto nem troca a medida.
	recusa(a, codEmUso, `{"name":"PORCA M8","motivo":"x"}`, "outro produto")
	recusa(a, codEmUso, `{"name":"PARAFUSO SEXTAVADO M10","motivo":"x"}`, "medida")
	if n := nomeDe(emUso); n != "PARAFUSO SEXTAVADO M8" {
		t.Fatalf("troca recusada gravou: %q", n)
	}
	// 2. Troca segura de item em uso: sem motivo recusa; com motivo grava e o
	//    histórico guarda o motivo junto da troca do nome.
	recusa(a, codEmUso, `{"name":"PARAFUSO SEXTAVADO M8 ZINCADO"}`, "motivo")
	aceita(a, codEmUso, `{"name":"PARAFUSO SEXTAVADO M8 ZINCADO","motivo":"acabamento no nome"}`)
	var motivo string
	if err := pool.QueryRow(bg, `SELECT COALESCE(motivo,'') FROM item_historico WHERE item_code=$1 AND campo='name' ORDER BY id DESC LIMIT 1`, emUso).Scan(&motivo); err != nil || motivo != "acabamento no nome" {
		t.Fatalf("motivo no histórico: %v %q", err, motivo)
	}
	// 3. Homônimo de outro item ativo da mesma empresa (acento, caixa e
	//    espaços não diferenciam) — mas o da empresa B não conta.
	recusa(a, codLivre, `{"name":"  porca   m10 "}`, fmt.Sprintf("TN%d", homonimo))
	aceita(a, codLivre, `{"name":"Arruela Pressão"}`) // a B tem "ARRUELA PRESSAO"
	// Item descontinuado/inativo não prende o nome.
	exec(`UPDATE items SET health='INATIVO' WHERE code=$1`, homonimo)
	aceita(a, codLivre, `{"name":"PORCA M10"}`)
	// 4. Nota de saída em rascunho com o item impede a troca; autorizada, libera.
	recusa(a, codNota, `{"name":"BUCHA NYLON 8 MM"}`, "nota")
	exec(`UPDATE fiscal_exits SET status='AUTHORIZED' WHERE enterprise_id=$1`, a.ID)
	aceita(a, codNota, `{"name":"BUCHA NYLON 8 MM"}`)
	// 5. Na empresa B valem o saldo e a nota da própria B.
	recusa(b, codB, `{"name":"PARAFUSO QUALQUER","motivo":"x"}`, "outro produto")
	notaDe(b, daB)
	recusa(b, codB, `{"name":"ARRUELA PRESSAO INOX","motivo":"x"}`, "nota")
	// A empresa B não renomeia o item da A, nem pelo código interno.
	if _, err := uc.Execute(b.Ctx, emUso, atualizacao(t, `{"name":"INVASAO"}`)); err == nil {
		t.Fatal("a empresa B renomeou o item da A")
	}
}
