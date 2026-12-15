package employee

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/repository"
)

// SafetyStore guarda EPI, ferramentas em posse, treinamentos e a matriz.
type SafetyStore interface {
	Today(ctx context.Context) (time.Time, error)
	EpiItems(ctx context.Context) ([]entity.EpiItem, error)
	EpiItem(ctx context.Context, id int64) (*entity.EpiItem, error)
	SaveEpiItem(ctx context.Context, e entity.EpiItem) (int64, error)
	EmployeeDeliveries(ctx context.Context, employeeID int64) ([]entity.EpiDelivery, error)
	OverdueDeliveries(ctx context.Context, on time.Time) ([]entity.EpiDelivery, error)
	Deliver(ctx context.Context, d *entity.EpiDelivery) error
	// EpiWarehouse acha o almoxarifado da entrega quando não vem no pedido.
	EpiWarehouse(ctx context.Context, itemCode int64, qty decimal.Decimal) (int64, string, error)
	Return(ctx context.Context, id int64, on time.Time, reason string, toStock bool, by uuid.UUID, check func(entity.EpiDelivery) error) error
	Sign(ctx context.Context, id int64, by uuid.UUID, check func(entity.EpiDelivery) error) (*entity.EpiDelivery, error)

	EmployeeCustody(ctx context.Context, employeeID int64) ([]entity.ToolCustody, error)
	AvailableSerials(ctx context.Context) ([]entity.ToolCustody, error)
	CheckOut(ctx context.Context, c *entity.ToolCustody, by uuid.UUID) error
	ReturnTool(ctx context.Context, id int64, notes string) error

	Courses(ctx context.Context) ([]entity.TrainingCourse, error)
	Course(ctx context.Context, id int64) (*entity.TrainingCourse, error)
	SaveCourse(ctx context.Context, c entity.TrainingCourse) (int64, error)
	RecordTraining(ctx context.Context, r *entity.TrainingRecord, c entity.TrainingCourse) error
	EmployeeTrainings(ctx context.Context, employeeID int64) ([]entity.TrainingRecord, error)
	SetTrainingCertificate(ctx context.Context, employeeID, recordID int64, file *uuid.UUID) error
	TrainingCertificate(ctx context.Context, employeeID, recordID int64) (*uuid.UUID, error)

	SetDepartmentQualifications(ctx context.Context, departmentCode string, ids []int64) error
	Matrix(ctx context.Context, departmentCode *string, on time.Time) (*entity.CompetencyMatrix, error)
}

// SafetyUseCase: EPI (NR-6), ferramentas em posse, treinamentos e matriz de
// competências. Entregar/devolver EPI mexe no estoque: exige a permissão de
// movimentar estoque; o resto, a de editar funcionários.
type SafetyUseCase struct {
	Store     SafetyStore
	Employees repository.EmployeeRepository
	Auth      ports.AuthService
	// Now: relógio (testes); nil = o dia do banco.
	Now func() time.Time
	// Arquivos lê o certificado do treinamento (arquivo_uc).
	Arquivos LeitorDeArquivos
	// PIN confere o PIN do crachá (mesma trava por erro do chão de fábrica).
	PIN VerificadorDePIN
}

// VerificadorDePIN: o PIN do funcionário, com a trava de tentativas.
type VerificadorDePIN interface {
	VerifyPIN(ctx context.Context, employeeID int64, pin string) error
}

type EpiSignDTO struct {
	PIN string `json:"pin"`
}

