package employee

import (
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
)

func toEmployeeResponse(e *entity.Employee) *response.EmployeeResponse {
	if e == nil {
		return nil
	}
	now := time.Now()
	r := &response.EmployeeResponse{
		ID: e.ID, Code: e.Code, Name: e.Name, SocialName: e.SocialName, Situation: string(e.Situation),
		ParticipatesBudget: e.ParticipatesBudget, TechnicalAssistant: e.HasRole(entity.RoleTecnico, now),
		Role: e.JobPositionName, AdmissionDate: fmtDate(e.AdmissionDate), TerminationDate: fmtDate(e.TerminationDate),
		TerminationReason: e.TerminationReason, TerminationNotes: e.TerminationNotes, ContractType: e.ContractType,
		JobPositionID: e.JobPositionID, JobPositionName: e.JobPositionName, DepartmentID: e.DepartmentID,
		DepartmentCode: e.DepartmentCode, DepartmentName: e.DepartmentName, CostCenterID: e.CostCenterID, CostCenterCode: e.CostCenterCode,
		ManagerEmployeeID: e.ManagerEmployeeID, ManagerCode: e.ManagerCode, ManagerName: e.ManagerName, WorkShift: e.WorkShift,
		UserID: e.UserID, UserEmail: e.UserEmail, BadgeCode: e.BadgeCode, HasPIN: e.HasPIN, WorkEmail: e.WorkEmail,
		WorkPhone: e.WorkPhone, Notes: e.Notes, Roles: []response.EmployeeRoleResponse{},
		CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt, CreatedBy: e.CreatedBy,
	}
	if r.Role == "" {
		r.Role = e.Role // cargo antigo em texto, até ser trocado pelo catálogo
	}
	if e.WeeklyHours != nil {
		s := e.WeeklyHours.String()
		r.WeeklyHours = &s
	}
	for _, ro := range e.Roles {
		r.Roles = append(r.Roles, response.EmployeeRoleResponse{Role: ro.Role, ValidFrom: fmtDate(ro.ValidFrom),
			ValidUntil: fmtDate(ro.ValidUntil), Active: ro.ValidOn(now)})
	}
	return r
}

func toEmployeeResponses(list []*entity.Employee) []*response.EmployeeResponse {
	out := make([]*response.EmployeeResponse, 0, len(list))
	for _, e := range list {
		out = append(out, toEmployeeResponse(e))
	}
	return out
}
