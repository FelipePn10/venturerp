package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/pkg/datetime"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	appsecurity "github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/shipment_uc"
	shipentity "github.com/FelipePn10/panossoerp/internal/domain/shipment/entity"
	shiprepo "github.com/FelipePn10/panossoerp/internal/domain/shipment/repository"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type ShipmentHandler struct {
	uc         *shipment_uc.ShipmentUseCase
	autoFillUC *shipment_uc.ShipmentAutoFillUseCase
	exportUC   *shipment_uc.ShipmentExportUseCase
	// Fluxo e NFe: fluxo guiado da expedição e NF-e direto do romaneio (opcionais).
	Fluxo *shipment_uc.FluxoDaExpedicaoUseCase
	NFe   NFeDoRomaneio
	// Frete: cotação no hub de frete e rastreio pela NF-e (opcional).
	Frete *shipment_uc.FreteOnlineUseCase
}

// NFeDoRomaneio emite a NF-e direto do romaneio.
type NFeDoRomaneio interface {
	ExecuteFromShipment(ctx context.Context, shipmentCode int64, dto request.CreateFiscalExitFromLoadDTO) (*response.FiscalExitResponse, error)
}

func NewShipmentHandler(uc *shipment_uc.ShipmentUseCase) *ShipmentHandler {
	return &ShipmentHandler{uc: uc}
}

func (h *ShipmentHandler) WithAutoFill(uc *shipment_uc.ShipmentAutoFillUseCase) *ShipmentHandler {
	h.autoFillUC = uc
	return h
}

func (h *ShipmentHandler) WithExport(uc *shipment_uc.ShipmentExportUseCase) *ShipmentHandler {
	h.exportUC = uc
	return h
}

// actingUser returns the authenticated user's ID from the request context, set
// by the JWT middleware. Falls back to uuid.Nil if absent (unauthenticated).
func actingUser(r *http.Request) uuid.UUID {
	if u, ok := r.Context().Value(contextkey.UserKey).(*appsecurity.AuthUser); ok && u != nil {
		if id, err := uuid.Parse(u.ID); err == nil {
			return id
		}
	}
	return uuid.Nil
}

type createShipmentRequest struct {
	ReferenceType       *string         `json:"reference_type,omitempty"`
	SalesOrderCode      *int64          `json:"sales_order_code,omitempty"`
	PurchaseOrderCode   *int64          `json:"purchase_order_code,omitempty"`
	ProductionOrderCode *int64          `json:"production_order_code,omitempty"`
	CarrierCode         *int64          `json:"carrier_code,omitempty"`
	ShippingCarrierID   *int64          `json:"shipping_carrier_id,omitempty"`
	TotalVolumes        int             `json:"total_volumes"`
	TotalNetWeight      decimal.Decimal `json:"total_net_weight"`
	TotalGrossWeight    decimal.Decimal `json:"total_gross_weight"`
	TotalCubageM3       decimal.Decimal `json:"total_cubage_m3"`
	Notes               *string         `json:"notes,omitempty"`
}

