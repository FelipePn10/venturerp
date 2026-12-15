package response

type ShopFloorSettingsResponse struct {
	RequirePIN          bool   `json:"require_pin"`
	QualificationPolicy string `json:"qualification_policy"`
}

type QualificationTargetResponse struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

type QualificationResponse struct {
	ID             int64                         `json:"id"`
	Code           string                        `json:"code"`
	Name           string                        `json:"name"`
	Description    string                        `json:"description,omitempty"`
	ValidityMonths *int                          `json:"validity_months,omitempty"`
	Active         bool                          `json:"active"`
	Operations     []QualificationTargetResponse `json:"operations"`
	Machines       []QualificationTargetResponse `json:"machines"`
}

type EmployeeQualificationResponse struct {
	ID                int64  `json:"id"`
	QualificationID   int64  `json:"qualification_id"`
	QualificationCode string `json:"qualification_code"`
	QualificationName string `json:"qualification_name"`
	ObtainedOn        string `json:"obtained_on"`
	ValidUntil        string `json:"valid_until,omitempty"`
	Notes             string `json:"notes,omitempty"`
	Valid             bool   `json:"valid"` // vale hoje
}
