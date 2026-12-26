package procurement_uc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/entity"
)

// ---- Receiving notice + divergences (FAVR) ----

func (uc *UseCase) CreateReceivingNotice(ctx context.Context, dto request.CreateReceivingNoticeDTO) (*response.ReceivingNoticeResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	enterpriseCode, err := uc.Auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	dto.EnterpriseCode = enterpriseCode
	scheduledAt, err := parseTimePtr(dto.ScheduledAt)
	if err != nil {
		return nil, fmt.Errorf("data de agendamento inválida: %w", err)
	}
	actor, errUsuario := uc.Auth.UserID(ctx)
	if errUsuario != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	notice := &entity.ReceivingNotice{
		EnterpriseCode:    dto.EnterpriseCode,
		SupplierCode:      dto.SupplierCode,
		PurchaseOrderCode: dto.PurchaseOrderCode,
		CarrierCode:       dto.CarrierCode,
		ShippingCarrierID: dto.ShippingCarrierID,
		Status:            "SCHEDULED",
		Dock:              dto.Dock,
		ScheduledAt:       scheduledAt,
		InvoiceNumber:     dto.InvoiceNumber,
		Notes:             dto.Notes,
		CreatedBy:         &actor,
	}
	for _, it := range dto.Items {
		if it.ItemCode <= 0 {
			return nil, errorsuc.NewValidationError("receiving notice item requires item_code")
		}
		notice.Items = append(notice.Items, &entity.ReceivingNoticeItem{
			PurchaseOrderItemCode: it.PurchaseOrderItemCode,
			ItemCode:              it.ItemCode,
			Mask:                  it.Mask,
			ExpectedQty:           it.ExpectedQty,
			Unit:                  it.Unit,
			Notes:                 it.Notes,
		})
	}
	created, err := uc.Repo.CreateReceivingNotice(ctx, notice)
	if err != nil {
		return nil, err
	}
	out := toReceivingNoticeResponse(created)
	aviso, err := uc.avisoDaJanela(ctx, created)
	if err != nil {
		return nil, err
	}
	if aviso != "" {
		out.Avisos = append(out.Avisos, aviso)
	}
	return out, nil
}

// janelaDoFornecedor é a leitura da janela de recebimento do fornecedor
// (VSUP0500 › Compras › Vencimentos) com a hora de parede no fuso da empresa.
type janelaDoFornecedor interface {
	JanelaDeRecebimento(ctx context.Context, fornecedor int64, em time.Time) (entity.JanelaDeRecebimento, string, bool, error)
}

// avisoDaJanela confere a chegada agendada contra a janela de recebimento do
// fornecedor do aviso (o informado ou o herdado do pedido).
func (uc *UseCase) avisoDaJanela(ctx context.Context, n *entity.ReceivingNotice) (string, error) {
	jr, ok := uc.Repo.(janelaDoFornecedor)
	if !ok || n.ScheduledAt == nil || n.SupplierCode == nil {
		return "", nil
	}
	j, hora, achou, err := jr.JanelaDeRecebimento(ctx, *n.SupplierCode, *n.ScheduledAt)
	if err != nil || !achou {
		return "", err
	}
	return j.Aviso(hora), nil
}

func (uc *UseCase) GetReceivingNotice(ctx context.Context, id int64) (*response.ReceivingNoticeResponse, error) {
	notice, err := uc.Repo.GetReceivingNotice(ctx, id)
	if err != nil {
		return nil, err
	}
	return toReceivingNoticeResponse(notice), nil
}

func (uc *UseCase) ListReceivingNotices(ctx context.Context, status string) ([]*response.ReceivingNoticeResponse, error) {
	notices, err := uc.Repo.ListReceivingNotices(ctx, status)
	if err != nil {
		return nil, err
	}
	out := make([]*response.ReceivingNoticeResponse, 0, len(notices))
	for _, n := range notices {
		out = append(out, toReceivingNoticeResponse(n))
	}
	return out, nil
}

