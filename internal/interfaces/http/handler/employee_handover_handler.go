package handler

import (
	"net/http"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// ComDesligamento liga o desligamento assistido (pendências e transferência).
func (h *EmployeeHandler) ComDesligamento(uc *employee.HandoverUseCase) *EmployeeHandler {
	h.handoverUC = uc
	return h
}

func (h *EmployeeHandler) Pendencies(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	list, err := h.handoverUC.Pendencies(r.Context(), code)
	respond(w, http.StatusOK, list, err)
}

func (h *EmployeeHandler) TransferPendencies(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	var dto employee.HandoverDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	out, err := h.handoverUC.Transfer(r.Context(), code, dto)
	respond(w, http.StatusOK, out, err)
}
