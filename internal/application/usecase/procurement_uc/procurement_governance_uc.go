package procurement_uc

import (
	"context"
	"errors"
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/google/uuid"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/entity"
	"github.com/jackc/pgx/v5"
)

// ---- IQF auto-computation (avaliação de fornecedor a partir de dados reais) ----

// ComputeSupplierScorecard calcula o IQF do período pela avaliação de cada
// recebimento (prazo, quantidade, qualidade e documentação — pacote iqf) com os
// critérios da empresa; comercial e atendimento são notas do avaliador e só
// entram quando informadas. Com Persist o resultado vai para o histórico.
func (uc *UseCase) ComputeSupplierScorecard(ctx context.Context, dto request.ComputeSupplierScorecardDTO) (*response.SupplierScorecardResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if dto.SupplierCode <= 0 {
		return nil, errorsuc.NewValidationError("informe o fornecedor")
	}
	start, err := time.Parse("2006-01-02", dto.PeriodStart)
	if err != nil {
		return nil, fmt.Errorf("início do período inválido: %w", err)
	}
	end, err := time.Parse("2006-01-02", dto.PeriodEnd)
	if err != nil {
		return nil, fmt.Errorf("fim do período inválido: %w", err)
	}
	if end.Before(start) {
		return nil, errorsuc.NewValidationError("o fim do período deve ser igual ou posterior ao início")
	}
	score, resumo, err := uc.scorecardDoPeriodo(ctx, dto.SupplierCode, start, end, dto.CommercialScore, dto.ServiceScore)
	if err != nil {
		return nil, err
	}
	score.Notes = dto.Notes

	out := toScorecardResponse(score)
	out.Resumo = resumo
	out.Computed = true
	if dto.Persist {
		actor, errUsuario := uc.Auth.UserID(ctx)
		if errUsuario != nil {
			return nil, errorsuc.ErrUnauthorized
		}
		score.CreatedBy = &actor
		created, err := uc.Repo.CreateSupplierScorecard(ctx, score)
		if err != nil {
			return nil, err
		}
		out = toScorecardResponse(created)
		out.Resumo = resumo
		out.Computed = true
		out.Persisted = true
	}
	return out, nil
}

// ratioScore returns num/den as a 0..100 score, defaulting to 100 when there is no
// denominator (no data to penalize the supplier).
func ratioScore(num, den float64) float64 {
	if den <= 0 {
		return 100
	}
	score := num / den * 100
	if score < 0 {
		return 0
	}
	if score > 100 {
		return 100
	}
	return score
}

func overallIQF(quality, delivery, commercial, service float64) float64 {
	return quality*0.40 + delivery*0.30 + commercial*0.20 + service*0.10
}

// ---- Approval limits (alçada de valores) ----

func (uc *UseCase) CreateApprovalLimit(ctx context.Context, dto request.CreateApprovalLimitDTO) (*response.ApprovalLimitResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	enterpriseCode, err := uc.Auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	dto.EnterpriseCode = enterpriseCode
	switch dto.Scope {
	case "GLOBAL", "SUPPLIER", "COST_CENTER", "CATEGORY":
	default:
		return nil, errorsuc.NewValidationError("escopo deve ser GLOBAL, SUPPLIER, COST_CENTER ou CATEGORY")
	}
	if dto.Scope != "GLOBAL" && (dto.ScopeRef == nil || *dto.ScopeRef == "") {
		return nil, errorsuc.NewValidationError("scope_ref é obrigatório quando o escopo não é GLOBAL")
	}
	if dto.AutoApproveMax.IsNegative() {
		return nil, errorsuc.NewValidationError("limite de aprovação automática deve ser maior ou igual a zero")
	}
	if dto.BlockAbove != nil && dto.BlockAbove.LessThan(dto.AutoApproveMax) {
		return nil, errorsuc.NewValidationError("limite de bloqueio deve ser maior ou igual ao limite de aprovação automática")
	}
	if dto.Currency == "" {
		dto.Currency = "BRL"
	}
	validFrom, err := parseOptionalDate(dto.ValidFrom, time.Now())
	if err != nil {
		return nil, fmt.Errorf("data inicial inválida: %w", err)
	}
	validTo, err := parseDatePtr(dto.ValidTo)
	if err != nil {
		return nil, fmt.Errorf("data final inválida: %w", err)
	}
	actor, errUsuario := uc.Auth.UserID(ctx)
	if errUsuario != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	limit := &entity.ApprovalLimit{
		EnterpriseCode: dto.EnterpriseCode,
		Scope:          dto.Scope,
		ScopeRef:       dto.ScopeRef,
		Currency:       dto.Currency,
		AutoApproveMax: dto.AutoApproveMax,
		BlockAbove:     dto.BlockAbove,
		ValidFrom:      validFrom,
		ValidTo:        validTo,
		Notes:          dto.Notes,
		CreatedBy:      &actor,
	}
	created, err := uc.Repo.CreateApprovalLimit(ctx, limit)
	if err != nil {
		return nil, err
	}
	return toApprovalLimitResponse(created), nil
}