func (uc *UseCase) UpdateReceivingNoticeStatus(ctx context.Context, id int64, dto request.UpdateReceivingNoticeStatusDTO) (*response.ReceivingNoticeResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if !validNoticeStatus(dto.Status) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("situação %q inválida", dto.Status))
	}
	atual, err := uc.Repo.GetReceivingNotice(ctx, id)
	if err != nil {
		return nil, err
	}
	if dto.Status == "RELEASED" && atual.Status != "RELEASED" {
		return nil, errorsuc.NewValidationError("o aviso é liberado pela conferência do recebimento (aba Conferir chegada), que confere o material e dá a entrada")
	}
	if !entity.TransicaoDoAvisoPermitida(atual.Status, dto.Status) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o aviso está %s e não pode passar para %s",
			entity.SituacaoDoAviso(atual.Status), entity.SituacaoDoAviso(dto.Status)))
	}
	// Bloqueado é a situação BLOCKED: a marca acompanha a situação.
	notice, err := uc.Repo.UpdateReceivingNoticeStatus(ctx, id, dto.Status, dto.Status == "BLOCKED")
	if err != nil {
		return nil, err
	}
	return toReceivingNoticeResponse(notice), nil
}

func (uc *UseCase) CreateReceivingDivergence(ctx context.Context, dto request.CreateReceivingDivergenceDTO) (*response.ReceivingDivergenceResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if !validDivergenceType(dto.DivergenceType) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("tipo de divergência %q inválido", dto.DivergenceType))
	}
	actor, errUsuario := uc.Auth.UserID(ctx)
	if errUsuario != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	div := &entity.ReceivingDivergence{
		NoticeID:              dto.NoticeID,
		PurchaseOrderCode:     dto.PurchaseOrderCode,
		PurchaseOrderItemCode: dto.PurchaseOrderItemCode,
		SupplierCode:          dto.SupplierCode,
		ItemCode:              dto.ItemCode,
		Mask:                  dto.Mask,
		DivergenceType:        dto.DivergenceType,
		ExpectedQty:           dto.ExpectedQty,
		ActualQty:             dto.ActualQty,
		ExpectedPrice:         dto.ExpectedPrice,
		ActualPrice:           dto.ActualPrice,
		Resolution:            "PENDING",
		AffectsSupplierScore:  dto.AffectsSupplierScore,
		Notes:                 dto.Notes,
		CreatedBy:             &actor,
	}
	created, err := uc.Repo.CreateReceivingDivergence(ctx, div)
	if err != nil {
		return nil, err
	}
	return toDivergenceResponse(created), nil
}

func (uc *UseCase) ListReceivingDivergences(ctx context.Context, supplierCode, noticeID *int64, resolution string) ([]*response.ReceivingDivergenceResponse, error) {
	rows, err := uc.Repo.ListReceivingDivergences(ctx, supplierCode, noticeID, resolution)
	if err != nil {
		return nil, err
	}
	out := make([]*response.ReceivingDivergenceResponse, 0, len(rows))
	for _, d := range rows {
		out = append(out, toDivergenceResponse(d))
	}
	return out, nil
}

func (uc *UseCase) ResolveReceivingDivergence(ctx context.Context, id int64, dto request.ResolveReceivingDivergenceDTO) (*response.ReceivingDivergenceResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if !validDivergenceResolution(dto.Resolution) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("resolução %q inválida", dto.Resolution))
	}
	updated, err := uc.Repo.ResolveReceivingDivergence(ctx, id, dto.Resolution)
	if err != nil {
		return nil, err
	}
	return toDivergenceResponse(updated), nil
}

// ---- Supplier EDI (FEDS) ----

