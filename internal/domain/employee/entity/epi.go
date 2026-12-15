package entity

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

// ── EPI (NR-6) ──

// EpiItem é o item do estoque usado como EPI, com o CA e o prazo de troca.
type EpiItem struct {
	ID           int64      `json:"id"`
	ItemCode     int64      `json:"item_code"`
	ItemName     string     `json:"item_name"`
	CANumber     string     `json:"ca_number"`
	CAValidUntil *time.Time `json:"ca_valid_until,omitempty"`
	ReplaceDays  *int       `json:"replace_days,omitempty"`
	Notes        string     `json:"notes"`
	Active       bool       `json:"active"`
}

var soDigitos = regexp.MustCompile(`^[0-9]{1,20}$`)

// Normalize confere o CA (só dígitos) e o prazo de troca.
func (e *EpiItem) Normalize() error {
	e.CANumber = strings.TrimSpace(e.CANumber)
	e.Notes = strings.TrimSpace(e.Notes)
	if e.ItemCode <= 0 {
		return domainerr.NewValidation("informe o item do EPI")
	}
	if !soDigitos.MatchString(e.CANumber) {
		return domainerr.NewValidation("o número do CA tem só dígitos (até 20)")
	}
	if e.ReplaceDays != nil && *e.ReplaceDays <= 0 {
		e.ReplaceDays = nil
	}
	return nil
}

// Motivos da devolução do EPI.
var EpiReturnReasons = []string{"TROCA", "DANIFICADO", "DESLIGAMENTO", "OUTRO"}

// EpiDelivery é uma entrega (e a devolução, quando houver).
type EpiDelivery struct {
	ID              int64           `json:"id"`
	EmployeeID      int64           `json:"employee_id"`
	EmployeeName    string          `json:"employee_name"`
	EpiItemID       int64           `json:"epi_item_id"`
	ItemCode        int64           `json:"item_code"`
	ItemName        string          `json:"item_name"`
	Quantity        decimal.Decimal `json:"quantity"`
	CANumber        string          `json:"ca_number"`
	DeliveredOn     time.Time       `json:"delivered_on"`
	ReplaceBy       *time.Time      `json:"replace_by,omitempty"`
	WarehouseID     int64           `json:"warehouse_id"`
	WarehouseName   string          `json:"warehouse_name"`
	Lot             *string         `json:"lot,omitempty"`
	ReturnedOn      *time.Time      `json:"returned_on,omitempty"`
	ReturnReason    *string         `json:"return_reason,omitempty"`
	ReturnedToStock bool            `json:"returned_to_stock"`
	Notes           string          `json:"notes"`
	CreatedBy       uuid.UUID       `json:"created_by"`
	// Recebimento assinado pelo funcionário (PIN): código de verificação da ficha.
	SignedAt        *time.Time `json:"signed_at,omitempty"`
	SignatureMethod string     `json:"signature_method,omitempty"`
	SignatureCode   string     `json:"signature_code,omitempty"`
}