func (uc *UseCase) ListApprovalLimits(ctx context.Context, enterpriseCode int64) ([]*response.ApprovalLimitResponse, error) {
	authEnterprise, err := uc.Auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	enterpriseCode = authEnterprise
	limits, err := uc.Repo.ListApprovalLimits(ctx, enterpriseCode)
	if err != nil {
		return nil, err
	}
	out := make([]*response.ApprovalLimitResponse, 0, len(limits))
	for _, l := range limits {
		out = append(out, toApprovalLimitResponse(l))
	}
	return out, nil
}

// EvaluatePurchaseApproval resolves the applicable approval rule for a purchase
// amount. When no rule is configured the purchase is auto-approvable (no alçada
// control). Implements the purchase_order_uc.ApprovalPolicy port.
func (uc *UseCase) EvaluatePurchaseApproval(ctx context.Context, enterpriseCode int64, supplierCode *int64, amount decimal.Decimal) (*entity.ApprovalDecision, error) {
	authEnterprise, authErr := uc.Auth.EnterpriseCode(ctx)
	if authErr != nil {
		return nil, authErr
	}
	enterpriseCode = authEnterprise
	var supplierRef *string
	if supplierCode != nil {
		s := strconv.FormatInt(*supplierCode, 10)
		supplierRef = &s
	}
	limit, err := uc.Repo.FindApprovalLimit(ctx, enterpriseCode, supplierRef, nil, nil)
	if err == pgx.ErrNoRows {
		// No rule configured: no alçada control, auto-approve.
		return &entity.ApprovalDecision{AutoApprove: true}, nil
	}
	if err != nil {
		return nil, err
	}
	decision := &entity.ApprovalDecision{
		Ceiling:     limit.AutoApproveMax,
		HardCeiling: limit.BlockAbove,
		LimitID:     &limit.ID,
		// Valores em centavos, comparados exatos.
		AutoApprove: !amount.GreaterThan(limit.AutoApproveMax),
	}
	if limit.BlockAbove != nil && amount.GreaterThan(*limit.BlockAbove) {
		decision.Blocked = true
	}
	return decision, nil
}

// ---- Supplier contracts ----

