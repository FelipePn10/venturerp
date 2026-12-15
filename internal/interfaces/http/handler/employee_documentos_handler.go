package handler

import (
	"fmt"
	"net/http"

	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// pdfRH responde um PDF do RH para abrir na tela ou salvar.
func pdfRH(w http.ResponseWriter, nome string, pdf []byte, err error) {
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, nome))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(pdf)
}

// EspelhoPDF: o espelho de ponto do mês para a pessoa conferir e assinar.
func (h *EmployeePontoHandler) EspelhoPDF(w http.ResponseWriter, r *http.Request) {
	code, ok := idDaRotaPonto(w, r, "code")
	if !ok {
		return
	}
	nome, pdf, err := h.UC.EspelhoPDF(r.Context(), code, r.URL.Query().Get("month"))
	pdfRH(w, nome, pdf, err)
}

// RelatorioPDF: o relatório do titular em PDF, para entregar à pessoa.
func (h *EmployeeLGPDHandler) RelatorioPDF(w http.ResponseWriter, r *http.Request) {
	code, ok := idDaRotaPonto(w, r, "code")
	if !ok {
		return
	}
	nome, pdf, err := h.UC.RelatorioPDF(r.Context(), code)
	pdfRH(w, nome, pdf, err)
}
