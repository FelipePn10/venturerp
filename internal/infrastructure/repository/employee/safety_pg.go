package employee

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	stockentity "github.com/FelipePn10/panossoerp/internal/domain/stock/entity"
	stockrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/stock"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// Safety guarda EPI (com a saída/entrada no estoque), ferramentas em posse,
// treinamentos e a matriz de competências.
type Safety struct{ pool *pgxpool.Pool }

func NewSafety(pool *pgxpool.Pool) *Safety { return &Safety{pool: pool} }

// referencia traduz FK/único em mensagem de tela.
func referencia(err error, fk, unico string) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23503":
			return errorsuc.NewValidationError(fk)
		case "23505":
			return errorsuc.NewConflictError(unico)
		case "P0001": // regra de gatilho (ex.: delegação sobreposta): a mensagem do banco já é a do usuário
			return errorsuc.NewConflictError(pg.Message)
		}
	}
	return err
}

// Today é o dia no banco (fuso da produção), não o do processo — que pode
// estar em UTC e já ter virado o dia à noite.
func (s *Safety) Today(ctx context.Context) (time.Time, error) {
	var d time.Time
	err := s.pool.QueryRow(ctx, `SELECT CURRENT_DATE`).Scan(&d)
	return d, err
}

// ── EPI ──

const epiItemCols = `e.id, e.item_code, COALESCE(NULLIF(i.name, ''), e.item_code::text), e.ca_number, e.ca_valid_until, e.replace_days, COALESCE(e.notes, ''), e.active`

func scanEpiItem(row pgx.Row) (entity.EpiItem, error) {
	var e entity.EpiItem
	err := row.Scan(&e.ID, &e.ItemCode, &e.ItemName, &e.CANumber, &e.CAValidUntil, &e.ReplaceDays, &e.Notes, &e.Active)
	return e, err
}