func (uc *UseCase) CreateSupplierContract(ctx context.Context, dto request.CreateSupplierContractDTO) (*response.SupplierContractResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if dto.SupplierCode <= 0 {
		return nil, errorsuc.NewValidationError("informe o fornecedor")
	}
	if dto.ContractNumber == "" {
		return nil, errorsuc.NewValidationError("informe o número do contrato")
	}
	enterpriseCode, err := uc.Auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	dto.EnterpriseCode = enterpriseCode
	if dto.Currency == "" {
		dto.Currency = "BRL"
	}
	status := dto.Status
	if status == "" {
		status = "DRAFT"
	}
	// O contrato nasce em rascunho ou já ativo; suspender, encerrar e
	// cancelar são passos depois.
	if status != "DRAFT" && status != "ACTIVE" {
		return nil, errorsuc.NewValidationError("o contrato novo fica em rascunho ou ativo")
	}
	// Liberação: o preço contratado vira pedido aprovado sozinho dentro da
	// alçada — o contrato entra em vigor só por quem aprova (como ativá-lo).
	if status == "ACTIVE" && uc.Areas != nil {
		ok, err := uc.Areas.PodeNoModulo(ctx, acesso.Suprimentos, acesso.Aprovar)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errorsuc.NewForbiddenError("criar o contrato já ativo exige a permissão de aprovar em Suprimentos: grave em rascunho e peça a ativação a quem aprova")
		}
	}
	validFrom, err := parseOptionalDate(dto.ValidFrom, time.Now())
	if err != nil {
		return nil, fmt.Errorf("início da vigência inválido: %w", err)
	}
	validTo, err := parseDatePtr(dto.ValidTo)
	if err != nil {
		return nil, fmt.Errorf("fim da vigência inválido: %w", err)
	}
	if validTo != nil && validTo.Before(validFrom) {
		return nil, errorsuc.NewValidationError("o fim da vigência é antes do início")
	}
	actor, errUsuario := uc.Auth.UserID(ctx)
	if errUsuario != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	contract := &entity.SupplierContract{
		EnterpriseCode: dto.EnterpriseCode,
		SupplierCode:   dto.SupplierCode,
		ContractNumber: dto.ContractNumber,
		Description:    dto.Description,
		Status:         status,
		Currency:       dto.Currency,
		ValidFrom:      validFrom,
		ValidTo:        validTo,
		PriceIndex:     dto.PriceIndex,
		Notes:          dto.Notes,
		CreatedBy:      &actor,
	}
	vistos := map[string]bool{}
	for i, it := range dto.Items {
		if it.ItemCode <= 0 {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("escolha o item da linha %d do contrato", i+1))
		}
		if !it.ContractedQty.IsPositive() {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("informe a quantidade contratada do item %d", it.ItemCode))
		}
		if !it.UnitPrice.IsPositive() {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("informe o preço contratado do item %d", it.ItemCode))
		}
		if it.MinOrderQty.IsNegative() || it.MinOrderQty.GreaterThan(it.ContractedQty) {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("o lote mínimo do item %d tem de ficar entre zero e a quantidade contratada", it.ItemCode))
		}
		chave := fmt.Sprintf("%d|%s", it.ItemCode, it.Mask)
		if vistos[chave] {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("o item %d aparece duas vezes no contrato", it.ItemCode))
		}
		vistos[chave] = true
		contract.Items = append(contract.Items, &entity.SupplierContractItem{
			ItemCode:      it.ItemCode,
			Mask:          it.Mask,
			Unit:          it.Unit,
			ContractedQty: it.ContractedQty,
			UnitPrice:     it.UnitPrice,
			MinOrderQty:   it.MinOrderQty,
			Notes:         it.Notes,
		})
	}
	if status == "ACTIVE" {
		hoje, err := uc.hojeDaEmpresa(ctx)
		if err != nil {
			return nil, err
		}
		if err := contract.ConferirAtivacao(hoje); err != nil {
			return nil, errorsuc.NewValidationError(err.Error())
		}
	}
	created, err := uc.Repo.CreateSupplierContract(ctx, contract)
	if err != nil {
		return nil, err
	}
	return toSupplierContractResponse(created), nil
}

// hojeDaEmpresa: a data de hoje no fuso da empresa (a mesma que os gatilhos
// do banco usam para a vigência do contrato).
func (uc *UseCase) hojeDaEmpresa(ctx context.Context) (time.Time, error) {
	if h, ok := uc.Repo.(interface {
		HojeDaEmpresa(context.Context) (time.Time, error)
	}); ok {
		return h.HojeDaEmpresa(ctx)
	}
	return time.Now(), nil
}

func (uc *UseCase) GetSupplierContract(ctx context.Context, id int64) (*response.SupplierContractResponse, error) {
	contract, err := uc.Repo.GetSupplierContract(ctx, id)
	if err != nil {
		return nil, err
	}
	return toSupplierContractResponse(contract), nil
}

func (uc *UseCase) ListSupplierContracts(ctx context.Context, supplierCode int64, status string) ([]*response.SupplierContractResponse, error) {
	contracts, err := uc.Repo.ListSupplierContracts(ctx, supplierCode, status)
	if err != nil {
		return nil, err
	}
	out := make([]*response.SupplierContractResponse, 0, len(contracts))
	for _, c := range contracts {
		out = append(out, toSupplierContractResponse(c))
	}
	return out, nil
}

