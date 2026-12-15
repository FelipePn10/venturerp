package handler

import (
	"io"
	"net/http"

	employeeuc "github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	dom "github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// EmployeeHealthHandler: ausências, ASO, equipe dos postos e encargos.
type EmployeeHealthHandler struct{ UC *employeeuc.HealthUseCase }

func (h *EmployeeHealthHandler) codeAndID(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return 0, 0, false
	}
	id, ok := urlInt(w, r, "id")
	return code, id, ok
}

func servir(w http.ResponseWriter, r *http.Request, a *dom.Arquivo, conteudo io.ReadSeekCloser, err error) {
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	defer conteudo.Close()
	ServirArquivo(w, r, a, conteudo)
}

func (h *EmployeeHealthHandler) Absences(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	v, err := h.UC.Absences(r.Context(), code)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHealthHandler) VacationPeriods(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	v, err := h.UC.AcquisitionPeriods(r.Context(), code)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHealthHandler) AbsenceImpact(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	v, err := h.UC.AbsenceImpact(r.Context(), code, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHealthHandler) AbsencesBetween(w http.ResponseWriter, r *http.Request) {
	v, err := h.UC.AbsencesBetween(r.Context(), r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHealthHandler) AddAbsence(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	var dto employeeuc.AbsenceDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	v, err := h.UC.AddAbsence(r.Context(), code, dto)
	respond(w, http.StatusCreated, v, err)
}

func (h *EmployeeHealthHandler) DeleteAbsence(w http.ResponseWriter, r *http.Request) {
	code, id, ok := h.codeAndID(w, r)
	if !ok {
		return
	}
	respond(w, http.StatusOK, map[string]bool{"ok": true}, h.UC.DeleteAbsence(r.Context(), code, id))
}

func (h *EmployeeHealthHandler) AbsenceFile(w http.ResponseWriter, r *http.Request) {
	code, id, ok := h.codeAndID(w, r)
	if !ok {
		return
	}
	a, c, err := h.UC.OpenAbsenceFile(r.Context(), code, id)
	servir(w, r, a, c, err)
}

func (h *EmployeeHealthHandler) Exams(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	v, err := h.UC.Exams(r.Context(), code)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHealthHandler) ExamsDue(w http.ResponseWriter, r *http.Request) {
	v, err := h.UC.ExamsDue(r.Context())
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHealthHandler) AddExam(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	var dto employeeuc.ExamDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	v, err := h.UC.AddExam(r.Context(), code, dto)
	respond(w, http.StatusCreated, v, err)
}

func (h *EmployeeHealthHandler) DeleteExam(w http.ResponseWriter, r *http.Request) {
	code, id, ok := h.codeAndID(w, r)
	if !ok {
		return
	}
	respond(w, http.StatusOK, map[string]bool{"ok": true}, h.UC.DeleteExam(r.Context(), code, id))
}

func (h *EmployeeHealthHandler) ExamFile(w http.ResponseWriter, r *http.Request) {
	code, id, ok := h.codeAndID(w, r)
	if !ok {
		return
	}
	a, c, err := h.UC.OpenExamFile(r.Context(), code, id)
	servir(w, r, a, c, err)
}

func (h *EmployeeHealthHandler) Crew(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	v, err := h.UC.Crew(r.Context(), code, r.URL.Query().Get("on"))
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHealthHandler) SaveCrew(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	var dto employeeuc.CrewDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	v, err := h.UC.SaveCrew(r.Context(), code, dto)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHealthHandler) LaborCharges(w http.ResponseWriter, r *http.Request) {
	v, err := h.UC.LaborCharges(r.Context())
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeeHealthHandler) SaveLaborCharges(w http.ResponseWriter, r *http.Request) {
	var dto employeeuc.LaborChargesDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	v, err := h.UC.SaveLaborCharges(r.Context(), dto)
	respond(w, http.StatusOK, v, err)
}