func (s *Safety) EpiItems(ctx context.Context) ([]entity.EpiItem, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+epiItemCols+` FROM epi_items e JOIN items i ON i.code = e.item_code
		WHERE e.enterprise_id = $1 ORDER BY e.active DESC, 3`, empresa)
	if err != nil {
		return nil, fmt.Errorf("listando EPIs: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (entity.EpiItem, error) { return scanEpiItem(r) })
}

func (s *Safety) EpiItem(ctx context.Context, id int64) (*entity.EpiItem, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	e, err := scanEpiItem(s.pool.QueryRow(ctx, `SELECT `+epiItemCols+` FROM epi_items e JOIN items i ON i.code = e.item_code
		WHERE e.enterprise_id = $1 AND e.id = $2`, empresa, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("EPI não encontrado")
	}
	return &e, err
}

func (s *Safety) SaveEpiItem(ctx context.Context, e entity.EpiItem) (int64, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var id int64
	if e.ID == 0 {
		err = s.pool.QueryRow(ctx, `INSERT INTO epi_items (enterprise_id, item_code, ca_number, ca_valid_until, replace_days, notes, active)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7) RETURNING id`,
			empresa, e.ItemCode, e.CANumber, e.CAValidUntil, e.ReplaceDays, e.Notes, e.Active).Scan(&id)
	} else {
		err = s.pool.QueryRow(ctx, `UPDATE epi_items SET item_code = $3, ca_number = $4, ca_valid_until = $5, replace_days = $6,
			notes = NULLIF($7, ''), active = $8 WHERE enterprise_id = $1 AND id = $2 RETURNING id`,
			empresa, e.ID, e.ItemCode, e.CANumber, e.CAValidUntil, e.ReplaceDays, e.Notes, e.Active).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, errorsuc.NewNotFoundError("EPI não encontrado")
		}
	}
	if err != nil {
		return 0, referencia(err, "o item não existe nesta empresa", "este item já está cadastrado como EPI")
	}
	return id, nil
}

const deliveryCols = `d.id, d.employee_id, emp.name, d.epi_item_id, d.item_code, COALESCE(NULLIF(i.name, ''), d.item_code::text), d.quantity,
	d.ca_number, d.delivered_on, d.replace_by, d.warehouse_id, COALESCE(w.description, ''), d.lot, d.returned_on, d.return_reason, d.returned_to_stock, COALESCE(d.notes, ''), d.created_by, d.signed_at, COALESCE(d.signature_method, ''), COALESCE(d.signature_code, '')`

const deliveryFrom = ` FROM epi_deliveries d JOIN employees emp ON emp.id = d.employee_id JOIN items i ON i.code = d.item_code LEFT JOIN warehouse w ON w.id = d.warehouse_id `

func scanDelivery(row pgx.Row) (entity.EpiDelivery, error) {
	var d entity.EpiDelivery
	err := row.Scan(&d.ID, &d.EmployeeID, &d.EmployeeName, &d.EpiItemID, &d.ItemCode, &d.ItemName, &d.Quantity, &d.CANumber, &d.DeliveredOn,
		&d.ReplaceBy, &d.WarehouseID, &d.WarehouseName, &d.Lot, &d.ReturnedOn, &d.ReturnReason, &d.ReturnedToStock, &d.Notes, &d.CreatedBy, &d.SignedAt, &d.SignatureMethod, &d.SignatureCode)
	return d, err
}

func (s *Safety) deliveries(ctx context.Context, where string, args ...any) ([]entity.EpiDelivery, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+deliveryCols+deliveryFrom+` WHERE d.enterprise_id = $1 AND `+where+` ORDER BY d.delivered_on DESC, d.id DESC`,
		append([]any{empresa}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("listando entregas de EPI: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (entity.EpiDelivery, error) { return scanDelivery(r) })
}

func (s *Safety) EmployeeDeliveries(ctx context.Context, employeeID int64) ([]entity.EpiDelivery, error) {
	return s.deliveries(ctx, "d.employee_id = $2", employeeID)
}

// OverdueDeliveries: EPIs em uso com a troca vencida na data.
func (s *Safety) OverdueDeliveries(ctx context.Context, on time.Time) ([]entity.EpiDelivery, error) {
	return s.deliveries(ctx, "d.returned_on IS NULL AND d.replace_by < $2::date AND emp.situation = 'ACTIVE'", on.Format("2006-01-02"))
}

// Deliver grava a entrega e tira o EPI do estoque, na mesma transação.
func (s *Safety) Deliver(ctx context.Context, d *entity.EpiDelivery) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, `INSERT INTO epi_deliveries (enterprise_id, employee_id, epi_item_id, item_code, quantity, ca_number,
			delivered_on, replace_by, warehouse_id, lot, notes, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, ''), $12) RETURNING id`,
		empresa, d.EmployeeID, d.EpiItemID, d.ItemCode, d.Quantity, d.CANumber, d.DeliveredOn, d.ReplaceBy, d.WarehouseID, d.Lot, d.Notes, d.CreatedBy).
		Scan(&d.ID); err != nil {
		return referencia(err, "funcionário, EPI ou almoxarifado não é desta empresa", "entrega repetida")
	}
	ref, nota := stockentity.ReferenceTypeEPI, fmt.Sprintf("Entrega de EPI (CA %s) ao funcionário %s", d.CANumber, d.EmployeeName)
	m := &stockentity.StockMovement{ItemCode: d.ItemCode, WarehouseID: d.WarehouseID, MovementType: stockentity.MovementTypeOut,
		Quantity: d.Quantity, Lot: d.Lot, ReferenceType: &ref, ReferenceCode: &d.ID, Notes: &nota, CreatedBy: d.CreatedBy, ExigirRastreio: true}
	if err := stockrepo.CreateMovementTx(ctx, tx, empresa, m); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE epi_deliveries SET stock_movement_id = $2 WHERE id = $1`, d.ID, m.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Return registra a devolução; com toStock, o EPI volta ao almoxarifado da
// entrega pelo custo da saída.
func (s *Safety) Return(ctx context.Context, id int64, on time.Time, reason string, toStock bool, by uuid.UUID, check func(entity.EpiDelivery) error) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	d, err := scanDelivery(tx.QueryRow(ctx, `SELECT `+deliveryCols+deliveryFrom+` WHERE d.enterprise_id = $1 AND d.id = $2 FOR UPDATE OF d`, empresa, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError("entrega de EPI não encontrada")
	}
	if err != nil {
		return err
	}
	if err := check(d); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE epi_deliveries SET returned_on = $2, return_reason = $3, returned_to_stock = $4 WHERE id = $1`,
		id, on, reason, toStock); err != nil {
		return err
	}
	if toStock {
		m := &stockentity.StockMovement{ItemCode: d.ItemCode, WarehouseID: d.WarehouseID, MovementType: stockentity.MovementTypeIn,
			Quantity: d.Quantity, Lot: d.Lot, CreatedBy: by}
		if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT unit_price FROM stock_movements WHERE id = (SELECT stock_movement_id FROM epi_deliveries WHERE id = $1)), 0)`, id).
			Scan(&m.UnitPrice); err != nil {
			return err
		}
		ref, nota := stockentity.ReferenceTypeEPI, fmt.Sprintf("Devolução de EPI (CA %s) de %s", d.CANumber, d.EmployeeName)
		m.ReferenceType, m.ReferenceCode, m.Notes = &ref, &d.ID, &nota
		if err := stockrepo.CreateMovementTx(ctx, tx, empresa, m); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ── Ferramentas em posse ──

const custodyCols = `c.id, c.tool_serial_id, t.code, t.name, ts.serial_number, c.employee_id, emp.name, c.checked_out_at, c.due_back_on,
	c.returned_at, COALESCE(c.return_notes, ''), COALESCE(c.notes, '')`

const custodyFrom = ` FROM tool_custody c JOIN tool_serials ts ON ts.id = c.tool_serial_id JOIN tools t ON t.id = ts.tool_id
	JOIN employees emp ON emp.id = c.employee_id `

func (s *Safety) custody(ctx context.Context, where string, args ...any) ([]entity.ToolCustody, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+custodyCols+custodyFrom+` WHERE c.enterprise_id = $1 AND `+where+` ORDER BY c.checked_out_at DESC`,
		append([]any{empresa}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("listando ferramentas em posse: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (entity.ToolCustody, error) {
		var c entity.ToolCustody
		err := r.Scan(&c.ID, &c.ToolSerialID, &c.ToolCode, &c.ToolName, &c.SerialNumber, &c.EmployeeID, &c.EmployeeName, &c.CheckedOutAt,
			&c.DueBackOn, &c.ReturnedAt, &c.ReturnNotes, &c.Notes)
		return c, err
	})
}

func (s *Safety) EmployeeCustody(ctx context.Context, employeeID int64) ([]entity.ToolCustody, error) {
	return s.custody(ctx, "c.employee_id = $2", employeeID)
}

// AvailableSerials: números de série ativos que não estão com ninguém.
func (s *Safety) AvailableSerials(ctx context.Context) ([]entity.ToolCustody, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT ts.id, t.code, t.name, ts.serial_number FROM tool_serials ts JOIN tools t ON t.id = ts.tool_id
		WHERE t.enterprise_id = $1 AND t.is_active AND ts.is_active AND ts.status = 'ATIVA'
		  AND NOT EXISTS (SELECT 1 FROM tool_custody c WHERE c.tool_serial_id = ts.id AND c.returned_at IS NULL)
		ORDER BY t.name, ts.serial_number`, empresa)
	if err != nil {
		return nil, fmt.Errorf("listando ferramentas disponíveis: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (entity.ToolCustody, error) {
		var c entity.ToolCustody
		return c, r.Scan(&c.ToolSerialID, &c.ToolCode, &c.ToolName, &c.SerialNumber)
	})
}

