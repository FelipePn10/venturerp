package production_order_uc

import (
	"context"
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	employeeuc "github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	employeeentity "github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	orderentity "github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	routingrepo "github.com/FelipePn10/panossoerp/internal/domain/routing/repository"
	"github.com/shopspring/decimal"
	"math"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	routingentity "github.com/FelipePn10/panossoerp/internal/domain/routing/entity"
	toolentity "github.com/FelipePn10/panossoerp/internal/domain/tool/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// OrderOperationsUseCase manages production order operations (exploding route + advancing status).
type OrderOperationsUseCase struct {
	Routing interface {
		GetRouteForItem(context.Context, int64, string) (*routingentity.ManufacturingRoute, error)
		GetRouteByID(context.Context, int64) (*routingentity.ManufacturingRoute, error)
		GetRouteOperations(context.Context, int64) ([]*routingentity.RouteOperation, error)
		GetNetworkEdges(context.Context, int64) ([]*routingentity.NetworkEdge, error)
	}

	Q                 *sqlc.Queries
	Auth              ports.AuthService
	WithinTransaction func(context.Context, func(*sqlc.Queries) error) error
	// CustoAutomatico recalcula o custo real da OF quando fechar a etapa grava
	// horas (o custo de máquina e mão de obra sai delas). Opcional.
	CustoAutomatico *SettleProductionCostUseCase
	MachinePlanning interface {
		ApplyMachinePlanToProduction(context.Context, int64) error
	}
	// Lotes calcula a amostragem do lote de inspeção de processo (opcional).
	Lotes AmostragemDeProcesso
	// Documentos exige a ciência dos documentos da OF antes de a etapa
	// entrar em andamento (opcional).
	Documentos cienciaDaEtapa
	// Equipe identifica quem executa a etapa e confere as habilitações;
	// Pessoas grava as horas por pessoa na transação da etapa. Opcionais.
	Equipe  EquipeDaEtapa
	Pessoas func(q *sqlc.Queries) LaborRecorder
}

// EquipeDaEtapa: além de conferir a equipe, sabe quem é o funcionário do login.
type EquipeDaEtapa interface {
	EquipePreparer
	SelfID(ctx context.Context) (int64, bool)
}

type cienciaDaEtapa interface {
	ConferirInicioDaEtapa(ctx context.Context, etapa int64) error
}

// ExplodeRoute creates production_order_operations from a manufacturing route.
// Called after creating a production order when route_id is provided.
//
// Cada etapa nasce com a quantidade que precisa PROCESSAR, não com a quantidade
// da ordem. Com refugo as duas divergem: para entregar 100 boas, a etapa final
// recebe 100 e a primeira recebe mais, acumulando o refugo de todas as
// seguintes. Sem isso o apontamento cobraria 100 peças de uma operação que
// tinha de fazer 106, e a ordem fecharia faltando peça.
func (uc *OrderOperationsUseCase) ExplodeRoute(ctx context.Context, orderID, routeID int64) ([]*response.ProductionOrderOperationResponse, error) {
	if uc.WithinTransaction == nil {
		return uc.explodeRoute(ctx, orderID, routeID)
	}
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	created := false
	err = uc.WithinTransaction(ctx, func(q *sqlc.Queries) error {
		order, err := q.LockProductionExecution(ctx, sqlc.LockProductionExecutionParams{ID: orderID, EnterpriseID: &empresa})
		if err != nil {
			return errorsuc.NewValidationError("ordem não encontrada na empresa autenticada")
		}
		existing, err := q.ListProductionOrderOperations(ctx, orderID)
		if err != nil {
			return err
		}
		if len(existing) > 0 {

			return nil
		}
		if order.Status != "OPEN" && order.Status != "IN_PROGRESS" {
			return errorsuc.NewValidationError("não é possível gerar etapas para uma ordem encerrada")
		}
		if routeID <= 0 {
			if uc.Routing == nil {
				return errorsuc.NewValidationError("selecione o roteiro do item")
			}
			qtdOrdem, _, errQtd := q.GetProductionOrderQty(ctx, orderID)
			if errQtd != nil {
				return fmt.Errorf("lendo a quantidade da ordem: %w", errQtd)
			}
			route, err := routingrepo.RoteiroParaQuantidade(ctx, uc.Routing, order.ItemCode, order.Mask, decimal.NewFromFloat(qtdOrdem))
			if err != nil {
				return errorsuc.NewValidationError("o item não possui roteiro aprovado para esta máscara")
			}
			routeID = route.ID
		}
		inner := *uc
		inner.Q = q
		inner.WithinTransaction = nil
		inner.MachinePlanning = nil
		_, err = inner.explodeRoute(ctx, orderID, routeID)
		created = err == nil
		return err
	})
	if err != nil {
		return nil, err
	}
	if created && uc.MachinePlanning != nil {
		if err := uc.MachinePlanning.ApplyMachinePlanToProduction(ctx, orderID); err != nil {
			return nil, err
		}
	}
	return uc.ListOperations(ctx, orderID)
}

func (uc *OrderOperationsUseCase) explodeRoute(ctx context.Context, orderID, routeID int64) ([]*response.ProductionOrderOperationResponse, error) {
	ops, err := uc.Q.GetRouteOpsForExplode(ctx, routeID)
	if err != nil {
		return nil, fmt.Errorf("fetching route operations: %w", err)
	}

	entraPorEtapa, err := uc.quantidadePorEtapa(ctx, orderID, routeID, ops)
	if err != nil {
		return nil, err
	}
	// Etapas FANTASMA/INATIVA do roteiro: entram na ordem já dispensadas.
	naoExecutadas := map[int64]bool{}
	if uc.Routing != nil {
		route, err := uc.Routing.GetRouteByID(ctx, routeID)
		if err != nil {
			return nil, err
		}
		qty, item, err := uc.Q.GetProductionOrderQty(ctx, orderID)
		if err != nil {
			return nil, err
		}
		if route.ItemCode != item {
			return nil, errorsuc.NewValidationError("o roteiro deve pertencer ao item da ordem")
		}
		resolved, err := uc.Routing.GetRouteOperations(ctx, routeID)
		if err != nil {
			return nil, err
		}
		edges, err := uc.Routing.GetNetworkEdges(ctx, routeID)
		if err != nil {
			return nil, err
		}
		if len(resolved) == 0 {
			return nil, errorsuc.NewValidationError("cadastre as etapas do roteiro antes de gerar a ordem")
		}
		if routingentity.CriticalPath(resolved, edges, qty).HasCycle() {
			return nil, errorsuc.NewValidationError("o roteiro contém um ciclo de dependências")
		}
		entraPorEtapa = routingentity.QuantidadePorOperacao(resolved, edges, qty)
		ops = make([]sqlc.DBRouteOpForExplode, 0, len(resolved))
		for _, op := range resolved {
			if !op.ConsomeTempo() {
				naoExecutadas[op.ID] = true
			} else if op.EffTime.SemMedida {
				return nil, routingentity.ErroSemMedida(op)
			}
			ops = append(ops, sqlc.DBRouteOpForExplode{ID: op.ID, Sequence: op.Sequence, OperationName: op.OperationName,
				WorkCenterID: pgutil.ToPgInt8Ptr(op.EffectiveWorkCenterID),
				PlannedHours: op.EffTime.Run * op.EffTime.Batches(entraPorEtapa[op.ID]), SetupHours: op.EffTime.Setup,
				EffectiveScrap: op.EffectiveScrap, InspectionRequired: op.InspectionRequired})
		}
	}

	out := make([]*response.ProductionOrderOperationResponse, 0, len(ops))
	for _, op := range ops {
		poo, err := uc.Q.CreateProductionOrderOperation(ctx, sqlc.CreateProductionOrderOperationParams{
			ProductionOrderID: orderID,
			RouteOperationID:  pgutil.ToPgInt8Ptr(&op.ID),
			Sequence:          op.Sequence,
			OperationName:     op.OperationName,
			WorkCenterID:      op.WorkCenterID,
			PlannedHours:      pgutil.ToPgNumericFromFloat64(op.PlannedHours),
			SetupHours:        pgutil.ToPgNumericFromFloat64(op.SetupHours),
			PlannedQty:        pgutil.ToPgNumericFromFloat64(entraPorEtapa[op.ID]),
		})
		if err != nil {
			return nil, fmt.Errorf("creating order operation seq %d: %w", op.Sequence, err)
		}
		if naoExecutadas[op.ID] {
			if err := uc.Q.MarkProductionOrderOperationSkipped(ctx, poo.ID); err != nil {
				return nil, fmt.Errorf("dispensando a etapa fantasma seq %d: %w", op.Sequence, err)
			}
			poo.Status = "SKIPPED"
		}
		out = append(out, pooToResponse(poo))
	}

	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	if err := uc.Q.SetProductionOrderRoute(ctx, orderID, routeID, enterpriseID); err != nil {
		return nil, fmt.Errorf("gravando o roteiro da ordem: %w", err)
	}
	if err := uc.Q.FreezeProductionRoutingDependencies(ctx, sqlc.FreezeProductionRoutingDependenciesParams{ID: orderID, EnterpriseID: &enterpriseID}); err != nil {
		return nil, err
	}
	if err := uc.Q.MarkProductionRoutingFrozen(ctx, sqlc.MarkProductionRoutingFrozenParams{ID: orderID, EnterpriseID: &enterpriseID}); err != nil {
		return nil, err
	}

	// A inspeção é um controle SOBRE a ordem, não um pré-requisito dela: falta de
	// plano vira aviso na etapa, não recusa da ordem.
	executadas := make([]sqlc.DBRouteOpForExplode, 0, len(ops))
	for _, op := range ops {
		if !naoExecutadas[op.ID] {
			executadas = append(executadas, op)
		}
	}
	avisos, err := uc.abrirInspecoesDaOrdem(ctx, orderID, routeID, executadas, entraPorEtapa)
	if err != nil {
		return nil, err
	}
	for _, resp := range out {
		if aviso, marcada := avisos[int16(resp.Sequence)]; marcada {
			resp.Warnings = append(resp.Warnings, aviso)
		}
	}
	if uc.MachinePlanning != nil {
		if err := uc.MachinePlanning.ApplyMachinePlanToProduction(ctx, orderID); err != nil {
			return nil, err
		}
		return uc.ListOperations(ctx, orderID)
	}
	return out, nil
}

// quantidadePorEtapa roda a cascata de refugo do roteiro sobre a quantidade boa
// da ordem, usando a MESMA função de domínio que o roteiro e o MRP usam.
// Se a quantidade da ordem não puder ser lida, cada etapa fica com a quantidade
// que o roteiro entrega — nunca com zero, que faria o apontamento parecer
// concluído antes de começar.
func (uc *OrderOperationsUseCase) quantidadePorEtapa(
	ctx context.Context, orderID, routeID int64, ops []sqlc.DBRouteOpForExplode,
) (map[int64]float64, error) {
	// Sem quantidade apontada ainda, a proporção parte de 1 (o roteiro só
	// distribui); falha de leitura é erro, não "1".
	boas, _, err := uc.Q.GetProductionOrderQty(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("lendo a quantidade da ordem: %w", err)
	}
	if boas <= 0 {
		boas = 1
	}

	etapas := make([]*routingentity.RouteOperation, 0, len(ops))
	for _, op := range ops {
		etapas = append(etapas, &routingentity.RouteOperation{
			ID: op.ID, Sequence: op.Sequence, EffectiveScrap: op.EffectiveScrap,
		})
	}

	var arestas []*routingentity.NetworkEdge
	edges, err := uc.Q.GetRouteNetworkForExplode(ctx, routeID)
	if err != nil {
		return nil, fmt.Errorf("lendo a rede do roteiro: %w", err)
	}
	for _, e := range edges {
		arestas = append(arestas, &routingentity.NetworkEdge{
			PredecessorID: e.PredecessorID, SuccessorID: e.SuccessorID, OverlapPct: e.OverlapPct,
		})
	}
	return routingentity.QuantidadePorOperacao(etapas, arestas, boas), nil
}

// AmostragemDeProcesso calcula o plano de amostragem do lote de processo pelo
// procedimento do plano de inspeção; nil quando o plano não tem procedimento.
type AmostragemDeProcesso interface {
	AmostragemDoProcesso(ctx context.Context, planoID, item, operacao int64, quantidade decimal.Decimal) (*AmostragemDoLote, error)
}

// AmostragemDoLote é o que vai gravado no lote de processo.
type AmostragemDoLote struct {
	ProcedimentoID int64
	Chave          string
	Plano          []byte
	Pulado         bool
}

// abrirInspecoesDaOrdem abre um lote de inspeção de processo (módulo de
// qualidade) para cada etapa marcada no roteiro que tenha plano ativo, com a
// quantidade que entra na etapa e a amostragem do plano, e devolve um AVISO por
// etapa marcada que não tenha plano.
//
// Nem recusar nem esquecer. A versão anterior recusava a ordem inteira: uma
// lacuna de cadastro no módulo de qualidade parava a fábrica, e o operador via
// "cadastre um plano ativo" sem poder resolver — o plano é de outra tela e de
// outra pessoa. A versão antes dela pulava em silêncio, e o controle de
// qualidade simplesmente não acontecia sem ninguém notar.
//
// A ordem nasce, e a etapa sem plano volta marcada. Quem quiser a trava ANTES
// tem a conferência de prontidão do roteiro (`/api/routing/routes/{id}/readiness`),
// que acusa a mesma falta enquanto o roteiro está sendo montado.
func (uc *OrderOperationsUseCase) abrirInspecoesDaOrdem(
	ctx context.Context, orderID, routeID int64, ops []sqlc.DBRouteOpForExplode, qtdPorEtapa map[int64]float64,
) (map[int16]string, error) {
	temInspecao := false
	for _, op := range ops {
		if op.InspectionRequired {
			temInspecao = true
			break
		}
	}
	if !temInspecao {
		return nil, nil
	}
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	etapas, err := uc.Q.ListInspectionStepsForOrderRoute(ctx, sqlc.ListInspectionStepsForOrderRouteParams{
		RouteID: routeID, EnterpriseID: empresa,
	})
	if err != nil {
		return nil, err
	}
	if uc.Auth == nil {
		return nil, errorsuc.NewValidationError("autenticação não configurada para abrir inspeções")
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	avisos := map[int16]string{}
	for _, etapa := range etapas {
		if !etapa.PlanID.Valid || etapa.ItemCode == nil {
			avisos[etapa.Sequence] = fmt.Sprintf(
				"esta etapa é ponto de inspeção, mas não há plano de inspeção ativo para ela: a ordem foi criada e a conferência não será aberta até o plano existir (etapa %d)",
				etapa.Sequence)
			continue
		}
		qtd := decimal.NewFromFloat(qtdPorEtapa[etapa.RouteOperationID]).Round(6)
		if !qtd.IsPositive() {
			qtd = decimal.NewFromInt(1)
		}
		params := sqlc.AbrirLoteDeProcessoParams{
			EnterpriseID: empresa, ItemCode: *etapa.ItemCode, Quantidade: pgutil.ToPgNumericFromDecimal(qtd),
			ProductionOrderID: orderID, RouteOperationID: etapa.RouteOperationID, InspectionPlanID: etapa.PlanID.Int64,
			CreatedBy: pgutil.ToPgUUID(actor),
		}
		// Amostragem do plano pela severidade corrente do item × operação.
		if uc.Lotes != nil {
			am, err := uc.Lotes.AmostragemDoProcesso(ctx, etapa.PlanID.Int64, *etapa.ItemCode, etapa.RouteOperationID, qtd)
			if err != nil {
				return nil, err
			}
			if am != nil {
				params.ProcedimentoID, params.Chave, params.Plano, params.Pulado = &am.ProcedimentoID, &am.Chave, am.Plano, am.Pulado
			}
		}
		if _, err = uc.Q.AbrirLoteDeProcesso(ctx, params); err != nil {
			return nil, fmt.Errorf("abrindo o lote de inspeção da etapa %d: %w", etapa.Sequence, err)
		}
	}
	return avisos, nil
}

// ListOperations lists operations for a production order.
func (uc *OrderOperationsUseCase) ListOperations(ctx context.Context, orderID int64) ([]*response.ProductionOrderOperationResponse, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uc.Q.GetProductionExecution(ctx, sqlc.GetProductionExecutionParams{ID: orderID, EnterpriseID: &empresa}); err != nil {
		return nil, errorsuc.NewValidationError("ordem não encontrada na empresa autenticada")
	}
	poos, err := uc.Q.ListProductionOrderOperations(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("listing operations: %w", err)
	}
	// Pendência de inspeção: dura até alguém cadastrar o plano, então é lida a
	// cada listagem. Computá-la só na explosão do roteiro fazia o aviso sumir no
	// primeiro recarregamento da tela — e a explosão devolve esta mesma listagem,
	// então o aviso nem chegava a aparecer uma vez.
	semPlano := map[int]bool{}
	pendentes, err := uc.Q.ListOrderStepsMissingInspectionPlan(ctx, sqlc.ListOrderStepsMissingInspectionPlanParams{
		ProductionOrderID: orderID, EnterpriseID: &empresa,
	})
	if err != nil {
		return nil, err
	}
	for _, seq := range pendentes {
		semPlano[int(seq)] = true
	}

	out := make([]*response.ProductionOrderOperationResponse, 0, len(poos))
	for _, poo := range poos {
		r := pooToResponse(poo)
		if semPlano[r.Sequence] {
			r.Warnings = append(r.Warnings, "esta etapa é ponto de inspeção e ainda não tem plano de inspeção ativo: a conferência de qualidade não será aberta até o plano existir")
		}
		blocked, err := uc.Q.OperationPredecessorsPending(ctx, poo.ID)
		if err != nil {
			return nil, err
		}
		r.CanStart = !blocked && (poo.Status == "PENDING" || poo.Status == "PAUSED" || poo.Status == "INTERRUPTED")
		os, err := uc.Q.OpenServiceOrderOfOperation(ctx, sqlc.OpenServiceOrderOfOperationParams{OperationID: poo.ID, EnterpriseID: empresa})
		if err != nil {
			return nil, err
		}
		if os != 0 {
			// Anda pela OS do terceiro: o posto não inicia nem conclui.
			r.ServiceOrderCode = &os
			r.CanStart = false
		}
		events, err := uc.Q.ListProductionExecutionEvents(ctx, sqlc.ListProductionExecutionEventsParams{OperationID: poo.ID, EnterpriseID: empresa})
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			r.ExecutionHistory = append(r.ExecutionHistory, response.ProductionOperationEvent{ID: event.ID, PreviousStatus: event.OldStatus, Status: event.NewStatus, Actor: event.ActorName, OccurredAt: event.OccurredAt.Time, ActualHours: pgutil.FromPgNumericToFloat64(event.ActualHoursDelta)})
		}
		if poo.Status == "IN_PROGRESS" {
			if inicio, ok := orderentity.InicioDoTrecho(eventosDaEtapa(events)); ok {
				r.RunningSince = &inicio
			} else if r.StartedAt != nil {
				r.RunningSince = r.StartedAt
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// AdvanceOperation changes an operation status (PENDING → IN_PROGRESS → DONE).
func (uc *OrderOperationsUseCase) AdvanceOperation(ctx context.Context, dto request.AdvanceOperationDTO) (*response.ProductionOrderOperationResponse, error) {
	if uc.Auth == nil || !uc.Auth.CanReportProduction(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if dto.OperationID <= 0 {
		return nil, errorsuc.NewValidationError("informe a operação")
	}
	if math.IsNaN(dto.ActualHours) || math.IsInf(dto.ActualHours, 0) || dto.ActualHours < 0 || math.IsNaN(dto.ProducedQty) || math.IsInf(dto.ProducedQty, 0) || dto.ProducedQty < 0 {
		return nil, errorsuc.NewValidationError("horas e quantidade devem ser finitas e não negativas")
	}
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	if uc.WithinTransaction == nil {
		return nil, errorsuc.NewValidationError("execução transacional de etapas não configurada")
	}
	equipe, horasProprias, err := uc.equipeDaEtapa(ctx, dto)
	if err != nil {
		return nil, err
	}
	var result *response.ProductionOrderOperationResponse
	var ordemDaEtapa int64
	err = uc.WithinTransaction(ctx, func(q *sqlc.Queries) error {
		prior, err := q.LockOperationExecution(ctx, sqlc.LockOperationExecutionParams{ID: dto.OperationID, EnterpriseID: &empresa})
		if err != nil {
			return errorsuc.NewValidationError("etapa não encontrada na empresa autenticada")
		}
		ordemDaEtapa = prior.ProductionOrderID
		if prior.OrderStatus != "IN_PROGRESS" {
			return errorsuc.NewValidationError("inicie a ordem antes de executar suas etapas; ordens encerradas não podem ser alteradas")
		}
		reason := strings.TrimSpace(dto.Reason)
		os, err := q.OpenServiceOrderOfOperation(ctx, sqlc.OpenServiceOrderOfOperationParams{OperationID: dto.OperationID, EnterpriseID: empresa})
		if err != nil {
			return err
		}
		if os != 0 {
			return errorsuc.NewValidationError(fmt.Sprintf("esta etapa é feita pelo terceiro: ela anda pela OS %d (VTPS0100) — a remessa põe em andamento e o recebimento de todas as peças conclui", os))
		}
		if err := orderentity.ValidateOperationTransition(prior.Status, dto.Status, reason); err != nil {
			return errorsuc.NewValidationError(err.Error())
		}
		// Ciência: quem vai executar a etapa confirma a leitura dos documentos
		// que a pedem (revisão congelada na OF) antes de começar.
		if dto.Status == "IN_PROGRESS" && uc.Documentos != nil {
			if err := uc.Documentos.ConferirInicioDaEtapa(ctx, dto.OperationID); err != nil {
				return err
			}
		}
		if dto.Status == "IN_PROGRESS" || dto.Status == "SKIPPED" {
			blocked, err := q.OperationPredecessorsPending(ctx, dto.OperationID)
			if err != nil {
				return err
			}
			if blocked {
				return errorsuc.NewValidationError("conclua as etapas predecessoras antes de iniciar esta etapa")
			}
		}
		if dto.Status == "DONE" {
			// Começar com parte das peças do terceiro pode; fechar a etapa
			// só depois de todas voltarem.
			pendente, err := q.OperationPredecessorsUnfinished(ctx, dto.OperationID)
			if err != nil {
				return err
			}
			if pendente {
				return errorsuc.NewValidationError("a etapa anterior ainda não terminou (o terceiro não devolveu todas as peças): esta etapa pode seguir com as peças que voltaram, mas só conclui depois")
			}
		}
		// Cronômetro: sem horas digitadas, fechar o trecho em andamento grava o
		// tempo corrido desde a última vez que a etapa entrou em andamento (as
		// pausas ficam de fora). Digitar continua valendo e corrige o relógio.
		horas, pecas := dto.ActualHours, dto.ProducedQty
		cronometrado, proposta := false, false
		if horas == 0 && orderentity.FechaTrecho(prior.Status, dto.Status) {
			inicio, ok, err := inicioDoTrechoEmAndamento(ctx, q, dto.OperationID, empresa)
			if err != nil {
				return err
			}
			if ok {
				horas, cronometrado = orderentity.HorasDoTrecho(inicio, time.Now()), true
				if orderentity.TrechoEsquecido(horas) {
					return errorsuc.NewValidationError("a etapa está em andamento há " + orderentity.HorasPorExtenso(horas) + " — parece que ficou aberta: informe as horas trabalhadas")
				}
			}
		}
		// Peças não informadas na conclusão: a quantidade da ordem, como a
		// confirmação do SAP propõe a quantidade da operação. Desconta a vida
		// útil da ferramenta.
		if pecas == 0 && dto.Status == "DONE" {
			boas, _, err := q.GetProductionOrderQty(ctx, prior.ProductionOrderID)
			if err != nil {
				return fmt.Errorf("lendo a quantidade da ordem: %w", err)
			}
			pecas, proposta = boas, boas > 0
		}
		actor, err := uc.Auth.UserID(ctx)
		if err != nil {
			return err
		}
		if err := q.SetProductionExecutionActor(ctx, sqlc.SetProductionExecutionActorParams{Actor: actor.String(), Source: "OPERATION"}); err != nil {
			return err
		}
		if err := q.UpdateOperationExecution(ctx, sqlc.UpdateOperationExecutionParams{ID: dto.OperationID, Status: dto.Status, Hours: pgutil.ToPgNumericFromFloat64(horas), Reason: reason}); err != nil {
			return err
		}
		// Horas por pessoa: cada um da equipe recebe as horas do trecho (ou as
		// que informou), com o custo-hora de hoje.
		if equipe != nil && uc.Pessoas != nil && horas > 0 && orderentity.FechaTrecho(prior.Status, dto.Status) {
			for i := range equipe.Members {
				if !horasProprias[i] {
					equipe.Members[i].Hours = decimal.NewFromFloat(horas).Round(4)
				}
			}
			etapa := dto.OperationID
			if err := uc.Pessoas(q).RecordLabor(ctx, equipe.Entries(prior.ProductionOrderID, &etapa, nil, time.Now(),
				employeeentity.LaborFromOperation, actor)); err != nil {
				return err
			}
		}
		op, err := q.GetProductionOrderOperation(ctx, dto.OperationID)
		if err != nil {
			return err
		}
		result = pooToResponse(op)
		if equipe != nil {
			result.QualificationAlerts = equipe.Warnings
		}
		if orderentity.FechaTrecho(prior.Status, dto.Status) {
			result.RecordedHours, result.HoursFromClock = horas, cronometrado
		}
		if dto.Status == "DONE" {
			result.RecordedQty, result.QtyProposed = pecas, proposta
		}
		// Começar a etapa é o último instante em que trocar a ferramenta ainda é
		// barato: depois dela rodar, a peça já saiu fora de medida. O aviso não
		// bloqueia — quem está no posto pode ter um motivo —, mas aparece.
		if dto.Status == "IN_PROGRESS" && op.RouteOperationID.Valid {
			transactional := *uc
			transactional.Q = q
			result.ToolAlerts = transactional.ferramentasVencidas(ctx, op.RouteOperationID.Int64)
		}
		if dto.Status == "DONE" && op.RouteOperationID.Valid {
			transactional := *uc
			transactional.Q = q
			result.ToolAlerts, err = transactional.consumeToolLife(ctx, op.ID, op.RouteOperationID.Int64, pecas, pgutil.FromPgNumericToFloat64(op.ActualHours))
			if err != nil {
				return err
			}
		}
		return nil
	})
	// Horas gravadas (cronômetro ou digitadas) mudam o custo real da OF:
	// atualiza depois de gravar, como o apontamento e o consumo fazem.
	if err == nil && result != nil && result.RecordedHours > 0 {
		uc.CustoAutomatico.Atualizar(ctx, ordemDaEtapa)
	}
	return result, err
}

// equipeDaEtapa confere quem executa a etapa. Pular a etapa não tem quem
// execute; sem pessoa informada vale o funcionário do login, e sem ele a etapa
// anda como antes (horas só na etapa, custo pela taxa do centro).
func (uc *OrderOperationsUseCase) equipeDaEtapa(ctx context.Context, dto request.AdvanceOperationDTO) (*employeeuc.Crew, []bool, error) {
	if uc.Equipe == nil || dto.Status == "SKIPPED" {
		return nil, nil, nil
	}
	var membros []employeeuc.CrewMemberInput
	var proprias []bool
	if (dto.EmployeeID != nil && *dto.EmployeeID > 0) || strings.TrimSpace(dto.Badge) != "" {
		membros = append(membros, employeeuc.CrewMemberInput{CodeOrID: dto.EmployeeID, Badge: dto.Badge, PIN: dto.PIN})
		proprias = append(proprias, false)
	}
	for _, m := range dto.Crew {
		membros = append(membros, employeeuc.CrewMemberInput{CodeOrID: m.EmployeeID, Badge: m.Badge, PIN: m.PIN, Hours: m.Hours})
		proprias = append(proprias, m.Hours != nil)
	}
	if len(membros) == 0 {
		eu, ok := uc.Equipe.SelfID(ctx)
		if !ok {
			return nil, nil, nil
		}
		membros = append(membros, employeeuc.CrewMemberInput{CodeOrID: &eu})
		proprias = append(proprias, false)
	}
	etapa := dto.OperationID
	equipe, err := uc.Equipe.PrepareCrew(ctx, employeeuc.CrewInput{Members: membros, OrderOperationID: &etapa, Day: time.Now()})
	return equipe, proprias, err
}

// inicioDoTrechoEmAndamento: o instante da última entrada em andamento da
// etapa, pela trilha de auditoria; etapa anterior à trilha usa o started_at.
func inicioDoTrechoEmAndamento(ctx context.Context, q *sqlc.Queries, operacao, empresa int64) (time.Time, bool, error) {
	events, err := q.ListProductionExecutionEvents(ctx, sqlc.ListProductionExecutionEventsParams{OperationID: operacao, EnterpriseID: empresa})
	if err != nil {
		return time.Time{}, false, err
	}
	if inicio, ok := orderentity.InicioDoTrecho(eventosDaEtapa(events)); ok {
		return inicio, true, nil
	}
	op, err := q.GetProductionOrderOperation(ctx, operacao)
	if err != nil {
		return time.Time{}, false, err
	}
	if op.StartedAt.Valid {
		return op.StartedAt.Time, true, nil
	}
	return time.Time{}, false, nil
}

func eventosDaEtapa(events []sqlc.ListProductionExecutionEventsRow) []orderentity.EventoDeEtapa {
	out := make([]orderentity.EventoDeEtapa, 0, len(events))
	for _, e := range events {
		out = append(out, orderentity.EventoDeEtapa{Status: e.NewStatus, Quando: e.OccurredAt.Time})
	}
	return out
}

// ferramentasVencidas lista as ferramentas da etapa que já passaram do limite de
// vida. É consulta de aviso: falhar aqui não pode impedir o operador de
// começar a etapa — a ordem existe, o alerta é um cuidado sobre ela.
func (uc *OrderOperationsUseCase) ferramentasVencidas(ctx context.Context, routeOpID int64) []string {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil
	}
	tools, err := uc.Q.ListToolsByRouteOp(ctx, sqlc.ListToolsByRouteOpParams{RouteOperationID: routeOpID, EnterpriseID: empresa})
	if err != nil {
		return nil
	}
	var alerts []string
	for _, t := range tools {
		limite := pgutil.FromPgNumericToFloat64(t.LifeLimit)
		usado := pgutil.FromPgNumericToFloat64(t.LifeUsed)
		if limite <= 0 || usado < limite {
			continue
		}
		alerts = append(alerts, fmt.Sprintf(
			"ferramenta %d (%s) já usou %.0f de %.0f %s de vida útil: troque antes de produzir",
			t.ToolCode, t.ToolName, usado, limite, strings.ToLower(t.LifeType)))
	}
	return alerts
}

// consumeToolLife charges each tool linked to the route operation for the work just
// completed (produced pieces for GOLPES/PECAS, actual hours for HORAS) and returns
// alerts for tools that reached their useful-life limit. When the tool production
// sheet has bound a physical serial to this operation/tool, the same amount is
// charged to that serial too, so per-instance wear stays in sync with the master.
func (uc *OrderOperationsUseCase) consumeToolLife(ctx context.Context, operationID, routeOpID int64, produced, hours float64) ([]string, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tools, err := uc.Q.ListToolsByRouteOp(ctx, sqlc.ListToolsByRouteOpParams{RouteOperationID: routeOpID, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	var alerts []string
	for _, t := range tools {
		amount := produced
		if t.LifeType == toolentity.LifeHours {
			amount = hours
		}
		if amount <= 0 {
			continue
		}
		updated, err := uc.Q.ConsumeToolLife(ctx, sqlc.ConsumeToolLifeParams{
			ID:       t.ToolID,
			LifeUsed: pgutil.ToPgNumericFromFloat64(amount),
		})
		if err != nil {
			return nil, err
		}
		// Charge the physical serial bound to this operation/tool, if any.
		if binding, err := uc.Q.GetOperationToolSerial(ctx, sqlc.GetOperationToolSerialParams{
			OperationID: operationID, ToolID: t.ToolID,
		}); err != nil && !errorsuc.EhNaoEncontrado(err) {
			return nil, fmt.Errorf("lendo o número de série da ferramenta %d: %w", t.ToolID, err)
		} else if err == nil {
			_, err = uc.Q.ConsumeToolSerialLife(ctx, sqlc.ConsumeToolSerialLifeParams{
				ID:       binding.ToolSerialID,
				LifeUsed: pgutil.ToPgNumericFromFloat64(amount),
			})
			if err != nil {
				return nil, err
			}
		}
		limit := pgutil.FromPgNumericToFloat64(updated.LifeLimit)
		used := pgutil.FromPgNumericToFloat64(updated.LifeUsed)
		if limit > 0 && used >= limit {
			alerts = append(alerts, fmt.Sprintf(
				"ferramenta %d (%s) atingiu o limite de vida útil (%.0f/%.0f %s) — troca necessária",
				updated.Code, updated.Name, used, limit, updated.LifeType))
		}
	}
	return alerts, nil
}

// ─── mappers ──────────────────────────────────────────────────────────────────

func pooToResponse(p sqlc.DBProductionOrderOperation) *response.ProductionOrderOperationResponse {
	r := &response.ProductionOrderOperationResponse{
		ID:                p.ID,
		ProductionOrderID: p.ProductionOrderID,
		Sequence:          int(p.Sequence),
		OperationName:     p.OperationName,
		PlannedHours:      pgutil.FromPgNumericToFloat64(p.PlannedHours),
		SetupHours:        pgutil.FromPgNumericToFloat64(p.SetupHours),
		ActualHours:       pgutil.FromPgNumericToFloat64(p.ActualHours),
		Status:            p.Status,
	}
	if p.RouteOperationID.Valid {
		v := p.RouteOperationID.Int64
		r.RouteOperationID = &v
	}
	if p.WorkCenterID.Valid {
		v := p.WorkCenterID.Int64
		r.WorkCenterID = &v
	}
	if p.StartedAt.Valid {
		t := pgutil.FromPgTimestamptz(p.StartedAt)
		r.StartedAt = &t
	}
	if p.CompletedAt.Valid {
		t := pgutil.FromPgTimestamptz(p.CompletedAt)
		r.CompletedAt = &t
	}
	if p.Notes.Valid {
		r.Notes = &p.Notes.String
	}
	return r
}
