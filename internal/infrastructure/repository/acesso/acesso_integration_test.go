//go:build integration

package acesso_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	dom "github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/acesso"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Perfis são da empresa: B não vê nem usa o perfil de A, e o banco recusa ligar
// o usuário de uma empresa ao perfil da outra. Vale a união dos perfis ATIVOS.
func TestPerfisDeAcessoPorEmpresa(t *testing.T) {
	pool := testutil.Pool(t)
	base := context.Background()
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		pool.Exec(base, `DELETE FROM acesso_perfis WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	for _, e := range []testutil.Empresa{a, b} {
		if _, err := pool.Exec(base, `INSERT INTO user_enterprises(user_id, enterprise_id, role) VALUES ($1, $2, 'USER') ON CONFLICT DO NOTHING`, actor, e.ID); err != nil {
			t.Fatal(err)
		}
	}
	repo := acesso.New(pool)

	vendas, err := repo.CriarPerfil(a.Ctx, &dom.Perfil{Nome: "Vendas", Ativo: true,
		Permissoes: dom.Permissoes{dom.Comercial: {dom.Ler: true, dom.IncluirAlterar: true}}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	fiscal, err := repo.CriarPerfil(a.Ctx, &dom.Perfil{Nome: "Fiscal", Ativo: true,
		Permissoes: dom.Permissoes{dom.Fiscal: {dom.Ler: true, dom.Autorizar: true}}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CriarPerfil(a.Ctx, &dom.Perfil{Nome: "vendas", Ativo: true}, actor); err == nil {
		t.Fatal("nome repetido (sem diferenciar maiúscula) deveria ser recusado")
	}
	if lista, _ := repo.ListarPerfis(b.Ctx); len(lista) != 0 {
		t.Fatalf("B viu os perfis de A: %+v", lista)
	}
	if err := repo.DefinirPerfisDoUsuario(b.Ctx, actor, []int64{vendas.ID}, actor); err == nil {
		t.Fatal("B ligou o usuário ao perfil de A")
	}

	if err := repo.DefinirPerfisDoUsuario(a.Ctx, actor, []int64{vendas.ID, fiscal.ID}, actor); err != nil {
		t.Fatal(err)
	}
	ac, err := repo.AcessoDoUsuario(base, actor, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !ac.Restrito || !ac.Pode(dom.Comercial, dom.IncluirAlterar) || !ac.Pode(dom.Fiscal, dom.Autorizar) || ac.Pode(dom.Financeiro, dom.Ler) {
		t.Fatalf("união dos perfis: %+v", ac)
	}
	if outra, _ := repo.AcessoDoUsuario(base, actor, b.ID); outra.Restrito {
		t.Fatal("na empresa B o usuário não tem perfil: segue só com o papel")
	}

	// Perfil inativo deixa de valer.
	fiscal.Ativo = false
	if err := repo.AtualizarPerfil(a.Ctx, fiscal, actor); err != nil {
		t.Fatal(err)
	}
	ac, _ = repo.AcessoDoUsuario(base, actor, a.ID)
	if ac.Pode(dom.Fiscal, dom.Autorizar) || !ac.Pode(dom.Comercial, dom.Ler) {
		t.Fatalf("perfil inativo não vale: %+v", ac)
	}
	// QA-110: inativar o ÚNICO perfil não pode devolver o acesso irrestrito.
	vendas.Ativo = false
	if err := repo.AtualizarPerfil(a.Ctx, vendas, actor); err != nil {
		t.Fatal(err)
	}
	if ac, _ = repo.AcessoDoUsuario(base, actor, a.ID); !ac.Restrito || ac.Pode(dom.Comercial, dom.Ler) || ac.Pode(dom.Financeiro, dom.Ler) {
		t.Fatalf("perfis inativados: o usuário fica restrito e sem permissão: %+v", ac)
	}
	vendas.Ativo = true
	if err := repo.AtualizarPerfil(a.Ctx, vendas, actor); err != nil {
		t.Fatal(err)
	}
	if err := repo.ExcluirPerfil(a.Ctx, vendas.ID); err == nil {
		t.Fatal("perfil em uso não pode ser excluído")
	}
	usuarios, err := repo.ListarUsuarios(a.Ctx)
	if err != nil || len(usuarios) == 0 {
		t.Fatalf("usuários da empresa: %v %v", usuarios, err)
	}
	achou := false
	for _, u := range usuarios {
		if u.UserID == actor && len(u.Perfis) == 2 {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("o usuário deveria aparecer com 2 perfis: %+v", usuarios)
	}
	if err := repo.DefinirPerfisDoUsuario(a.Ctx, actor, nil, actor); err != nil {
		t.Fatal(err)
	}
	if err := repo.ExcluirPerfil(a.Ctx, vendas.ID); err != nil {
		t.Fatalf("sem usuários o perfil pode ser excluído: %v", err)
	}
}

// Acesso por pessoa: permissões diretas somam aos perfis, telas restringem o
// menu, tudo por empresa; ADMIN não é restringido.
func TestAcessoPorPessoa(t *testing.T) {
	pool := testutil.Pool(t)
	base := context.Background()
	actor := testutil.Actor(t, pool)
	var chefe uuid.UUID
	if err := pool.QueryRow(base, `INSERT INTO users(id, name, email, password, role) VALUES (gen_random_uuid(), 'Chefe', $1, 'x', 'ADMIN') RETURNING id`,
		"chefe-"+uuid.NewString()[:8]+"@teste.local").Scan(&chefe); err != nil {
		t.Fatal(err)
	}
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		pool.Exec(base, `DELETE FROM acesso_perfis WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
		pool.Exec(base, `DELETE FROM user_enterprises WHERE user_id = $1`, chefe)
		pool.Exec(base, `DELETE FROM users WHERE id = $1`, chefe)
	})
	for _, e := range []testutil.Empresa{a, b} {
		if _, err := pool.Exec(base, `INSERT INTO user_enterprises(user_id, enterprise_id, role) VALUES ($1, $2, 'USER') ON CONFLICT DO NOTHING`, actor, e.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(base, `INSERT INTO user_enterprises(user_id, enterprise_id, role) VALUES ($1, $2, 'ADMIN')`, chefe, a.ID); err != nil {
		t.Fatal(err)
	}
	repo := acesso.New(pool)
	t.Cleanup(func() {
		pool.Exec(base, `DELETE FROM acesso_usuario_permissoes WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
		pool.Exec(base, `DELETE FROM acesso_usuario_telas WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})

	estoque, err := repo.CriarPerfil(a.Ctx, &dom.Perfil{Nome: "Estoque", Ativo: true, Permissoes: dom.Permissoes{dom.Estoque: {dom.Ler: true}}}, actor)
	if err != nil {
		t.Fatal(err)
	}
	quer := dom.AcessoDaPessoa{Perfis: []int64{estoque.ID}, Permissoes: dom.Permissoes{dom.Financeiro: {dom.Ler: true, dom.IncluirAlterar: true}},
		Telas: []string{"VFIN0200", "VPME0102ITE"}}
	if err := repo.DefinirAcessoDaPessoa(a.Ctx, actor, quer, actor); err != nil {
		t.Fatal(err)
	}
	ac, err := repo.AcessoDoUsuario(base, actor, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !ac.Restrito || !ac.Pode(dom.Estoque, dom.Ler) || !ac.Pode(dom.Financeiro, dom.IncluirAlterar) || ac.Pode(dom.Fiscal, dom.Ler) || len(ac.Telas) != 2 {
		t.Fatalf("perfil + diretas + telas: %+v", ac)
	}
	lido, err := repo.AcessoDaPessoa(a.Ctx, actor)
	if err != nil || len(lido.Perfis) != 1 || !lido.Permissoes.Pode(dom.Financeiro, dom.IncluirAlterar) || len(lido.Telas) != 2 {
		t.Fatalf("acesso da pessoa: %+v %v", lido, err)
	}
	// Empresa B: nada vaza, e B não liga o perfil de A.
	if outra, _ := repo.AcessoDoUsuario(base, actor, b.ID); outra.Restrito || len(outra.Telas) != 0 {
		t.Fatalf("o acesso de A valeu em B: %+v", outra)
	}
	if lidoB, _ := repo.AcessoDaPessoa(b.Ctx, actor); len(lidoB.Perfis)+len(lidoB.Telas) != 0 || len(lidoB.Permissoes) != 0 {
		t.Fatalf("B lê o acesso de A: %+v", lidoB)
	}
	if err := repo.DefinirAcessoDaPessoa(b.Ctx, actor, dom.AcessoDaPessoa{Perfis: []int64{estoque.ID}}, actor); err == nil {
		t.Fatal("B ligou o usuário ao perfil de A")
	}
	if _, err := repo.AcessoDaPessoa(b.Ctx, chefe); err == nil {
		t.Fatal("B leu usuário que não é dela")
	}
	// ADMIN não é restringido.
	if err := repo.DefinirAcessoDaPessoa(a.Ctx, chefe, quer, actor); err == nil {
		t.Fatal("restringiu o administrador")
	}
	usuarios, _ := repo.ListarUsuarios(a.Ctx)
	for _, u := range usuarios {
		if u.UserID == actor && (u.Diretas != 2 || u.Telas != 2) {
			t.Fatalf("contagem na lista: %+v", u)
		}
	}
	// Limpar tudo volta ao papel.
	if err := repo.DefinirAcessoDaPessoa(a.Ctx, actor, dom.AcessoDaPessoa{}, actor); err != nil {
		t.Fatal(err)
	}
	if ac, _ := repo.AcessoDoUsuario(base, actor, a.ID); ac.Restrito {
		t.Fatalf("sem nada definido, segue o papel: %+v", ac)
	}
	if _, err := dom.NovasTelas([]string{"VFIN0200", "drop table"}); err == nil {
		t.Fatal("tela inválida aceita")
	}
}
