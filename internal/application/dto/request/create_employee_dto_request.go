package request

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// EmployeeRoleDTO é um papel do funcionário; datas em AAAA-MM-DD.
type EmployeeRoleDTO struct {
	Role       string  `json:"role"`
	ValidFrom  *string `json:"valid_from,omitempty"`
	ValidUntil *string `json:"valid_until,omitempty"`
}

// EmployeeFieldsDTO são os campos do cadastro. Na alteração, campo ausente
// (nil) mantém o gravado — o desktop antigo manda só código, nome e situação e
// não pode apagar o resto. Para limpar: texto "", id 0, decimal 0.
type EmployeeFieldsDTO struct {
	Name               *string            `json:"name,omitempty"`
	SocialName         *string            `json:"social_name,omitempty"`
	ParticipatesBudget *bool              `json:"participates_budget,omitempty"`
	TechnicalAssistant *bool              `json:"technical_assistant,omitempty"` // antigo: papel TECNICO
	Role               *string            `json:"role,omitempty"`                // antigo: papel ou cargo em texto
	AdmissionDate      *string            `json:"admission_date,omitempty"`
	TerminationDate    *string            `json:"termination_date,omitempty"`
	TerminationReason  *string            `json:"termination_reason,omitempty"`
	TerminationNotes   *string            `json:"termination_notes,omitempty"`
	ContractType       *string            `json:"contract_type,omitempty"`
	JobPositionID      *int64             `json:"job_position_id,omitempty"`
	DepartmentCode     *string            `json:"department_code,omitempty"` // setor (VNOT0100)
	CostCenterID       *int64             `json:"cost_center_id,omitempty"`
	ManagerCode        *int64             `json:"manager_code,omitempty"`
	WorkShift          *string            `json:"work_shift,omitempty"`
	WeeklyHours        *decimal.Decimal   `json:"weekly_hours,omitempty"`
	HourlyCost         *decimal.Decimal   `json:"hourly_cost,omitempty"`
	UserID             *string            `json:"user_id,omitempty"`
	WorkEmail          *string            `json:"work_email,omitempty"`
	WorkPhone          *string            `json:"work_phone,omitempty"`
	Notes              *string            `json:"notes,omitempty"`
	Roles              *[]EmployeeRoleDTO `json:"roles,omitempty"`
}

type CreateEmployeeDTO struct {
	// Code 0 (ou ausente): o sistema numera.
	Code int64 `json:"code"`
	EmployeeFieldsDTO
	CreatedBy uuid.UUID `json:"created_by"`
}

type UpdateEmployeeDTO struct {
	Code      int64   `json:"code"`
	Situation *string `json:"situation,omitempty"`
	EmployeeFieldsDTO
}

// EmployeePersonalDataDTO: dados pessoais, documentos, endereço, salário e conta.
type EmployeePersonalDataDTO struct {
	CPF                 string           `json:"cpf"`
	RG                  string           `json:"rg"`
	RGIssuer            string           `json:"rg_issuer"`
	RGUF                string           `json:"rg_uf"`
	RGIssueDate         string           `json:"rg_issue_date"`
	BirthDate           string           `json:"birth_date"`
	Gender              string           `json:"gender"`
	MaritalStatus       string           `json:"marital_status"`
	Nationality         string           `json:"nationality"`
	BirthCity           string           `json:"birth_city"`
	BirthUF             string           `json:"birth_uf"`
	NationalityCountry  string           `json:"nationality_country"` // sigla do país (BRA, ARG, HTI…)
	BirthCountry        string           `json:"birth_country"`
	Passport            string           `json:"passport"`
	RNM                 string           `json:"rnm"` // Registro Nacional Migratório
	ArrivalDate         string           `json:"arrival_date"`
	MotherName          string           `json:"mother_name"`
	FatherName          string           `json:"father_name"`
	PIS                 string           `json:"pis"`
	CTPSNumber          string           `json:"ctps_number"`
	CTPSSeries          string           `json:"ctps_series"`
	CTPSUF              string           `json:"ctps_uf"`
	VoterTitle          string           `json:"voter_title"`
	MilitaryCertificate string           `json:"military_certificate"`
	CNHNumber           string           `json:"cnh_number"`
	CNHCategory         string           `json:"cnh_category"`
	CNHExpiry           string           `json:"cnh_expiry"`
	EducationLevel      string           `json:"education_level"`
	Race                string           `json:"race"`
	HasDisability       bool             `json:"has_disability"`
	DisabilityNotes     string           `json:"disability_notes"`
	ZipCode             string           `json:"zip_code"`
	Street              string           `json:"street"`
	StreetNumber        string           `json:"street_number"`
	Complement          string           `json:"complement"`
	District            string           `json:"district"`
	City                string           `json:"city"`
	UF                  string           `json:"uf"`
	PersonalEmail       string           `json:"personal_email"`
	PersonalPhone       string           `json:"personal_phone"`
	EmergencyName       string           `json:"emergency_name"`
	EmergencyPhone      string           `json:"emergency_phone"`
	Salary              *decimal.Decimal `json:"salary,omitempty"`
	SalaryType          string           `json:"salary_type"`
	BankCode            string           `json:"bank_code"`
	BankAgency          string           `json:"bank_agency"`
	BankAccount         string           `json:"bank_account"`
	BankAccountType     string           `json:"bank_account_type"`
	PixKey              string           `json:"pix_key"`
	PayrollRegistration string           `json:"payroll_registration"`
}

type EmployeeDependentDTO struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Relationship    string `json:"relationship"`
	BirthDate       string `json:"birth_date"`
	CPF             string `json:"cpf"`
	IncomeTax       bool   `json:"income_tax"`
	FamilyAllowance bool   `json:"family_allowance"`
	HealthPlan      bool   `json:"health_plan"`
}

type EmployeeJobPositionDTO struct {
	ID          int64  `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	CBO         string `json:"cbo"`
	Description string `json:"description"`
	Active      *bool  `json:"active,omitempty"`
}
