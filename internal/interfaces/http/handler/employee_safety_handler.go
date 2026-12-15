package handler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// ComSeguranca liga EPI, ferramentas em posse, treinamentos e a matriz.
func (h *EmployeeHandler) ComSeguranca(uc *employee.SafetyUseCase) *EmployeeHandler {
	h.safetyUC = uc
	return h
}

// idOpcional: o {id} da rota (0 quando é criação).
func idOpcional(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if chi.URLParam(r, "id") == "" {
		return 0, true
	}
	return urlInt(w, r, "id")
}

func (h *EmployeeHandler) ListEpiItems(w http.ResponseWriter, r *http.Request) {
	list, err := h.safetyUC.EpiItems(r.Context())
	respond(w, http.StatusOK, list, err)
}

func (h *EmployeeHandler) SaveEpiItem(w http.ResponseWriter, r *http.Request) {
	id, ok := idOpcional(w, r)
	var dto employee.EpiItemDTO
	if !ok || !security.DecodeBody(w, r, &dto) {
		return
	}
	e, err := h.safetyUC.SaveEpiItem(r.Context(), id, dto)
	respond(w, http.StatusOK, e, err)
}

func (h *EmployeeHandler) OverdueEpi(w http.ResponseWriter, r *http.Request) {
	list, err := h.safetyUC.Overdue(r.Context())
	respond(w, http.StatusOK, list, err)
}

func (h *EmployeeHandler) ListEpiDeliveries(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	list, err := h.safetyUC.Deliveries(r.Context(), code)
	respond(w, http.StatusOK, list, err)
}

func (h *EmployeeHandler) DeliverEpi(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	var dto employee.EpiDeliveryDTO
	if !ok || !security.DecodeBody(w, r, &dto) {
		return
	}
	d, err := h.safetyUC.Deliver(r.Context(), code, dto)
	respond(w, http.StatusCreated, d, err)
}

func (h *EmployeeHandler) ReturnEpi(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	var dto employee.EpiReturnDTO
	if !ok || !security.DecodeBody(w, r, &dto) {
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "devolução registrada"}, h.safetyUC.ReturnEpi(r.Context(), id, dto))
}

// SignEpi: o funcionário assina o recebimento com o PIN do crachá.
func (h *EmployeeHandler) SignEpi(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	var dto employee.EpiSignDTO
	if !ok || !security.DecodeBody(w, r, &dto) {
		return
	}
	d, err := h.safetyUC.SignEpi(r.Context(), id, dto)
	respond(w, http.StatusOK, d, err)
}

func (h *EmployeeHandler) AvailableTools(w http.ResponseWriter, r *http.Request) {
	list, err := h.safetyUC.AvailableTools(r.Context())
	respond(w, http.StatusOK, list, err)
}

func (h *EmployeeHandler) ListToolCustody(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	list, err := h.safetyUC.Custody(r.Context(), code)
	respond(w, http.StatusOK, list, err)
}

func (h *EmployeeHandler) CheckOutTool(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	var dto employee.CheckOutDTO
	if !ok || !security.DecodeBody(w, r, &dto) {
		return
	}
	c, err := h.safetyUC.CheckOut(r.Context(), code, dto)
	respond(w, http.StatusCreated, c, err)
}

func (h *EmployeeHandler) ReturnTool(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	var dto struct {
		Notes string `json:"notes"`
	}
	if !ok || !security.DecodeBody(w, r, &dto) {
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "ferramenta devolvida"}, h.safetyUC.ReturnTool(r.Context(), id, dto.Notes))
}

func (h *EmployeeHandler) ListTrainingCourses(w http.ResponseWriter, r *http.Request) {
	list, err := h.safetyUC.Courses(r.Context())
	respond(w, http.StatusOK, list, err)
}

func (h *EmployeeHandler) SaveTrainingCourse(w http.ResponseWriter, r *http.Request) {
	id, ok := idOpcional(w, r)
	var dto employee.TrainingCourseDTO
	if !ok || !security.DecodeBody(w, r, &dto) {
		return
	}
	c, err := h.safetyUC.SaveCourse(r.Context(), id, dto)
	respond(w, http.StatusOK, c, err)
}

func (h *EmployeeHandler) ListEmployeeTrainings(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	list, err := h.safetyUC.Trainings(r.Context(), code)
	respond(w, http.StatusOK, list, err)
}

func (h *EmployeeHandler) RecordTraining(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	var dto employee.TrainingRecordDTO
	if !ok || !security.DecodeBody(w, r, &dto) {
		return
	}
	rec, err := h.safetyUC.RecordTraining(r.Context(), code, dto)
	respond(w, http.StatusCreated, rec, err)
}

func (h *EmployeeHandler) CompetencyMatrix(w http.ResponseWriter, r *http.Request) {
	m, err := h.safetyUC.Matrix(r.Context(), r.URL.Query().Get("department"))
	respond(w, http.StatusOK, m, err)
}

func (h *EmployeeHandler) SetDepartmentQualifications(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		QualificationIDs []int64 `json:"qualification_ids"`
	}
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "exigências do setor gravadas"},
		h.safetyUC.SetDepartmentQualifications(r.Context(), chi.URLParam(r, "department"), dto.QualificationIDs))
}

func (h *EmployeeHandler) SetTrainingCertificate(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	id, ok := urlInt(w, r, "id")
	var dto struct {
		FileID *string `json:"certificate_file_id"`
	}
	if !ok || !security.DecodeBody(w, r, &dto) {
		return
	}
	err := h.safetyUC.SetTrainingCertificate(r.Context(), code, id, dto.FileID)
	respond(w, http.StatusOK, map[string]bool{"ok": true}, err)
}

func (h *EmployeeHandler) TrainingCertificate(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	a, conteudo, err := h.safetyUC.OpenTrainingCertificate(r.Context(), code, id)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	defer conteudo.Close()
	ServirArquivo(w, r, a, conteudo)
}
