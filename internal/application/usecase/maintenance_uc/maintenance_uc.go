package maintenance_uc

import (
	"context"
	"errors"

	"fmt"
	"github.com/jackc/pgx/v5/pgconn"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/maintenance/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/maintenance/repository"
)

type MaintenanceUseCase struct {
	repo repository.MaintenanceRepository
	auth ports.AuthService
}

func New(repo repository.MaintenanceRepository, auth ports.AuthService) *MaintenanceUseCase {
	return &MaintenanceUseCase{repo: repo, auth: auth}
}

// ─── plans ────────────────────────────────────────────────────────────────────

type CreatePlanDTO struct {
	MachineID      int64   `json:"machine_id"`
	WorkCenterID   *int64  `json:"work_center_id,omitempty"`
	Description    string  `json:"description"`
	Frequency      string  `json:"frequency"`
	FrequencyDays  int     `json:"frequency_days"`
	EstimatedHours float64 `json:"estimated_hours"`
}

func (uc *MaintenanceUseCase) CreatePlan(ctx context.Context, dto CreatePlanDTO) (*response.MaintenancePlanResponse, error) {
	createdBy, err := uc.auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	plan, err := entity.NewMaintenancePlan(
		dto.MachineID,
		dto.WorkCenterID,
		dto.Description,
		entity.Frequency(dto.Frequency),
		dto.FrequencyDays,
		dto.EstimatedHours,
		createdBy,
	)
	if err != nil {
		return nil, err
	}
	created, err := uc.repo.CreatePlan(ctx, plan)
	if err != nil {
		return nil, err
	}
	return toMaintenancePlanResponse(created), nil
}

func (uc *MaintenanceUseCase) GetPlan(ctx context.Context, id int64) (*response.MaintenancePlanResponse, error) {
	p, err := uc.repo.GetPlanByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return toMaintenancePlanResponse(p), nil
}

func (uc *MaintenanceUseCase) ListPlans(ctx context.Context, onlyActive bool) ([]*response.MaintenancePlanResponse, error) {
	list, err := uc.repo.ListPlans(ctx, onlyActive)
	if err != nil {
		return nil, err
	}
	return toMaintenancePlanResponses(list), nil
}

func (uc *MaintenanceUseCase) ListPlansByMachine(ctx context.Context, machineID int64) ([]*response.MaintenancePlanResponse, error) {
	list, err := uc.repo.ListPlansByMachine(ctx, machineID)
	if err != nil {
		return nil, err
	}
	return toMaintenancePlanResponses(list), nil
}

func (uc *MaintenanceUseCase) DeactivatePlan(ctx context.Context, id int64) error {
	return uc.repo.DeactivatePlan(ctx, id)
}

// ─── orders ───────────────────────────────────────────────────────────────────

type CreateOrderDTO struct {
	PlanID         int64   `json:"plan_id"`
	WorkCenterID   *int64  `json:"work_center_id,omitempty"`
	ScheduledDate  string  `json:"scheduled_date"` // "2006-01-02"
	EstimatedHours float64 `json:"estimated_hours"`
}

func (uc *MaintenanceUseCase) CreateOrder(ctx context.Context, dto CreateOrderDTO) (*response.MaintenanceOrderResponse, error) {
	scheduledDate, err := time.Parse("2006-01-02", dto.ScheduledDate)
	if err != nil {
		return nil, errorsuc.NewValidationError("o campo 'scheduled_date' deve estar no formato AAAA-MM-DD")
	}
	plan, err := uc.repo.GetPlanByID(ctx, dto.PlanID)
	if err != nil {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("plano de manutenção %d não encontrado — selecione um cadastro existente", dto.PlanID))
	}
	if !plan.IsActive {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o plano de manutenção %d está desativado: reative-o para abrir ordem", dto.PlanID))
	}
	workCenterID := dto.WorkCenterID
	if workCenterID == nil {
		workCenterID = plan.WorkCenterID
	}
	estimatedHours := dto.EstimatedHours
	if estimatedHours <= 0 {
		estimatedHours = plan.EstimatedHours
	}
	machineID := plan.MachineID
	order, err := entity.NewMaintenanceOrder(dto.PlanID, &machineID, workCenterID, scheduledDate, estimatedHours)
	if err != nil {
		return nil, err
	}
	created, err := uc.repo.CreateOrder(ctx, order)
	if err != nil {
		return nil, err
	}
	return toMaintenanceOrderResponse(created), nil
}

type AdvanceOrderDTO struct {
	OrderID     int64    `json:"order_id"`
	Status      string   `json:"status"`
	ActualHours *float64 `json:"actual_hours,omitempty"`
	Notes       *string  `json:"notes,omitempty"`
}

