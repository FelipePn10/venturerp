//go:build integration

package aprovacao_uc_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/aprovacao_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/aprovacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	aprovacaoRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/aprovacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

type efetivador struct{ feitos []int64 }

func (e *efetivador) Efetivar(_ context.Context, doc, _ int64) error {
	e.feitos = append(e.feitos, doc)
	return nil
}
func (e *efetivador) Reprovar(context.Context, int64, int64, string) error { return nil }

// Delegação: durante o período, o substituto aprova o que o titular aprovaria,
// em nome dele, com a segregação valendo para os dois; e tudo é da empresa.
func TestDelegacaoDeAprovacao(t *testing.T) {
	pool := testutil.Pool(t)
	base := context.Background()
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		ids := []int64{a.ID, b.ID}
		tx, err := pool.Begin(base)
		if err != nil {
			return
		}
		defer tx.Rollback(base)
		_, _ = tx.Exec(base, `ALTER TABLE aprovacao_eventos DISABLE TRIGGER trg_aprovacao_eventos_imutaveis`)
		_, _ = tx.Exec(base, `DELETE FROM aprovacao_eventos WHERE enterprise_id = ANY($1)`, ids)
		_, _ = tx.Exec(base, `ALTER TABLE aprovacao_eventos ENABLE TRIGGER trg_aprovacao_eventos_imutaveis`)
		_, _ = tx.Exec(base, `DELETE FROM aprovacao_delegacoes WHERE enterprise_id = ANY($1)`, ids)
		_, _ = tx.Exec(base, `DELETE FROM aprovacao_solicitacoes WHERE enterprise_id = ANY($1)`, ids)
		_, _ = tx.Exec(base, `DELETE FROM aprovacao_politicas WHERE enterprise_id = ANY($1)`, ids)
		_ = tx.Commit(base)
	})
	sufixo := testutil.UniqueCode()
	usuario := func(nome string, empresas ...testutil.Empresa) uuid.UUID {
		id := uuid.New()
		testutil.Exec(t, pool, `INSERT INTO users (id, name, email, password, role) VALUES ($1, $2, $3, 'x', 'USER')`,
			id, nome, fmt.Sprintf("deleg-%s-%d@teste.local", strings.ToLower(nome), sufixo))
		for _, e := range empresas {
			testutil.Exec(t, pool, `INSERT INTO user_enterprises(user_id, enterprise_id, role) VALUES ($1, $2, 'USER')`, id, e.ID)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(base, `DELETE FROM user_enterprises WHERE user_id = $1`, id)
			_, _ = pool.Exec(base, `DELETE FROM users WHERE id = $1`, id)
		})
		return id
	}
	titular := usuario("Titular", a, b)
	substituto := usuario("Substituto", a, b)
	solicitante := usuario("Solicitante", a)
	deFora := usuario("DeFora", b)
	ctx := func(e testutil.Empresa, u uuid.UUID, role string) context.Context {
		return context.WithValue(base, contextkey.UserKey, &security.AuthUser{ID: u.String(), Role: role, EnterpriseID: e.ID, EnterpriseCode: e.Code})
	}
	repo := aprovacaoRepo.New(pool)
	ef := &efetivador{}
	uc := &aprovacao_uc.UseCase{Repo: repo, Auth: &auth.AuthService{}}
	uc.Registrar(aprovacao.LiberacaoCredito, ef)
	if err := uc.SalvarPolitica(a.Ctx, string(aprovacao.LiberacaoCredito), aprovacao_uc.PoliticaDTO{Ativa: true, Segregacao: true,
		Niveis: []aprovacao_uc.NivelDTO{{UserID: ptr(titular.String())}}}); err != nil {
		t.Fatal(err)
	}
	doc := sufixo
	s, err := uc.Solicitar(ctx(a, solicitante, "USER"), aprovacao.LiberacaoCredito, doc, decimal.NewFromInt(900), "pedido acima do limite")
	if err != nil || s == nil {
		t.Fatalf("solicitação: %v", err)
	}
	daSub := ctx(a, substituto, "USER")
	if _, err := uc.Aprovar(daSub, s.ID, aprovacao_uc.DecisaoDTO{}); err == nil {
		t.Fatal("o substituto aprovou sem delegação")
	}

	// ── criação: regras e isolamento ──
	hoje := time.Now().In(time.FixedZone("BRT", -3*3600))
	dia := func(d int) string { return hoje.AddDate(0, 0, d).Format("2006-01-02") }
	if _, err := uc.CriarDelegacao(ctx(a, substituto, "USER"), aprovacao_uc.DelegacaoDTO{Titular: titular.String(), Substituto: solicitante.String(), Inicio: dia(0), Fim: dia(5)}); err == nil {
		t.Fatal("um USER delegou as aprovações de outra pessoa")
	}
	if _, err := uc.CriarDelegacao(ctx(a, titular, "USER"), aprovacao_uc.DelegacaoDTO{Substituto: deFora.String(), Inicio: dia(0), Fim: dia(5)}); err == nil ||
		!strings.Contains(err.Error(), "não é usuário ativo desta empresa") {
		t.Fatalf("substituto de outra empresa: %v", err)
	}
	// Duas gravações simultâneas do mesmo titular: só uma passa (gatilho com trava).
	var wg sync.WaitGroup
	erros := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, erros[i] = uc.CriarDelegacao(ctx(a, titular, "USER"), aprovacao_uc.DelegacaoDTO{Substituto: substituto.String(), Inicio: dia(-1 + i), Fim: dia(10), Motivo: ptr("férias")})
		}()
	}
	wg.Wait()
	if (erros[0] == nil) == (erros[1] == nil) {
		t.Fatalf("delegações cruzadas do mesmo titular: %v / %v", erros[0], erros[1])
	}
	if l, err := uc.ListarDelegacoes(ctx(b, titular, "USER")); err != nil || len(l) != 0 {
		t.Fatalf("a empresa B vê a delegação da A: %v %d", err, len(l))
	}
	l, err := uc.ListarDelegacoes(daSub)
	if err != nil || len(l) != 1 || l[0].Situacao != "VIGENTE" || l[0].PossoCancelar {
		t.Fatalf("delegação vista pelo substituto: %v %+v", err, l)
	}
	if err := uc.CancelarDelegacao(ctx(b, titular, "ADMIN"), l[0].ID); err == nil {
		t.Fatal("a empresa B cancelou a delegação da A pelo id")
	}

	// ── aprovação pelo substituto, em nome do titular ──
	if _, err := uc.Aprovar(ctx(b, substituto, "USER"), s.ID, aprovacao_uc.DecisaoDTO{}); err == nil {
		t.Fatal("o substituto aprovou pela empresa B")
	}
	lista, err := uc.ListarSolicitacoes(daSub, "PENDENTE")
	if err != nil {
		t.Fatal(err)
	}
	achou := false
	for _, x := range lista {
		if x.ID == s.ID {
			achou = x.PossoAprovar && x.ComoSubstitutoDe == "Titular"
		}
	}
	if !achou {
		t.Fatalf("a lista não mostra que o substituto pode aprovar: %+v", lista)
	}
	feita, err := uc.Aprovar(daSub, s.ID, aprovacao_uc.DecisaoDTO{Justificativa: "titular de férias"})
	if err != nil || feita.Status != "APROVADA" || len(ef.feitos) != 1 {
		t.Fatalf("aprovação do substituto: %v %+v", err, feita)
	}
	ultimo := feita.Eventos[len(feita.Eventos)-1]
	if ultimo.Ator != substituto.String() || ultimo.EmNomeDe == nil || *ultimo.EmNomeDe != "Titular" {
		t.Fatalf("histórico sem o titular: %+v", ultimo)
	}

	// ── segregação: o substituto não aprova o que ele mesmo pediu ──
	s2, err := uc.Solicitar(daSub, aprovacao.LiberacaoCredito, doc+1, decimal.NewFromInt(100), "pedido do substituto")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Aprovar(daSub, s2.ID, aprovacao_uc.DecisaoDTO{}); err == nil || !strings.Contains(err.Error(), "segregação") && !strings.Contains(err.Error(), "aprovador") {
		t.Fatalf("o substituto aprovou o próprio pedido: %v", err)
	}

	// ── cancelada, a delegação deixa de valer ──
	if err := uc.CancelarDelegacao(ctx(a, titular, "USER"), l[0].ID); err != nil {
		t.Fatal(err)
	}
	s3, _ := uc.Solicitar(ctx(a, solicitante, "USER"), aprovacao.LiberacaoCredito, doc+2, decimal.NewFromInt(100), "outro")
	if _, err := uc.Aprovar(daSub, s3.ID, aprovacao_uc.DecisaoDTO{}); err == nil {
		t.Fatal("o substituto aprovou com a delegação cancelada")
	}

	// ── QA-101: titular desligado ou sem login não aprova por procuração ──
	if _, err := uc.CriarDelegacao(ctx(a, titular, "USER"), aprovacao_uc.DelegacaoDTO{Substituto: substituto.String(), Inicio: dia(0), Fim: dia(5)}); err != nil {
		t.Fatal(err)
	}
	var func_ int64
	if err := pool.QueryRow(base, `INSERT INTO employees(code,name,created_by,enterprise_id,user_id,situation) VALUES($1,'TITULAR',$2,$3,$4,'INACTIVE') RETURNING id`,
		testutil.UniqueCode(), testutil.Actor(t, pool), a.ID, titular).Scan(&func_); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(base, `DELETE FROM employees WHERE id = $1`, func_) })
	if _, err := uc.Aprovar(daSub, s3.ID, aprovacao_uc.DecisaoDTO{}); err == nil {
		t.Fatal("o substituto aprovou em nome de titular desligado")
	}
	testutil.Exec(t, pool, `UPDATE employees SET situation = 'ACTIVE' WHERE id = $1`, func_)
	testutil.Exec(t, pool, `UPDATE users SET is_active = FALSE WHERE id = $1`, titular)
	if _, err := uc.Aprovar(daSub, s3.ID, aprovacao_uc.DecisaoDTO{}); err == nil {
		t.Fatal("o substituto aprovou em nome de titular com o login desativado")
	}
	testutil.Exec(t, pool, `UPDATE users SET is_active = TRUE WHERE id = $1`, titular)
	if _, err := uc.Aprovar(daSub, s3.ID, aprovacao_uc.DecisaoDTO{}); err != nil {
		t.Fatalf("titular ativo de novo: a delegação volta a valer: %v", err)
	}
	t.Log("✓ substituto aprova em nome do titular só no período, com segregação, e só na empresa")
}

func ptr[T any](v T) *T { return &v }
