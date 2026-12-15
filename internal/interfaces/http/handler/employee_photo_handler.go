package handler

import (
	"io"
	"net/http"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
)

// ComFoto liga a foto do funcionário.
func (h *EmployeeHandler) ComFoto(uc *employee.PhotoUseCase) *EmployeeHandler {
	h.photoUC = uc
	return h
}

// GetPhoto devolve a imagem; sem foto, 204 (a tela mostra as iniciais).
func (h *EmployeeHandler) GetPhoto(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	foto, tipo, err := h.photoUC.Get(r.Context(), code)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if len(foto) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", tipo)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(foto)
}

// SavePhoto recebe a imagem crua no corpo (JPEG, PNG ou WebP).
func (h *EmployeeHandler) SavePhoto(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	foto, err := io.ReadAll(io.LimitReader(r.Body, employee.MaxPhotoBytes+1))
	if err != nil {
		respond(w, 0, nil, errorsuc.NewValidationError("não foi possível ler a foto"))
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "foto gravada"}, h.photoUC.Save(r.Context(), code, foto))
}

func (h *EmployeeHandler) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "foto apagada"}, h.photoUC.Delete(r.Context(), code))
}