// CodigoDaAssinatura: sha256 do que foi entregue e de quando foi assinado. Se
// alguém mudar a entrega depois, o código impresso na ficha deixa de conferir.
func CodigoDaAssinatura(d EpiDelivery, em time.Time) string {
	s := fmt.Sprintf("EPI|%d|%d|%d|%s|%s|%s|%s", d.ID, d.EmployeeID, d.ItemCode, d.Quantity.String(), d.CANumber,
		d.DeliveredOn.Format("2006-01-02"), em.UTC().Format(time.RFC3339))
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// Situações da entrega na data.
const (
	EpiInUse    = "EM_USO"
	EpiOverdue  = "TROCA_VENCIDA"
	EpiReturned = "DEVOLVIDO"
)

// Status da entrega na data: devolvido, troca vencida ou em uso.
func (d EpiDelivery) Status(on time.Time) string {
	switch {
	case d.ReturnedOn != nil:
		return EpiReturned
	case d.ReplaceBy != nil && d.ReplaceBy.Before(dateOf(on)):
		return EpiOverdue
	}
	return EpiInUse
}

// PrepareDelivery confere a entrega contra o cadastro do EPI: EPI ativo e CA
// válido na data (NR-6 proíbe entregar EPI com CA vencido) e calcula a troca.
func PrepareDelivery(item EpiItem, d *EpiDelivery) error {
	if !item.Active {
		return domainerr.NewValidation("este EPI está inativo")
	}
	if !d.Quantity.IsPositive() {
		return domainerr.NewValidation("informe a quantidade entregue")
	}
	d.DeliveredOn = dateOf(d.DeliveredOn)
	if item.CAValidUntil != nil && item.CAValidUntil.Before(d.DeliveredOn) {
		return domainerr.NewValidation("o CA " + item.CANumber + " venceu em " + item.CAValidUntil.Format("02/01/2006") + ": a NR-6 não permite entregar EPI com CA vencido")
	}
	d.EpiItemID, d.ItemCode, d.CANumber = item.ID, item.ItemCode, item.CANumber
	d.ReplaceBy = nil
	if item.ReplaceDays != nil {
		t := d.DeliveredOn.AddDate(0, 0, *item.ReplaceDays)
		d.ReplaceBy = &t
	}
	return nil
}

// ValidateReturn confere a devolução.
func ValidateReturn(d EpiDelivery, on time.Time, reason string) error {
	if d.ReturnedOn != nil {
		return domainerr.NewValidation("esta entrega já foi devolvida")
	}
	if !slices.Contains(EpiReturnReasons, reason) {
		return domainerr.NewValidation("motivo da devolução inválido")
	}
	if dateOf(on).Before(d.DeliveredOn) {
		return domainerr.NewValidation("a devolução não pode ser antes da entrega")
	}
	return nil
}

// ── Ferramentas em posse ──

// ToolCustody é um número de série de ferramenta com um funcionário.
type ToolCustody struct {
	ID           int64      `json:"id"`
	ToolSerialID int64      `json:"tool_serial_id"`
	ToolCode     int64      `json:"tool_code"`
	ToolName     string     `json:"tool_name"`
	SerialNumber string     `json:"serial_number"`
	EmployeeID   int64      `json:"employee_id"`
	EmployeeName string     `json:"employee_name"`
	CheckedOutAt time.Time  `json:"checked_out_at"`
	DueBackOn    *time.Time `json:"due_back_on,omitempty"`
	ReturnedAt   *time.Time `json:"returned_at,omitempty"`
	ReturnNotes  string     `json:"return_notes"`
	Notes        string     `json:"notes"`
}

// Overdue: a devolução combinada já passou.
func (c ToolCustody) Overdue(on time.Time) bool {
	return c.ReturnedAt == nil && c.DueBackOn != nil && c.DueBackOn.Before(dateOf(on))
}

// ── Treinamentos ──

// TrainingCourse é o curso; com QualificationID, concluir gera/renova a habilitação.
type TrainingCourse struct {
	ID                int64            `json:"id"`
	Code              string           `json:"code"`
	Name              string           `json:"name"`
	WorkloadHours     *decimal.Decimal `json:"workload_hours,omitempty"`
	ValidityMonths    *int             `json:"validity_months,omitempty"`
	QualificationID   *int64           `json:"qualification_id,omitempty"`
	QualificationName string           `json:"qualification_name"`
	Active            bool             `json:"active"`
}

func (c *TrainingCourse) Normalize() error {
	c.Code = strings.ToUpper(strings.TrimSpace(c.Code))
	c.Name = strings.TrimSpace(c.Name)
	if c.Code == "" || c.Name == "" {
		return domainerr.NewValidation("informe o código e o nome do treinamento")
	}
	if c.ValidityMonths != nil && *c.ValidityMonths <= 0 {
		c.ValidityMonths = nil
	}
	if c.WorkloadHours != nil && !c.WorkloadHours.IsPositive() {
		c.WorkloadHours = nil
	}
	return nil
}

// TrainingRecord é um funcionário que concluiu o curso.
type TrainingRecord struct {
	ID           int64      `json:"id"`
	CourseID     int64      `json:"course_id"`
	CourseCode   string     `json:"course_code"`
	CourseName   string     `json:"course_name"`
	EmployeeID   int64      `json:"employee_id"`
	EmployeeName string     `json:"employee_name"`
	CompletedOn  time.Time  `json:"completed_on"`
	ValidUntil   *time.Time `json:"valid_until,omitempty"`
	Instructor   string     `json:"instructor"`
	Notes        string     `json:"notes"`
	CreatedBy    uuid.UUID  `json:"created_by"`
	// Certificado (PDF ou imagem) no armazenamento de arquivos da empresa.
	CertificateFileID *uuid.UUID `json:"certificate_file_id,omitempty"`
	CertificateName   string     `json:"certificate_name,omitempty"`
}

// Prepare completa a validade pelo curso quando não veio.
func (r *TrainingRecord) Prepare(c TrainingCourse) error {
	if !c.Active {
		return domainerr.NewValidation("este treinamento está inativo")
	}
	r.CompletedOn = dateOf(r.CompletedOn)
	if r.ValidUntil == nil && c.ValidityMonths != nil {
		t := r.CompletedOn.AddDate(0, *c.ValidityMonths, 0)
		r.ValidUntil = &t
	}
	if r.ValidUntil != nil && r.ValidUntil.Before(r.CompletedOn) {
		return domainerr.NewValidation("a validade não pode ser antes da conclusão")
	}
	r.Instructor, r.Notes = strings.TrimSpace(r.Instructor), strings.TrimSpace(r.Notes)
	return nil
}

// ── Matriz de competências ──

// Situação de uma célula da matriz.
const (
	CompetencyValid    = "VALIDA"
	CompetencyExpiring = "VENCENDO" // vence em até 30 dias
	CompetencyExpired  = "VENCIDA"
	CompetencyMissing  = "FALTA"
)

// CompetencyStatus classifica a habilitação na data (validUntil nil = sem vencimento).
func CompetencyStatus(has bool, validUntil *time.Time, on time.Time) string {
	hoje := dateOf(on)
	switch {
	case !has:
		return CompetencyMissing
	case validUntil == nil:
		return CompetencyValid
	case validUntil.Before(hoje):
		return CompetencyExpired
	case !validUntil.After(hoje.AddDate(0, 0, 30)):
		return CompetencyExpiring
	}
	return CompetencyValid
}

// CompetencyCell é uma pessoa × habilitação.
type CompetencyCell struct {
	QualificationID int64      `json:"qualification_id"`
	ValidUntil      *time.Time `json:"valid_until,omitempty"`
	Status          string     `json:"status"`
	Required        bool       `json:"required"`
}

// CompetencyRow é uma pessoa da matriz.
type CompetencyRow struct {
	EmployeeID   int64            `json:"employee_id"`
	EmployeeCode int64            `json:"employee_code"`
	EmployeeName string           `json:"employee_name"`
	Cells        []CompetencyCell `json:"cells"`
}

// CompetencyMatrix: as colunas são as habilitações exigidas pelo setor e as que
// alguém dele já tem.
type CompetencyMatrix struct {
	Qualifications []QualificationTarget `json:"qualifications"`
	Required       []int64               `json:"required"`
	Rows           []CompetencyRow       `json:"rows"`
}