func (uc *UseCase) CreateEDIMessage(ctx context.Context, dto request.CreateEDIMessageDTO) (*response.SupplierEDIMessageResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	enterpriseCode, err := uc.Auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	dto.EnterpriseCode = enterpriseCode
	if dto.Direction != "INBOUND" && dto.Direction != "OUTBOUND" {
		return nil, errorsuc.NewValidationError("direção deve ser INBOUND ou OUTBOUND")
	}
	if !validEDIMessageType(dto.MessageType) {
		return nil, errorsuc.NewValidationError("tipo de mensagem deve ser PO_CONFIRMATION, ASN ou INVOICE")
	}
	payload := dto.Payload
	if len(payload) == 0 || !json.Valid(payload) {
		return nil, errorsuc.NewValidationError("payload EDI deve ser um JSON válido")
	}
	actor, errUsuario := uc.Auth.UserID(ctx)
	if errUsuario != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	msg := &entity.SupplierEDIMessage{
		EnterpriseCode:    dto.EnterpriseCode,
		SupplierCode:      dto.SupplierCode,
		Direction:         dto.Direction,
		MessageType:       dto.MessageType,
		PurchaseOrderCode: dto.PurchaseOrderCode,
		ExternalReference: dto.ExternalReference,
		Payload:           payload,
		Notes:             dto.Notes,
		CreatedBy:         &actor,
	}
	divergences := 0
	for _, l := range dto.Lines {
		confirmedDate, err := parseDatePtr(l.ConfirmedDate)
		if err != nil {
			return nil, fmt.Errorf("data de confirmação inválida: %w", err)
		}
		poDate, err := parseDatePtr(l.PoDate)
		if err != nil {
			return nil, fmt.Errorf("data do pedido de compra inválida: %w", err)
		}
		line := &entity.SupplierEDILine{
			PurchaseOrderItemCode: l.PurchaseOrderItemCode,
			ItemCode:              l.ItemCode,
			Mask:                  l.Mask,
			ConfirmedQty:          l.ConfirmedQty,
			ConfirmedPrice:        l.ConfirmedPrice,
			ConfirmedDate:         confirmedDate,
			Notes:                 l.Notes,
		}
		// Detect divergence against the PO reference values, when they were provided.
		if l.PoQty.IsPositive() || l.PoPrice.IsPositive() {
			code := entity.DetectEDILineDivergence(l.PoQty, l.PoPrice, poDate, l.ConfirmedQty, l.ConfirmedPrice, confirmedDate, dto.QtyTolerance, dto.PriceTolerance)
			if code != "" {
				line.Divergence = &code
				divergences++
			}
		}
		msg.Lines = append(msg.Lines, line)
	}
	msg.DivergenceCount = divergences
	switch {
	case dto.Direction == "OUTBOUND":
		msg.Status = "SENT"
		now := time.Now()
		msg.ProcessedAt = &now
	case divergences > 0:
		msg.Status = "WITH_DIVERGENCE"
	default:
		msg.Status = "PROCESSED"
		now := time.Now()
		msg.ProcessedAt = &now
	}
	created, err := uc.Repo.CreateEDIMessage(ctx, msg)
	if err != nil {
		return nil, err
	}
	return toEDIMessageResponse(created), nil
}

func (uc *UseCase) GetEDIMessage(ctx context.Context, id int64) (*response.SupplierEDIMessageResponse, error) {
	msg, err := uc.Repo.GetEDIMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	return toEDIMessageResponse(msg), nil
}

func (uc *UseCase) ListEDIMessages(ctx context.Context, supplierCode *int64) ([]*response.SupplierEDIMessageResponse, error) {
	msgs, err := uc.Repo.ListEDIMessages(ctx, supplierCode)
	if err != nil {
		return nil, err
	}
	out := make([]*response.SupplierEDIMessageResponse, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, toEDIMessageResponse(m))
	}
	return out, nil
}

// ---- Import landed cost (FREC0203 / FIMP) ----