// SignEpi: o funcionário confirma o recebimento com o PIN do crachá (NR-6,
// 6.6.1 "h": o registro pode ser por sistema eletrônico).
func (uc *SafetyUseCase) SignEpi(ctx context.Context, id int64, dto EpiSignDTO) (*entity.EpiDelivery, error) {
	if !uc.Auth.CanCreateStockMovement(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	if uc.PIN == nil {
		return nil, errorsuc.NewValidationError("a conferência do PIN não está configurada")
	}
	pin := strings.TrimSpace(dto.PIN)
	if pin == "" {
		return nil, errorsuc.NewValidationError("o funcionário digita o PIN do crachá para assinar")
	}
	return uc.Store.Sign(ctx, id, actor, func(d entity.EpiDelivery) error {
		if d.SignedAt != nil {
			return errorsuc.NewConflictError("esta entrega já foi assinada em " + d.SignedAt.Format("02/01/2006 15:04"))
		}
		if d.ReturnedOn != nil {
			return errorsuc.NewValidationError("o EPI já foi devolvido: a entrega não é mais assinada")
		}
		return uc.PIN.VerifyPIN(ctx, d.EmployeeID, pin)
	})
}

// LeitorDeArquivos é o serviço de arquivos (arquivo_uc).
type LeitorDeArquivos interface {
	Abrir(ctx context.Context, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error)
}

func (uc *SafetyUseCase) hoje(ctx context.Context) (time.Time, error) {
	if uc.Now != nil {
		return uc.Now(), nil
	}
	return uc.Store.Today(ctx)
}

func (uc *SafetyUseCase) editor(ctx context.Context) error {
	if !uc.Auth.CanCreateEmployee(ctx) {
		return errorsuc.ErrUnauthorized
	}
	return nil
}

// ativo: o funcionário da empresa, ativo (só quem trabalha recebe EPI/ferramenta).
func (uc *SafetyUseCase) ativo(ctx context.Context, code int64) (*entity.Employee, error) {
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if e.Situation != entity.EmployeeActive {
		return nil, errorsuc.NewValidationError(e.Name + " está inativo")
	}
	return e, nil
}

func data(s string, padrao time.Time) (time.Time, error) {
	if strings.TrimSpace(s) == "" {
		return padrao, nil
	}
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, errorsuc.NewValidationError("data inválida: " + s)
	}
	return t, nil
}

func dataOpcional(s *string) (*time.Time, error) {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil, nil
	}
	t, err := data(*s, time.Time{})
	return &t, err
}

// ── EPI ──

type EpiItemDTO struct {
	ItemCode     int64   `json:"item_code"`
	CANumber     string  `json:"ca_number"`
	CAValidUntil *string `json:"ca_valid_until"`
	ReplaceDays  *int    `json:"replace_days"`
	Notes        string  `json:"notes"`
	Active       bool    `json:"active"`
}

func (uc *SafetyUseCase) EpiItems(ctx context.Context) ([]entity.EpiItem, error) {
	return uc.Store.EpiItems(ctx)
}

func (uc *SafetyUseCase) SaveEpiItem(ctx context.Context, id int64, dto EpiItemDTO) (*entity.EpiItem, error) {
	if err := uc.editor(ctx); err != nil {
		return nil, err
	}
	validade, err := dataOpcional(dto.CAValidUntil)
	if err != nil {
		return nil, err
	}
	e := entity.EpiItem{ID: id, ItemCode: dto.ItemCode, CANumber: dto.CANumber, CAValidUntil: validade, ReplaceDays: dto.ReplaceDays, Notes: dto.Notes, Active: dto.Active}
	if err := e.Normalize(); err != nil {
		return nil, err
	}
	if e.ID, err = uc.Store.SaveEpiItem(ctx, e); err != nil {
		return nil, err
	}
	return uc.Store.EpiItem(ctx, e.ID)
}

type EpiDeliveryDTO struct {
	EpiItemID   int64           `json:"epi_item_id"`
	Quantity    decimal.Decimal `json:"quantity"`
	WarehouseID int64           `json:"warehouse_id"` // 0 = o sistema acha (estoque do item ou maior saldo livre)
	Lot         *string         `json:"lot"`
	DeliveredOn string          `json:"delivered_on"`
	Notes       string          `json:"notes"`
}

func (uc *SafetyUseCase) Deliveries(ctx context.Context, code int64) ([]entity.EpiDelivery, error) {
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return uc.Store.EmployeeDeliveries(ctx, e.ID)
}

