package handler

import (
	"encoding/json"
	"net/http"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/fiscal_uc"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// NotaAjusteHandler: nota de crédito/débito da reforma sobre uma NF-e de venda.
type NotaAjusteHandler struct {
	uc *fiscal_uc.NotaDeAjusteUseCase
}

func NewNotaAjusteHandler(uc *fiscal_uc.NotaDeAjusteUseCase) *NotaAjusteHandler {
	return &NotaAjusteHandler{uc: uc}
}

func (h *NotaAjusteHandler) Criar(w http.ResponseWriter, r *http.Request) {
	exitID, ok := idDaRota(r, "id")
	if !ok {
		security.RespondError(w, http.StatusBadRequest, "nota inválida")
		return
	}
	var dto fiscal_uc.NotaDeAjusteDTO
	if err := json.NewDecoder(r.Body).Decode(&dto); err != nil {
		security.RespondError(w, http.StatusBadRequest, "conteúdo da requisição inválido")
		return
	}
	dto.FiscalExitID = exitID
	out, err := h.uc.Criar(r.Context(), dto)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, http.StatusCreated, out)
}