func (h *ShipmentHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createShipmentRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	input := shipment_uc.CreateShipmentInput{
		SalesOrderCode:      req.SalesOrderCode,
		PurchaseOrderCode:   req.PurchaseOrderCode,
		ProductionOrderCode: req.ProductionOrderCode,
		CarrierCode:         req.CarrierCode,
		ShippingCarrierID:   req.ShippingCarrierID,
		TotalVolumes:        req.TotalVolumes,
		TotalNetWeight:      req.TotalNetWeight,
		TotalGrossWeight:    req.TotalGrossWeight,
		TotalCubageM3:       req.TotalCubageM3,
		Notes:               req.Notes,
		CreatedBy:           actingUser(r),
	}
	if req.ReferenceType != nil {
		rt := shipentity.ShipmentReferenceType(*req.ReferenceType)
		input.ReferenceType = &rt
	}
	result, err := h.uc.Create(r.Context(), input)
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

type addShipmentItemRequest struct {
	Sequence           int             `json:"sequence"`
	ItemCode           int64           `json:"item_code"`
	SalesOrderItemCode *int64          `json:"sales_order_item_code,omitempty"`
	WarehouseID        *int64          `json:"warehouse_id,omitempty"`
	Quantity           decimal.Decimal `json:"quantity"`
	UnitNetWeight      decimal.Decimal `json:"unit_net_weight"`
	UnitGrossWeight    decimal.Decimal `json:"unit_gross_weight"`
	Notes              *string         `json:"notes,omitempty"`
}

func (h *ShipmentHandler) AddItem(w http.ResponseWriter, r *http.Request) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	var req addShipmentItemRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	result, err := h.uc.AddItem(r.Context(), shipment_uc.AddShipmentItemInput{
		ShipmentCode:       code,
		Sequence:           req.Sequence,
		ItemCode:           req.ItemCode,
		SalesOrderItemCode: req.SalesOrderItemCode,
		WarehouseID:        req.WarehouseID,
		Quantity:           req.Quantity,
		UnitNetWeight:      req.UnitNetWeight,
		UnitGrossWeight:    req.UnitGrossWeight,
		Notes:              req.Notes,
	})
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

func (h *ShipmentHandler) Get(w http.ResponseWriter, r *http.Request) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	result, err := h.uc.Get(r.Context(), code)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

// List supports query filters: ?status=&carrier_code=&from=&to=&limit=&offset=.
func (h *ShipmentHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var f shiprepo.ShipmentFilter
	if s := q.Get("status"); s != "" {
		st := shipentity.ShipmentStatus(s)
		f.Status = &st
	}
	var msg string
	if f.CarrierCode, f.From, f.To, f.Limit, f.Offset, msg = filtroDeLista(q); msg != "" {
		jsonError(w, http.StatusBadRequest, msg)
		return
	}

	result, err := h.uc.List(r.Context(), f)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

type createLoadRequest struct {
	Description       *string `json:"description,omitempty"`
	CarrierCode       *int64  `json:"carrier_code,omitempty"`
	ShippingCarrierID *int64  `json:"shipping_carrier_id,omitempty"`
	VehiclePlate      *string `json:"vehicle_plate,omitempty"`
	DriverName        *string `json:"driver_name,omitempty"`
	DriverDocument    *string `json:"driver_document,omitempty"`
	DriverEmployeeID  *int64  `json:"driver_employee_id,omitempty"`
	RouteCode         *string `json:"route_code,omitempty"`
	Origin            *string `json:"origin,omitempty"`
	Destination       *string `json:"destination,omitempty"`
	DispatchBoxCode   *string `json:"dispatch_box_code,omitempty"`
	PlannedShipDate   *string `json:"planned_ship_date,omitempty"`
	EstimatedDelivery *string `json:"estimated_delivery,omitempty"`
	Notes             *string `json:"notes,omitempty"`
}

func (h *ShipmentHandler) CreateLoad(w http.ResponseWriter, r *http.Request) {
	var req createLoadRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	result, err := h.uc.CreateLoad(r.Context(), shipment_uc.CreateLoadInput{
		Description:       req.Description,
		CarrierCode:       req.CarrierCode,
		ShippingCarrierID: req.ShippingCarrierID,
		VehiclePlate:      req.VehiclePlate,
		DriverName:        req.DriverName,
		DriverDocument:    req.DriverDocument,
		DriverEmployeeID:  req.DriverEmployeeID,
		RouteCode:         req.RouteCode,
		Origin:            req.Origin,
		Destination:       req.Destination,
		DispatchBoxCode:   req.DispatchBoxCode,
		PlannedShipDate:   parseDatePtr(req.PlannedShipDate),
		EstimatedDelivery: parseDatePtr(req.EstimatedDelivery),
		Notes:             req.Notes,
		CreatedBy:         actingUser(r),
	})
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

func (h *ShipmentHandler) ListLoads(w http.ResponseWriter, r *http.Request) {
	filtro, msg := loadFilterFromQuery(r)
	if msg != "" {
		jsonError(w, http.StatusBadRequest, msg)
		return
	}
	result, err := h.uc.ListLoads(r.Context(), filtro)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

func (h *ShipmentHandler) GetLoad(w http.ResponseWriter, r *http.Request) {
	code, err := h.loadCodeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código da carga inválido")
		return
	}
	result, err := h.uc.GetLoad(r.Context(), code)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

type addShipmentToLoadRequest struct {
	ShipmentCode int64 `json:"shipment_code"`
	Sequence     int   `json:"sequence"`
}

func (h *ShipmentHandler) AddShipmentToLoad(w http.ResponseWriter, r *http.Request) {
	code, err := h.loadCodeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código da carga inválido")
		return
	}
	var req addShipmentToLoadRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	result, err := h.uc.AddShipmentToLoad(r.Context(), code, req.ShipmentCode, req.Sequence)
	if err != nil {
		if strings.Contains(err.Error(), "não encontrad") {
			security.RespondErrorCode(w, http.StatusNotFound, "ROMANEIO_OU_CARGA_NAO_ENCONTRADO", err.Error())
			return
		}
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

func (h *ShipmentHandler) RemoveShipmentFromLoad(w http.ResponseWriter, r *http.Request) {
	code, err := h.loadCodeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código da carga inválido")
		return
	}
	shipmentCode, err := strconv.ParseInt(chi.URLParam(r, "shipmentCode"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	if err := h.uc.RemoveShipmentFromLoad(r.Context(), code, shipmentCode); err != nil {
		if strings.Contains(err.Error(), "não encontrad") || strings.Contains(err.Error(), "não está vinculado") {
			security.RespondErrorCode(w, http.StatusNotFound, "VINCULO_ROMANEIO_CARGA_NAO_ENCONTRADO", err.Error())
			return
		}
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, map[string]any{
		"status":        "REMOVED",
		"message":       "romaneio removido da carga",
		"shipment_code": shipmentCode,
		"load_code":     code,
	})
}

type addFiscalNoteToLoadRequest struct {
	ShipmentCode *int64  `json:"shipment_code,omitempty"`
	FiscalExitID int64   `json:"fiscal_exit_id"`
	NFeNumber    *int64  `json:"nfe_number,omitempty"`
	NFeKey       *string `json:"nfe_key,omitempty"`
	Sequence     int     `json:"sequence"`
}

func (h *ShipmentHandler) AddFiscalNoteToLoad(w http.ResponseWriter, r *http.Request) {
	code, err := h.loadCodeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código da carga inválido")
		return
	}
	var req addFiscalNoteToLoadRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	result, err := h.uc.AddFiscalNoteToLoad(r.Context(), shiprepo.AddFiscalNoteToLoadInput{
		LoadCode:     code,
		ShipmentCode: req.ShipmentCode,
		FiscalExitID: req.FiscalExitID,
		NFeNumber:    req.NFeNumber,
		NFeKey:       req.NFeKey,
		Sequence:     req.Sequence,
	})
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

func (h *ShipmentHandler) ReleaseLoad(w http.ResponseWriter, r *http.Request) {
	h.transitionLoad(w, r, shipentity.LoadStatusReleased, "released")
}

func (h *ShipmentHandler) StartLoading(w http.ResponseWriter, r *http.Request) {
	h.transitionLoad(w, r, shipentity.LoadStatusLoading, "loading")
}

func (h *ShipmentHandler) FinishLoading(w http.ResponseWriter, r *http.Request) {
	h.transitionLoad(w, r, shipentity.LoadStatusLoaded, "loaded")
}

func (h *ShipmentHandler) ShipLoad(w http.ResponseWriter, r *http.Request) {
	h.transitionLoad(w, r, shipentity.LoadStatusShipped, "shipped")
}

func (h *ShipmentHandler) CancelLoad(w http.ResponseWriter, r *http.Request) {
	h.transitionLoad(w, r, shipentity.LoadStatusCancelled, "cancelled")
}

type createDeliveryInstructionRequest struct {
	LoadCode    *int64 `json:"load_code,omitempty"`
	CustomerID  *int64 `json:"customer_id,omitempty"`
	Title       string `json:"title"`
	Instruction string `json:"instruction"`
	Priority    int    `json:"priority"`
}

func (h *ShipmentHandler) CreateDeliveryInstruction(w http.ResponseWriter, r *http.Request) {
	var req createDeliveryInstructionRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	result, err := h.uc.CreateDeliveryInstruction(r.Context(), &shipentity.DeliveryInstruction{
		LoadCode:    req.LoadCode,
		CustomerID:  req.CustomerID,
		Title:       req.Title,
		Instruction: req.Instruction,
		Priority:    req.Priority,
	})
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

func (h *ShipmentHandler) ListDeliveryInstructions(w http.ResponseWriter, r *http.Request) {
	if !queryValida(w, r, filtrosDaQuery{Inteiros: []string{"load_code"}}) {
		return
	}
	var loadCode *int64
	if v := r.URL.Query().Get("load_code"); v != "" {
		if parsed, err := strconv.ParseInt(v, 10, 64); err == nil {
			loadCode = &parsed
		}
	}
	activeOnly := r.URL.Query().Get("active_only") != "false"
	result, err := h.uc.ListDeliveryInstructions(r.Context(), loadCode, activeOnly)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

type createDispatchBoxRequest struct {
	Code        string  `json:"code"`
	Description *string `json:"description,omitempty"`
	WarehouseID *int64  `json:"warehouse_id,omitempty"`
	Zone        *string `json:"zone,omitempty"`
}

func (h *ShipmentHandler) CreateDispatchBox(w http.ResponseWriter, r *http.Request) {
	var req createDispatchBoxRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	result, err := h.uc.CreateDispatchBox(r.Context(), &shipentity.DispatchBox{
		Code:        req.Code,
		Description: req.Description,
		WarehouseID: req.WarehouseID,
		Zone:        req.Zone,
	})
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

func (h *ShipmentHandler) ListDispatchBoxes(w http.ResponseWriter, r *http.Request) {
	activeOnly := r.URL.Query().Get("active_only") != "false"
	result, err := h.uc.ListDispatchBoxes(r.Context(), activeOnly)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

type assignBoxRequest struct {
	BoxCode string `json:"box_code"`
}

func (h *ShipmentHandler) AssignBoxToLoad(w http.ResponseWriter, r *http.Request) {
	code, err := h.loadCodeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código da carga inválido")
		return
	}
	var req assignBoxRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	if err := h.uc.AssignBoxToLoad(r.Context(), code, req.BoxCode, actingUser(r)); err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, map[string]string{"status": "assigned"})
}

func (h *ShipmentHandler) LoadMonitor(w http.ResponseWriter, r *http.Request) {
	filtro, msg := loadFilterFromQuery(r)
	if msg != "" {
		jsonError(w, http.StatusBadRequest, msg)
		return
	}
	result, err := h.uc.LoadMonitor(r.Context(), filtro)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

func (h *ShipmentHandler) SeparationMonitor(w http.ResponseWriter, r *http.Request) {
	filtro, msg := loadFilterFromQuery(r)
	if msg != "" {
		jsonError(w, http.StatusBadRequest, msg)
		return
	}
	result, err := h.uc.SeparationMonitor(r.Context(), filtro)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

func (h *ShipmentHandler) LogisticPanel(w http.ResponseWriter, r *http.Request) {
	result, err := h.uc.LogisticPanel(r.Context())
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

func (h *ShipmentHandler) ListBySalesOrder(w http.ResponseWriter, r *http.Request) {
	h.listByOrder(w, r, h.uc.ListBySalesOrder, "sales order")
}

func (h *ShipmentHandler) ListByPurchaseOrder(w http.ResponseWriter, r *http.Request) {
	h.listByOrder(w, r, h.uc.ListByPurchaseOrder, "purchase order")
}

func (h *ShipmentHandler) ListByProductionOrder(w http.ResponseWriter, r *http.Request) {
	h.listByOrder(w, r, h.uc.ListByProductionOrder, "production order")
}

func (h *ShipmentHandler) listByOrder(w http.ResponseWriter, r *http.Request, fn func(context.Context, int64) ([]*response.ShipmentResponse, error), label string) {
	code, err := strconv.ParseInt(chi.URLParam(r, "orderCode"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código de "+label+" inválido")
		return
	}
	result, err := fn(r.Context(), code)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

type conferItemRequest struct {
	ItemID       int64           `json:"item_id"`
	ConferredQty decimal.Decimal `json:"conferred_qty"`
}

func (h *ShipmentHandler) ConferItem(w http.ResponseWriter, r *http.Request) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	var req conferItemRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	if err := h.uc.ConferItem(r.Context(), code, req.ItemID, req.ConferredQty); err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, map[string]string{"status": "conferred"})
}

// quemFezRequest: corpo opcional da separação e da conferência.
type quemFezRequest struct {
	EmployeeID *int64 `json:"employee_id,omitempty"`
}

func (h *ShipmentHandler) Separate(w http.ResponseWriter, r *http.Request) {
	var req quemFezRequest
	if !security.DecodeBodyOptional(w, r, &req) {
		return
	}
	h.transition(w, r, func(ctx context.Context, code int64) error {
		return h.uc.SeparateBy(ctx, code, actingUser(r), req.EmployeeID)
	}, "separated")
}

func (h *ShipmentHandler) Confer(w http.ResponseWriter, r *http.Request) {
	var req quemFezRequest
	if !security.DecodeBodyOptional(w, r, &req) {
		return
	}
	h.transition(w, r, func(ctx context.Context, code int64) error {
		return h.uc.ConferBy(ctx, code, actingUser(r), req.EmployeeID)
	}, "conferred")
}

type shipRequest struct {
	AcceptDivergences bool `json:"accept_divergences"`
}

func (h *ShipmentHandler) Ship(w http.ResponseWriter, r *http.Request) {
	var req shipRequest
	if !security.DecodeBodyOptional(w, r, &req) {
		return
	}
	h.transition(w, r, func(ctx context.Context, code int64) error {
		return h.uc.Ship(ctx, code, actingUser(r), req.AcceptDivergences)
	}, "shipped")
}

type cancelRequest struct {
	Reason string `json:"reason"`
}

func (h *ShipmentHandler) Cancel(w http.ResponseWriter, r *http.Request) {
	var req cancelRequest
	if !security.DecodeBodyOptional(w, r, &req) {
		return
	}
	h.transition(w, r, func(ctx context.Context, code int64) error {
		return h.uc.Cancel(ctx, code, actingUser(r), req.Reason)
	}, "cancelled")
}

type updateTransportRequest struct {
	CarrierCode       *int64          `json:"carrier_code,omitempty"`
	ShippingCarrierID *int64          `json:"shipping_carrier_id,omitempty"`
	FreightModality   *string         `json:"freight_modality,omitempty"`
	FreightValue      decimal.Decimal `json:"freight_value"`
	InsuranceValue    decimal.Decimal `json:"insurance_value"`
	VehiclePlate      *string         `json:"vehicle_plate,omitempty"`
	DriverName        *string         `json:"driver_name,omitempty"`
	DriverDocument    *string         `json:"driver_document,omitempty"`
	DriverEmployeeID  *int64          `json:"driver_employee_id,omitempty"`
	ANTTCode          *string         `json:"antt_code,omitempty"`
	Seals             *string         `json:"seals,omitempty"`
	EstimatedDelivery *string         `json:"estimated_delivery,omitempty"` // YYYY-MM-DD
}

func (h *ShipmentHandler) UpdateTransport(w http.ResponseWriter, r *http.Request) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	var req updateTransportRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	t := shiprepo.TransportInput{
		CarrierCode:       req.CarrierCode,
		ShippingCarrierID: req.ShippingCarrierID,
		FreightModality:   req.FreightModality,
		FreightValue:      req.FreightValue,
		InsuranceValue:    req.InsuranceValue,
		VehiclePlate:      req.VehiclePlate,
		DriverName:        req.DriverName,
		DriverDocument:    req.DriverDocument,
		DriverEmployeeID:  req.DriverEmployeeID,
		ANTTCode:          req.ANTTCode,
		Seals:             req.Seals,
	}
	if d, msg := datetime.Opcional("previsão de entrega", req.EstimatedDelivery); msg != "" {
		jsonError(w, http.StatusUnprocessableEntity, msg)
		return
	} else if d != nil {
		t.EstimatedDelivery = d
	}
	result, err := h.uc.UpdateTransport(r.Context(), code, t, actingUser(r))
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

type addVolumeRequest struct {
	VolumeNumber int             `json:"volume_number"`
	PackageType  string          `json:"package_type"`
	NetWeight    decimal.Decimal `json:"net_weight"`
	GrossWeight  decimal.Decimal `json:"gross_weight"`
	LengthCm     decimal.Decimal `json:"length_cm"`
	WidthCm      decimal.Decimal `json:"width_cm"`
	HeightCm     decimal.Decimal `json:"height_cm"`
	Marking      *string         `json:"marking,omitempty"`
	Contents     *string         `json:"contents,omitempty"`
}

func (h *ShipmentHandler) AddVolume(w http.ResponseWriter, r *http.Request) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	var req addVolumeRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	result, err := h.uc.AddVolume(r.Context(), shipment_uc.AddVolumeInput{
		ShipmentCode: code,
		VolumeNumber: req.VolumeNumber,
		PackageType:  req.PackageType,
		NetWeight:    req.NetWeight,
		GrossWeight:  req.GrossWeight,
		LengthCm:     req.LengthCm,
		WidthCm:      req.WidthCm,
		HeightCm:     req.HeightCm,
		Marking:      req.Marking,
		Contents:     req.Contents,
	})
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

func (h *ShipmentHandler) ListVolumes(w http.ResponseWriter, r *http.Request) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	result, err := h.uc.ListVolumes(r.Context(), code)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

func (h *ShipmentHandler) DeleteVolume(w http.ResponseWriter, r *http.Request) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	volumeID, err := strconv.ParseInt(chi.URLParam(r, "volumeID"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "identificador do volume inválido")
		return
	}
	if err := h.uc.DeleteVolume(r.Context(), code, volumeID); err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, map[string]string{"status": "deleted"})
}

type linkFiscalExitRequest struct {
	FiscalExitID *int64  `json:"fiscal_exit_id,omitempty"`
	NFeNumber    *int64  `json:"nfe_number,omitempty"`
	NFeKey       *string `json:"nfe_key,omitempty"`
}

func (h *ShipmentHandler) LinkFiscalExit(w http.ResponseWriter, r *http.Request) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	var req linkFiscalExitRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	if err := h.uc.LinkFiscalExit(r.Context(), code, req.FiscalExitID, req.NFeNumber, req.NFeKey, actingUser(r)); err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, map[string]string{"status": "linked"})
}

func (h *ShipmentHandler) ListEvents(w http.ResponseWriter, r *http.Request) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	result, err := h.uc.ListEvents(r.Context(), code)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, result)
}

type autoFillSalesOrderRequest struct {
	SalesOrderCode int64 `json:"sales_order_code"`
}

func (h *ShipmentHandler) AutoFillFromSalesOrder(w http.ResponseWriter, r *http.Request) {
	if h.autoFillUC == nil {
		jsonError(w, http.StatusNotImplemented, "o preenchimento automático não está configurado")
		return
	}
	var req autoFillSalesOrderRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	result, err := h.autoFillUC.AutoFillFromSalesOrder(r.Context(), req.SalesOrderCode, actingUser(r))
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

type autoFillPurchaseOrderRequest struct {
	PurchaseOrderCode int64 `json:"purchase_order_code"`
}

func (h *ShipmentHandler) AutoFillFromPurchaseOrder(w http.ResponseWriter, r *http.Request) {
	if h.autoFillUC == nil {
		jsonError(w, http.StatusNotImplemented, "o preenchimento automático não está configurado")
		return
	}
	var req autoFillPurchaseOrderRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	result, err := h.autoFillUC.AutoFillFromPurchaseOrder(r.Context(), req.PurchaseOrderCode, actingUser(r))
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

type autoFillProductionOrderRequest struct {
	ProductionOrderCode int64 `json:"production_order_code"`
}

func (h *ShipmentHandler) AutoFillFromProductionOrder(w http.ResponseWriter, r *http.Request) {
	if h.autoFillUC == nil {
		jsonError(w, http.StatusNotImplemented, "o preenchimento automático não está configurado")
		return
	}
	var req autoFillProductionOrderRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	result, err := h.autoFillUC.AutoFillFromProductionOrder(r.Context(), req.ProductionOrderCode, actingUser(r))
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, result)
}

func (h *ShipmentHandler) ExportPDF(w http.ResponseWriter, r *http.Request) {
	if h.exportUC == nil {
		jsonError(w, http.StatusNotImplemented, "a exportação não está configurada")
		return
	}
	h.exportFile(w, r, "pdf", h.exportUC.GeneratePDF)
}

func (h *ShipmentHandler) ExportXLSX(w http.ResponseWriter, r *http.Request) {
	if h.exportUC == nil {
		jsonError(w, http.StatusNotImplemented, "a exportação não está configurada")
		return
	}
	h.exportFile(w, r, "xlsx", h.exportUC.GenerateXLSX)
}

func (h *ShipmentHandler) exportFile(w http.ResponseWriter, r *http.Request, format string, generate func(context.Context, int64) ([]byte, error)) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	data, err := generate(r.Context(), code)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	contentType := "application/pdf"
	ext := "pdf"
	if format == "xlsx" {
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		ext = "xlsx"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="romaneio_%d.%s"`, code, ext))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}

func (h *ShipmentHandler) transition(w http.ResponseWriter, r *http.Request, fn func(context.Context, int64) error, ok string) {
	code, err := h.codeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do romaneio inválido")
		return
	}
	if err := fn(r.Context(), code); err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, map[string]string{"status": ok})
}

func (h *ShipmentHandler) transitionLoad(w http.ResponseWriter, r *http.Request, next shipentity.LoadStatus, ok string) {
	code, err := h.loadCodeParam(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código da carga inválido")
		return
	}
	var req cancelRequest
	if !security.DecodeBodyOptional(w, r, &req) {
		return
	}
	if err := h.uc.TransitionLoad(r.Context(), code, next, actingUser(r), req.Reason); err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, map[string]string{"status": ok})
}

func (h *ShipmentHandler) codeParam(r *http.Request) (int64, error) {
	return strconv.ParseInt(chi.URLParam(r, "code"), 10, 64)
}

func (h *ShipmentHandler) loadCodeParam(r *http.Request) (int64, error) {
	return strconv.ParseInt(chi.URLParam(r, "loadCode"), 10, 64)
}

func parseDatePtr(v *string) *time.Time {
	if v == nil || *v == "" {
		return nil
	}
	t, err := time.Parse("2006-01-02", *v)
	if err != nil {
		return nil
	}
	return &t
}

func loadFilterFromQuery(r *http.Request) (shiprepo.LoadFilter, string) {
	q := r.URL.Query()
	var f shiprepo.LoadFilter
	if s := q.Get("status"); s != "" {
		st := shipentity.LoadStatus(s)
		f.Status = &st
	}
	if b := q.Get("box_code"); b != "" {
		f.BoxCode = &b
	}
	var msg string
	f.CarrierCode, f.From, f.To, f.Limit, f.Offset, msg = filtroDeLista(q)
	return f, msg
}

// filtroDeLista lê os filtros comuns das listas de romaneio e de carga. Valor
// mal digitado é recusado com o motivo — antes era ignorado e a lista vinha
// sem o filtro, como se o usuário não tivesse pedido nada.
func filtroDeLista(q url.Values) (transportadora *int64, de, ate *time.Time, limit, offset int, msg string) {
	if c := strings.TrimSpace(q.Get("carrier_code")); c != "" {
		v, err := strconv.ParseInt(c, 10, 64)
		if err != nil {
			return nil, nil, nil, 0, 0, fmt.Sprintf("transportadora inválida (%q)", c)
		}
		transportadora = &v
	}
	d := q.Get("from")
	if de, msg = datetime.Opcional("data inicial", &d); msg != "" {
		return nil, nil, nil, 0, 0, msg
	}
	d = q.Get("to")
	if ate, msg = datetime.Opcional("data final", &d); msg != "" {
		return nil, nil, nil, 0, 0, msg
	}
	if ate != nil {
		fim := ate.AddDate(0, 0, 1) // fim do dia, inclusive
		ate = &fim
	}
	for nome, alvo := range map[string]*int{"limit": &limit, "offset": &offset} {
		if v := strings.TrimSpace(q.Get(nome)); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return nil, nil, nil, 0, 0, fmt.Sprintf("%s inválido (%q)", nome, v)
			}
			*alvo = n
		}
	}
	normalizeCatalogPage(&limit, &offset)
	return transportadora, de, ate, limit, offset, ""
}

func normalizeCatalogPage(limit, offset *int) {
	if *limit <= 0 {
		*limit = 50
	}
	if *limit > 200 {
		*limit = 200
	}
	if *offset < 0 {
		*offset = 0
	}
}

// FluxoDoPedido: GET /api/shipments/fluxo/pedido/{code} — pedido → separação →
// conferência → NF-e → despacho, com a próxima ação de cada romaneio.
func (h *ShipmentHandler) FluxoDoPedido(w http.ResponseWriter, r *http.Request) {
	if h.Fluxo == nil {
		jsonError(w, http.StatusNotImplemented, "o fluxo da expedição não está configurado")
		return
	}
	code, err := strconv.ParseInt(chi.URLParam(r, "code"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "pedido inválido")
		return
	}
	out, err := h.Fluxo.Fluxo(r.Context(), code)
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, out)
}

// EmitirNFe: POST /api/shipments/{code}/nfe — NF-e (rascunho) direto do romaneio.
func (h *ShipmentHandler) EmitirNFe(w http.ResponseWriter, r *http.Request) {
	if h.NFe == nil {
		jsonError(w, http.StatusNotImplemented, "a NF-e do romaneio não está configurada")
		return
	}
	code, err := strconv.ParseInt(chi.URLParam(r, "code"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "romaneio inválido")
		return
	}
	var dto request.CreateFiscalExitFromLoadDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	out, err := h.NFe.ExecuteFromShipment(r.Context(), code, dto)
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, out)
}

// CotacaoOnline: POST /api/shipments/{code}/cotacao-online — cota a carga no hub de frete.
func (h *ShipmentHandler) CotacaoOnline(w http.ResponseWriter, r *http.Request) {
	if h.Frete == nil {
		jsonError(w, http.StatusNotImplemented, "a cotação de frete não está configurada")
		return
	}
	code, err := strconv.ParseInt(chi.URLParam(r, "code"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "romaneio inválido")
		return
	}
	out, err := h.Frete.Cotar(r.Context(), code)
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, out)
}

// Rastreio: GET /api/shipments/{code}/rastreio — ocorrências da carga pela NF-e.
func (h *ShipmentHandler) Rastreio(w http.ResponseWriter, r *http.Request) {
	if h.Frete == nil {
		jsonError(w, http.StatusNotImplemented, "o rastreio de carga não está configurado")
		return
	}
	code, err := strconv.ParseInt(chi.URLParam(r, "code"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "romaneio inválido")
		return
	}
	out, err := h.Frete.Rastrear(r.Context(), code)
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, out)
}
