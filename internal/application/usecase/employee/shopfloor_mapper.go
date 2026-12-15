package employee

import (
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
)

func ToShopFloorSettingsResponse(s entity.ShopFloorSettings) response.ShopFloorSettingsResponse {
	return response.ShopFloorSettingsResponse{RequirePIN: s.RequirePIN, QualificationPolicy: s.QualificationPolicy}
}

func targets(ts []entity.QualificationTarget) []response.QualificationTargetResponse {
	out := make([]response.QualificationTargetResponse, 0, len(ts))
	for _, t := range ts {
		out = append(out, response.QualificationTargetResponse{ID: t.ID, Code: t.Code, Name: t.Name})
	}
	return out
}

func ToQualificationResponse(q entity.Qualification) response.QualificationResponse {
	return response.QualificationResponse{ID: q.ID, Code: q.Code, Name: q.Name, Description: q.Description,
		ValidityMonths: q.ValidityMonths, Active: q.Active, Operations: targets(q.Operations), Machines: targets(q.Machines)}
}

func ToQualificationResponses(list []entity.Qualification) []response.QualificationResponse {
	out := make([]response.QualificationResponse, 0, len(list))
	for _, q := range list {
		out = append(out, ToQualificationResponse(q))
	}
	return out
}

func ToEmployeeQualificationResponses(list []entity.EmployeeQualification) []response.EmployeeQualificationResponse {
	hoje := time.Now()
	out := make([]response.EmployeeQualificationResponse, 0, len(list))
	for _, g := range list {
		out = append(out, ToEmployeeQualificationResponse(g, hoje))
	}
	return out
}

func ToEmployeeQualificationResponse(g entity.EmployeeQualification, hoje time.Time) response.EmployeeQualificationResponse {
	return response.EmployeeQualificationResponse{ID: g.ID, QualificationID: g.QualificationID, QualificationCode: g.QualificationCode,
		QualificationName: g.QualificationName, ObtainedOn: deref(fmtDate(&g.ObtainedOn)), ValidUntil: deref(fmtDate(g.ValidUntil)), Notes: g.Notes, Valid: g.ValidOn(hoje)}
}

// QualificationFromDTO monta a habilitação (ativa por padrão).
func QualificationFromDTO(d request.QualificationDTO) entity.Qualification {
	q := entity.Qualification{ID: d.ID, Code: d.Code, Name: d.Name, Description: d.Description, ValidityMonths: d.ValidityMonths, Active: d.Active == nil || *d.Active}
	for _, id := range d.OperationIDs {
		q.Operations = append(q.Operations, entity.QualificationTarget{ID: id})
	}
	for _, id := range d.MachineIDs {
		q.Machines = append(q.Machines, entity.QualificationTarget{ID: id})
	}
	return q
}

// EmployeeQualificationFromDTO converte as datas (inválida é erro).
func EmployeeQualificationFromDTO(d request.EmployeeQualificationDTO) (entity.EmployeeQualification, error) {
	g := entity.EmployeeQualification{QualificationID: d.QualificationID, Notes: d.Notes}
	obtida, err := optDate("data de obtenção", d.ObtainedOn)
	if err != nil {
		return g, err
	}
	if obtida != nil {
		g.ObtainedOn = *obtida
	}
	if g.ValidUntil, err = optDate("validade", d.ValidUntil); err != nil {
		return g, err
	}
	return g, nil
}
