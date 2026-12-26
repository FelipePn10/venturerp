package handler

import (
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
	"mime"
	"net/http"
	"strconv"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/item_supplier_uc"
	"github.com/go-chi/chi/v5"
)

type ItemSupplierHandler struct {
	uc *item_supplier_uc.ItemSupplierUseCase
}

func NewItemSupplierHandler(uc *item_supplier_uc.ItemSupplierUseCase) *ItemSupplierHandler {
	return &ItemSupplierHandler{uc: uc}
}

func (h *ItemSupplierHandler) Upsert(w http.ResponseWriter, r *http.Request) {
	var dto request.UpsertItemPreferredSupplierDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	res, err := h.uc.Upsert(r.Context(), dto)
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, res)
}

func (h *ItemSupplierHandler) ListByItem(w http.ResponseWriter, r *http.Request) {
	itemCode, err := strconv.ParseInt(chi.URLParam(r, "itemCode"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código de item inválido")
		return
	}
	res, err := h.uc.ListByItem(r.Context(), itemCode)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, res)
}

func (h *ItemSupplierHandler) ListBySupplier(w http.ResponseWriter, r *http.Request) {
	supplierCode, err := strconv.ParseInt(chi.URLParam(r, "supplierCode"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código de fornecedor inválido")
		return
	}
	res, err := h.uc.ListBySupplier(r.Context(), supplierCode)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, res)
}

func (h *ItemSupplierHandler) SearchExternal(w http.ResponseWriter, r *http.Request) {
	supplier, err := strconv.ParseInt(r.URL.Query().Get("supplier_code"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código do fornecedor inválido")
		return
	}
	res, err := h.uc.SearchExternal(r.Context(), supplier, r.URL.Query().Get("term"))
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, res)
}

func (h *ItemSupplierHandler) CreateQualityReport(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código inválido")
		return
	}
	var dto request.CreateItemSupplierQualityReportDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	res, err := h.uc.CreateQualityReport(r.Context(), id, dto)
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusCreated, res)
}

func (h *ItemSupplierHandler) ListQualityReports(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código inválido")
		return
	}
	res, err := h.uc.ListQualityReports(r.Context(), id)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, res)
}

func (h *ItemSupplierHandler) DownloadQualityReport(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "reportID"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "identificador do laudo inválido")
		return
	}
	report, err := h.uc.GetQualityReport(r.Context(), id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "laudo não encontrado")
		return
	}
	if len(report.Content) == 0 {
		// O laudo da entrega ou da inspeção fica no módulo de arquivos.
		a, c, err := h.uc.AbrirArquivoDoLaudo(r.Context(), id)
		servir(w, r, a, c, err)
		return
	}
	contentType := "application/octet-stream"
	if report.ContentType != nil && *report.ContentType != "" {
		contentType = *report.ContentType
	}
	w.Header().Set("Content-Type", contentType)
	if report.FileName != nil {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": *report.FileName}))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(report.Content)
}

func (h *ItemSupplierHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código inválido")
		return
	}
	if err := h.uc.Delete(r.Context(), id); err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *ItemSupplierHandler) block(w http.ResponseWriter, r *http.Request, bloquear bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código inválido")
		return
	}
	var dto request.ItemSupplierBlockDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	fn := h.uc.Unblock
	if bloquear {
		fn = h.uc.Block
	}
	res, err := fn(r.Context(), id, dto)
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, res)
}

func (h *ItemSupplierHandler) Block(w http.ResponseWriter, r *http.Request)   { h.block(w, r, true) }
func (h *ItemSupplierHandler) Unblock(w http.ResponseWriter, r *http.Request) { h.block(w, r, false) }

func (h *ItemSupplierHandler) BlockHistory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código inválido")
		return
	}
	res, err := h.uc.BlockHistory(r.Context(), id)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, res)
}

func (h *ItemSupplierHandler) ClearLearned(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "código inválido")
		return
	}
	res, err := h.uc.ClearLearned(r.Context(), id)
	if err != nil {
		respondErr(w, err)
		return
	}
	jsonResponse(w, http.StatusOK, res)
}