// CheckOut entrega o número de série ao funcionário: só ativo e livre.
func (s *Safety) CheckOut(ctx context.Context, c *entity.ToolCustody, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	err = s.pool.QueryRow(ctx, `INSERT INTO tool_custody (enterprise_id, tool_serial_id, employee_id, due_back_on, notes, created_by)
		SELECT $1, ts.id, $3, $4, NULLIF($5, ''), $6 FROM tool_serials ts JOIN tools t ON t.id = ts.tool_id
		 WHERE ts.id = $2 AND t.enterprise_id = $1 AND ts.status = 'ATIVA' AND ts.is_active
		RETURNING id, checked_out_at`, empresa, c.ToolSerialID, c.EmployeeID, c.DueBackOn, c.Notes, by).Scan(&c.ID, &c.CheckedOutAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewValidationError("esta ferramenta não existe nesta empresa ou não está ativa (manutenção, baixada)")
	}
	return referencia(err, "funcionário ou ferramenta de outra empresa", "esta ferramenta já está com alguém: devolva antes")
}

// ReturnTool devolve a ferramenta.
func (s *Safety) ReturnTool(ctx context.Context, id int64, notes string) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE tool_custody SET returned_at = NOW(), return_notes = NULLIF($3, '')
		WHERE enterprise_id = $1 AND id = $2 AND returned_at IS NULL`, empresa, id, notes)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("posse de ferramenta não encontrada ou já devolvida")
	}
	return nil
}

// ── Treinamentos ──

const courseCols = `c.id, c.code, c.name, c.workload_hours, c.validity_months, c.qualification_id, COALESCE(q.name, ''), c.active`

func scanCourse(r pgx.Row) (entity.TrainingCourse, error) {
	var c entity.TrainingCourse
	err := r.Scan(&c.ID, &c.Code, &c.Name, &c.WorkloadHours, &c.ValidityMonths, &c.QualificationID, &c.QualificationName, &c.Active)
	return c, err
}

func (s *Safety) Courses(ctx context.Context) ([]entity.TrainingCourse, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+courseCols+` FROM training_courses c LEFT JOIN qualifications q ON q.id = c.qualification_id
		WHERE c.enterprise_id = $1 ORDER BY c.active DESC, c.name`, empresa)
	if err != nil {
		return nil, fmt.Errorf("listando treinamentos: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (entity.TrainingCourse, error) { return scanCourse(r) })
}

func (s *Safety) Course(ctx context.Context, id int64) (*entity.TrainingCourse, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	c, err := scanCourse(s.pool.QueryRow(ctx, `SELECT `+courseCols+` FROM training_courses c LEFT JOIN qualifications q ON q.id = c.qualification_id
		WHERE c.enterprise_id = $1 AND c.id = $2`, empresa, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("treinamento não encontrado")
	}
	return &c, err
}

func (s *Safety) SaveCourse(ctx context.Context, c entity.TrainingCourse) (int64, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var id int64
	if c.ID == 0 {
		err = s.pool.QueryRow(ctx, `INSERT INTO training_courses (enterprise_id, code, name, workload_hours, validity_months, qualification_id, active)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, empresa, c.Code, c.Name, c.WorkloadHours, c.ValidityMonths, c.QualificationID, c.Active).Scan(&id)
	} else {
		err = s.pool.QueryRow(ctx, `UPDATE training_courses SET code = $3, name = $4, workload_hours = $5, validity_months = $6, qualification_id = $7, active = $8
			WHERE enterprise_id = $1 AND id = $2 RETURNING id`, empresa, c.ID, c.Code, c.Name, c.WorkloadHours, c.ValidityMonths, c.QualificationID, c.Active).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, errorsuc.NewNotFoundError("treinamento não encontrado")
		}
	}
	if err != nil {
		return 0, referencia(err, "a habilitação não existe nesta empresa", "já existe treinamento com este código")
	}
	return id, nil
}

