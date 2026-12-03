package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/financial_uc"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// FinanciamentoHandler expõe os contratos de financiamento/empréstimo.
type FinanciamentoHandler struct {
	uc *financial_uc.FinanciamentoUseCase
}

func NewFinanciamentoHandler(uc *financial_uc.FinanciamentoUseCase) *FinanciamentoHandler {
	return &FinanciamentoHandler{uc: uc}
}

func (h *FinanciamentoHandler) decodificar(w http.ResponseWriter, r *http.Request) (request.FinanciamentoDTO, bool) {
	var dto request.FinanciamentoDTO
	if err := json.NewDecoder(r.Body).Decode(&dto); err != nil {
		security.RespondError(w, http.StatusBadRequest, "conteúdo da requisição inválido")
		return dto, false
	}
	return dto, true
}

func (h *FinanciamentoHandler) Simular(w http.ResponseWriter, r *http.Request) {
	dto, ok := h.decodificar(w, r)
	if !ok {
		return
	}
	out, err := h.uc.Simular(r.Context(), dto)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

func (h *FinanciamentoHandler) Criar(w http.ResponseWriter, r *http.Request) {
	dto, ok := h.decodificar(w, r)
	if !ok {
		return
	}
	out, err := h.uc.Criar(r.Context(), dto)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, http.StatusCreated, out)
}

func (h *FinanciamentoHandler) Listar(w http.ResponseWriter, r *http.Request) {
	var status, busca *string
	if v := r.URL.Query().Get("status"); v != "" {
		status = &v
	}
	if v := r.URL.Query().Get("busca"); v != "" {
		busca = &v
	}
	out, err := h.uc.Listar(r.Context(), status, busca)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

func idDaRotaFinanciamento(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		security.RespondError(w, http.StatusBadRequest, "código inválido")
		return 0, false
	}
	return id, true
}

func (h *FinanciamentoHandler) Detalhar(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRotaFinanciamento(w, r)
	if !ok {
		return
	}
	out, err := h.uc.Detalhar(r.Context(), id)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

func (h *FinanciamentoHandler) Cancelar(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRotaFinanciamento(w, r)
	if !ok {
		return
	}
	out, err := h.uc.Cancelar(r.Context(), id)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}
