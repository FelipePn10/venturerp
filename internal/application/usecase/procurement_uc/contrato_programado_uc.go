package procurement_uc

import (
	"context"
	"errors"
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/contrato"
)

// ContratoProgramadoRepo guarda a programação dos contratos, as liberações e o
// histórico. Tudo na empresa da sessão.
type ContratoProgramadoRepo interface {
	HojeDaEmpresa(ctx context.Context) (time.Time, error)
	// DiasUteis lê o calendário industrial da empresa entre as datas; dia sem
	// cadastro no calendário vale como útil de segunda a sexta.
	DiasUteis(ctx context.Context, de, ate time.Time) (func(time.Time) bool, error)
	Contrato(ctx context.Context, id int64) (*contrato.Programado, error)
	SalvarTermos(ctx context.Context, id int64, t contrato.Termos, almox *int64, porLiberacao map[int64]decimal.Decimal, ator uuid.UUID) error
	MarcarNaoRenovar(ctx context.Context, id int64, nao bool, ator uuid.UUID) error
	// Programados: contratos ativos com programação salva (ou só um, se apenas > 0).
	Programados(ctx context.Context, apenas int64) ([]*contrato.Programado, error)
	Renovar(ctx context.Context, id int64, de, para time.Time, prazoMeses int) error
	Vencido(ctx context.Context, id int64, fim time.Time) error
	ValoresDoIndice(ctx context.Context, indice string, de, ate time.Time) (map[string]decimal.Decimal, error)
	AplicarReajuste(ctx context.Context, r contrato.Reajuste) error
	AguardandoIndice(ctx context.Context, id int64, data time.Time, indice string, mensagem string) error
	// ReservarLiberacao: nova (ou nova tentativa de uma que falhou) devolve o id
	// e Gerar; já gerada devolve Pronta; a que falhou há menos de um dia (sem
	// forcar) ou está sendo gerada agora devolve Esperar; a interrompida há mais
	// de meia hora é recuperada (Pronta, se o documento saiu; senão Gerar).
	ReservarLiberacao(ctx context.Context, id int64, competencia, data time.Time, tipo string, forcar bool) (int64, Reserva, error)
	ConcluirLiberacao(ctx context.Context, liberacao int64, pedido, titulo *int64, valor decimal.Decimal) error
	FalhaNaLiberacao(ctx context.Context, liberacao int64, mensagem string) error
	AvancarCompetencia(ctx context.Context, id int64, proxima time.Time) error
	Liberacoes(ctx context.Context, id int64) ([]contrato.LiberacaoGravada, error)
	Eventos(ctx context.Context, id int64) ([]contrato.Evento, error)
	PlanoDoFornecedor(ctx context.Context, fornecedor int64) (*int64, error)
}

// Reserva é o que fazer com a liberação de uma competência.
type Reserva int

const (
	// Gerar: a liberação é nova (ou é a nova tentativa de uma que falhou).
	Gerar Reserva = iota
	// Pronta: o documento já saiu.
	Pronta
	// Esperar: falhou há pouco; a nova tentativa automática é no dia seguinte.
	Esperar
)

// GeradorDePedidoDoContrato cria e aprova o pedido de compra da liberação.
type GeradorDePedidoDoContrato interface {
	PedidoDoContrato(ctx context.Context, l contrato.Liberacao) (int64, error)
}

// GeradorDeTituloDoContrato lança o título a pagar da liberação do serviço.
type GeradorDeTituloDoContrato interface {
	TituloDoContrato(ctx context.Context, l contrato.Liberacao) (int64, error)
}

// ContratoProgramadoUseCase executa o que o contrato combinou: na data
// (no dia útil do calendário industrial) gera o pedido aprovado ou o título;
// no fim da vigência renova sozinho (se não foi denunciado); no aniversário
// reajusta os preços pelo índice acumulado.
type ContratoProgramadoUseCase struct {
	Repo    ContratoProgramadoRepo
	Auth    ports.AuthService
	Pedidos GeradorDePedidoDoContrato
	Titulos GeradorDeTituloDoContrato
	// Sessao põe o responsável do contrato na sessão: os documentos gerados
	// saem em nome dele. Sem ela, vale a sessão de quem chamou.
	Sessao func(ctx context.Context, usuario uuid.UUID) context.Context
	// Hoje é o dia da empresa (fuso dela). Sem ele, o do banco.
	Hoje func(ctx context.Context) (time.Time, error)
	// Areas confere a permissão de aprovar em Suprimentos para mudar os termos
	// do contrato em vigor. Nil não confere (só a trava da rota).
	Areas PermissaoDeArea
}