// RecordTraining grava a conclusão e, se o curso gera habilitação, concede ou
// renova (a data mais nova vale) na mesma transação.
func (s *Safety) RecordTraining(ctx context.Context, r *entity.TrainingRecord, c entity.TrainingCourse) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, `INSERT INTO training_records (enterprise_id, course_id, employee_id, completed_on, valid_until, instructor, notes, created_by, certificate_file_id)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), NULLIF($7, ''), $8, $9) RETURNING id`,
		empresa, r.CourseID, r.EmployeeID, r.CompletedOn, r.ValidUntil, r.Instructor, r.Notes, r.CreatedBy, r.CertificateFileID).Scan(&r.ID); err != nil {
		return referencia(err, "funcionário, treinamento ou certificado de outra empresa", "treinamento repetido")
	}
	if c.QualificationID != nil {
		if _, err := tx.Exec(ctx, `INSERT INTO employee_qualifications (enterprise_id, employee_id, qualification_id, obtained_on, valid_until, notes, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (employee_id, qualification_id) DO UPDATE
			   SET obtained_on = EXCLUDED.obtained_on, valid_until = EXCLUDED.valid_until, notes = EXCLUDED.notes
			 WHERE employee_qualifications.obtained_on <= EXCLUDED.obtained_on`,
			empresa, r.EmployeeID, *c.QualificationID, r.CompletedOn, r.ValidUntil, "Treinamento "+c.Code, r.CreatedBy); err != nil {
			return referencia(err, "a habilitação do treinamento não é desta empresa", "habilitação repetida")
		}
	}
	return tx.Commit(ctx)
}

