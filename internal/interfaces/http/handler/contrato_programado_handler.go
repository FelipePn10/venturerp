package handler

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// ContratoProgramadoHandler: programação do contrato de fornecedor (VCON0200)
// e os índices de reajuste.
type ContratoProgramadoHandler struct {
	contratos *procurement_uc.ContratoProgramadoUseCase
	indices   *procurement_uc.IndicesUseCase
}

func NewContratoProgramadoHandler(c *procurement_uc.ContratoProgramadoUseCase, i *procurement_uc.IndicesUseCase) *ContratoProgramadoHandler {
	return &ContratoProgramadoHandler{contratos: c, indices: i}
}

func idDoContrato(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		security.RespondError(w, http.StatusBadRequest, "código inválido")
		return 0, false
	}
	return id, true
}

func (h *ContratoProgramadoHandler) Termos(w http.ResponseWriter, r *http.Request) {
	id, ok := idDoContrato(w, r)
	if !ok {
		return
	}
	out, err := h.contratos.Termos(r.Context(), id)
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

func (h *ContratoProgramadoHandler) SalvarTermos(w http.ResponseWriter, r *http.Request) {
	id, ok := idDoContrato(w, r)
	if !ok {
		return
	}
	var dto request.SupplierContractTermsDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	out, err := h.contratos.SalvarTermos(r.Context(), id, dto)
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

func (h *ContratoProgramadoHandler) NaoRenovar(w http.ResponseWriter, r *http.Request) {
	id, ok := idDoContrato(w, r)
	if !ok {
		return
	}
	var dto request.ContractNotRenewDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	out, err := h.contratos.NaoRenovar(r.Context(), id, dto.NotRenew)
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

// Processar roda agora o que venceu até hoje neste contrato.
func (h *ContratoProgramadoHandler) Processar(w http.ResponseWriter, r *http.Request) {
	id, ok := idDoContrato(w, r)
	if !ok {
		return
	}
	out, err := h.contratos.Processar(r.Context(), id)
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

func (h *ContratoProgramadoHandler) Indices(w http.ResponseWriter, r *http.Request) {
	out, err := h.indices.Listar(r.Context())
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, out)
}

func (h *ContratoProgramadoHandler) SalvarValorManual(w http.ResponseWriter, r *http.Request) {
	var dto request.EconomicIndexValueDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	if err := h.indices.SalvarManual(r.Context(), chi.URLParam(r, "code"), dto.Competence, dto.Percent); err != nil {
		respondErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *ContratoProgramadoHandler) RemoverValorManual(w http.ResponseWriter, r *http.Request) {
	if err := h.indices.RemoverManual(r.Context(), chi.URLParam(r, "code"), chi.URLParam(r, "competence")); err != nil {
		respondErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *ContratoProgramadoHandler) AtualizarIndices(w http.ResponseWriter, r *http.Request) {
	n, err := h.indices.AtualizarPelaTela(r.Context())
	if err != nil {
		respondErr(w, err)
		return
	}
	security.RespondJSON(w, http.StatusOK, map[string]int{"updated": n})
}
