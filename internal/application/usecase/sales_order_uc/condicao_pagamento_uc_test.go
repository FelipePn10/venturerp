package sales_order_uc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/aprovacao"
	custentity "github.com/FelipePn10/panossoerp/internal/domain/customer/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/sales_order/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/sales_order/repository"
)

type authCondicao struct{ fakeAuth }

func (authCondicao) UserID(context.Context) (uuid.UUID, error) { return uuid.New(), nil }

type capaFalsa struct {
	status      string
	bloqueado   bool
	atual       *int64
	gravada     *int64
	complemento string
}

func (c *capaFalsa) TravarCapa(context.Context, int64) (string, *int64, bool, error) {
	return c.status, c.atual, c.bloqueado, nil
}

func (c *capaFalsa) GravarCondicao(_ context.Context, _ int64, cond int64, _ uuid.UUID, complemento string) error {
	c.gravada, c.complemento = &cond, complemento
	return nil
}

type condicoesFalsas map[int64]*custentity.PaymentCondition

func (m condicoesFalsas) GetPaymentConditionByCode(_ context.Context, code int64) (*custentity.PaymentCondition, error) {
	if c, ok := m[code]; ok {
		return c, nil
	}
	return nil, fmt.Errorf("fetching payment condition %d: %w", code, pgx.ErrNoRows)
}

type creditoFalso struct {
	aprova  bool
	err     error
	chamado bool
}

func (c *creditoFalso) Check(context.Context, int64, repository.SalesOrderRepository) (bool, error) {
	c.chamado = true
	return c.aprova, c.err
}

type aprovacoesFalsas struct {
	pedidas  int
	falha    error
	pendente bool
}

func (a *aprovacoesFalsas) Solicitar(context.Context, aprovacao.Tipo, int64, decimal.Decimal, string) (*aprovacao.Solicitacao, error) {
	a.pedidas++
	return &aprovacao.Solicitacao{}, a.falha
}

func (a *aprovacoesFalsas) PendenteDoDocumento(context.Context, aprovacao.Tipo, int64) (*aprovacao.Solicitacao, error) {
	if a.pendente {
		return &aprovacao.Solicitacao{}, nil
	}
	return nil, nil
}

func i64(v int64) *int64 { return &v }

func novaTrocaDeCondicao(capa *capaFalsa, credito *creditoFalso, aprov *aprovacoesFalsas) *AlterarCondicaoPagamentoUseCase {
	return &AlterarCondicaoPagamentoUseCase{
		Repo: &fakeSORepo{order: &entity.SalesOrder{Code: 2}},
		Auth: authCondicao{fakeAuth{can: true}},
		Condicoes: condicoesFalsas{
			1: {Code: 1, Description: "1 parcela 30 dias", IsActive: true},
			5: {Code: 5, Description: "À vista", IsActive: true},
			9: {Code: 9, Description: "Antiga", IsActive: false},
		},
		Credito:    credito,
		Aprovacoes: aprov,
		Transacao: func(ctx context.Context, fn func(ConfirmacaoRepos) error) error {
			return fn(ConfirmacaoRepos{Pedidos: &fakeSORepo{}, Condicao: capa})
		},
	}
}

func ehValidacaoCom(t *testing.T, err error, trecho string) {
	t.Helper()
	var v *errorsuc.ValidationError
	if !errors.As(err, &v) || !strings.Contains(err.Error(), trecho) {
		t.Fatalf("queria validação com %q, veio %v", trecho, err)
	}
}