func (uc *UseCase) UpdateSupplierContractStatus(ctx context.Context, id int64, dto request.UpdateSupplierContractStatusDTO) (*response.SupplierContractResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if !validContractStatus(dto.Status) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("situação %q inválida", dto.Status))
	}
	atual, err := uc.Repo.GetSupplierContract(ctx, id)
	if err != nil {
		return nil, err
	}
	if !entity.TransicaoDeContratoPermitida(atual.Status, dto.Status) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o contrato %s está %s e não pode passar para %s",
			atual.ContractNumber, entity.SituacaoDoContrato(atual.Status), entity.SituacaoDoContrato(dto.Status)))
	}
	if dto.Status == "ACTIVE" {
		hoje, err := uc.hojeDaEmpresa(ctx)
		if err != nil {
			return nil, err
		}
		if err := atual.ConferirAtivacao(hoje); err != nil {
			return nil, errorsuc.NewValidationError(err.Error())
		}
	}
	// Encerrar e cancelar conferem o que pende nos próximos 30 dias e cancelam
	// o saldo de depois (VCON0200).
	if dto.Status == "CLOSED" || dto.Status == "CANCELLED" {
		if enc, ok := uc.Repo.(interface {
			EncerrarContrato(ctx context.Context, id int64, status string, hoje time.Time, ator uuid.UUID) (*entity.SupplierContract, error)
		}); ok {
			hoje, err := uc.hojeDaEmpresa(ctx)
			if err != nil {
				return nil, err
			}
			ator, err := uc.Auth.UserID(ctx)
			if err != nil {
				return nil, err
			}
			contract, err := enc.EncerrarContrato(ctx, id, dto.Status, hoje, ator)
			if err != nil {
				return nil, err
			}
			return toSupplierContractResponse(contract), nil
		}
	}
	contract, err := uc.Repo.UpdateSupplierContractStatus(ctx, id, dto.Status)
	if err != nil {
		return nil, err
	}
	return toSupplierContractResponse(contract), nil
}

func (uc *UseCase) ConsumeSupplierContract(ctx context.Context, id int64, dto request.ConsumeSupplierContractDTO) (*response.SupplierContractItemResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if !dto.Quantity.IsPositive() {
		return nil, errorsuc.NewValidationError("a quantidade deve ser maior que zero")
	}
	contract, err := uc.Repo.GetSupplierContract(ctx, id)
	if err != nil {
		return nil, err
	}
	if contract.Status != "ACTIVE" {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o contrato %s não está ativo (situação: %s)", contract.ContractNumber, entity.SituacaoDoContrato(contract.Status)))
	}
	hoje, err := uc.hojeDaEmpresa(ctx)
	if err != nil {
		return nil, err
	}
	if !contract.Vigente(hoje) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o contrato %s não está vigente hoje", contract.ContractNumber))
	}
	item, err := uc.Repo.FindContractItem(ctx, id, dto.ItemCode, dto.Mask)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o item %d não faz parte do contrato %s", dto.ItemCode, contract.ContractNumber))
	}
	updated, err := uc.Repo.ConsumeContractItem(ctx, item.ID, dto.Quantity)
	if err != nil {
		return nil, err
	}
	return toSupplierContractItemResponse(updated), nil
}

// ---- Consolidated purchase movement history ----

