package handler

import (
	"net/http"
	"strconv"
	"time"

	employeeuc "github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// EmployeeProvisionHandler: provisão mensal de férias e 13º.
type EmployeeProvisionHandler struct{ UC *employeeuc.ProvisionUseCase }

type competenciaRequest struct {
	Competence string `json:"competence"`
}

func (h *EmployeeProvisionHandler) List(w http.ResponseWriter, r *http.Request) {
	ano, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil {
		ano = time.Now().Year()
	}
	v, err := h.UC.List(r.Context(), ano)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeProvisionHandler) Preview(w http.ResponseWriter, r *http.Request) {
	v, err := h.UC.Preview(r.Context(), r.URL.Query().Get("competence"))
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeProvisionHandler) Post(w http.ResponseWriter, r *http.Request) {
	var req competenciaRequest
	if !security.DecodeBody(w, r, &req) {
		return
	}
	v, err := h.UC.Post(r.Context(), req.Competence)
	respond(w, http.StatusCreated, v, err)
}

func (h *EmployeeProvisionHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	v, err := h.UC.Get(r.Context(), id)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeProvisionHandler) Cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	respond(w, http.StatusOK, map[string]bool{"ok": true}, h.UC.Cancel(r.Context(), id))
}