// Pedido confirmado sem condição (o caso da Usimac): a condição é gravada, o
// histórico diz de qual para qual, e o crédito é conferido de novo.
func TestTrocaDeCondicaoNoPedidoConfirmadoConfereOCredito(t *testing.T) {
	capa, cred := &capaFalsa{status: "P"}, &creditoFalso{aprova: true}
	res, err := novaTrocaDeCondicao(capa, cred, &aprovacoesFalsas{}).Execute(context.Background(), 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if capa.gravada == nil || *capa.gravada != 1 || !cred.chamado || res.BloqueadoPorCredito {
		t.Fatalf("gravada %v, crédito chamado %v, bloqueado %v", capa.gravada, cred.chamado, res.BloqueadoPorCredito)
	}
	if capa.complemento != "de nenhuma para 1 — 1 parcela 30 dias" {
		t.Fatalf("histórico: %q", capa.complemento)
	}
}

// A condição nova pode passar do limite: o pedido vai para a liberação de crédito.
func TestTrocaDeCondicaoQueBloqueiaPedeLiberacao(t *testing.T) {
	capa, aprov := &capaFalsa{status: "P", atual: i64(5)}, &aprovacoesFalsas{}
	res, err := novaTrocaDeCondicao(capa, &creditoFalso{aprova: false}, aprov).Execute(context.Background(), 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !res.BloqueadoPorCredito || aprov.pedidas != 1 {
		t.Fatalf("bloqueado %v, liberações pedidas %d", res.BloqueadoPorCredito, aprov.pedidas)
	}
	if capa.complemento != "de 5 — À vista para 1 — 1 parcela 30 dias" {
		t.Fatalf("histórico: %q", capa.complemento)
	}
}

// A liberação que não abre depois do commit explica o caminho que resta.
func TestTrocaDeCondicaoComLiberacaoQueFalhaIndicaODesbloqueio(t *testing.T) {
	aprov := &aprovacoesFalsas{falha: errors.New("banco fora")}
	_, err := novaTrocaDeCondicao(&capaFalsa{status: "P"}, &creditoFalso{aprova: false}, aprov).Execute(context.Background(), 2, 1)
	ehValidacaoCom(t, err, "botão Desbloquear")
}

// Falha na análise desfaz a troca (o erro volta para a transação).
func TestTrocaDeCondicaoSemAnaliseNaoGrava(t *testing.T) {
	_, err := novaTrocaDeCondicao(&capaFalsa{status: "P"}, &creditoFalso{err: errors.New("banco fora")}, &aprovacoesFalsas{}).Execute(context.Background(), 2, 1)
	ehValidacaoCom(t, err, "a condição não foi trocada")
}

// Rascunho e pedido em análise não passam pela análise agora: ela vem na
// confirmação ou na liberação.
func TestTrocaDeCondicaoNoRascunhoNaoAnalisa(t *testing.T) {
	for _, status := range []string{"R", "A"} {
		capa, cred := &capaFalsa{status: status}, &creditoFalso{}
		if _, err := novaTrocaDeCondicao(capa, cred, &aprovacoesFalsas{}).Execute(context.Background(), 2, 1); err != nil {
			t.Fatal(status, err)
		}
		if capa.gravada == nil || cred.chamado {
			t.Fatalf("%s: gravada %v, crédito chamado %v", status, capa.gravada, cred.chamado)
		}
	}
}

// Retentativa depois de a liberação falhar (Codex #323): o pedido ficou
// bloqueado sem aprovação pendente. Gravar a MESMA condição refaz a análise e
// abre a liberação que faltou, sem gravar a condição nem o histórico de novo.
func TestRetentativaDaMesmaCondicaoReabreALiberacao(t *testing.T) {
	capa, cred, aprov := &capaFalsa{status: "P", bloqueado: true, atual: i64(1)}, &creditoFalso{aprova: false}, &aprovacoesFalsas{}
	res, err := novaTrocaDeCondicao(capa, cred, aprov).Execute(context.Background(), 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if capa.gravada != nil || !cred.chamado || !res.BloqueadoPorCredito || aprov.pedidas != 1 {
		t.Fatalf("gravada %v, crédito chamado %v, bloqueado %v, liberações %d", capa.gravada, cred.chamado, res.BloqueadoPorCredito, aprov.pedidas)
	}
}

// Bloqueado sem liberação e o crédito agora aprova (ex.: bloqueio manual):
// nada é pedido, o pedido segue bloqueado para o Desbloquear.
func TestRetentativaComCreditoAprovadoNaoPedeLiberacao(t *testing.T) {
	capa, aprov := &capaFalsa{status: "P", bloqueado: true, atual: i64(1)}, &aprovacoesFalsas{}
	res, err := novaTrocaDeCondicao(capa, &creditoFalso{aprova: true}, aprov).Execute(context.Background(), 2, 1)
	if err != nil || res.BloqueadoPorCredito || aprov.pedidas != 0 {
		t.Fatalf("err %v, bloqueado %v, liberações %d", err, res.BloqueadoPorCredito, aprov.pedidas)
	}
}

// Pedido já bloqueado com liberação pendente: grava a condição e deixa a
// liberação pendente decidir, sem abrir outra solicitação.
func TestTrocaDeCondicaoNoPedidoBloqueadoNaoReabreLiberacao(t *testing.T) {
	capa, cred, aprov := &capaFalsa{status: "P", bloqueado: true}, &creditoFalso{}, &aprovacoesFalsas{pendente: true}
	if _, err := novaTrocaDeCondicao(capa, cred, aprov).Execute(context.Background(), 2, 1); err != nil {
		t.Fatal(err)
	}
	if capa.gravada == nil || cred.chamado || aprov.pedidas != 0 {
		t.Fatalf("gravada %v, crédito chamado %v, liberações %d", capa.gravada, cred.chamado, aprov.pedidas)
	}
}

func TestTrocaDeCondicaoRecusas(t *testing.T) {
	casos := []struct {
		nome, status, trecho string
		cond                 int64
	}{
		{"faturado", "F", "já foi faturado", 1},
		{"cancelado", "CANCELLED", "está cancelado", 1},
		{"inexistente", "P", "a condição de pagamento 77 não existe", 77},
		{"inativa", "P", "está inativa", 9},
		{"sem condição", "P", "escolha a condição", 0},
	}
	for _, c := range casos {
		capa := &capaFalsa{status: c.status}
		_, err := novaTrocaDeCondicao(capa, &creditoFalso{aprova: true}, &aprovacoesFalsas{}).Execute(context.Background(), 2, c.cond)
		ehValidacaoCom(t, err, c.trecho)
		if capa.gravada != nil {
			t.Fatalf("%s: gravou mesmo recusando", c.nome)
		}
	}
}

// A mesma condição não grava nem reanalisa.
func TestTrocaDeCondicaoIgualNaoFazNada(t *testing.T) {
	capa, cred := &capaFalsa{status: "P", atual: i64(1)}, &creditoFalso{}
	if _, err := novaTrocaDeCondicao(capa, cred, &aprovacoesFalsas{}).Execute(context.Background(), 2, 1); err != nil {
		t.Fatal(err)
	}
	if capa.gravada != nil || cred.chamado {
		t.Fatal("trocou pela mesma condição")
	}
}

func TestTrocaDeCondicaoSemPermissao(t *testing.T) {
	uc := novaTrocaDeCondicao(&capaFalsa{status: "P"}, &creditoFalso{}, &aprovacoesFalsas{})
	uc.Auth = authCondicao{fakeAuth{can: false}}
	if _, err := uc.Execute(context.Background(), 2, 1); !errors.Is(err, errorsuc.ErrUnauthorized) {
		t.Fatalf("sem permissão: %v", err)
	}
}