func (uc *UseCase) ListPurchaseMovementHistory(ctx context.Context, supplierCode, itemCode *int64, limit int) ([]*response.PurchaseMovementHistoryResponse, error) {
	rows, err := uc.Repo.ListPurchaseMovementHistory(ctx, supplierCode, itemCode, limit)
	if err != nil {
		return nil, err
	}
	out := make([]*response.PurchaseMovementHistoryResponse, 0, len(rows))
	for _, h := range rows {
		open := h.RequestedQty.Sub(h.ReceivedQty).Sub(h.CancelledQty)
		if open.IsNegative() {
			open = decimal.Zero
		}
		out = append(out, &response.PurchaseMovementHistoryResponse{
			SupplierCode:      h.SupplierCode,
			PurchaseOrderCode: h.PurchaseOrderCode,
			OrderNumber:       h.OrderNumber,
			ItemCode:          h.ItemCode,
			Mask:              h.Mask,
			RequestedQty:      h.RequestedQty.InexactFloat64(),
			ReceivedQty:       h.ReceivedQty.InexactFloat64(),
			CancelledQty:      h.CancelledQty.InexactFloat64(),
			OpenQty:           open.InexactFloat64(),
			UnitPrice:         h.UnitPrice.InexactFloat64(),
			Status:            h.Status,
			EmissionDate:      h.EmissionDate,
			DeliveryDate:      h.DeliveryDate,
		})
	}
	return out, nil
}

// ---- FINS0212: inspection gate driven from purchase receipt ----

// ResolveInspectionRoute returns the inspection warehouse of an active route matching
// the item, and whether a route matched. Implements the
// purchase_order_uc.ReceivingInspectionGate port.
func (uc *UseCase) ResolveInspectionRoute(ctx context.Context, itemCode int64, mask string) (int64, bool) {
	enterpriseCode, authErr := uc.Auth.EnterpriseCode(ctx)
	if authErr != nil {
		return 0, false
	}
	route, err := uc.Repo.FindReceivingInspectionRoute(ctx, enterpriseCode, itemCode, mask, nil)
	if err != nil {
		return 0, false
	}
	return route.InspectionWarehouseID, true
}

func validContractStatus(s string) bool {
	switch s {
	case "DRAFT", "ACTIVE", "SUSPENDED", "CLOSED", "CANCELLED":
		return true
	default:
		return false
	}
}

func toApprovalLimitResponse(l *entity.ApprovalLimit) *response.ApprovalLimitResponse {
	return &response.ApprovalLimitResponse{
		ID:             l.ID,
		EnterpriseCode: l.EnterpriseCode,
		Scope:          l.Scope,
		ScopeRef:       l.ScopeRef,
		Currency:       l.Currency,
		AutoApproveMax: l.AutoApproveMax,
		BlockAbove:     l.BlockAbove,
		IsActive:       l.IsActive,
		ValidFrom:      l.ValidFrom,
		ValidTo:        l.ValidTo,
		Notes:          l.Notes,
		CreatedBy:      l.CreatedBy,
		CreatedAt:      l.CreatedAt,
	}
}

func toSupplierContractResponse(c *entity.SupplierContract) *response.SupplierContractResponse {
	out := &response.SupplierContractResponse{
		ID:             c.ID,
		EnterpriseCode: c.EnterpriseCode,
		SupplierCode:   c.SupplierCode,
		ContractNumber: c.ContractNumber,
		Description:    c.Description,
		Status:         c.Status,
		Currency:       c.Currency,
		ValidFrom:      c.ValidFrom,
		ValidTo:        c.ValidTo,
		PriceIndex:     c.PriceIndex,
		Notes:          c.Notes,
		CreatedBy:      c.CreatedBy,
		CreatedAt:      c.CreatedAt,
	}
	for _, it := range c.Items {
		out.Items = append(out.Items, *toSupplierContractItemResponse(it))
	}
	return out
}

func toSupplierContractItemResponse(it *entity.SupplierContractItem) *response.SupplierContractItemResponse {
	return &response.SupplierContractItemResponse{
		ID:            it.ID,
		ContractID:    it.ContractID,
		ItemCode:      it.ItemCode,
		Mask:          it.Mask,
		Unit:          it.Unit,
		ContractedQty: it.ContractedQty,
		ConsumedQty:   it.ConsumedQty,
		CommittedQty:  it.CommittedQty,
		RemainingQty:  it.RemainingQty(),
		UnitPrice:     it.UnitPrice,
		MinOrderQty:   it.MinOrderQty,
		Notes:         it.Notes,
	}
}

