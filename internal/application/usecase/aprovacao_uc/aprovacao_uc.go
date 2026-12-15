// Package aprovacao_uc é o motor de aprovação: os módulos pedem aprovação de um
// documento (Solicitar), os aprovadores aprovam ou reprovam nível a nível e,
// no último nível, o efetivador do tipo aplica o resultado no documento.
package aprovacao_uc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/aprovacao"
)

type UseCase struct {
	Repo         aprovacao.Repository
	Auth         ports.AuthService
	Efetivadores map[aprovacao.Tipo]aprovacao.Efetivador
}

// Registrar liga o efetivador de um tipo (feito na montagem da aplicação).
func (uc *UseCase) Registrar(t aprovacao.Tipo, e aprovacao.Efetivador) {
	if uc.Efetivadores == nil {
		uc.Efetivadores = map[aprovacao.Tipo]aprovacao.Efetivador{}
	}
	uc.Efetivadores[t] = e
}

// ─── DTOs ─────────────────────────────────────────────────────────────────────

type NivelDTO struct {
	ValorAte *decimal.Decimal `json:"valor_ate"`
	PerfilID *int64           `json:"perfil_id,omitempty"`
	UserID   *string          `json:"user_id,omitempty"`
	// Gestor: aprova o gestor de quem pediu; o perfil, se houver, é o substituto.
	Gestor bool `json:"gestor"`
}

type PoliticaDTO struct {
	Descricao  *string    `json:"descricao,omitempty"`
	Ativa      bool       `json:"ativa"`
	Segregacao bool       `json:"segregacao"`
	Niveis     []NivelDTO `json:"niveis"`
}

type NivelResponse struct {
	Ordem    int              `json:"ordem"`
	ValorAte *decimal.Decimal `json:"valor_ate"`
	PerfilID *int64           `json:"perfil_id,omitempty"`
	UserID   *string          `json:"user_id,omitempty"`
	Gestor   bool             `json:"gestor"`
}

type PoliticaResponse struct {
	Tipo       string          `json:"tipo"`
	Nome       string          `json:"nome"`
	Existe     bool            `json:"existe"`
	Descricao  *string         `json:"descricao,omitempty"`
	Ativa      bool            `json:"ativa"`
	Segregacao bool            `json:"segregacao"`
	Niveis     []NivelResponse `json:"niveis"`
	UpdatedAt  *string         `json:"updated_at,omitempty"`
}

type EventoResponse struct {
	Evento   string `json:"evento"`
	Nivel    *int   `json:"nivel,omitempty"`
	Ator     string `json:"ator"`
	AtorNome string `json:"ator_nome"`
	// Decidiu como substituto, em nome deste aprovador.
	EmNomeDe      *string `json:"em_nome_de,omitempty"`
	Justificativa *string `json:"justificativa,omitempty"`
	CreatedAt     string  `json:"created_at"`
}

type SolicitacaoResponse struct {
	ID              int64           `json:"id"`
	Tipo            string          `json:"tipo"`
	TipoNome        string          `json:"tipo_nome"`
	DocumentoCodigo int64           `json:"documento_codigo"`
	Valor           decimal.Decimal `json:"valor"`
	Descricao       string          `json:"descricao"`
	Solicitante     string          `json:"solicitante"`
	SolicitanteNome string          `json:"solicitante_nome"`
	Status          string          `json:"status"`
	NiveisExigidos  int             `json:"niveis_exigidos"`
	NivelAtual      int             `json:"nivel_atual"`
	PossoAprovar    bool            `json:"posso_aprovar"`
	// Posso aprovar como substituto (delegação) de:
	ComoSubstitutoDe string           `json:"como_substituto_de,omitempty"`
	MotivoBloqueio   string           `json:"motivo_bloqueio,omitempty"`
	CreatedAt        string           `json:"created_at"`
	ConcluidaAt      *string          `json:"concluida_at,omitempty"`
	Eventos          []EventoResponse `json:"eventos,omitempty"`
}

type DecisaoDTO struct {
	Justificativa string `json:"justificativa"`
}

func nomeDoTipo(t aprovacao.Tipo) string {
	for _, x := range aprovacao.Tipos {
		if x.Tipo == t {
			return x.Nome
		}
	}
	return string(t)
}

// ─── solicitar (usado pelos módulos) ──────────────────────────────────────────