func (uc *SafetyUseCase) Deliver(ctx context.Context, code int64, dto EpiDeliveryDTO) (*entity.EpiDelivery, error) {
	if !uc.Auth.CanCreateStockMovement(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	e, err := uc.ativo(ctx, code)
	if err != nil {
		return nil, err
	}
	item, err := uc.Store.EpiItem(ctx, dto.EpiItemID)
	if err != nil {
		return nil, err
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	dia, err := data(dto.DeliveredOn, hoje)
	if err != nil {
		return nil, err
	}
	if lot := dto.Lot; lot != nil && strings.TrimSpace(*lot) == "" {
		dto.Lot = nil
	}
	d := &entity.EpiDelivery{EmployeeID: e.ID, EmployeeName: e.Name, Quantity: dto.Quantity, WarehouseID: dto.WarehouseID, Lot: dto.Lot,
		DeliveredOn: dia, Notes: strings.TrimSpace(dto.Notes), CreatedBy: actor, ItemName: item.ItemName}
	if d.WarehouseID <= 0 && d.Quantity.IsPositive() {
		if d.WarehouseID, d.WarehouseName, err = uc.Store.EpiWarehouse(ctx, item.ItemCode, d.Quantity); err != nil {
			return nil, err
		}
	}
	if err := entity.PrepareDelivery(*item, d); err != nil {
		return nil, err
	}
	if err := uc.Store.Deliver(ctx, d); err != nil {
		return nil, err
	}
	return d, nil
}

type EpiReturnDTO struct {
	ReturnedOn string `json:"returned_on"`
	Reason     string `json:"reason"`
	ToStock    bool   `json:"to_stock"`
}

func (uc *SafetyUseCase) ReturnEpi(ctx context.Context, id int64, dto EpiReturnDTO) error {
	if !uc.Auth.CanCreateStockMovement(ctx) {
		return errorsuc.ErrUnauthorized
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return errorsuc.ErrUnauthorized
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return err
	}
	dia, err := data(dto.ReturnedOn, hoje)
	if err != nil {
		return err
	}
	motivo := strings.ToUpper(strings.TrimSpace(dto.Reason))
	return uc.Store.Return(ctx, id, dia, motivo, dto.ToStock, actor, func(d entity.EpiDelivery) error {
		return entity.ValidateReturn(d, dia, motivo)
	})
}

// Overdue: EPIs com a troca vencida na empresa (aviso).
func (uc *SafetyUseCase) Overdue(ctx context.Context) ([]entity.EpiDelivery, error) {
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	return uc.Store.OverdueDeliveries(ctx, hoje)
}

// ── Ferramentas em posse ──

type CheckOutDTO struct {
	ToolSerialID int64   `json:"tool_serial_id"`
	DueBackOn    *string `json:"due_back_on"`
	Notes        string  `json:"notes"`
}

func (uc *SafetyUseCase) Custody(ctx context.Context, code int64) ([]entity.ToolCustody, error) {
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return uc.Store.EmployeeCustody(ctx, e.ID)
}

func (uc *SafetyUseCase) AvailableTools(ctx context.Context) ([]entity.ToolCustody, error) {
	return uc.Store.AvailableSerials(ctx)
}

func (uc *SafetyUseCase) CheckOut(ctx context.Context, code int64, dto CheckOutDTO) (*entity.ToolCustody, error) {
	if err := uc.editor(ctx); err != nil {
		return nil, err
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	e, err := uc.ativo(ctx, code)
	if err != nil {
		return nil, err
	}
	devolver, err := dataOpcional(dto.DueBackOn)
	if err != nil {
		return nil, err
	}
	c := &entity.ToolCustody{ToolSerialID: dto.ToolSerialID, EmployeeID: e.ID, DueBackOn: devolver, Notes: strings.TrimSpace(dto.Notes)}
	if err := uc.Store.CheckOut(ctx, c, actor); err != nil {
		return nil, err
	}
	return c, nil
}

func (uc *SafetyUseCase) ReturnTool(ctx context.Context, id int64, notes string) error {
	if err := uc.editor(ctx); err != nil {
		return err
	}
	return uc.Store.ReturnTool(ctx, id, strings.TrimSpace(notes))
}

// ── Treinamentos ──

type TrainingCourseDTO struct {
	Code            string           `json:"code"`
	Name            string           `json:"name"`
	WorkloadHours   *decimal.Decimal `json:"workload_hours"`
	ValidityMonths  *int             `json:"validity_months"`
	QualificationID *int64           `json:"qualification_id"`
	Active          bool             `json:"active"`
}

func (uc *SafetyUseCase) Courses(ctx context.Context) ([]entity.TrainingCourse, error) {
	return uc.Store.Courses(ctx)
}

func (uc *SafetyUseCase) SaveCourse(ctx context.Context, id int64, dto TrainingCourseDTO) (*entity.TrainingCourse, error) {
	if err := uc.editor(ctx); err != nil {
		return nil, err
	}
	if dto.QualificationID != nil && *dto.QualificationID <= 0 {
		dto.QualificationID = nil
	}
	c := entity.TrainingCourse{ID: id, Code: dto.Code, Name: dto.Name, WorkloadHours: dto.WorkloadHours, ValidityMonths: dto.ValidityMonths,
		QualificationID: dto.QualificationID, Active: dto.Active}
	if err := c.Normalize(); err != nil {
		return nil, err
	}
	var err error
	if c.ID, err = uc.Store.SaveCourse(ctx, c); err != nil {
		return nil, err
	}
	return uc.Store.Course(ctx, c.ID)
}

type TrainingRecordDTO struct {
	CourseID    int64   `json:"course_id"`
	CompletedOn string  `json:"completed_on"`
	ValidUntil  *string `json:"valid_until"`
	Instructor  string  `json:"instructor"`
	Notes       string  `json:"notes"`
	// CertificateFileID: arquivo já enviado por /api/arquivos (PDF do certificado).
	CertificateFileID *string `json:"certificate_file_id"`
}

func arquivoOpcional(s *string) (*uuid.UUID, error) {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil, nil
	}
	id, err := uuid.Parse(strings.TrimSpace(*s))
	if err != nil {
		return nil, errorsuc.NewValidationError("arquivo do certificado inválido")
	}
	return &id, nil
}

// SetTrainingCertificate anexa, troca ou tira (vazio) o certificado.
func (uc *SafetyUseCase) SetTrainingCertificate(ctx context.Context, code, recordID int64, fileID *string) error {
	if err := uc.editor(ctx); err != nil {
		return err
	}
	file, err := arquivoOpcional(fileID)
	if err != nil {
		return err
	}
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return err
	}
	return uc.Store.SetTrainingCertificate(ctx, e.ID, recordID, file)
}

// OpenTrainingCertificate abre o certificado para ver ou baixar.
func (uc *SafetyUseCase) OpenTrainingCertificate(ctx context.Context, code, recordID int64) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	if uc.Arquivos == nil {
		return nil, nil, errorsuc.NewValidationError("o armazenamento de arquivos não está configurado")
	}
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return nil, nil, err
	}
	file, err := uc.Store.TrainingCertificate(ctx, e.ID, recordID)
	if err != nil {
		return nil, nil, err
	}
	if file == nil {
		return nil, nil, errorsuc.NewNotFoundError("este treinamento não tem certificado anexado")
	}
	return uc.Arquivos.Abrir(ctx, *file)
}