func (s *Safety) EmployeeTrainings(ctx context.Context, employeeID int64) ([]entity.TrainingRecord, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT r.id, r.course_id, c.code, c.name, r.employee_id, e.name, r.completed_on, r.valid_until,
			COALESCE(r.instructor, ''), COALESCE(r.notes, ''), r.created_by, r.certificate_file_id, COALESCE(a.nome, '')
		  FROM training_records r JOIN training_courses c ON c.id = r.course_id JOIN employees e ON e.id = r.employee_id
		  LEFT JOIN arquivos a ON a.id = r.certificate_file_id AND a.enterprise_id = r.enterprise_id
		 WHERE r.enterprise_id = $1 AND r.employee_id = $2 ORDER BY r.completed_on DESC, r.id DESC`, empresa, employeeID)
	if err != nil {
		return nil, fmt.Errorf("listando treinamentos do funcionário: %w", err)
	}
	return pgx.CollectRows(rows, func(x pgx.CollectableRow) (entity.TrainingRecord, error) {
		var r entity.TrainingRecord
		return r, x.Scan(&r.ID, &r.CourseID, &r.CourseCode, &r.CourseName, &r.EmployeeID, &r.EmployeeName, &r.CompletedOn, &r.ValidUntil,
			&r.Instructor, &r.Notes, &r.CreatedBy, &r.CertificateFileID, &r.CertificateName)
	})
}

// SetTrainingCertificate troca (ou tira, com nil) o certificado do treinamento
// do funcionário; o arquivo tem de ser da empresa (chave composta).
func (s *Safety) SetTrainingCertificate(ctx context.Context, employeeID, recordID int64, file *uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE training_records SET certificate_file_id = $4
		WHERE enterprise_id = $1 AND employee_id = $2 AND id = $3`, empresa, employeeID, recordID, file)
	if err != nil {
		return referencia(err, "o arquivo não é desta empresa", "certificado repetido")
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("treinamento não encontrado")
	}
	return nil
}

// TrainingCertificate devolve o arquivo do certificado (nil = sem certificado).
func (s *Safety) TrainingCertificate(ctx context.Context, employeeID, recordID int64) (*uuid.UUID, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var file *uuid.UUID
	err = s.pool.QueryRow(ctx, `SELECT certificate_file_id FROM training_records WHERE enterprise_id = $1 AND employee_id = $2 AND id = $3`,
		empresa, employeeID, recordID).Scan(&file)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("treinamento não encontrado")
	}
	return file, err
}

// ── Matriz de competências ──

// SetDepartmentQualifications troca as habilitações exigidas pelo setor.
func (s *Safety) SetDepartmentQualifications(ctx context.Context, departmentCode string, ids []int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var departmentID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM enterprise_departments WHERE enterprise_id = $1 AND code = $2`, empresa, departmentCode).Scan(&departmentID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewNotFoundError("setor não encontrado")
		}
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM department_qualifications WHERE enterprise_id = $1 AND department_id = $2`, empresa, departmentID); err != nil {
		return err
	}
	for _, q := range ids {
		if _, err := tx.Exec(ctx, `INSERT INTO department_qualifications (enterprise_id, department_id, qualification_id) VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING`, empresa, departmentID, q); err != nil {
			return referencia(err, "setor ou habilitação de outra empresa", "habilitação repetida")
		}
	}
	return tx.Commit(ctx)
}