// Solicitar abre a aprovação do documento quando a empresa tem política ativa
// para o tipo. Sem política devolve nil — o módulo segue como antes. Documento
// com pendente devolve a pendente (não duplica).
func (uc *UseCase) Solicitar(ctx context.Context, t aprovacao.Tipo, documento int64, valor decimal.Decimal, descricao string) (*aprovacao.Solicitacao, error) {
	p, err := uc.Repo.PoliticaAtiva(ctx, t)
	if err != nil || p == nil {
		return nil, err
	}
	solicitante, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	if valor.IsNegative() {
		valor = decimal.Zero
	}
	s := &aprovacao.Solicitacao{PoliticaID: p.ID, Tipo: t, DocumentoCodigo: documento, Valor: valor.Round(2),
		Descricao: strings.TrimSpace(descricao), Solicitante: solicitante, NiveisExigidos: p.NiveisExigidos(valor)}
	if s.Descricao == "" {
		s.Descricao = nomeDoTipo(t)
	}
	criada, _, err := uc.Repo.CriarSolicitacao(ctx, s)
	return criada, err
}

// TemPoliticaAtiva: há política de aprovação ativa para o tipo (sem ela,
// Solicitar não abre nada e ninguém aprovaria).
func (uc *UseCase) TemPoliticaAtiva(ctx context.Context, t aprovacao.Tipo) (bool, error) {
	p, err := uc.Repo.PoliticaAtiva(ctx, t)
	return p != nil, err
}

// AprovadaDoDocumento devolve a última solicitação aprovada do documento.
func (uc *UseCase) AprovadaDoDocumento(ctx context.Context, t aprovacao.Tipo, documento int64) (*aprovacao.Solicitacao, error) {
	return uc.Repo.AprovadaDoDocumento(ctx, t, documento)
}

// PendenteDoDocumento devolve a solicitação pendente do documento, se houver.
func (uc *UseCase) PendenteDoDocumento(ctx context.Context, t aprovacao.Tipo, documento int64) (*aprovacao.Solicitacao, error) {
	return uc.Repo.PendenteDoDocumento(ctx, t, documento)
}

// ─── políticas ────────────────────────────────────────────────────────────────

