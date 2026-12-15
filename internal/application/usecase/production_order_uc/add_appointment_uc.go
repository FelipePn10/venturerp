package production_order_uc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	employeeuc "github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/employeeresolution"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	employeeentity "github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/production_order/repository"
	stockentity "github.com/FelipePn10/panossoerp/internal/domain/stock/entity"
	stockrepo "github.com/FelipePn10/panossoerp/internal/domain/stock/repository"
	"github.com/FelipePn10/panossoerp/internal/pkg/datetime"
)

type AddAppointmentUseCase struct {
	// CustoAutomatico recalcula o custo real da OF depois do movimento. Opcional.
	CustoAutomatico *SettleProductionCostUseCase
	Repo            repository.ProductionOrderRepository
	Auth            ports.AuthService
	// StockRepo: com ele, o apontamento baixa os materiais automáticos da OF
	// (OUT) na proporção do produzido. Sem ele (testes), só grava o apontamento.
	StockRepo stockrepo.StockRepository
	// Employees traduz o CÓDIGO do funcionário que a tela manda para a chave
	// interna que `production_appointments` exige. Opcional: sem ele o valor
	// segue como está (comportamento anterior).
	Employees employeeresolution.Finder
	// Transacao grava o apontamento e as baixas dos componentes juntos: ou os
	// dois, ou nenhum. Sem ela (testes), roda direto nos repositórios.
	Transacao EmTransacaoApontamento
	// Equipe identifica as pessoas (crachá/PIN) e confere as habilitações; as
	// horas por pessoa entram na transação (ApontamentoRepos.Pessoas). Sem
	// ela, só o operador é resolvido, como antes.
	Equipe EquipePreparer
	// Pessoas grava as horas fora de transação (testes sem Transacao).
	Pessoas LaborRecorder
}

// EquipePreparer é o pedaço do chão de fábrica que o apontamento usa.
type EquipePreparer interface {
	PrepareCrew(ctx context.Context, in employeeuc.CrewInput) (*employeeuc.Crew, error)
}

// LaborRecorder grava as horas por pessoa.
type LaborRecorder interface {
	RecordLabor(ctx context.Context, entries []employeeentity.LaborEntry) error
}

// ApontamentoRepos são os repositórios ligados à transação do apontamento.
type ApontamentoRepos struct {
	Ordens  repository.ProductionOrderRepository
	Estoque stockrepo.StockRepository
	Pessoas LaborRecorder
}

// EmTransacaoApontamento roda fn numa transação; erro devolvido desfaz tudo.
type EmTransacaoApontamento func(ctx context.Context, fn func(ApontamentoRepos) error) error

// Execute grava o movimento e, dando certo, atualiza o custo real da OF
// (CustoAutomatico; ver SettleProductionCostUseCase.Atualizar).
func (uc *AddAppointmentUseCase) Execute(ctx context.Context, dto request.AddAppointmentDTO) (*entity.ProductionAppointment, error) {
	out, err := uc.executar(ctx, dto)
	if err == nil {
		uc.CustoAutomatico.Atualizar(ctx, dto.ProductionOrderID)
	}
	return out, err
}