const formatoDia = "2006-01-02"

func diaTexto(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(formatoDia)
	return &s
}

func (uc *ContratoProgramadoUseCase) hoje(ctx context.Context) (time.Time, error) {
	if uc.Hoje != nil {
		return uc.Hoje(ctx)
	}
	return uc.Repo.HojeDaEmpresa(ctx)
}

// lerCompetencia aceita "AAAA-MM" ou uma data; devolve o 1º dia do mês.
func lerCompetencia(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if len(s) == 7 {
		s += "-01"
	}
	d, err := time.Parse(formatoDia, s)
	if err != nil {
		return time.Time{}, errorsuc.NewValidationError(fmt.Sprintf("competência %q inválida: use AAAA-MM", s))
	}
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC), nil
}

// SalvarTermos grava a programação do contrato.
func (uc *ContratoProgramadoUseCase) SalvarTermos(ctx context.Context, id int64, dto request.SupplierContractTermsDTO) (*response.SupplierContractTermsResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	c, err := uc.Repo.Contrato(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.Status == "CLOSED" || c.Status == "CANCELLED" {
		return nil, errorsuc.NewValidationError("contrato encerrado ou cancelado não tem programação")
	}
	// Em vigor (ativo ou suspenso), os termos mudam o preço e o que o contrato
	// gera sozinho: é de quem aprova, como a ativação.
	if (c.Status == "ACTIVE" || c.Status == "SUSPENDED") && uc.Areas != nil {
		pode, err := uc.Areas.PodeNoModulo(ctx, acesso.Suprimentos, acesso.Aprovar)
		if err != nil {
			return nil, err
		}
		if !pode {
			return nil, errorsuc.NewForbiddenError("mudar os termos do contrato em vigor (reajuste, programação, vencimento) exige a permissão de aprovar em Suprimentos")
		}
	}
	t := contrato.Termos{Tipo: dto.ContractKind, RenovaSozinho: dto.AutoRenew, NaoRenovar: c.Termos.NaoRenovar,
		Indice: strings.ToUpper(strings.TrimSpace(dto.AdjustmentIndex)), PercentualFixo: dto.AdjustmentFixedPct,
		MesesEntreReajustes: dto.AdjustmentEveryMonths, PermiteReducao: dto.AdjustmentAllowsReduction,
		FrequenciaMeses: dto.ReleaseEveryMonths, Regra: dto.ReleaseRule, Dia: dto.ReleaseDay, VencimentoDias: dto.PaymentDays}
	if t.Tipo == "" {
		t.Tipo = contrato.TipoMaterial
	}
	if dto.TermMonths != nil {
		t.PrazoMeses = *dto.TermMonths
	}
	if t.Indice == "" {
		t.MesesEntreReajustes = 0
	} else if t.MesesEntreReajustes == 0 {
		t.MesesEntreReajustes = 12
	}
	if t.FrequenciaMeses == 0 {
		t.Regra, t.Dia = "", 0
	}
	if err := t.Validar(); err != nil {
		return nil, errorsuc.NewValidationError(err.Error())
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	if t.Indice != "" {
		if dto.NextAdjustmentDate != nil && strings.TrimSpace(*dto.NextAdjustmentDate) != "" {
			d, err := time.Parse(formatoDia, strings.TrimSpace(*dto.NextAdjustmentDate))
			if err != nil {
				return nil, errorsuc.NewValidationError("data do próximo reajuste inválida: use AAAA-MM-DD")
			}
			t.ProximoReajuste = &d
		} else {
			// Sem data: o primeiro aniversário do contrato.
			d := c.ValidFrom.AddDate(0, t.MesesEntreReajustes, 0)
			t.ProximoReajuste = &d
		}
	}
	porLiberacao := map[int64]decimal.Decimal{}
	if t.FrequenciaMeses > 0 {
		var comp time.Time
		if dto.FirstReleaseCompetence != nil && strings.TrimSpace(*dto.FirstReleaseCompetence) != "" {
			if comp, err = lerCompetencia(*dto.FirstReleaseCompetence); err != nil {
				return nil, err
			}
		} else if c.Termos.ProximaCompetencia != nil {
			comp = *c.Termos.ProximaCompetencia
		} else {
			base := hoje
			if c.ValidFrom.After(base) {
				base = c.ValidFrom
			}
			comp = time.Date(base.Year(), base.Month(), 1, 0, 0, 0, 0, time.UTC)
		}
		t.ProximaCompetencia = &comp
	}
	itens := map[int64]bool{}
	for _, it := range c.Itens {
		itens[it.ID] = true
	}
	algum := false
	for _, it := range dto.Items {
		if !itens[it.ContractItemID] {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("o item %d não é deste contrato", it.ContractItemID))
		}
		if it.ReleaseQty.IsNegative() {
			return nil, errorsuc.NewValidationError("a quantidade por liberação não pode ser negativa")
		}
		porLiberacao[it.ContractItemID] = it.ReleaseQty
		if it.ReleaseQty.IsPositive() {
			algum = true
		}
	}
	if t.FrequenciaMeses > 0 && !algum {
		return nil, errorsuc.NewValidationError("informe quanto de cada item sai em cada liberação programada")
	}
	if err := uc.Repo.SalvarTermos(ctx, id, t, dto.WarehouseID, porLiberacao, ator); err != nil {
		return nil, err
	}
	return uc.Termos(ctx, id)
}

// NaoRenovar registra a denúncia do contrato (ou a desfaz).
func (uc *ContratoProgramadoUseCase) NaoRenovar(ctx context.Context, id int64, nao bool) (*response.SupplierContractTermsResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	ator, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	if err := uc.Repo.MarcarNaoRenovar(ctx, id, nao, ator); err != nil {
		return nil, err
	}
	return uc.Termos(ctx, id)
}

// Termos é a programação do contrato com as liberações e o histórico.
func (uc *ContratoProgramadoUseCase) Termos(ctx context.Context, id int64) (*response.SupplierContractTermsResponse, error) {
	c, err := uc.Repo.Contrato(ctx, id)
	if err != nil {
		return nil, err
	}
	t := c.Termos
	out := &response.SupplierContractTermsResponse{ContractID: c.ID, Saved: c.TemTermos, ContractKind: t.Tipo, AutoRenew: t.RenovaSozinho, NotRenew: t.NaoRenovar,
		AdjustmentIndex: t.Indice, AdjustmentFixedPct: t.PercentualFixo, AdjustmentEveryMonths: t.MesesEntreReajustes, AdjustmentAllowsReduction: t.PermiteReducao,
		NextAdjustmentDate: diaTexto(t.ProximoReajuste), ReleaseEveryMonths: t.FrequenciaMeses, ReleaseRule: t.Regra, ReleaseDay: t.Dia,
		NextReleaseCompetence: diaTexto(t.ProximaCompetencia), PaymentDays: t.VencimentoDias, WarehouseID: c.Almoxarifado,
		Items: []response.SupplierContractTermsItemResponse{}, Releases: []response.SupplierContractReleaseResponse{}, Events: []response.SupplierContractEventResponse{}}
	if t.PrazoMeses > 0 {
		p := t.PrazoMeses
		out.TermMonths = &p
	}
	if t.FrequenciaMeses > 0 && t.ProximaCompetencia != nil {
		util, err := uc.Repo.DiasUteis(ctx, *t.ProximaCompetencia, t.ProximaCompetencia.AddDate(0, 2, 0))
		if err != nil {
			return nil, err
		}
		d := contrato.DataDaLiberacao(*t.ProximaCompetencia, t.Regra, t.Dia, util)
		out.NextReleaseDate = diaTexto(&d)
	}
	for _, it := range c.Itens {
		out.Items = append(out.Items, response.SupplierContractTermsItemResponse{ContractItemID: it.ID, ItemCode: it.Item, Mask: it.Mascara, UnitPrice: it.Preco, ReleaseQty: it.PorLiberacao})
	}
	libs, err := uc.Repo.Liberacoes(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, l := range libs {
		out.Releases = append(out.Releases, response.SupplierContractReleaseResponse{Competence: l.Competencia.Format(formatoDia), ReleaseDate: l.Data.Format(formatoDia),
			Kind: l.Tipo, Status: l.Status, PurchaseOrderCode: l.Pedido, PurchaseOrderStatus: l.SituacaoDoPedido, PayableID: l.Titulo, Amount: l.Valor, Error: l.Erro, Attempts: l.Tentativas})
	}
	evs, err := uc.Repo.Eventos(ctx, id)
	if err != nil {
		return nil, err
	}
	txt := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.Format(formatoDia)
	}
	for _, e := range evs {
		out.Events = append(out.Events, response.SupplierContractEventResponse{Event: e.Evento, ReferenceDate: txt(e.Referencia), IndexCode: e.Indice,
			WindowFrom: txt(e.De), WindowTo: txt(e.Ate), Percent: e.Pct, OldValidTo: txt(e.FimAntigo), NewValidTo: txt(e.FimNovo), Message: e.Mensagem, At: e.Em})
	}
	return out, nil
}

// Processar faz o que venceu até hoje em todos os contratos programados da
// empresa (ou só num, se apenas > 0). Rodar de novo não duplica nada.
func (uc *ContratoProgramadoUseCase) Processar(ctx context.Context, apenas int64) (*response.ContractProcessingResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	hoje = time.Date(hoje.Year(), hoje.Month(), hoje.Day(), 0, 0, 0, 0, time.UTC)
	contratos, err := uc.Repo.Programados(ctx, apenas)
	if err != nil {
		return nil, err
	}
	out := &response.ContractProcessingResponse{Failures: []string{}}
	if len(contratos) == 0 {
		return out, nil
	}
	util, err := uc.Repo.DiasUteis(ctx, hoje.AddDate(-2, 0, 0), hoje.AddDate(0, 3, 0))
	if err != nil {
		return nil, err
	}
	// Pedido pela tela (um contrato) tenta de novo na hora o que falhou; o
	// agendador tenta uma vez por dia — sem saldo, por exemplo, não adianta
	// gerar e cancelar um pedido a cada hora.
	forcar := apenas > 0
	for _, c := range contratos {
		if err := uc.processar(ctx, c, hoje, util, forcar, out); err != nil {
			out.Failures = append(out.Failures, fmt.Sprintf("contrato %s: %s", c.Numero, err.Error()))
		}
	}
	return out, nil
}

func (uc *ContratoProgramadoUseCase) processar(ctx context.Context, c *contrato.Programado, hoje time.Time, util func(time.Time) bool, forcar bool, out *response.ContractProcessingResponse) error {
	t := &c.Termos
	// 1. Fim da vigência: renova pelo prazo (quantas vezes faltar) ou vence.
	for c.ValidTo != nil && c.ValidTo.Before(hoje) {
		if !t.RenovaSozinho || t.NaoRenovar || t.PrazoMeses == 0 {
			if err := uc.Repo.Vencido(ctx, c.ID, *c.ValidTo); err != nil {
				return err
			}
			break
		}
		novo := contrato.Renovar(*c.ValidTo, t.PrazoMeses)
		if err := uc.Repo.Renovar(ctx, c.ID, *c.ValidTo, novo, t.PrazoMeses); err != nil {
			return err
		}
		c.ValidTo = &novo
		out.Renewals++
	}
	vencido := c.ValidTo != nil && c.ValidTo.Before(hoje)

	// 2. Reajuste no aniversário (os que ficaram para trás, em ordem).
	for !vencido && t.Indice != "" && t.ProximoReajuste != nil && !t.ProximoReajuste.After(hoje) {
		quando := *t.ProximoReajuste
		r := contrato.Reajuste{Contrato: c.ID, Data: quando, Indice: t.Indice, Proximo: quando.AddDate(0, t.MesesEntreReajustes, 0)}
		if t.Indice == contrato.IndiceFixo {
			r.Pct = *t.PercentualFixo
		} else {
			de, ate := contrato.JanelaDoReajuste(quando, t.MesesEntreReajustes)
			valores, err := uc.Repo.ValoresDoIndice(ctx, t.Indice, de, ate)
			if err != nil {
				return err
			}
			var mensais []decimal.Decimal
			var faltam []string
			for m := de; !m.After(ate); m = m.AddDate(0, 1, 0) {
				v, ok := valores[m.Format(formatoDia)]
				if !ok {
					faltam = append(faltam, m.Format("01/2006"))
					continue
				}
				mensais = append(mensais, v)
			}
			if len(faltam) > 0 {
				msg := fmt.Sprintf("reajuste de %s esperando o %s de %s (ainda não publicado nem lançado à mão); o preço continua o mesmo até lá",
					quando.Format("02/01/2006"), t.Indice, strings.Join(faltam, ", "))
				if err := uc.Repo.AguardandoIndice(ctx, c.ID, quando, t.Indice, msg); err != nil {
					return err
				}
				out.WaitingIndex++
				break
			}
			r.De, r.Ate = &de, &ate
			r.Pct = contrato.Acumulado(mensais)
		}
		partes := []string{}
		for i := range c.Itens {
			it := &c.Itens[i]
			novo := contrato.NovoPreco(it.Preco, r.Pct, t.PermiteReducao)
			r.Itens = append(r.Itens, contrato.PrecoReajustado{ItemID: it.ID, Item: it.Item, De: it.Preco, Para: novo})
			partes = append(partes, fmt.Sprintf("item %d: %s → %s", it.Item, it.Preco.String(), novo.String()))
			it.Preco = novo
		}
		origem := "percentual fixo do contrato"
		if r.De != nil {
			origem = fmt.Sprintf("%s acumulado de %s a %s", t.Indice, r.De.Format("01/2006"), r.Ate.Format("01/2006"))
		}
		aviso := ""
		if r.Pct.IsNegative() && !t.PermiteReducao {
			aviso = " (índice negativo e o contrato não prevê redução: preços mantidos)"
		}
		r.Mensagem = fmt.Sprintf("reajuste de %s%% (%s)%s — %s", r.Pct.String(), origem, aviso, strings.Join(partes, "; "))
		if err := uc.Repo.AplicarReajuste(ctx, r); err != nil {
			return err
		}
		t.ProximoReajuste = &r.Proximo
		out.Adjustments++
	}

	// 3. Liberações que já chegaram no dia (as que ficaram para trás também).
	for t.FrequenciaMeses > 0 && t.ProximaCompetencia != nil {
		comp := *t.ProximaCompetencia
		data := contrato.DataDaLiberacao(comp, t.Regra, t.Dia, util)
		if data.After(hoje) {
			break
		}
		if c.ValidTo != nil && data.After(*c.ValidTo) {
			break // vencido: espera a renovação
		}
		proxima := contrato.ProximaCompetencia(comp, t.FrequenciaMeses)
		if data.Before(c.ValidFrom) {
			if err := uc.Repo.AvancarCompetencia(ctx, c.ID, proxima); err != nil {
				return err
			}
			t.ProximaCompetencia = &proxima
			continue
		}
		tipo := "PEDIDO"
		if t.Tipo == contrato.TipoServico {
			tipo = "TITULO"
		}
		lib, reserva, err := uc.Repo.ReservarLiberacao(ctx, c.ID, comp, data, tipo, forcar)
		if err != nil {
			return err
		}
		if reserva == Esperar {
			break
		}
		if reserva == Gerar {
			if err := uc.gerar(ctx, c, comp, data, lib, out); err != nil {
				return err
			}
		}
		if err := uc.Repo.AvancarCompetencia(ctx, c.ID, proxima); err != nil {
			return err
		}
		t.ProximaCompetencia = &proxima
	}
	return nil
}

func (uc *ContratoProgramadoUseCase) gerar(ctx context.Context, c *contrato.Programado, comp, data time.Time, lib int64, out *response.ContractProcessingResponse) error {
	falhar := func(msg string) error {
		if err := uc.Repo.FalhaNaLiberacao(ctx, lib, msg); err != nil {
			return err
		}
		return errors.New(msg)
	}
	l := contrato.Liberacao{ContratoID: c.ID, Numero: c.Numero, Fornecedor: c.Fornecedor, Competencia: comp, Data: data,
		Vencimento: data.AddDate(0, 0, c.Termos.VencimentoDias), Almoxarifado: c.Almoxarifado}
	for _, it := range c.Itens {
		if it.PorLiberacao.IsPositive() {
			l.Itens = append(l.Itens, contrato.ItemDaLiberacao{Item: it.Item, Mascara: it.Mascara, Quantidade: it.PorLiberacao, Preco: it.Preco})
		}
	}
	sort.Slice(l.Itens, func(i, j int) bool { return l.Itens[i].Item < l.Itens[j].Item })
	if len(l.Itens) == 0 {
		return falhar(fmt.Sprintf("competência %s sem item com quantidade por liberação", comp.Format("01/2006")))
	}
	if c.Responsavel == nil {
		return falhar("o contrato não tem responsável (quem o cadastrou): os documentos precisam sair em nome de alguém")
	}
	sessao := ctx
	if uc.Sessao != nil {
		sessao = uc.Sessao(ctx, *c.Responsavel)
	}
	var pedido, titulo *int64
	if c.Termos.Tipo == contrato.TipoServico {
		plano, err := uc.Repo.PlanoDoFornecedor(ctx, c.Fornecedor)
		if err != nil {
			return err
		}
		l.PlanoContas = plano
		id, err := uc.Titulos.TituloDoContrato(sessao, l)
		if err != nil {
			return falhar(fmt.Sprintf("título de %s não lançado: %s", comp.Format("01/2006"), err.Error()))
		}
		titulo = &id
		out.Payables++
	} else {
		code, err := uc.Pedidos.PedidoDoContrato(sessao, l)
		if err != nil {
			return falhar(fmt.Sprintf("pedido de %s não gerado: %s", comp.Format("01/2006"), err.Error()))
		}
		pedido = &code
		out.PurchaseOrders++
	}
	return uc.Repo.ConcluirLiberacao(ctx, lib, pedido, titulo, l.Valor())
}