func (uc *UseCase) ListarPoliticas(ctx context.Context) ([]PoliticaResponse, error) {
	existentes, err := uc.Repo.ListarPoliticas(ctx)
	if err != nil {
		return nil, err
	}
	porTipo := map[aprovacao.Tipo]aprovacao.Politica{}
	for _, p := range existentes {
		porTipo[p.Tipo] = p
	}
	out := []PoliticaResponse{}
	for _, t := range aprovacao.Tipos {
		r := PoliticaResponse{Tipo: string(t.Tipo), Nome: t.Nome, Segregacao: true, Niveis: []NivelResponse{}}
		if p, ok := porTipo[t.Tipo]; ok {
			r.Existe, r.Descricao, r.Ativa, r.Segregacao = true, p.Descricao, p.Ativa, p.Segregacao
			em := p.UpdatedAt.Format(time.RFC3339)
			r.UpdatedAt = &em
			for _, n := range p.Niveis {
				nr := NivelResponse{Ordem: n.Ordem, PerfilID: n.PerfilID, Gestor: n.Gestor}
				if n.ValorAte != nil {
					v := n.ValorAte.Round(2)
					nr.ValorAte = &v
				}
				if n.UserID != nil {
					u := n.UserID.String()
					nr.UserID = &u
				}
				r.Niveis = append(r.Niveis, nr)
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func (uc *UseCase) SalvarPolitica(ctx context.Context, tipo string, dto PoliticaDTO) error {
	p := &aprovacao.Politica{Tipo: aprovacao.Tipo(tipo), Descricao: dto.Descricao, Ativa: dto.Ativa, Segregacao: dto.Segregacao}
	for _, n := range dto.Niveis {
		nivel := aprovacao.Nivel{ValorAte: n.ValorAte, PerfilID: n.PerfilID, Gestor: n.Gestor}
		if n.UserID != nil && strings.TrimSpace(*n.UserID) != "" {
			u, err := uuid.Parse(strings.TrimSpace(*n.UserID))
			if err != nil {
				return errorsuc.NewValidationError("usuário aprovador inválido")
			}
			nivel.UserID = &u
		}
		p.Niveis = append(p.Niveis, nivel)
	}
	if err := p.Validar(); err != nil {
		return err
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return err
	}
	return uc.Repo.SalvarPolitica(ctx, p, actor)
}

// ─── solicitações ─────────────────────────────────────────────────────────────

// cache da conferência: políticas e delegações do ator lidas uma vez por chamada.
type cache struct {
	politicas  map[int64]*aprovacao.Politica
	delegacoes []aprovacao.Delegacao
	lidas      bool
}

func novoCache() *cache { return &cache{politicas: map[int64]*aprovacao.Politica{}} }

func (uc *UseCase) resposta(ctx context.Context, s aprovacao.Solicitacao, ator uuid.UUID, c *cache) SolicitacaoResponse {
	r := SolicitacaoResponse{ID: s.ID, Tipo: string(s.Tipo), TipoNome: nomeDoTipo(s.Tipo), DocumentoCodigo: s.DocumentoCodigo,
		Valor: s.Valor.Round(2), Descricao: s.Descricao, Solicitante: s.Solicitante.String(), SolicitanteNome: s.SolicitanteNome,
		Status: string(s.Status), NiveisExigidos: s.NiveisExigidos, NivelAtual: s.NivelAtual, CreatedAt: s.CreatedAt.Format(time.RFC3339)}
	if s.ConcluidaAt != nil {
		c := s.ConcluidaAt.Format(time.RFC3339)
		r.ConcluidaAt = &c
	}
	for _, e := range s.Eventos {
		ev := EventoResponse{Evento: e.Evento, Nivel: e.Nivel, Ator: e.Ator.String(), AtorNome: e.AtorNome,
			Justificativa: e.Justificativa, CreatedAt: e.CreatedAt.Format(time.RFC3339)}
		if e.EmNomeDe != nil {
			n := e.EmNomeDeNome
			ev.EmNomeDe = &n
		}
		r.Eventos = append(r.Eventos, ev)
	}
	if s.Status == aprovacao.Pendente {
		if del, err := uc.conferir(ctx, s, ator, c); err != nil {
			r.MotivoBloqueio = err.Error()
		} else {
			r.PossoAprovar = true
			if del != nil {
				r.ComoSubstitutoDe = del.TitularNome
			}
		}
	}
	return r
}

func (uc *UseCase) politicaDe(ctx context.Context, id int64, cache map[int64]*aprovacao.Politica) (*aprovacao.Politica, error) {
	if p, ok := cache[id]; ok {
		return p, nil
	}
	p, err := uc.Repo.PoliticaPorID(ctx, id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errorsuc.NewNotFoundError("a política desta solicitação não existe mais")
	}
	cache[id] = p
	return p, nil
}

// conferir decide se o ator aprova o nível atual: por si ou, se não, como
// substituto de um titular que delegou a ele (delegação vigente hoje). Devolve
// a delegação usada (nil = por si).
func (uc *UseCase) conferir(ctx context.Context, s aprovacao.Solicitacao, ator uuid.UUID, c *cache) (*aprovacao.Delegacao, error) {
	p, err := uc.politicaDe(ctx, s.PoliticaID, c.politicas)
	if err != nil {
		return nil, err
	}
	n, temNivel := p.Nivel(s.NivelAtual)
	var gestor *uuid.UUID
	if temNivel && n.Gestor {
		if gestor, err = uc.Repo.GestorDoUsuario(ctx, s.Solicitante); err != nil {
			return nil, err
		}
	}
	temPerfil := func(u uuid.UUID) (bool, error) {
		if !temNivel || n.PerfilID == nil {
			return false, nil
		}
		return uc.Repo.UsuarioTemPerfil(ctx, u, *n.PerfilID)
	}
	tem, err := temPerfil(ator)
	if err != nil {
		return nil, err
	}
	direto := aprovacao.ConferirAprovador(*p, s, ator, tem, gestor)
	if direto == nil || s.Status != aprovacao.Pendente || !temNivel {
		return nil, direto
	}
	if !c.lidas {
		hoje, err := uc.Repo.Hoje(ctx)
		if err != nil {
			return nil, err
		}
		if c.delegacoes, err = uc.Repo.DelegacoesAtivas(ctx, ator, hoje); err != nil {
			return nil, err
		}
		c.lidas = true
	}
	for i := range c.delegacoes {
		d := &c.delegacoes[i]
		tem, err := temPerfil(d.Titular)
		if err != nil {
			return nil, err
		}
		if aprovacao.ConferirDelegado(*p, s, ator, d.Titular, tem, gestor) == nil {
			return d, nil
		}
	}
	return nil, direto
}

func (uc *UseCase) ListarSolicitacoes(ctx context.Context, status string) ([]SolicitacaoResponse, error) {
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	st := aprovacao.Status(strings.ToUpper(strings.TrimSpace(status)))
	if st != "" && st != aprovacao.Pendente && st != aprovacao.Aprovada && st != aprovacao.Reprovada && st != aprovacao.Cancelada {
		return nil, errorsuc.NewValidationError("situação inválida: use PENDENTE, APROVADA, REPROVADA ou CANCELADA")
	}
	lista, err := uc.Repo.ListarSolicitacoes(ctx, st, 300)
	if err != nil {
		return nil, err
	}
	c := novoCache()
	out := make([]SolicitacaoResponse, 0, len(lista))
	for _, s := range lista {
		// A lista não traz o histórico; quem já aprovou importa para a segregação.
		if s.Status == aprovacao.Pendente && s.NivelAtual > 1 {
			if completa, err := uc.Repo.BuscarSolicitacao(ctx, s.ID); err == nil {
				s.Eventos = completa.Eventos
			}
		}
		r := uc.resposta(ctx, s, ator, c)
		r.Eventos = nil
		out = append(out, r)
	}
	return out, nil
}

func (uc *UseCase) Obter(ctx context.Context, id int64) (*SolicitacaoResponse, error) {
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	s, err := uc.Repo.BuscarSolicitacao(ctx, id)
	if err != nil {
		return nil, err
	}
	r := uc.resposta(ctx, *s, ator, novoCache())
	return &r, nil
}

func (uc *UseCase) Aprovar(ctx context.Context, id int64, dto DecisaoDTO) (*SolicitacaoResponse, error) {
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	s, err := uc.Repo.BuscarSolicitacao(ctx, id)
	if err != nil {
		return nil, err
	}
	del, err := uc.conferir(ctx, *s, ator, novoCache())
	if err != nil {
		return nil, err
	}
	concluir := s.NivelAtual >= s.NiveisExigidos
	if concluir {
		// Efetiva ANTES de concluir: se o documento não puder ser liberado, a
		// aprovação continua pendente e o erro aparece para o aprovador.
		e, ok := uc.Efetivadores[s.Tipo]
		if !ok {
			return nil, fmt.Errorf("tipo de aprovação %s sem efetivador configurado", s.Tipo)
		}
		if err := e.Efetivar(ctx, s.DocumentoCodigo, s.ID); err != nil {
			return nil, err
		}
	}
	var just *string
	if j := strings.TrimSpace(dto.Justificativa); j != "" {
		just = &j
	}
	if err := uc.Repo.RegistrarAprovacaoDeNivel(ctx, id, s.NivelAtual, concluir, ator, just, del); err != nil {
		return nil, err
	}
	return uc.Obter(ctx, id)
}

func (uc *UseCase) Reprovar(ctx context.Context, id int64, dto DecisaoDTO) (*SolicitacaoResponse, error) {
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	just := strings.TrimSpace(dto.Justificativa)
	if len([]rune(just)) < 5 {
		return nil, errorsuc.NewValidationError("informe a justificativa da reprovação")
	}
	s, err := uc.Repo.BuscarSolicitacao(ctx, id)
	if err != nil {
		return nil, err
	}
	del, err := uc.conferir(ctx, *s, ator, novoCache())
	if err != nil {
		return nil, err
	}
	if err := uc.Repo.RegistrarReprovacao(ctx, id, s.NivelAtual, ator, just, del); err != nil {
		return nil, err
	}
	if e, ok := uc.Efetivadores[s.Tipo]; ok {
		if err := e.Reprovar(ctx, s.DocumentoCodigo, s.ID, just); err != nil {
			return nil, err
		}
	}
	return uc.Obter(ctx, id)
}

// ─── delegações ───────────────────────────────────────────────────────────────

type DelegacaoDTO struct {
	// Titular vazio = quem está logado. Delegar por outra pessoa é do ADMIN.
	Titular    string  `json:"titular"`
	Substituto string  `json:"substituto"`
	Inicio     string  `json:"inicio"`
	Fim        string  `json:"fim"`
	Motivo     *string `json:"motivo,omitempty"`
}

type DelegacaoResponse struct {
	ID             int64   `json:"id"`
	Titular        string  `json:"titular"`
	TitularNome    string  `json:"titular_nome"`
	Substituto     string  `json:"substituto"`
	SubstitutoNome string  `json:"substituto_nome"`
	Inicio         string  `json:"inicio"`
	Fim            string  `json:"fim"`
	Motivo         *string `json:"motivo,omitempty"`
	PelaAusencia   bool    `json:"pela_ausencia"`
	Situacao       string  `json:"situacao"` // VIGENTE, PROGRAMADA, ENCERRADA, CANCELADA
	PossoCancelar  bool    `json:"posso_cancelar"`
}

func (uc *UseCase) admin(ctx context.Context) bool {
	a, ok := uc.Auth.(interface{ IsAdmin(context.Context) bool })
	return ok && a.IsAdmin(ctx)
}

func (uc *UseCase) respostaDelegacao(d aprovacao.Delegacao, hoje time.Time, ator uuid.UUID, admin bool) DelegacaoResponse {
	r := DelegacaoResponse{ID: d.ID, Titular: d.Titular.String(), TitularNome: d.TitularNome, Substituto: d.Substituto.String(),
		SubstitutoNome: d.SubstitutoNome, Inicio: d.Inicio.Format("2006-01-02"), Fim: d.Fim.Format("2006-01-02"), Motivo: d.Motivo,
		PelaAusencia: d.AusenciaID != nil}
	switch {
	case d.CanceladaAt != nil:
		r.Situacao = "CANCELADA"
	case d.Fim.Before(hoje):
		r.Situacao = "ENCERRADA"
	case d.Inicio.After(hoje):
		r.Situacao = "PROGRAMADA"
	default:
		r.Situacao = "VIGENTE"
	}
	r.PossoCancelar = d.CanceladaAt == nil && !d.Fim.Before(hoje) && (admin || d.Titular == ator || d.CriadaPor == ator)
	return r
}

// ListarDelegacoes: o ADMIN vê as da empresa; os demais, as suas (como
// titular ou substituto).
func (uc *UseCase) ListarDelegacoes(ctx context.Context) ([]DelegacaoResponse, error) {
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	admin := uc.admin(ctx)
	var filtro *uuid.UUID
	if !admin {
		filtro = &ator
	}
	l, err := uc.Repo.ListarDelegacoes(ctx, filtro)
	if err != nil {
		return nil, err
	}
	hoje, err := uc.Repo.Hoje(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DelegacaoResponse, 0, len(l))
	for _, d := range l {
		out = append(out, uc.respostaDelegacao(d, hoje, ator, admin))
	}
	return out, nil
}

func (uc *UseCase) CriarDelegacao(ctx context.Context, dto DelegacaoDTO) (*DelegacaoResponse, error) {
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	admin := uc.admin(ctx)
	d := aprovacao.Delegacao{Titular: ator, Motivo: dto.Motivo, CriadaPor: ator}
	if t := strings.TrimSpace(dto.Titular); t != "" {
		if d.Titular, err = uuid.Parse(t); err != nil {
			return nil, errorsuc.NewValidationError("aprovador titular inválido")
		}
	}
	if d.Titular != ator && !admin {
		return nil, fmt.Errorf("%w: só o administrador delega as aprovações de outra pessoa", errorsuc.ErrUnauthorized)
	}
	if d.Substituto, err = uuid.Parse(strings.TrimSpace(dto.Substituto)); err != nil {
		return nil, errorsuc.NewValidationError("informe o substituto")
	}
	for _, x := range []struct {
		v string
		d *time.Time
	}{{dto.Inicio, &d.Inicio}, {dto.Fim, &d.Fim}} {
		if *x.d, err = time.Parse("2006-01-02", strings.TrimSpace(x.v)); err != nil {
			return nil, errorsuc.NewValidationError("informe o início e o fim da delegação (AAAA-MM-DD)")
		}
	}
	hoje, err := uc.Repo.Hoje(ctx)
	if err != nil {
		return nil, err
	}
	if err := d.Validar(hoje); err != nil {
		return nil, err
	}
	if err := uc.Repo.CriarDelegacao(ctx, &d); err != nil {
		return nil, err
	}
	criada, err := uc.Repo.BuscarDelegacao(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	r := uc.respostaDelegacao(*criada, hoje, ator, admin)
	return &r, nil
}

// CancelarDelegacao: o ADMIN, o titular ou quem criou.
func (uc *UseCase) CancelarDelegacao(ctx context.Context, id int64) error {
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return err
	}
	d, err := uc.Repo.BuscarDelegacao(ctx, id)
	if err != nil {
		return err
	}
	if !uc.admin(ctx) && d.Titular != ator && d.CriadaPor != ator {
		return fmt.Errorf("%w: só o titular, quem criou a delegação ou o administrador a cancela", errorsuc.ErrUnauthorized)
	}
	return uc.Repo.CancelarDelegacao(ctx, id, ator)
}

type UsuarioResponse struct {
	UserID string `json:"user_id"`
	Nome   string `json:"nome"`
}

// Usuarios: quem pode ser escolhido como substituto (usuários ativos da empresa).
func (uc *UseCase) Usuarios(ctx context.Context) ([]UsuarioResponse, error) {
	l, err := uc.Repo.Usuarios(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]UsuarioResponse, 0, len(l))
	for _, u := range l {
		out = append(out, UsuarioResponse{UserID: u.ID.String(), Nome: u.Nome})
	}
	return out, nil
}