func (uc *MaintenanceUseCase) AdvanceOrder(ctx context.Context, dto AdvanceOrderDTO) (*response.MaintenanceOrderResponse, error) {
	order, err := uc.repo.GetOrderByID(ctx, dto.OrderID)
	if err != nil {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("ordem %d não encontrada", dto.OrderID))
	}

	de, nova := order.Status, entity.OrderStatus(dto.Status)
	if !de.PodeIrPara(nova) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("a ordem %d está %s e não pode passar para %q", order.ID, de, dto.Status))
	}
	if nova == entity.OrderStatusDone && (dto.ActualHours == nil || *dto.ActualHours <= 0) {
		return nil, errorsuc.NewValidationError("informe as horas gastas para concluir a ordem de manutenção")
	}
	order.Status = nova
	if dto.ActualHours != nil {
		order.ActualHours = dto.ActualHours
	}
	if dto.Notes != nil { // sem observação nova, mantém a que havia
		order.Notes = dto.Notes
	}

	now := time.Now()
	var proxima *time.Time
	switch order.Status {
	case entity.OrderStatusInProgress:
		if order.StartedAt == nil {
			order.StartedAt = &now
		}
	case entity.OrderStatusDone:
		order.CompletedAt = &now
		// QA-077: concluída, o plano registra a execução e anda para a próxima
		// data — antes nada mudava e a preventiva não voltava a ser gerada.
		plan, err := uc.repo.GetPlanByID(ctx, order.PlanID)
		if err != nil {
			return nil, err
		}
		if plan.FrequencyDays > 0 {
			// Conta da execução; adiantada, conta da data programada (senão a
			// próxima cairia no mesmo dia da que acabou de ser feita).
			base := now
			if order.ScheduledDate.After(base) {
				base = order.ScheduledDate
			}
			p := base.AddDate(0, 0, plan.FrequencyDays)
			proxima = &p
		}
	}

	if err := uc.repo.AvancarOrdem(ctx, order, de, proxima); err != nil {
		return nil, err
	}
	updated, err := uc.repo.GetOrderByID(ctx, order.ID)
	if err != nil {
		return nil, err
	}
	return toMaintenanceOrderResponse(updated), nil
}

func (uc *MaintenanceUseCase) ListOrdersByPlan(ctx context.Context, planID int64) ([]*response.MaintenanceOrderResponse, error) {
	list, err := uc.repo.ListOrdersByPlan(ctx, planID)
	if err != nil {
		return nil, err
	}
	return toMaintenanceOrderResponses(list), nil
}

func (uc *MaintenanceUseCase) ListOrdersByWorkCenter(ctx context.Context, workCenterID int64, from, to time.Time) ([]*response.MaintenanceOrderResponse, error) {
	list, err := uc.repo.ListOrdersByWorkCenter(ctx, workCenterID, from, to)
	if err != nil {
		return nil, err
	}
	return toMaintenanceOrderResponses(list), nil
}

// GenerateOrders auto-creates maintenance orders for all active plans whose
// next_scheduled_at falls within the planning horizon (today + horizonDays).
func (uc *MaintenanceUseCase) GenerateOrders(ctx context.Context, horizonDays int) (int, error) {
	plans, err := uc.repo.ListPlans(ctx, true)
	if err != nil {
		return 0, err
	}
	horizon := time.Now().AddDate(0, 0, horizonDays)
	created := 0
	for _, plan := range plans {
		if plan.NextScheduledAt == nil || plan.NextScheduledAt.After(horizon) {
			continue
		}
		scheduled := *plan.NextScheduledAt
		exists, err := uc.repo.ExistsOrderForPlanAndDate(ctx, plan.ID, scheduled)
		if err != nil {
			return created, fmt.Errorf("conferindo a ordem do plano %d: %w", plan.ID, err)
		}
		if exists {
			continue
		}
		// Plano com dado inválido ou falha ao gravar param a geração dizendo qual
		// plano: antes ele só não gerava ordem, e a manutenção não acontecia.
		order, err := entity.NewMaintenanceOrder(
			plan.ID, &plan.MachineID, plan.WorkCenterID, scheduled, plan.EstimatedHours,
		)
		if err != nil {
			return created, errorsuc.NewValidationError(fmt.Sprintf("plano de manutenção %d: %s", plan.ID, err.Error()))
		}
		if _, err := uc.repo.CreateOrder(ctx, order); err != nil {
			// Outra geração ao mesmo tempo já criou esta ordem (índice único da
			// migração 550): não é erro, só não conta duas vezes.
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				continue
			}
			return created, fmt.Errorf("gerando a ordem do plano %d: %w", plan.ID, err)
		}
		created++
	}
	return created, nil
}
