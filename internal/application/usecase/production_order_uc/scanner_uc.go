package production_order_uc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	employeeuc "github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	employeeentity "github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/production_order/repository"
	"github.com/shopspring/decimal"
)

type ProductionScannerUseCase struct {
	Repo repository.ProductionScannerRepository
	Auth ports.AuthService
	// CustoAutomatico recalcula o custo real da OF depois da leitura que
	// apontou peças ou fechou etapa (horas). Opcional.
	CustoAutomatico *SettleProductionCostUseCase
	// Equipe identifica o operador (id do posto ou crachá + PIN) e confere as
	// habilitações da etapa e da máquina. Opcional.
	Equipe EquipePreparer
}

func (uc *ProductionScannerUseCase) CreateToken(ctx context.Context, dto request.CreateProductionScanTokenDTO) (*response.ProductionScanTokenResponse, error) {
	if !uc.Auth.CanReleaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	enterpriseID, err := uc.Auth.EnterpriseID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	userID, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	if dto.ProductionOrderID <= 0 {
		return nil, errorsuc.NewValidationError("ordem de fabricacao obrigatoria")
	}
	var validUntil *time.Time
	if dto.ValidUntil != nil {
		parsed, e := time.Parse(time.RFC3339, *dto.ValidUntil)
		if e != nil {
			return nil, errorsuc.NewValidationError("valid_until deve estar em RFC3339")
		}
		validUntil = &parsed
	}
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return nil, fmt.Errorf("gerar token: %w", err)
	}
	token := "OF1_" + base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(token))
	record := &entity.ScanToken{EnterpriseID: enterpriseID, ProductionOrderID: dto.ProductionOrderID, OperationID: dto.OperationID, TokenHash: hash[:], ValidUntil: validUntil, CreatedBy: userID}
	if err = uc.Repo.CreateScanToken(ctx, record); err != nil {
		return nil, err
	}
	return &response.ProductionScanTokenResponse{Token: token, BarcodeValue: token, ProductionOrderID: dto.ProductionOrderID, OperationID: dto.OperationID, ValidUntil: validUntil}, nil
}

func (uc *ProductionScannerUseCase) Scan(ctx context.Context, dto request.ProductionScanDTO) (*entity.ScanResult, error) {
	if !uc.Auth.CanReportProduction(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	enterpriseID, err := uc.Auth.EnterpriseID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	userID, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	action := entity.ScanAction(strings.ToUpper(strings.TrimSpace(dto.Action)))
	if action != entity.ScanResolve && action != entity.ScanStart && action != entity.ScanAppoint && action != entity.ScanComplete {
		return nil, errorsuc.NewValidationError("acao deve ser RESOLVER, INICIAR, APONTAR ou CONCLUIR")
	}
	if strings.TrimSpace(dto.Token) == "" || strings.TrimSpace(dto.IdempotencyKey) == "" || strings.TrimSpace(dto.DeviceID) == "" {
		return nil, errorsuc.NewValidationError("informe o token, a chave de controle de duplicidade e o dispositivo")
	}
	good, e := decimal.NewFromString(defaultZero(dto.GoodQuantity))
	if e != nil {
		return nil, errorsuc.NewValidationError("quantidade boa inválida")
	}
	scrap, e := decimal.NewFromString(defaultZero(dto.ScrapQuantity))
	if e != nil {
		return nil, errorsuc.NewValidationError("quantidade de refugo inválida")
	}
	hours, e := decimal.NewFromString(defaultZero(dto.Hours))
	if e != nil {
		return nil, errorsuc.NewValidationError("quantidade de horas inválida")
	}
	if good.IsNegative() || scrap.IsNegative() || hours.IsNegative() {
		return nil, errorsuc.NewValidationError("quantidades e horas nao podem ser negativas")
	}
	if action == entity.ScanAppoint && (dto.EmployeeID == nil || *dto.EmployeeID <= 0) && strings.TrimSpace(dto.Badge) == "" {
		return nil, errorsuc.NewValidationError("informe o operador")
	}
	if scrap.IsPositive() && (dto.ScrapReason == nil || strings.TrimSpace(*dto.ScrapReason) == "") {
		return nil, errorsuc.NewValidationError("informe o motivo do refugo")
	}
	payload, _ := json.Marshal(dto)
	fingerprint := sha256.Sum256(payload)
	tokenHash := sha256.Sum256([]byte(dto.Token))
	command := entity.ScanCommand{EnterpriseID: enterpriseID, UserID: userID, TokenHash: tokenHash[:], Action: action, IdempotencyKey: dto.IdempotencyKey, DeviceID: dto.DeviceID, Fingerprint: fingerprint[:], EmployeeID: dto.EmployeeID, MachineID: dto.MachineID, GoodQuantity: good, ScrapQuantity: scrap, Hours: hours, ScrapReason: dto.ScrapReason, CompleteOperation: dto.CompleteOperation}
	var avisos []string
	if action == entity.ScanAppoint && uc.Equipe != nil {
		ordem, etapa, err := uc.Repo.ScanTarget(ctx, enterpriseID, tokenHash[:])
		if err != nil {
			return nil, err
		}
		// O posto guarda o id do operador; o crachá dispensa a escolha.
		membro := employeeuc.CrewMemberInput{ID: dto.EmployeeID, Badge: dto.Badge, PIN: dto.PIN, Hours: &hours}
		if strings.TrimSpace(dto.Badge) != "" {
			membro.ID = nil
		}
		hoje := time.Now()
		equipe, err := uc.Equipe.PrepareCrew(ctx, employeeuc.CrewInput{Members: []employeeuc.CrewMemberInput{membro},
			OrderOperationID: etapa, MachineID: dto.MachineID, Day: hoje})
		if err != nil {
			return nil, err
		}
		lider := equipe.LeaderID()
		command.EmployeeID = &lider
		command.Labor = equipe.Entries(ordem, etapa, nil, hoje, employeeentity.LaborFromScan, userID)
		avisos = equipe.Warnings
	}
	res, err := uc.Repo.ExecuteScan(ctx, command)
	if res != nil && len(avisos) > 0 {
		res.Warnings = avisos
	}
	// A leitura que aponta mexe no custo como o apontamento da tela: material
	// da baixa automática, peças e horas da etapa. Repetição não muda nada.
	if err == nil && res != nil && !res.Replayed && action == entity.ScanAppoint {
		uc.CustoAutomatico.Atualizar(ctx, res.ProductionOrderID)
	}
	return res, err
}
func defaultZero(v string) string {
	if strings.TrimSpace(v) == "" {
		return "0"
	}
	return v
}