// Matrix monta a matriz do setor (nil = toda a empresa): pessoas ativas do
// setor × habilitações exigidas por ele e as que alguém dele já tem.
func (s *Safety) Matrix(ctx context.Context, departmentCode *string, on time.Time) (*entity.CompetencyMatrix, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var departmentID *uuid.UUID
	if departmentCode != nil {
		var id uuid.UUID
		if err := s.pool.QueryRow(ctx, `SELECT id FROM enterprise_departments WHERE enterprise_id = $1 AND code = $2`, empresa, *departmentCode).Scan(&id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, errorsuc.NewNotFoundError("setor não encontrado")
			}
			return nil, err
		}
		departmentID = &id
	}
	m := &entity.CompetencyMatrix{Qualifications: []entity.QualificationTarget{}, Required: []int64{}, Rows: []entity.CompetencyRow{}}
	rows, err := s.pool.Query(ctx, `
		WITH pessoas AS (SELECT id FROM employees WHERE enterprise_id = $1 AND situation = 'ACTIVE'
		                    AND ($2::uuid IS NULL OR department_id = $2)),
		     exigidas AS (SELECT qualification_id FROM department_qualifications
		                   WHERE enterprise_id = $1 AND ($2::uuid IS NULL OR department_id = $2))
		SELECT q.id, q.code, q.name, q.id IN (SELECT qualification_id FROM exigidas)
		  FROM qualifications q
		 WHERE q.enterprise_id = $1 AND q.active
		   AND (q.id IN (SELECT qualification_id FROM exigidas)
		        OR EXISTS (SELECT 1 FROM employee_qualifications eq WHERE eq.qualification_id = q.id AND eq.employee_id IN (SELECT id FROM pessoas)))
		 ORDER BY q.code`, empresa, departmentID)
	if err != nil {
		return nil, fmt.Errorf("colunas da matriz: %w", err)
	}
	for rows.Next() {
		var q entity.QualificationTarget
		var req bool
		if err := rows.Scan(&q.ID, &q.Code, &q.Name, &req); err != nil {
			rows.Close()
			return nil, err
		}
		m.Qualifications = append(m.Qualifications, q)
		if req {
			m.Required = append(m.Required, q.ID)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Exigida é pelo setor de CADA pessoa (na visão "todos" os setores se misturam).
	pessoas, err := s.pool.Query(ctx, `SELECT e.id, e.code, e.name,
			COALESCE(jsonb_object_agg(eq.qualification_id::text, eq.valid_until) FILTER (WHERE eq.id IS NOT NULL), '{}'),
			COALESCE((SELECT array_agg(dq.qualification_id) FROM department_qualifications dq
			           WHERE dq.enterprise_id = $1 AND dq.department_id = e.department_id), '{}')
		  FROM employees e LEFT JOIN employee_qualifications eq ON eq.employee_id = e.id
		 WHERE e.enterprise_id = $1 AND e.situation = 'ACTIVE' AND ($2::uuid IS NULL OR e.department_id = $2)
		 GROUP BY e.id ORDER BY e.name`, empresa, departmentID)
	if err != nil {
		return nil, fmt.Errorf("linhas da matriz: %w", err)
	}
	defer pessoas.Close()
	for pessoas.Next() {
		r := entity.CompetencyRow{Cells: []entity.CompetencyCell{}}
		var tem map[string]*string
		var doSetor []int64
		if err := pessoas.Scan(&r.EmployeeID, &r.EmployeeCode, &r.EmployeeName, &tem, &doSetor); err != nil {
			return nil, err
		}
		for _, q := range m.Qualifications {
			v, ok := tem[fmt.Sprint(q.ID)]
			var ate *time.Time
			if ok && v != nil {
				if t, err := time.Parse("2006-01-02", *v); err == nil {
					ate = &t
				}
			}
			r.Cells = append(r.Cells, entity.CompetencyCell{QualificationID: q.ID, ValidUntil: ate,
				Status: entity.CompetencyStatus(ok, ate, on), Required: slices.Contains(doSetor, q.ID)})
		}
		m.Rows = append(m.Rows, r)
	}
	return m, pessoas.Err()
}

// EpiWarehouse acha de onde o EPI sai: o almoxarifado de estoque do item, o de
// suprimentos, ou o de maior saldo livre — sempre um almoxarifado disponível
// (fora de inspeção e rejeição) da empresa com saldo livre para a quantidade.
func (s *Safety) EpiWarehouse(ctx context.Context, itemCode int64, qty decimal.Decimal) (int64, string, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, "", err
	}
	var id int64
	var nome string
	err = s.pool.QueryRow(ctx, `
SELECT b.warehouse_id, MIN(w.description)
  FROM stock_balances b
  JOIN warehouse w ON w.id = b.warehouse_id AND w.enterprise_id = $1
                  AND w.disposition AND w.location::text NOT IN ('INSPECAO', 'REJEICAO')
  JOIN items it ON it.code = b.item_code
 WHERE b.enterprise_id = $1 AND b.item_code = $2
 GROUP BY b.warehouse_id, it.warehouse_code, it.supplies_warehouse_code
HAVING SUM(b.available_qty) >= $3
 ORDER BY (b.warehouse_id = it.warehouse_code) DESC, (b.warehouse_id = it.supplies_warehouse_code) DESC, SUM(b.available_qty) DESC, b.warehouse_id
 LIMIT 1`, empresa, itemCode, pgutil.ToPgNumericFromDecimal(qty)).Scan(&id, &nome)
	if errors.Is(err, pgx.ErrNoRows) {
		var livre decimal.Decimal
		var lv pgtype.Numeric
		if err := s.pool.QueryRow(ctx, `SELECT COALESCE(SUM(b.available_qty), 0) FROM stock_balances b
			JOIN warehouse w ON w.id = b.warehouse_id AND w.enterprise_id = $1 AND w.disposition AND w.location::text NOT IN ('INSPECAO', 'REJEICAO')
			WHERE b.enterprise_id = $1 AND b.item_code = $2`, empresa, itemCode).Scan(&lv); err != nil {
			return 0, "", err
		}
		livre = pgutil.FromPgNumericToDecimal(lv)
		return 0, "", errorsuc.NewValidationError(fmt.Sprintf("sem saldo livre do EPI para entregar %s: há %s livre(s) no total, e a entrega sai de um almoxarifado só. Dê entrada ou transfira o saldo antes",
			qty.String(), livre.String()))
	}
	if err != nil {
		return 0, "", fmt.Errorf("almoxarifado do EPI: %w", err)
	}
	return id, nome, nil
}