func (uc *UseCase) CreateImportProcess(ctx context.Context, dto request.CreateImportProcessDTO) (*response.ImportProcessResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	enterpriseCode, err := uc.Auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	dto.EnterpriseCode = enterpriseCode
	if dto.Currency == "" {
		dto.Currency = "USD"
	}
	if !dto.ExchangeRate.IsPositive() {
		return nil, errorsuc.NewValidationError("a taxa de câmbio deve ser maior que zero")
	}
	if dto.ApportionBasis == "" {
		dto.ApportionBasis = "VALUE"
	}
	if !validApportionBasis(dto.ApportionBasis) {
		return nil, errorsuc.NewValidationError("a base de rateio deve ser valor, peso ou quantidade")
	}
	if len(dto.Items) == 0 {
		return nil, errorsuc.NewValidationError("informe ao menos um item para importar")
	}
	actor, errUsuario := uc.Auth.UserID(ctx)
	if errUsuario != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	process := &entity.ImportProcess{
		EnterpriseCode:    dto.EnterpriseCode,
		SupplierCode:      dto.SupplierCode,
		PurchaseOrderCode: dto.PurchaseOrderCode,
		Reference:         dto.Reference,
		Incoterm:          dto.Incoterm,
		Currency:          dto.Currency,
		ExchangeRate:      dto.ExchangeRate,
		ApportionBasis:    dto.ApportionBasis,
		Status:            "OPEN",
		Notes:             dto.Notes,
		CreatedBy:         &actor,
	}
	for _, it := range dto.Items {
		if it.ItemCode <= 0 || !it.Quantity.IsPositive() {
			return nil, errorsuc.NewValidationError("cada item importado precisa de código e quantidade maior que zero")
		}
		process.Items = append(process.Items, &entity.ImportProcessItem{
			ItemCode:     it.ItemCode,
			Mask:         it.Mask,
			Quantity:     it.Quantity,
			Weight:       it.Weight,
			FobUnitPrice: it.FobUnitPrice,
			Notes:        it.Notes,
		})
	}
	for _, e := range dto.Expenses {
		if e.Amount.IsNegative() {
			return nil, errorsuc.NewValidationError("o valor da despesa deve ser maior ou igual a zero")
		}
		inCost := true
		if e.InItemCost != nil {
			inCost = *e.InItemCost
		}
		process.Expenses = append(process.Expenses, &entity.ImportExpense{
			ExpenseType: e.ExpenseType,
			Amount:      e.Amount,
			InItemCost:  inCost,
			Notes:       e.Notes,
		})
	}
	// Compute landed costs before persisting so the stored values are authoritative.
	entity.ComputeLandedCosts(process)
	created, err := uc.Repo.CreateImportProcess(ctx, process)
	if err != nil {
		return nil, err
	}
	return toImportProcessResponse(created), nil
}

func (uc *UseCase) GetImportProcess(ctx context.Context, id int64) (*response.ImportProcessResponse, error) {
	p, err := uc.Repo.GetImportProcess(ctx, id)
	if err != nil {
		return nil, err
	}
	return toImportProcessResponse(p), nil
}

func (uc *UseCase) ListImportProcesses(ctx context.Context, status string) ([]*response.ImportProcessResponse, error) {
	rows, err := uc.Repo.ListImportProcesses(ctx, status)
	if err != nil {
		return nil, err
	}
	out := make([]*response.ImportProcessResponse, 0, len(rows))
	for _, p := range rows {
		out = append(out, toImportProcessResponse(p))
	}
	return out, nil
}

// RecomputeImportProcess reloads a process, recomputes the landed costs from its
// current items/expenses and persists them.
func (uc *UseCase) RecomputeImportProcess(ctx context.Context, id int64) (*response.ImportProcessResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	p, err := uc.Repo.GetImportProcess(ctx, id)
	if err != nil {
		return nil, err
	}
	entity.ComputeLandedCosts(p)
	if err := uc.Repo.UpdateImportItemCosts(ctx, p.Items); err != nil {
		return nil, err
	}
	return toImportProcessResponse(p), nil
}

func (uc *UseCase) UpdateImportProcessStatus(ctx context.Context, id int64, dto request.UpdateImportProcessStatusDTO) (*response.ImportProcessResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if !validImportStatus(dto.Status) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("situação %q inválida", dto.Status))
	}
	p, err := uc.Repo.UpdateImportProcessStatus(ctx, id, dto.Status)
	if err != nil {
		return nil, err
	}
	return toImportProcessResponse(p), nil
}

