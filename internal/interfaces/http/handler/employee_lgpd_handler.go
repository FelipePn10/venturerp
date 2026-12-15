package handler

import (
	"encoding/json"
	"fmt"
	"net/http"

	employeeuc "github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// EmployeeLGPDHandler: direitos do titular (acessos, relatório, anonimização).
type EmployeeLGPDHandler struct{ UC *employeeuc.LGPDUseCase }

func (h *EmployeeLGPDHandler) Situacao(w http.ResponseWriter, r *http.Request) {
	code, ok := idDaRotaPonto(w, r, "code")
	if !ok {
		return
	}
	v, err := h.UC.Situacao(r.Context(), code)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeLGPDHandler) Relatorio(w http.ResponseWriter, r *http.Request) {
	code, ok := idDaRotaPonto(w, r, "code")
	if !ok {
		return
	}
	v, err := h.UC.Relatorio(r.Context(), code)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fmt.Sprintf("dados-pessoais-%d.json", code)))
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func (h *EmployeeLGPDHandler) Anonimizar(w http.ResponseWriter, r *http.Request) {
	code, ok := idDaRotaPonto(w, r, "code")
	if !ok {
		return
	}
	var req struct {
		Motivo string `json:"reason"`
	}
	if !security.DecodeBody(w, r, &req) {
		return
	}
	semCorpo(w, h.UC.Anonimizar(r.Context(), code, req.Motivo))
}