func (uc *SafetyUseCase) Trainings(ctx context.Context, code int64) ([]entity.TrainingRecord, error) {
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return uc.Store.EmployeeTrainings(ctx, e.ID)
}

// RecordTraining grava a conclusão; o curso com habilitação a concede/renova.
func (uc *SafetyUseCase) RecordTraining(ctx context.Context, code int64, dto TrainingRecordDTO) (*entity.TrainingRecord, error) {
	if err := uc.editor(ctx); err != nil {
		return nil, err
	}
	actor, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	e, err := uc.Employees.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	c, err := uc.Store.Course(ctx, dto.CourseID)
	if err != nil {
		return nil, err
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	dia, err := data(dto.CompletedOn, hoje)
	if err != nil {
		return nil, err
	}
	validade, err := dataOpcional(dto.ValidUntil)
	if err != nil {
		return nil, err
	}
	r := &entity.TrainingRecord{CourseID: c.ID, CourseCode: c.Code, CourseName: c.Name, EmployeeID: e.ID, EmployeeName: e.Name,
		CompletedOn: dia, ValidUntil: validade, Instructor: dto.Instructor, Notes: dto.Notes, CreatedBy: actor}
	if r.CertificateFileID, err = arquivoOpcional(dto.CertificateFileID); err != nil {
		return nil, err
	}
	if err := r.Prepare(*c); err != nil {
		return nil, err
	}
	if err := uc.Store.RecordTraining(ctx, r, *c); err != nil {
		return nil, err
	}
	return r, nil
}

// ── Matriz ──

func (uc *SafetyUseCase) SetDepartmentQualifications(ctx context.Context, departmentCode string, ids []int64) error {
	if err := uc.editor(ctx); err != nil {
		return err
	}
	if strings.TrimSpace(departmentCode) == "" {
		return errorsuc.NewValidationError("informe o setor")
	}
	return uc.Store.SetDepartmentQualifications(ctx, strings.TrimSpace(departmentCode), ids)
}

func (uc *SafetyUseCase) Matrix(ctx context.Context, departmentCode string) (*entity.CompetencyMatrix, error) {
	var setor *string
	if d := strings.TrimSpace(departmentCode); d != "" {
		setor = &d
	}
	hoje, err := uc.hoje(ctx)
	if err != nil {
		return nil, err
	}
	return uc.Store.Matrix(ctx, setor, hoje)
}