// ---- Procurement parameters (FUTL0125) ----

func (uc *UseCase) UpsertParameter(ctx context.Context, dto request.UpsertProcurementParameterDTO) (*response.ProcurementParameterResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	enterpriseCode, err := uc.Auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	dto.EnterpriseCode = enterpriseCode
	if !validParameterDomain(dto.Domain) {
		return nil, errorsuc.NewValidationError("domínio deve ser PURCHASE_TABLE, PURCHASE_ORDER, QUOTATION, REQUISITION, RECEIVING_NOTICE, INSPECTION, SUPPLIER_EVALUATION, CONTRACT, SUPPLIER, NF_ENTRY ou PAYABLE")
	}
	if dto.Key == "" {
		return nil, errorsuc.NewValidationError("chave do parâmetro é obrigatória")
	}
	if dto.ValueType == "" {
		dto.ValueType = "STRING"
	}
	if !validParameterValueType(dto.ValueType) {
		return nil, errorsuc.NewValidationError("tipo do valor deve ser STRING, NUMBER, BOOL ou JSON")
	}
	actor, errUsuario := uc.Auth.UserID(ctx)
	if errUsuario != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	param := &entity.ProcurementParameter{
		EnterpriseCode: dto.EnterpriseCode,
		Domain:         dto.Domain,
		Key:            dto.Key,
		Value:          dto.Value,
		ValueType:      dto.ValueType,
		Description:    dto.Description,
		UpdatedBy:      &actor,
	}
	saved, err := uc.Repo.UpsertParameter(ctx, param)
	if err != nil {
		return nil, err
	}
	return toParameterResponse(saved), nil
}

// ListParameters lista os parâmetros da empresa de quem pergunta. O código
// da empresa que a consulta traga é ignorado: antes ele vinha do cliente e,
// sem ele, a lista era a da empresa 1.
func (uc *UseCase) ListParameters(ctx context.Context, _ int64, domain string) ([]*response.ProcurementParameterResponse, error) {
	enterpriseCode, err := uc.Auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	params, err := uc.Repo.ListParameters(ctx, enterpriseCode, domain)
	if err != nil {
		return nil, err
	}
	out := make([]*response.ProcurementParameterResponse, 0, len(params))
	for _, p := range params {
		out = append(out, toParameterResponse(p))
	}
	return out, nil
}

// ---- Supplier homologation (FAVF0203) ----

func (uc *UseCase) CreateSupplierHomologation(ctx context.Context, dto request.CreateSupplierHomologationDTO) (*response.SupplierHomologationResponse, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if dto.SupplierCode <= 0 {
		return nil, errorsuc.NewValidationError("informe o fornecedor")
	}
	validUntil, err := parseDatePtr(dto.ValidUntil)
	if err != nil {
		return nil, fmt.Errorf("data de validade inválida: %w", err)
	}
	actor, errUsuario := uc.Auth.UserID(ctx)
	if errUsuario != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	h := &entity.SupplierHomologation{
		SupplierCode: dto.SupplierCode,
		Category:     dto.Category,
		ValidUntil:   validUntil,
		Notes:        dto.Notes,
		DecidedBy:    &actor,
	}
	// If a status is not forced, derive it from the IQF over the given period.
	if dto.Status != "" {
		if !validHomologationStatus(dto.Status) {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("situação %q inválida", dto.Status))
		}
		// Situação informada à mão é decisão do avaliador sobre o IQF (e o que
		// libera a compra de fornecedor classe D): exige a justificativa.
		if dto.Notes == nil || strings.TrimSpace(*dto.Notes) == "" {
			return nil, errorsuc.NewValidationError("informe a justificativa (observação) da situação escolhida à mão")
		}
		h.Status = dto.Status
	} else {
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
		sc, resumo, err := uc.scorecardDoPeriodo(ctx, dto.SupplierCode, start, end, nil, nil)
		if err != nil {
			return nil, err
		}
		if resumo.IQF == nil {
			return nil, errorsuc.NewValidationError("o fornecedor não tem recebimento aprovado no período para calcular o IQF; informe a situação")
		}
		if resumo.Classe == "" {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("%s: o IQF ainda não classifica o fornecedor; informe a situação", resumo.Situacao))
		}
		// Faixas: as informadas na tela ou as dos critérios da empresa.
		criterios, err := uc.IQF.Repo.Criterios(ctx)
		if err != nil {
			return nil, err
		}
		homologatedMin := dto.HomologatedMin
		if homologatedMin <= 0 {
			homologatedMin = criterios.FaixaA.InexactFloat64() // classe A homologa
		}
		conditionalMin := dto.ConditionalMin
		if conditionalMin <= 0 {
			conditionalMin = criterios.FaixaC.InexactFloat64() // B e C: condicional; D reprova
		}
		if conditionalMin > homologatedMin {
			return nil, errorsuc.NewValidationError("o mínimo para condicional não pode passar do mínimo para homologar")
		}
		iqf := sc.OverallScore
		h.IQFScore = &iqf
		h.Status = entity.HomologationStatusForIQF(iqf, homologatedMin, conditionalMin)
	}
	created, err := uc.Repo.CreateHomologation(ctx, h)
	if err != nil {
		return nil, err
	}
	return toHomologationResponse(created), nil
}

