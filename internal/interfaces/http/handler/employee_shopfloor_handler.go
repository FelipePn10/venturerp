package handler

import (
	"net/http"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
	"github.com/go-chi/chi/v5"
)

// ComChaoDeFabrica liga crachá/PIN, habilitações e as regras do chão de fábrica.
func (h *EmployeeHandler) ComChaoDeFabrica(uc *employee.ShopFloorUseCase) *EmployeeHandler {
	h.shopUC = uc
	return h
}

func (h *EmployeeHandler) ShopFloorSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.shopUC.Settings(r.Context())
	respond(w, http.StatusOK, employee.ToShopFloorSettingsResponse(s), err)
}

func (h *EmployeeHandler) SaveShopFloorSettings(w http.ResponseWriter, r *http.Request) {
	var dto request.ShopFloorSettingsDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	s, err := h.shopUC.SaveSettings(r.Context(), entity.ShopFloorSettings{RequirePIN: dto.RequirePIN, QualificationPolicy: dto.QualificationPolicy})
	respond(w, http.StatusOK, employee.ToShopFloorSettingsResponse(s), err)
}

func (h *EmployeeHandler) ListQualifications(w http.ResponseWriter, r *http.Request) {
	list, err := h.shopUC.Qualifications(r.Context())
	respond(w, http.StatusOK, employee.ToQualificationResponses(list), err)
}

func (h *EmployeeHandler) SaveQualification(w http.ResponseWriter, r *http.Request) {
	var dto request.QualificationDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	dto.ID = 0
	if chi.URLParam(r, "id") != "" {
		id, ok := urlInt(w, r, "id")
		if !ok {
			return
		}
		dto.ID = id
	}
	q, err := h.shopUC.SaveQualification(r.Context(), employee.QualificationFromDTO(dto))
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	respond(w, http.StatusOK, employee.ToQualificationResponse(*q), nil)
}

func (h *EmployeeHandler) DeleteQualification(w http.ResponseWriter, r *http.Request) {
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "habilitação excluída"}, h.shopUC.DeleteQualification(r.Context(), id))
}

func (h *EmployeeHandler) ListEmployeeQualifications(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	list, err := h.shopUC.EmployeeQualifications(r.Context(), code)
	respond(w, http.StatusOK, employee.ToEmployeeQualificationResponses(list), err)
}

func (h *EmployeeHandler) GrantQualification(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	var dto request.EmployeeQualificationDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	g, err := employee.EmployeeQualificationFromDTO(dto)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	saved, err := h.shopUC.GrantQualification(r.Context(), code, g)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	list, err := h.shopUC.EmployeeQualifications(r.Context(), code)
	for _, x := range list {
		if x.ID == saved.ID {
			respond(w, http.StatusOK, employee.ToEmployeeQualificationResponses([]entity.EmployeeQualification{x})[0], err)
			return
		}
	}
	respond(w, http.StatusOK, map[string]int64{"id": saved.ID}, err)
}

func (h *EmployeeHandler) RevokeQualification(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	id, ok := urlInt(w, r, "id")
	if !ok {
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "habilitação retirada"}, h.shopUC.RevokeQualification(r.Context(), code, id))
}

func (h *EmployeeHandler) SetBadge(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	var dto request.EmployeeBadgeDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "crachá gravado"}, h.shopUC.SetBadge(r.Context(), code, dto.Badge))
}

func (h *EmployeeHandler) SetPIN(w http.ResponseWriter, r *http.Request) {
	code, ok := urlInt(w, r, "code")
	if !ok {
		return
	}
	var dto request.EmployeePINDTO
	if !security.DecodeBody(w, r, &dto) {
		return
	}
	respond(w, http.StatusOK, map[string]string{"message": "PIN gravado"}, h.shopUC.SetPIN(r.Context(), code, dto.PIN))
}