// scorecardDoPeriodo monta o scorecard do período pelo motor do IQF. Critério
// sem avaliação no período (nenhum recebimento com pedido, nenhuma inspeção,
// nenhum checklist) fica nulo — não pesa no IQF e o histórico mostra "—".
func (uc *UseCase) scorecardDoPeriodo(ctx context.Context, supplierCode int64, start, end time.Time, comercial, atendimento *float64) (*entity.SupplierScorecard, *response.IQFResumo, error) {
	if uc.IQF == nil {
		return nil, nil, fmt.Errorf("avaliação de fornecedor não configurada")
	}
	nota := func(v *float64) (*decimal.Decimal, error) {
		if v == nil {
			return nil, nil
		}
		if *v < 0 || *v > 100 {
			return nil, errorsuc.NewValidationError("as notas comercial e de atendimento vão de 0 a 100")
		}
		d := decimal.NewFromFloat(*v).Round(2)
		return &d, nil
	}
	com, err := nota(comercial)
	if err != nil {
		return nil, nil, err
	}
	ate, err := nota(atendimento)
	if err != nil {
		return nil, nil, err
	}
	resumo, criterios, avs, err := uc.IQF.Periodo(ctx, supplierCode, start, end, com, ate)
	if err != nil {
		return nil, nil, err
	}
	pf := func(d *decimal.Decimal) *float64 {
		if d == nil {
			return nil
		}
		v := d.InexactFloat64()
		return &v
	}
	geral := 0.0
	if resumo.IQF != nil {
		geral = resumo.IQF.InexactFloat64()
	}
	s := &entity.SupplierScorecard{
		SupplierCode: supplierCode, PeriodStart: start, PeriodEnd: end,
		QualityScore: pf(resumo.Qualidade), DeliveryScore: pf(resumo.Prazo),
		QuantityScore: pf(resumo.Quantidade), DocumentationScore: pf(resumo.Documentacao), PriceScore: pf(resumo.Preco),
		CommercialScore: pf(resumo.Comercial), ServiceScore: pf(resumo.Atendimento),
		OverallScore: geral, TotalReceipts: resumo.Recebimentos, RNCCount: resumo.RNC,
	}
	if resumo.Classe != "" {
		c := resumo.Classe
		s.Classe = &c
	}
	for _, a := range avs {
		if a.DiasAtraso > criterios.ToleranciaDias {
			s.LateReceipts++
		}
		if a.QtdNaoConforme.IsPositive() || a.LotesReprovados > 0 {
			s.RejectedReceipts++
		}
	}
	r := resumoResponse(resumo)
	return s, &r, nil
}

// FotoMensalAutomatica grava o scorecard do mês de `mes` (do dia 1 ao último
// dia) de cada fornecedor com recebimento avaliado nele, na empresa da
// sessão. Não troca a foto que já existe para o período (gravada à mão ou
// numa rodada anterior). Devolve quantas fotos novas gravou.
func (uc *UseCase) FotoMensalAutomatica(ctx context.Context, mes time.Time) (int, error) {
	if uc.IQF == nil {
		return 0, fmt.Errorf("avaliação de fornecedor não configurada")
	}
	inicio := time.Date(mes.Year(), mes.Month(), 1, 0, 0, 0, 0, time.UTC)
	fim := inicio.AddDate(0, 1, -1)
	fornecedores, err := uc.IQF.Repo.FornecedoresAvaliados(ctx, inicio, fim)
	if err != nil {
		return 0, err
	}
	nota := fmt.Sprintf("Foto mensal automática do IQF (%02d/%d)", inicio.Month(), inicio.Year())
	gravadas := 0
	for _, f := range fornecedores {
		if ctx.Err() != nil {
			return gravadas, ctx.Err()
		}
		s, _, err := uc.scorecardDoPeriodo(ctx, f.Code, inicio, fim, nil, nil)
		if err != nil {
			return gravadas, fmt.Errorf("foto do IQF do fornecedor %d: %w", f.Code, err)
		}
		s.Automatico = true
		s.Notes = &nota
		criada, err := uc.Repo.CreateSupplierScorecard(ctx, s)
		if err != nil {
			return gravadas, fmt.Errorf("gravando a foto do IQF do fornecedor %d: %w", f.Code, err)
		}
		if criada != nil {
			gravadas++
		}
	}
	return gravadas, nil
}