// GenerateItemSuppliers (FFOR0204) creates item-supplier links for every item
// bought from the supplier that is not linked yet, returning how many were created.
func (uc *UseCase) GenerateItemSuppliers(ctx context.Context, supplierCode int64) (int, error) {
	if !uc.Auth.CanUpdatePurchaseOrder(ctx) {
		return 0, errorsuc.ErrUnauthorized
	}
	if supplierCode <= 0 {
		return 0, errorsuc.NewValidationError("informe o fornecedor")
	}
	actor, errUsuario := uc.Auth.UserID(ctx)
	if errUsuario != nil {
		return 0, errorsuc.ErrUnauthorized
	}
	return uc.Repo.GenerateItemSuppliersFromHistory(ctx, supplierCode, actor)
}

func (uc *UseCase) ListSupplierHomologations(ctx context.Context, supplierCode int64) ([]*response.SupplierHomologationResponse, error) {
	rows, err := uc.Repo.ListHomologations(ctx, supplierCode)
	if err != nil {
		return nil, err
	}
	out := make([]*response.SupplierHomologationResponse, 0, len(rows))
	for _, h := range rows {
		out = append(out, toHomologationResponse(h))
	}
	return out, nil
}

// ---- validation helpers ----

func validNoticeStatus(s string) bool {
	switch s {
	case "SCHEDULED", "ARRIVED", "IN_CONFERENCE", "RELEASED", "BLOCKED", "CANCELLED":
		return true
	}
	return false
}

func validDivergenceType(s string) bool {
	switch s {
	case "SHORTAGE", "EXCESS", "DAMAGE", "WRONG_ITEM", "PRICE", "DOCUMENT", "LATE", "OTHER":
		return true
	}
	return false
}

func validDivergenceResolution(s string) bool {
	switch s {
	case "PENDING", "ACCEPTED", "PARTIAL_RETURN", "FULL_RETURN", "WAIVED", "SUPPLIER_DEBIT":
		return true
	}
	return false
}

func validEDIMessageType(s string) bool {
	switch s {
	case "PO_CONFIRMATION", "ASN", "INVOICE":
		return true
	}
	return false
}

func validApportionBasis(s string) bool {
	switch s {
	case "VALUE", "WEIGHT", "QUANTITY":
		return true
	}
	return false
}

func validImportStatus(s string) bool {
	switch s {
	case "OPEN", "NATIONALIZED", "CANCELLED":
		return true
	}
	return false
}