// Sign grava a assinatura do recebimento; a conferência (PIN, devolvido, já
// assinado) roda com a entrega travada.
func (s *Safety) Sign(ctx context.Context, id int64, by uuid.UUID, check func(entity.EpiDelivery) error) (*entity.EpiDelivery, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	d, err := scanDelivery(tx.QueryRow(ctx, `SELECT `+deliveryCols+deliveryFrom+` WHERE d.enterprise_id = $1 AND d.id = $2 FOR UPDATE OF d`, empresa, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("entrega de EPI não encontrada")
	}
	if err != nil {
		return nil, err
	}
	if err := check(d); err != nil {
		return nil, err
	}
	var agora time.Time
	if err := tx.QueryRow(ctx, `SELECT date_trunc('second', NOW())`).Scan(&agora); err != nil {
		return nil, err
	}
	codigo := entity.CodigoDaAssinatura(d, agora)
	if _, err := tx.Exec(ctx, `UPDATE epi_deliveries SET signed_at = $3, signature_method = 'PIN', signature_code = $4, signed_by = $5
		WHERE enterprise_id = $1 AND id = $2`, empresa, id, agora, codigo, by); err != nil {
		return nil, err
	}
	d.SignedAt, d.SignatureMethod, d.SignatureCode = &agora, "PIN", codigo
	return &d, tx.Commit(ctx)
}
