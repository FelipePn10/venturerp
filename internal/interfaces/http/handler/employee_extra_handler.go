package handler

import (
	"net/http"
	"strconv"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
	"github.com/go-chi/chi/v5"
)

// ComExtras liga ao handler do funcionário o vínculo com o usuário, o
// histórico, os dados restritos de RH e o catálogo de cargos.
func (h *EmployeeHandler) ComExtras(me *employee.MyEmployeeUseCase, history *employee.EmployeeHistoryUseCase,
	personal *employee.PersonalDataUseCase, jobs *employee.JobPositionUseCase) *EmployeeHandler {
	h.meUC, h.historyUC, h.personalUC, h.jobUC = me, history, personal, jobs
	return h
}

func urlInt(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	v, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil || v <= 0 {
		security.RespondError(w, http.StatusBadRequest, name+" inválido")
		return 0, false
	}
	return v, true
}

func respond(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	security.RespondJSON(w, status, v)
}

func (h *EmployeeHandler) Me(w http.ResponseWriter, r *http.Request) {
	v, err := h.meUC.Execute(r.Context())
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHandler) CompanyUsers(w http.ResponseWriter, r *http.Request) {
	v, err := h.meUC.CompanyUsers(r.Context())
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHandler) History(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	v, err := h.historyUC.Execute(r.Context(), code)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHandler) GetPersonalData(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	v, err := h.personalUC.Get(r.Context(), code)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHandler) SavePersonalData(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	var dto request.EmployeePersonalDataDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	v, err := h.personalUC.Save(r.Context(), code, dto)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHandler) ListDependents(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	v, err := h.personalUC.ListDependents(r.Context(), code)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHandler) SaveDependent(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	var dto request.EmployeeDependentDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	if id := chi.URLParam(r, "id"); id != "" {
		n, ok := urlInt(w, r, "id")
		if !ok {
			return
		}
		dto.ID = n
	}
	v, err := h.personalUC.SaveDependent(r.Context(), code, dto)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHandler) DeleteDependent(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "dependente excluído"}, h.personalUC.DeleteDependent(r.Context(), code, id))
}

func (h *EmployeeHandler) ListJobPositions(w http.ResponseWriter, r *http.Request) {
	v, err := h.jobUC.List(r.Context())
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHandler) SaveJobPosition(w http.ResponseWriter, r *http.Request) {
	var dto request.EmployeeJobPositionDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	if chi.URLParam(r, "id") != "" {
		n, ok := urlInt(w, r, "id")
		if !ok {
			return
		}
		dto.ID = n
	}
	v, err := h.jobUC.Save(r.Context(), dto)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHandler) DeleteJobPosition(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "cargo excluído"}, h.jobUC.Delete(r.Context(), id))
}