func validParameterDomain(s string) bool {
	switch s {
	case "PURCHASE_TABLE", "PURCHASE_ORDER", "QUOTATION", "REQUISITION", "RECEIVING_NOTICE",
		"INSPECTION", "SUPPLIER_EVALUATION", "CONTRACT", "SUPPLIER", "NF_ENTRY", "PAYABLE":
		return true
	}
	return false
}

func validParameterValueType(s string) bool {
	switch s {
	case "STRING", "NUMBER", "BOOL", "JSON":
		return true
	}
	return false
}

func validHomologationStatus(s string) bool {
	switch s {
	case "HOMOLOGATED", "CONDITIONAL", "PENDING", "SUSPENDED", "REJECTED":
		return true
	}
	return false
}

func parseTimePtr(value *string) (*time.Time, error) {
	if value == nil || *value == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, *value); err == nil {
		return &t, nil
	}
	t, err := time.Parse("2006-01-02", *value)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// ---- mappers ----

func toReceivingNoticeResponse(n *entity.ReceivingNotice) *response.ReceivingNoticeResponse {
	out := &response.ReceivingNoticeResponse{
		ID:                n.ID,
		EnterpriseCode:    n.EnterpriseCode,
		NoticeNumber:      n.NoticeNumber,
		SupplierCode:      n.SupplierCode,
		PurchaseOrderCode: n.PurchaseOrderCode,
		CarrierCode:       n.CarrierCode,
		ShippingCarrierID: n.ShippingCarrierID,
		Origem:            n.Origem,
		Status:            n.Status,
		Dock:              n.Dock,
		ScheduledAt:       n.ScheduledAt,
		ArrivedAt:         n.ArrivedAt,
		InvoiceNumber:     n.InvoiceNumber,
		Blocked:           n.Blocked,
		Notes:             n.Notes,
		CreatedBy:         n.CreatedBy,
		CreatedAt:         n.CreatedAt,
	}
	for _, it := range n.Items {
		out.Items = append(out.Items, response.ReceivingNoticeItemResponse{
			ID:                    it.ID,
			PurchaseOrderItemCode: it.PurchaseOrderItemCode,
			ItemCode:              it.ItemCode,
			Mask:                  it.Mask,
			ExpectedQty:           it.ExpectedQty.InexactFloat64(),
			ReceivedQty:           it.ReceivedQty.InexactFloat64(),
			Unit:                  it.Unit,
			Notes:                 it.Notes,
		})
	}
	return out
}

func toDivergenceResponse(d *entity.ReceivingDivergence) *response.ReceivingDivergenceResponse {
	return &response.ReceivingDivergenceResponse{
		ID:                    d.ID,
		NoticeID:              d.NoticeID,
		PurchaseOrderCode:     d.PurchaseOrderCode,
		PurchaseOrderItemCode: d.PurchaseOrderItemCode,
		SupplierCode:          d.SupplierCode,
		ItemCode:              d.ItemCode,
		Mask:                  d.Mask,
		DivergenceType:        d.DivergenceType,
		ExpectedQty:           d.ExpectedQty.InexactFloat64(),
		ActualQty:             d.ActualQty.InexactFloat64(),
		ExpectedPrice:         floatPtr(d.ExpectedPrice),
		ActualPrice:           floatPtr(d.ActualPrice),
		Resolution:            d.Resolution,
		AffectsSupplierScore:  d.AffectsSupplierScore,
		Notes:                 d.Notes,
		CreatedAt:             d.CreatedAt,
		ResolvedAt:            d.ResolvedAt,
		ComplaintNumber:       d.ComplaintNumber,
		ComplaintStatus:       d.ComplaintStatus,
	}
}