func (uc *AddAppointmentUseCase) executar(
	ctx context.Context,
	dto request.AddAppointmentDTO,
) (*entity.ProductionAppointment, error) {
	if !uc.Auth.CanReportProduction(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	dto.CreatedBy = actor
	if dto.ProductionOrderID <= 0 {
		return nil, errorsuc.NewValidationError("ordem de fabricacao obrigatoria")
	}
	temOperador := (dto.EmployeeID != nil && *dto.EmployeeID > 0) || strings.TrimSpace(dto.Badge) != ""
	if !temOperador && (uc.Equipe == nil || len(dto.Crew) == 0) {
		return nil, errorsuc.NewValidationError("informe o operador")
	}
	if err := conferirHorasDoApontamento(dto.StartTime, dto.EndTime); err != nil {
		return nil, err
	}
	// Data vazia é hoje; data mal digitada é erro (antes virava "hoje" em silêncio).
	if msg := datetime.PrimeiraInvalida(datetime.Campo("data do apontamento", &dto.AppointmentDate)); msg != "" {
		return nil, errorsuc.NewValidationError(msg)
	}
	appointmentDate := datetime.ParseDateOrDefault(dto.AppointmentDate, time.Now())

	var equipe *employeeuc.Crew
	if uc.Equipe != nil {
		membros := make([]employeeuc.CrewMemberInput, 0, len(dto.Crew)+1)
		if temOperador {
			membros = append(membros, employeeuc.CrewMemberInput{CodeOrID: dto.EmployeeID, Badge: dto.Badge, PIN: dto.PIN, Hours: dto.Hours})
		}
		for _, m := range dto.Crew {
			membros = append(membros, employeeuc.CrewMemberInput{CodeOrID: m.EmployeeID, Badge: m.Badge, PIN: m.PIN, Hours: m.Hours})
		}
		if equipe, err = uc.Equipe.PrepareCrew(ctx, employeeuc.CrewInput{Members: membros, OrderOperationID: dto.OperationID,
			MachineID: dto.MachineID, Day: appointmentDate, DefaultHours: horasDoIntervalo(dto.StartTime, dto.EndTime)}); err != nil {
			return nil, err
		}
		lider := equipe.LeaderID()
		dto.EmployeeID = &lider
	} else {
		if dto.EmployeeID == nil || *dto.EmployeeID <= 0 {
			return nil, errorsuc.NewValidationError("informe o operador")
		}
		operador, err := employeeresolution.ResolveID(ctx, uc.Employees, *dto.EmployeeID)
		if err != nil {
			return nil, err
		}
		dto.EmployeeID = &operador
	}
	if dto.ProducedQty.IsNegative() || dto.ScrappedQty.IsNegative() || !dto.ProducedQty.Add(dto.ScrappedQty).IsPositive() {
		return nil, errorsuc.NewValidationError("quantidades boas/refugadas devem ser nao negativas e possuir total maior que zero")
	}
	if dto.ScrappedQty.IsPositive() && (dto.ScrapReason == nil || strings.TrimSpace(*dto.ScrapReason) == "") {
		return nil, errorsuc.NewValidationError("informe o motivo do refugo")
	}

	appointment := &entity.ProductionAppointment{
		ProductionOrderID: dto.ProductionOrderID,
		MachineID:         dto.MachineID,
		EmployeeID:        dto.EmployeeID,
		AppointmentDate:   appointmentDate,
		StartTime:         dto.StartTime,
		EndTime:           dto.EndTime,
		ProducedQty:       dto.ProducedQty,
		ScrappedQty:       dto.ScrappedQty,
		ScrapReason:       dto.ScrapReason,
		Notes:             dto.Notes,
		CreatedBy:         dto.CreatedBy,
		OperationID:       dto.OperationID,
	}

	// Os materiais são lidos antes de gravar qualquer coisa: se a leitura
	// falhar, nada é gravado.
	var baixas []*stockentity.StockMovement
	var foto *entity.FotoDasBaixas
	var ordemID int64
	if uc.shouldBackflush(dto) {
		if baixas, foto, ordemID, err = uc.planejarBaixas(ctx, dto); err != nil {
			return nil, err
		}
	}

	emTransacao := uc.Transacao
	if emTransacao == nil {
		emTransacao = func(ctx context.Context, fn func(ApontamentoRepos) error) error {
			return fn(ApontamentoRepos{Ordens: uc.Repo, Estoque: uc.StockRepo, Pessoas: uc.Pessoas})
		}
	}
	var saved *entity.ProductionAppointment
	err = emTransacao(ctx, func(r ApontamentoRepos) error {
		var err error
		// Sob a trava da OF, confere que as baixas foram calculadas sobre o que
		// está gravado: dois apontamentos juntos baixavam a mesma fração (QA-036).
		if c, ok := r.Ordens.(conferenciaDasBaixas); ok && foto != nil && len(baixas) > 0 {
			if err := c.ConferirBaixasTravada(ctx, ordemID, *foto); err != nil {
				return err
			}
		}
		if saved, err = r.Ordens.AddAppointment(ctx, appointment); err != nil {
			return err
		}
		if equipe != nil && r.Pessoas != nil {
			if err := r.Pessoas.RecordLabor(ctx, equipe.Entries(dto.ProductionOrderID, dto.OperationID, &saved.ID,
				appointmentDate, employeeentity.LaborFromAppointment, dto.CreatedBy)); err != nil {
				return err
			}
		}
		for _, mov := range baixas {
			if _, err := r.Estoque.CreateMovement(ctx, mov); err != nil {
				return fmt.Errorf("baixando o material %d da OF: %w", mov.ItemCode, err)
			}
			// A baixa automática é consumo da OF: sem a linha, a lista de
			// consumos ficava vazia e o material "atendido 0" — e a tela
			// convidava a uma segunda baixa manual.
			almox := mov.WarehouseID
			if _, err := r.Ordens.AddConsumption(ctx, &entity.ProductionConsumption{
				ProductionOrderID: dto.ProductionOrderID, AppointmentID: &saved.ID, ItemCode: mov.ItemCode,
				ConsumedQty: mov.Quantity, WarehouseID: &almox, Lot: mov.Lot, ConsumptionDate: appointmentDate,
				Notes: &notaBaixaAutomatica, CreatedBy: dto.CreatedBy,
			}); err != nil {
				return fmt.Errorf("registrando o consumo automático do material %d: %w", mov.ItemCode, err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if equipe != nil {
		saved.Warnings = equipe.Warnings
		for _, m := range equipe.Members {
			saved.Crew = append(saved.Crew, entity.AppointmentWorker{EmployeeID: m.EmployeeID, Name: m.Name, Hours: m.Hours})
		}
	}
	return saved, nil
}

// horasDoIntervalo: as horas entre início e fim (virando a meia-noite quando o
// fim é menor); sem os dois, zero.
func horasDoIntervalo(inicio, fim *string) decimal.Decimal {
	ler := func(v *string) (time.Time, bool) {
		if v == nil {
			return time.Time{}, false
		}
		for _, formato := range []string{"15:04", "15:04:05"} {
			if t, err := time.Parse(formato, strings.TrimSpace(*v)); err == nil {
				return t, true
			}
		}
		return time.Time{}, false
	}
	a, ok1 := ler(inicio)
	b, ok2 := ler(fim)
	if !ok1 || !ok2 {
		return decimal.Zero
	}
	d := b.Sub(a)
	if d < 0 {
		d += 24 * time.Hour
	}
	return decimal.NewFromFloat(d.Hours()).Round(4)
}

var notaBaixaAutomatica = "Baixa automática do apontamento"

func (uc *AddAppointmentUseCase) shouldBackflush(dto request.AddAppointmentDTO) bool {
	return uc.StockRepo != nil && dto.ProducedQty.IsPositive()
}

// planejarBaixas calcula as saídas automáticas dos materiais da OF para o
// bom acumulado depois deste apontamento (ver baixa_automatica_da_of.go).
// Falha de leitura é erro: nada é gravado.
func (uc *AddAppointmentUseCase) planejarBaixas(ctx context.Context, dto request.AddAppointmentDTO) ([]*stockentity.StockMovement, *entity.FotoDasBaixas, int64, error) {
	order, err := uc.Repo.GetByCode(ctx, dto.ProductionOrderID)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("lendo a OF para a baixa dos materiais: %w", err)
	}
	materiais, err := lerMateriaisAutomaticos(ctx, uc.Repo, order.ID)
	if err != nil || len(materiais) == 0 {
		return nil, nil, 0, err
	}
	baixado := map[int64]decimal.Decimal{}
	apontadoAntes := decimal.Zero
	var foto *entity.FotoDasBaixas
	if b, ok := uc.Repo.(baixasDaOrdemRepository); ok {
		var entregue decimal.Decimal
		if baixado, entregue, apontadoAntes, err = b.BaixasDaOrdem(ctx, order.ID); err != nil {
			return nil, nil, 0, err
		}
		foto = &entity.FotoDasBaixas{Baixado: baixado, Entregue: entregue, Apontado: apontadoAntes}
	}
	fracao := fracaoProduzida(apontadoAntes.Add(dto.ProducedQty), order.PlannedQty)
	return baixasAutomaticas(materiais, baixado, fracao, dto.BackflushWarehouseID, stockentity.MovementTypeOut, nil, order.ID, dto.CreatedBy), foto, order.ID, nil
}

// conferenciaDasBaixas é implementada pelo repositório ligado à transação.
type conferenciaDasBaixas interface {
	ConferirBaixasTravada(ctx context.Context, ordem int64, foto entity.FotoDasBaixas) error
}

// conferirHorasDoApontamento valida a hora de início e de fim (HH:MM ou
// HH:MM:SS). Hora em outro formato chegava ao banco e voltava como "erro
// interno do servidor".
func conferirHorasDoApontamento(inicio, fim *string) error {
	ler := func(rotulo string, v *string) (*time.Time, error) {
		if v == nil || strings.TrimSpace(*v) == "" {
			return nil, nil
		}
		texto := strings.TrimSpace(*v)
		for _, formato := range []string{"15:04", "15:04:05"} {
			if t, err := time.Parse(formato, texto); err == nil {
				return &t, nil
			}
		}
		return nil, errorsuc.NewValidationError("a hora de " + rotulo + " deve estar no formato HH:MM (ex.: 08:30)")
	}
	if _, err := ler("início", inicio); err != nil {
		return err
	}
	// Fim menor que o início é válido: turno que vira a noite (22:00 → 06:00).
	_, err := ler("fim", fim)
	return err
}
