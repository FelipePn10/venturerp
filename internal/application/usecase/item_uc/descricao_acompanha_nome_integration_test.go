//go:build integration

package item_uc_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_governanca_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	itemrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/item"
	govpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/itemgovernanca"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/shipment"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Relato: cadastrou o item "X", pôs na estrutura de um produto e trocou o nome
// para "Y" — a estrutura (e as buscas, o onde-usado, o romaneio) continuou com
// "X". A descrição técnica guardava a cópia do nome e é mostrada antes dele.
//
// O cenário reproduz o cadastro antigo (técnica = cópia do nome) e o corpo que
// a VENT0200 manda ao alterar (a técnica carregada no formulário vai junto).
func TestRenomearItemAtualizaEstruturaOndeUsadoERomaneio(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	actor := testutil.Actor(t, pool)
	u := testutil.UniqueCode()
	pai, filho, proprio := 96_000_000+u%900_000, 97_000_000+u%900_000, 98_000_000+u%900_000
	rival := 99_000_000 + u%900_000
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{
				`DELETE FROM item_structures s USING items i WHERE i.code = s.parent_code AND i.enterprise_id=$1`,
				`DELETE FROM items WHERE enterprise_id=$1`,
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
	novoItem := func(code int64, negocio string, almox, empresa int64, nome, tecnica string) {
		exec(`INSERT INTO items(code,business_code,warehouse_code,created_by,enterprise_id,name,pdm_description_technique,engineering_type,engineering_weight)
		      VALUES($1,$2,$3,$4,$5,$6,$7,1,'{"gross":1,"net":1,"unit":"KG"}'::jsonb)`, code, negocio, almox, actor, empresa, nome, tecnica)
	}
	codFilho := fmt.Sprintf("DSC%d", filho)
	codProprio := fmt.Sprintf("DSP%d", proprio)
	novoItem(pai, fmt.Sprintf("DPA%d", pai), almox, a.ID, "PRODUTO", "PRODUTO")
	novoItem(filho, codFilho, almox, a.ID, "X", "X")                        // cadastro antigo: cópia do nome
	novoItem(proprio, codProprio, almox, a.ID, "PARAFUSO", "PARAF SEXT M8") // descrição técnica de verdade
	// A outra empresa tem um item com o MESMO código de negócio e o mesmo nome.
	novoItem(rival, codFilho, almoxB, b.ID, "X", "X")
	exec(`INSERT INTO item_structures(parent_code,child_code,quantity,unit_of_measurement,created_by,sequence) VALUES($1,$2,1,'UN',$3,10),($1,$4,2,'UN',$3,20)`, pai, filho, actor, proprio)

	q := sqlc.New(pool)
	repo := itemrepo.NewRepositoryItemSQLC(q).ComPool(pool)
	uc := item_uc.NewUpdateItemUseCase(repo, permissaoTotal{ator: actor})
	uc.Uso = &item_governanca_uc.UseCase{Repo: govpg.New(pool), Auth: permissaoTotal{ator: actor}, Items: repo}
	descricaoNaEstrutura := func() map[int64]string {
		t.Helper()
		linhas, err := q.GetAllDirectChildren(bg, sqlc.GetAllDirectChildrenParams{ParentCode: pai, EnterpriseID: a.ID})
		if err != nil {
			t.Fatal(err)
		}
		m := map[int64]string{}
		for _, l := range linhas {
			m[l.ChildCode] = l.ChildDescription
		}
		return m
	}

	// Corpo idêntico ao da VENT0200: nome novo e a técnica "X" que veio do formulário.
	if _, err := uc.ExecuteBusinessCode(a.Ctx, codFilho, atualizacao(t, `{"name":"Y","pdm":{"description_technique":"X"},"motivo":"nome definitivo"}`)); err != nil {
		t.Fatal(err)
	}
	if got := descricaoNaEstrutura()[filho]; got != "Y" {
		t.Fatalf("estrutura mostra %q depois de renomear X→Y", got)
	}
	// Segunda troca, agora sem PDM no corpo: continua acompanhando.
	if _, err := uc.ExecuteBusinessCode(a.Ctx, codFilho, atualizacao(t, `{"name":"Z","motivo":"ajuste"}`)); err != nil {
		t.Fatal(err)
	}
	if got := descricaoNaEstrutura()[filho]; got != "Z" {
		t.Fatalf("estrutura mostra %q depois de renomear Y→Z", got)
	}
	usados, err := q.GetWhereUsed(bg, sqlc.GetWhereUsedParams{ChildCode: filho, Column2: 5, EnterpriseID: a.ID})
	if err != nil || len(usados) != 1 {
		t.Fatalf("onde-usado: %v %+v", err, usados)
	}
	if d, err := q.GetItemCodeAndDescription(bg, sqlc.GetItemCodeAndDescriptionParams{Code: filho, EnterpriseID: a.ID}); err != nil || d.Description != "Z" {
		t.Fatalf("descrição do item na estrutura: %v %+v", err, d)
	}
	rom := &shipment.RomaneioEnricherAdapter{Items: repo}
	if linha, err := rom.GetItemDetails(a.Ctx, filho); err != nil || linha.Description != "Z" {
		t.Fatalf("romaneio: %v %+v", err, linha)
	}

	// Descrição técnica própria não é apagada pela troca de nome.
	if _, err := uc.ExecuteBusinessCode(a.Ctx, codProprio, atualizacao(t, `{"name":"PARAFUSO M8","pdm":{"description_technique":"PARAF SEXT M8"},"motivo":"medida no nome"}`)); err != nil {
		t.Fatal(err)
	}
	if got := descricaoNaEstrutura()[proprio]; got != "PARAF SEXT M8" {
		t.Fatalf("a descrição técnica própria virou %q", got)
	}

	// Isolamento: a empresa B não enxerga a estrutura da A nem altera o item da A;
	// e a troca na A não mexe no item homônimo da B.
	if linhas, err := q.GetAllDirectChildren(bg, sqlc.GetAllDirectChildrenParams{ParentCode: pai, EnterpriseID: b.ID}); err != nil || len(linhas) != 0 {
		t.Fatalf("a empresa B leu a estrutura da A: %v %+v", err, linhas)
	}
	var nomeB, tecB string
	if err := pool.QueryRow(bg, `SELECT name, pdm_description_technique FROM items WHERE code=$1`, rival).Scan(&nomeB, &tecB); err != nil || nomeB != "X" || tecB != "X" {
		t.Fatalf("o item da empresa B mudou junto: %v nome=%q técnica=%q", err, nomeB, tecB)
	}
	if _, err := uc.ExecuteBusinessCode(b.Ctx, codFilho, atualizacao(t, `{"name":"DA B"}`)); err != nil {
		t.Fatal(err)
	}
	var nomeA string
	if err := pool.QueryRow(bg, `SELECT name FROM items WHERE code=$1`, filho).Scan(&nomeA); err != nil || nomeA != "Z" {
		t.Fatalf("a alteração da B atingiu o item da A: %v nome=%q", err, nomeA)
	}
	if _, err := uc.Execute(b.Ctx, filho, atualizacao(t, `{"name":"INVASAO"}`)); err == nil {
		t.Fatal("a empresa B alterou o item da A pelo código interno")
	}

	// A descrição técnica gravada é a cópia do nome, nunca vazia: a VENT0210 e
	// várias consultas leem só ela (regressão da v1.19.23).
	var tecA string
	if err := pool.QueryRow(bg, `SELECT pdm_description_technique FROM items WHERE code=$1`, filho).Scan(&tecA); err != nil || tecA != "Z" {
		t.Fatalf("descrição técnica gravada: %v %q, quer a cópia do nome %q", err, tecA, "Z")
	}

	// A troca ficou no histórico do item, campo a campo: X→Y e Y→Z.
	var trocas int
	if err := pool.QueryRow(bg, `SELECT COUNT(*) FROM item_historico WHERE item_code=$1 AND campo='pdm_description_technique'`, filho).Scan(&trocas); err != nil || trocas != 2 {
		t.Fatalf("histórico da descrição técnica: %v trocas=%d", err, trocas)
	}
}