func toEDIMessageResponse(m *entity.SupplierEDIMessage) *response.SupplierEDIMessageResponse {
	out := &response.SupplierEDIMessageResponse{
		ID:                m.ID,
		EnterpriseCode:    m.EnterpriseCode,
		SupplierCode:      m.SupplierCode,
		Direction:         m.Direction,
		MessageType:       m.MessageType,
		PurchaseOrderCode: m.PurchaseOrderCode,
		ExternalReference: m.ExternalReference,
		Status:            m.Status,
		DivergenceCount:   m.DivergenceCount,
		Payload:           m.Payload,
		Notes:             m.Notes,
		CreatedAt:         m.CreatedAt,
		ProcessedAt:       m.ProcessedAt,
	}
	for _, l := range m.Lines {
		out.Lines = append(out.Lines, response.SupplierEDILineResponse{
			ID:                    l.ID,
			PurchaseOrderItemCode: l.PurchaseOrderItemCode,
			ItemCode:              l.ItemCode,
			Mask:                  l.Mask,
			ConfirmedQty:          l.ConfirmedQty.InexactFloat64(),
			ConfirmedPrice:        l.ConfirmedPrice.InexactFloat64(),
			ConfirmedDate:         l.ConfirmedDate,
			Divergence:            l.Divergence,
			Notes:                 l.Notes,
		})
	}
	return out
}

func toImportProcessResponse(p *entity.ImportProcess) *response.ImportProcessResponse {
	out := &response.ImportProcessResponse{
		ID:                p.ID,
		EnterpriseCode:    p.EnterpriseCode,
		ProcessNumber:     p.ProcessNumber,
		SupplierCode:      p.SupplierCode,
		PurchaseOrderCode: p.PurchaseOrderCode,
		Reference:         p.Reference,
		Incoterm:          p.Incoterm,
		Currency:          p.Currency,
		ExchangeRate:      p.ExchangeRate.InexactFloat64(),
		ApportionBasis:    p.ApportionBasis,
		Status:            p.Status,
		Notes:             p.Notes,
		CreatedAt:         p.CreatedAt,
		NationalizedAt:    p.NationalizedAt,
	}
	landed, despesas := decimal.Zero, decimal.Zero
	for _, it := range p.Items {
		out.Items = append(out.Items, response.ImportProcessItemResponse{
			ID:                  it.ID,
			ItemCode:            it.ItemCode,
			Mask:                it.Mask,
			Quantity:            it.Quantity.InexactFloat64(),
			Weight:              it.Weight.InexactFloat64(),
			FobUnitPrice:        it.FobUnitPrice.InexactFloat64(),
			ApportionedExpenses: it.ApportionedExpenses.InexactFloat64(),
			LandedUnitCost:      it.LandedUnitCost.InexactFloat64(),
			Notes:               it.Notes,
		})
		landed = landed.Add(it.LandedUnitCost.Mul(it.Quantity))
	}
	for _, e := range p.Expenses {
		out.Expenses = append(out.Expenses, response.ImportExpenseResponse{
			ID:          e.ID,
			ExpenseType: e.ExpenseType,
			Amount:      e.Amount.InexactFloat64(),
			InItemCost:  e.InItemCost,
			Notes:       e.Notes,
		})
		despesas = despesas.Add(e.Amount)
	}
	out.TotalLandedValue = landed.Round(6).InexactFloat64()
	out.TotalExpenses = despesas.Round(4).InexactFloat64()
	return out
}

func toParameterResponse(p *entity.ProcurementParameter) *response.ProcurementParameterResponse {
	return &response.ProcurementParameterResponse{
		ID:          p.ID,
		Domain:      p.Domain,
		Key:         p.Key,
		Value:       p.Value,
		ValueType:   p.ValueType,
		Description: p.Description,
		UpdatedBy:   p.UpdatedBy,
		UpdatedAt:   p.UpdatedAt,
	}
}

func toHomologationResponse(h *entity.SupplierHomologation) *response.SupplierHomologationResponse {
	return &response.SupplierHomologationResponse{
		ID:           h.ID,
		SupplierCode: h.SupplierCode,
		Status:       h.Status,
		IQFScore:     h.IQFScore,
		Category:     h.Category,
		ValidUntil:   h.ValidUntil,
		Notes:        h.Notes,
		DecidedBy:    h.DecidedBy,
		DecidedAt:    h.DecidedAt,
	}
}
