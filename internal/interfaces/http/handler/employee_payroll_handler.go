package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// ComFolha liga a folha do mês → contas a pagar.
func (h *EmployeeHandler) ComFolha(uc *employee.PayrollUseCase) *EmployeeHandler {
	h.payrollUC = uc
	return h
}

func (h *EmployeeHandler) PayrollSuggestion(w http.ResponseWriter, r *http.Request) {
	s, err := h.payrollUC.Suggestion(r.Context(), r.URL.Query().Get("competence"))
	respond(w, http.StatusOK, s, err)
}

func (h *EmployeeHandler) ListPayrolls(w http.ResponseWriter, r *http.Request) {
	ano, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil {
		ano = time.Now().Year()
	}
	list, err := h.payrollUC.List(r.Context(), ano)
	respond(w, http.StatusOK, list, err)
}

func (h *EmployeeHandler) GetPayroll(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	run, err := h.payrollUC.Get(r.Context(), id)
	respond(w, http.StatusOK, run, err)
}

// PayrollFile serve um arquivo do contador anexado à folha.
func (h *EmployeeHandler) PayrollFile(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	a, conteudo, err := h.payrollUC.OpenFile(r.Context(), id, chi.URLParam(r, "arquivo"))
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	defer conteudo.Close()
	ServirArquivo(w, r, a, conteudo)
}

func (h *EmployeeHandler) PostPayroll(w http.ResponseWriter, r *http.Request) {
	var dto employee.PayrollDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	run, err := h.payrollUC.Post(r.Context(), dto)
	respond(w, http.StatusCreated, run, err)
}

func (h *EmployeeHandler) CancelPayroll(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	err := h.payrollUC.Cancel(r.Context(), id)
	respond(w, http.StatusOK, map[string]bool{"ok": true}, err)
}

// Leavers: desligados (ou com saída marcada) que ainda têm pendências.
func (h *EmployeeHandler) Leavers(w http.ResponseWriter, r *http.Request) {
	list, err := h.handoverUC.Leavers(r.Context())
	respond(w, http.StatusOK, list, err)
}

// Payslips: os holerites da pessoa.
func (h *EmployeeHandler) Payslips(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	list, err := h.payrollUC.Payslips(r.Context(), code)
	respond(w, http.StatusOK, list, err)
}

// Payslip: o PDF só com as páginas da pessoa naquela folha.
func (h *EmployeeHandler) Payslip(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	run, ok := urlInt(w, r, "run")
	if !ok {
		return
	}
	nome, b, err := h.payrollUC.Payslip(r.Context(), code, run)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", nome))
	_, _ = w.Write(b)
}
