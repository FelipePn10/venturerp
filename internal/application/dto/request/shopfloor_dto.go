package request

// ShopFloorSettingsDTO: regras do chão de fábrica da empresa.
type ShopFloorSettingsDTO struct {
	RequirePIN          bool   `json:"require_pin"`
	QualificationPolicy string `json:"qualification_policy"` // NONE | WARN | BLOCK
}

// QualificationDTO: habilitação do catálogo e o que a exige.
type QualificationDTO struct {
	ID             int64   `json:"id"`
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	ValidityMonths *int    `json:"validity_months"`
	Active         *bool   `json:"active"`
	OperationIDs   []int64 `json:"operation_ids"`
	MachineIDs     []int64 `json:"machine_ids"`
}

// EmployeeQualificationDTO: habilitação concedida (validade vazia = a do catálogo).
type EmployeeQualificationDTO struct {
	QualificationID int64  `json:"qualification_id"`
	ObtainedOn      string `json:"obtained_on"`
	ValidUntil      string `json:"valid_until"`
	Notes           string `json:"notes"`
}

type EmployeeBadgeDTO struct {
	Badge string `json:"badge"`
}

type EmployeePINDTO struct {
	PIN string `json:"pin"`
}
