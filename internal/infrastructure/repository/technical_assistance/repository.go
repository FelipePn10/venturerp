package technical_assistance

import (
	"context"
	"errors"
	"fmt"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/technical_assistance/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/technical_assistance/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type RepositoryPGX struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *RepositoryPGX {
	return &RepositoryPGX{pool: pool}
}

// TravarChamado serializa a geração de pedido/OF do chamado: o segundo
// clique (ou outro usuário) recebe conflito em vez de gerar em dobro.
func (r *RepositoryPGX) TravarChamado(ctx context.Context, enterpriseID, callCode int64) (func(), error) {
	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("reservando conexão para o chamado: %w", err)
	}
	chave := fmt.Sprintf("chamado-assistencia:%d:%d", enterpriseID, callCode)
	var obtido bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, chave).Scan(&obtido); err != nil {
		conn.Release()
		return nil, fmt.Errorf("travando o chamado %d: %w", callCode, err)
	}
	if !obtido {
		conn.Release()
		return nil, errorsuc.NewConflictError(fmt.Sprintf("o chamado %d já está gerando pedido/ordens; aguarde e atualize a tela", callCode))
	}
	return func() {
		fim := context.WithoutCancel(ctx)
		if _, err := conn.Exec(fim, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, chave); err != nil {
			_ = conn.Conn().Close(fim)
		}
		conn.Release()
	}, nil
}

func (r *RepositoryPGX) NextCallNumber(ctx context.Context, enterpriseID int64) (int64, error) {
	var n int64
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(MAX(call_number), 0) + 1 FROM technical_assistance_calls
		WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`, enterpriseID).Scan(&n)
	return n, err
}

// Grupos e motivos de defeito são catálogos da empresa (enterprise_id); o
// motivo pertence a um grupo da mesma empresa.

func (r *RepositoryPGX) CreateDefectGroup(ctx context.Context, g *entity.DefectGroup) (*entity.DefectGroup, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `INSERT INTO technical_assistance_defect_groups (description, is_active, created_by, enterprise_id)
		VALUES ($1,$2,$3,$4)
		RETURNING code, description, is_active, created_at, updated_at, created_by`,
		g.Description, trueOrDefault(g.IsActive), pgutil.ToPgUUID(g.CreatedBy), empresa)
	return scanDefectGroup(row)
}

func (r *RepositoryPGX) ListDefectGroups(ctx context.Context, onlyActive bool) ([]*entity.DefectGroup, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	q := `SELECT code, description, is_active, created_at, updated_at, created_by FROM technical_assistance_defect_groups WHERE enterprise_id = $1`
	if onlyActive {
		q += ` AND is_active`
	}
	q += ` ORDER BY description`
	rows, err := r.pool.Query(ctx, q, empresa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*entity.DefectGroup
	for rows.Next() {
		v, err := scanDefectGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *RepositoryPGX) CreateDefectReason(ctx context.Context, d *entity.DefectReason) (*entity.DefectReason, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `INSERT INTO technical_assistance_defect_reasons
		(group_code, description, allows_complement, generates_revenue, requires_return_note,
		 generates_sales_order, generates_production_order, is_replacement, is_service, available_web, is_active, created_by, enterprise_id)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13
		 WHERE EXISTS (SELECT 1 FROM technical_assistance_defect_groups g WHERE g.code = $1 AND g.enterprise_id = $13)
		RETURNING code, group_code, description, allows_complement, generates_revenue, requires_return_note,
		          generates_sales_order, generates_production_order, is_replacement, is_service, available_web,
		          is_active, created_at, updated_at, created_by`,
		d.GroupCode, d.Description, d.AllowsComplement, d.GeneratesRevenue, d.RequiresReturnNote,
		d.GeneratesSalesOrder, d.GeneratesProductionOrder, d.IsReplacement, d.IsService, d.AvailableWeb,
		trueOrDefault(d.IsActive), pgutil.ToPgUUID(d.CreatedBy), empresa)
	v, err := scanDefectReason(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("grupo de defeito %d não encontrado", d.GroupCode))
	}
	return v, err
}

func (r *RepositoryPGX) ListDefectReasons(ctx context.Context, groupCode *int64, onlyActive bool) ([]*entity.DefectReason, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	conds := []string{"enterprise_id=$1"}
	args := []any{empresa}
	if groupCode != nil {
		args = append(args, *groupCode)
		conds = append(conds, fmt.Sprintf("group_code=$%d", len(args)))
	}
	if onlyActive {
		conds = append(conds, "is_active")
	}
	q := `SELECT code, group_code, description, allows_complement, generates_revenue, requires_return_note,
	             generates_sales_order, generates_production_order, is_replacement, is_service, available_web,
	             is_active, created_at, updated_at, created_by
	      FROM technical_assistance_defect_reasons`
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	q += " ORDER BY description"
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*entity.DefectReason
	for rows.Next() {
		v, err := scanDefectReason(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *RepositoryPGX) GetDefectReason(ctx context.Context, code int64) (*entity.DefectReason, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `SELECT code, group_code, description, allows_complement, generates_revenue, requires_return_note,
		generates_sales_order, generates_production_order, is_replacement, is_service, available_web,
		is_active, created_at, updated_at, created_by
		FROM technical_assistance_defect_reasons WHERE code=$1 AND enterprise_id=$2`, code, empresa)
	v, err := scanDefectReason(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("motivo de defeito %d não encontrado", code))
	}
	return v, err
}

func (r *RepositoryPGX) CreateWarrantyResponsible(ctx context.Context, w *entity.WarrantyResponsible) (*entity.WarrantyResponsible, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	// O responsável é da empresa da sessão; o cliente citado também.
	row := r.pool.QueryRow(ctx, `INSERT INTO technical_assistance_warranty_responsibles
		(name, employee_code, customer_code, email, phone, is_active, created_by, enterprise_code)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8::bigint
		 WHERE $3::bigint IS NULL OR EXISTS (SELECT 1 FROM customers c JOIN enterprise e ON e.id = c.enterprise_id WHERE c.code = $3 AND e.code = $8::bigint)
		RETURNING code, name, employee_code, customer_code, email, phone, is_active, created_at, updated_at, created_by`,
		w.Name, w.EmployeeCode, w.CustomerCode, w.Email, w.Phone, trueOrDefault(w.IsActive), pgutil.ToPgUUID(w.CreatedBy), empresa)
	return scanWarrantyResponsible(row)
}

func (r *RepositoryPGX) ListWarrantyResponsibles(ctx context.Context, onlyActive bool) ([]*entity.WarrantyResponsible, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	q := `SELECT code, name, employee_code, customer_code, email, phone, is_active, created_at, updated_at, created_by FROM technical_assistance_warranty_responsibles WHERE enterprise_code = $1`
	if onlyActive {
		q += ` AND is_active`
	}
	q += ` ORDER BY name`
	rows, err := r.pool.Query(ctx, q, empresa)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*entity.WarrantyResponsible
	for rows.Next() {
		v, err := scanWarrantyResponsible(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// referenciasDaEmpresa confere que cliente, responsável de garantia, pedido de
// venda e ordem de produção citados no atendimento são da empresa.
func (r *RepositoryPGX) referenciasDaEmpresa(ctx context.Context, enterpriseID int64, cliente, responsavel, pedido, ordem *int64) error {
	var cli, resp, ped, op bool
	err := r.pool.QueryRow(ctx, `SELECT
		($2::bigint IS NULL OR EXISTS (SELECT 1 FROM customers WHERE code = $2 AND enterprise_id = $1)),
		($3::bigint IS NULL OR EXISTS (SELECT 1 FROM technical_assistance_warranty_responsibles w JOIN enterprise e ON e.code = w.enterprise_code WHERE w.code = $3 AND e.id = $1)),
		($4::bigint IS NULL OR EXISTS (SELECT 1 FROM sales_orders so JOIN enterprise e ON e.code = so.enterprise_code WHERE so.code = $4 AND e.id = $1)),
		($5::bigint IS NULL OR EXISTS (SELECT 1 FROM production_orders po WHERE po.id = $5 AND po.enterprise_id = $1))`,
		enterpriseID, cliente, responsavel, pedido, ordem).Scan(&cli, &resp, &ped, &op)
	switch {
	case err != nil:
		return err
	case !cli:
		return errorsuc.NewNotFoundError(fmt.Sprintf("cliente %d não encontrado", *cliente))
	case !resp:
		return errorsuc.NewNotFoundError(fmt.Sprintf("responsável de garantia %d não encontrado", *responsavel))
	case !ped:
		return errorsuc.NewNotFoundError(fmt.Sprintf("pedido de venda %d não encontrado", *pedido))
	case !op:
		return errorsuc.NewNotFoundError(fmt.Sprintf("ordem de produção %d não encontrada", *ordem))
	}
	return nil
}

func (r *RepositoryPGX) CreateCall(ctx context.Context, enterpriseID int64, c *entity.Call) (*entity.Call, error) {
	if err := r.referenciasDaEmpresa(ctx, enterpriseID, &c.CustomerCode, c.WarrantyResponsibleCode, nil, nil); err != nil {
		return nil, err
	}
	if err := r.pool.QueryRow(ctx, `SELECT code FROM enterprise WHERE id=$1`, enterpriseID).Scan(&c.EnterpriseCode); err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `INSERT INTO technical_assistance_calls
		(call_number, enterprise_code, customer_code, consumer_name, consumer_document, technical_assistant_code,
		 warranty_responsible_code, status, priority, opened_at, promised_date, subject, description,
		 return_note_required, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		RETURNING code, call_number, enterprise_code, customer_code, consumer_name, consumer_document,
		          technical_assistant_code, warranty_responsible_code, status, priority, opened_at, promised_date,
		          attended_at, closed_at, subject, description, diagnosis, solution, return_note_required,
		          sales_order_code, production_order_id, service_invoice_number, close_reason,
		          is_active, created_at, updated_at, created_by`,
		c.CallNumber, c.EnterpriseCode, c.CustomerCode, c.ConsumerName, c.ConsumerDocument,
		c.TechnicalAssistantCode, c.WarrantyResponsibleCode, string(c.Status), c.Priority, c.OpenedAt,
		datePtr(c.PromisedDate), c.Subject, c.Description, c.ReturnNoteRequired, pgutil.ToPgUUID(c.CreatedBy))
	return scanCall(row)
}

func (r *RepositoryPGX) UpdateCall(ctx context.Context, enterpriseID int64, c *entity.Call) (*entity.Call, error) {
	if err := r.referenciasDaEmpresa(ctx, enterpriseID, nil, nil, c.SalesOrderCode, c.ProductionOrderID); err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `UPDATE technical_assistance_calls SET
		status=$2, priority=$3, promised_date=$4, attended_at=$5, closed_at=$6, subject=$7, description=$8,
		diagnosis=$9, solution=$10, return_note_required=$11, sales_order_code=$12, production_order_id=$13,
		service_invoice_number=$14, close_reason=$15, updated_at=NOW()
		WHERE code=$1 AND enterprise_code=(SELECT code FROM enterprise WHERE id=$16)
		RETURNING code, call_number, enterprise_code, customer_code, consumer_name, consumer_document,
		          technical_assistant_code, warranty_responsible_code, status, priority, opened_at, promised_date,
		          attended_at, closed_at, subject, description, diagnosis, solution, return_note_required,
		          sales_order_code, production_order_id, service_invoice_number, close_reason,
		          is_active, created_at, updated_at, created_by`,
		c.Code, string(c.Status), c.Priority, datePtr(c.PromisedDate), timePtr(c.AttendedAt), timePtr(c.ClosedAt),
		c.Subject, c.Description, c.Diagnosis, c.Solution, c.ReturnNoteRequired, c.SalesOrderCode,
		c.ProductionOrderID, c.ServiceInvoiceNumber, c.CloseReason, enterpriseID)
	return scanCall(row)
}

func (r *RepositoryPGX) GetCall(ctx context.Context, enterpriseID, code int64) (*entity.Call, error) {
	row := r.pool.QueryRow(ctx, callSelect()+` WHERE code=$1 AND enterprise_code=(SELECT code FROM enterprise WHERE id=$2)`, code, enterpriseID)
	call, err := scanCall(row)
	if err != nil {
		return nil, err
	}
	if call.Items, err = r.ListCallItems(ctx, enterpriseID, code); err != nil {
		return nil, fmt.Errorf("itens do atendimento %d: %w", code, err)
	}
	if call.ReturnNotes, err = r.ListReturnNotes(ctx, enterpriseID, code); err != nil {
		return nil, fmt.Errorf("notas de retorno do atendimento %d: %w", code, err)
	}
	return call, nil
}

func (r *RepositoryPGX) ListCalls(ctx context.Context, enterpriseID int64, filter repository.CallFilter) ([]*entity.Call, error) {
	conds := []string{"enterprise_code=(SELECT code FROM enterprise WHERE id=$1)"}
	args := []any{enterpriseID}
	if filter.Status != nil {
		args = append(args, string(*filter.Status))
		conds = append(conds, fmt.Sprintf("status=$%d", len(args)))
	}
	if filter.CustomerCode != nil {
		args = append(args, *filter.CustomerCode)
		conds = append(conds, fmt.Sprintf("customer_code=$%d", len(args)))
	}
	if filter.From != nil {
		args = append(args, *filter.From)
		conds = append(conds, fmt.Sprintf("opened_at >= $%d", len(args)))
	}
	if filter.To != nil {
		args = append(args, *filter.To)
		conds = append(conds, fmt.Sprintf("opened_at < $%d", len(args)))
	}
	if filter.OnlyActive {
		conds = append(conds, "is_active")
	}
	q := callSelect()
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	q += " ORDER BY opened_at DESC, code DESC"
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*entity.Call
	for rows.Next() {
		v, err := scanCall(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *RepositoryPGX) AddCallItem(ctx context.Context, enterpriseID int64, it *entity.CallItem) (*entity.CallItem, error) {
	row := r.pool.QueryRow(ctx, `INSERT INTO technical_assistance_call_items
		(call_code, sequence, item_code, mask, serial_number, quantity, defect_reason_code, defect_complement,
		 purchase_invoice_number, purchase_invoice_date, warranty_days, warranty_until, in_warranty,
		 generates_revenue, requested_action, status, notes,
		 serie_id, garantia_origem, garantia_inicio, cobre_pecas, cobre_mao_obra, cobre_deslocamento)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$19,$20,$21,$22,$23,$24
		WHERE EXISTS (SELECT 1 FROM technical_assistance_calls c JOIN enterprise e ON e.code=c.enterprise_code WHERE c.code=$1 AND e.id=$18)
		  AND ($19::bigint IS NULL OR EXISTS (SELECT 1 FROM numeros_serie s WHERE s.id=$19 AND s.enterprise_id=$18))
		  -- A linha não tem empresa própria: item e motivo são conferidos aqui.
		  AND EXISTS (SELECT 1 FROM items i WHERE i.code=$3 AND i.enterprise_id=$18)
		  AND ($7::bigint IS NULL OR EXISTS (SELECT 1 FROM technical_assistance_defect_reasons d WHERE d.code=$7 AND d.enterprise_id=$18))
		RETURNING `+itemColunas,
		it.CallCode, it.Sequence, it.ItemCode, it.Mask, it.SerialNumber, it.Quantity, it.DefectReasonCode,
		it.DefectComplement, it.PurchaseInvoiceNumber, datePtr(it.PurchaseInvoiceDate), it.WarrantyDays,
		datePtr(it.WarrantyUntil), it.InWarranty, it.GeneratesRevenue, it.RequestedAction, it.Status, it.Notes, enterpriseID,
		it.SerieID, it.GarantiaOrigem, datePtr(it.GarantiaInicio), it.CobrePecas, it.CobreMaoObra, it.CobreDeslocamento)
	v, err := scanCallItem(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("chamado, item, série ou motivo de defeito não encontrado na empresa autenticada")
	}
	return v, err
}

func (r *RepositoryPGX) ListCallItems(ctx context.Context, enterpriseID, callCode int64) ([]*entity.CallItem, error) {
	rows, err := r.pool.Query(ctx, itemSelect()+` WHERE call_code=$1 AND EXISTS
		(SELECT 1 FROM technical_assistance_calls c JOIN enterprise e ON e.code=c.enterprise_code WHERE c.code=$1 AND e.id=$2)
		ORDER BY sequence`, callCode, enterpriseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*entity.CallItem
	for rows.Next() {
		v, err := scanCallItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *RepositoryPGX) AddReturnNote(ctx context.Context, enterpriseID int64, n *entity.ReturnNote) (*entity.ReturnNote, error) {
	if err := r.referenciasDaEmpresa(ctx, enterpriseID, n.CustomerCode, nil, nil, nil); err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `INSERT INTO technical_assistance_return_notes
		(call_code, note_number, note_series, emission_date, customer_code, operation_type, access_key, total_value, notes, created_by)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10
		WHERE EXISTS (SELECT 1 FROM technical_assistance_calls c JOIN enterprise e ON e.code=c.enterprise_code WHERE c.code=$1 AND e.id=$11)
		RETURNING code, call_code, note_number, note_series, emission_date, customer_code, operation_type,
		          access_key, total_value, notes, created_at, created_by`,
		n.CallCode, n.NoteNumber, n.NoteSeries, n.EmissionDate, n.CustomerCode, n.OperationType, n.AccessKey,
		n.TotalValue, n.Notes, pgutil.ToPgUUID(n.CreatedBy), enterpriseID)
	return scanReturnNote(row)
}

func (r *RepositoryPGX) ListReturnNotes(ctx context.Context, enterpriseID, callCode int64) ([]*entity.ReturnNote, error) {
	rows, err := r.pool.Query(ctx, returnNoteSelect()+` WHERE call_code=$1 AND EXISTS
		(SELECT 1 FROM technical_assistance_calls c JOIN enterprise e ON e.code=c.enterprise_code WHERE c.code=$1 AND e.id=$2)
		ORDER BY emission_date DESC, code DESC`, callCode, enterpriseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*entity.ReturnNote
	for rows.Next() {
		v, err := scanReturnNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *RepositoryPGX) AddOrderLink(ctx context.Context, enterpriseID int64, l *entity.OrderLink) (*entity.OrderLink, error) {
	if err := r.referenciasDaEmpresa(ctx, enterpriseID, nil, nil, l.SalesOrderCode, l.ProductionOrderID); err != nil {
		return nil, err
	}
	row := r.pool.QueryRow(ctx, `INSERT INTO technical_assistance_order_links
		(call_code, call_item_code, generated_type, sales_order_code, production_order_id, created_by, notes)
		SELECT $1,$2,$3,$4,$5,$6,$7
		WHERE EXISTS (SELECT 1 FROM technical_assistance_calls c JOIN enterprise e ON e.code=c.enterprise_code WHERE c.code=$1 AND e.id=$8)
		RETURNING code, call_code, call_item_code, generated_type, sales_order_code, production_order_id,
		          generated_at, created_by, notes`,
		l.CallCode, l.CallItemCode, l.GeneratedType, l.SalesOrderCode, l.ProductionOrderID, pgutil.ToPgUUID(l.CreatedBy), l.Notes, enterpriseID)
	return scanOrderLink(row)
}

func (r *RepositoryPGX) ListOrderLinks(ctx context.Context, enterpriseID, callCode int64) ([]*entity.OrderLink, error) {
	rows, err := r.pool.Query(ctx, `SELECT code, call_code, call_item_code, generated_type, sales_order_code, production_order_id,
		generated_at, created_by, notes FROM technical_assistance_order_links WHERE call_code=$1 AND EXISTS
		(SELECT 1 FROM technical_assistance_calls c JOIN enterprise e ON e.code=c.enterprise_code WHERE c.code=$1 AND e.id=$2)
		ORDER BY generated_at DESC`, callCode, enterpriseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*entity.OrderLink
	for rows.Next() {
		v, err := scanOrderLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *RepositoryPGX) Report(ctx context.Context, enterpriseID int64, f repository.ReportFilter) (*repository.Report, error) {
	conds := []string{"c.is_active", "c.enterprise_code=(SELECT code FROM enterprise WHERE id=$1)"}
	args := []any{enterpriseID}
	if f.From != nil {
		args = append(args, *f.From)
		conds = append(conds, fmt.Sprintf("c.opened_at >= $%d", len(args)))
	}
	if f.To != nil {
		args = append(args, *f.To)
		conds = append(conds, fmt.Sprintf("c.opened_at < $%d", len(args)))
	}
	if f.CustomerCode != nil {
		args = append(args, *f.CustomerCode)
		conds = append(conds, fmt.Sprintf("c.customer_code=$%d", len(args)))
	}
	if f.Status != nil {
		args = append(args, string(*f.Status))
		conds = append(conds, fmt.Sprintf("c.status=$%d", len(args)))
	}
	q := `SELECT COUNT(DISTINCT c.code),
		COUNT(DISTINCT c.code) FILTER (WHERE c.status IN ('PENDING','IN_ANALYSIS','WAITING_RETURN','WAITING_ORDER')),
		COUNT(DISTINCT c.code) FILTER (WHERE c.status='ATTENDED'),
		COUNT(DISTINCT c.code) FILTER (WHERE c.status='CLOSED'),
		COUNT(DISTINCT c.code) FILTER (WHERE c.status='CANCELLED'),
		COUNT(i.code) FILTER (WHERE i.in_warranty),
		COUNT(i.code) FILTER (WHERE i.generates_revenue),
		COALESCE(AVG(EXTRACT(EPOCH FROM (COALESCE(c.attended_at, c.closed_at) - c.opened_at))/3600)
			FILTER (WHERE c.attended_at IS NOT NULL OR c.closed_at IS NOT NULL), 0)
		FROM technical_assistance_calls c
		LEFT JOIN technical_assistance_call_items i ON i.call_code=c.code
		WHERE ` + strings.Join(conds, " AND ")
	out := &repository.Report{}
	err := r.pool.QueryRow(ctx, q, args...).Scan(&out.TotalCalls, &out.PendingCalls, &out.AttendedCalls,
		&out.ClosedCalls, &out.CancelledCalls, &out.InWarrantyItems, &out.RevenueItems, &out.AverageLeadHours)
	return out, err
}

func scanDefectGroup(row pgx.Row) (*entity.DefectGroup, error) {
	var v entity.DefectGroup
	err := row.Scan(&v.Code, &v.Description, &v.IsActive, &v.CreatedAt, &v.UpdatedAt, &v.CreatedBy)
	return &v, err
}

func scanDefectReason(row pgx.Row) (*entity.DefectReason, error) {
	var v entity.DefectReason
	err := row.Scan(&v.Code, &v.GroupCode, &v.Description, &v.AllowsComplement, &v.GeneratesRevenue,
		&v.RequiresReturnNote, &v.GeneratesSalesOrder, &v.GeneratesProductionOrder, &v.IsReplacement,
		&v.IsService, &v.AvailableWeb, &v.IsActive, &v.CreatedAt, &v.UpdatedAt, &v.CreatedBy)
	return &v, err
}

func scanWarrantyResponsible(row pgx.Row) (*entity.WarrantyResponsible, error) {
	var v entity.WarrantyResponsible
	err := row.Scan(&v.Code, &v.Name, &v.EmployeeCode, &v.CustomerCode, &v.Email, &v.Phone, &v.IsActive, &v.CreatedAt, &v.UpdatedAt, &v.CreatedBy)
	return &v, err
}

func scanCall(row pgx.Row) (*entity.Call, error) {
	var v entity.Call
	var status string
	err := row.Scan(&v.Code, &v.CallNumber, &v.EnterpriseCode, &v.CustomerCode, &v.ConsumerName, &v.ConsumerDocument,
		&v.TechnicalAssistantCode, &v.WarrantyResponsibleCode, &status, &v.Priority, &v.OpenedAt, &v.PromisedDate,
		&v.AttendedAt, &v.ClosedAt, &v.Subject, &v.Description, &v.Diagnosis, &v.Solution, &v.ReturnNoteRequired,
		&v.SalesOrderCode, &v.ProductionOrderID, &v.ServiceInvoiceNumber, &v.CloseReason, &v.IsActive,
		&v.CreatedAt, &v.UpdatedAt, &v.CreatedBy)
	v.Status = entity.CallStatus(status)
	return &v, err
}

func scanCallItem(row pgx.Row) (*entity.CallItem, error) {
	var v entity.CallItem
	err := row.Scan(&v.Code, &v.CallCode, &v.Sequence, &v.ItemCode, &v.Mask, &v.SerialNumber, &v.Quantity,
		&v.DefectReasonCode, &v.DefectComplement, &v.PurchaseInvoiceNumber, &v.PurchaseInvoiceDate,
		&v.WarrantyDays, &v.WarrantyUntil, &v.InWarranty, &v.GeneratesRevenue, &v.RequestedAction,
		&v.Status, &v.Notes, &v.CreatedAt, &v.UpdatedAt,
		&v.SerieID, &v.GarantiaOrigem, &v.GarantiaInicio, &v.CobrePecas, &v.CobreMaoObra, &v.CobreDeslocamento)
	return &v, err
}

func scanReturnNote(row pgx.Row) (*entity.ReturnNote, error) {
	var v entity.ReturnNote
	err := row.Scan(&v.Code, &v.CallCode, &v.NoteNumber, &v.NoteSeries, &v.EmissionDate, &v.CustomerCode,
		&v.OperationType, &v.AccessKey, &v.TotalValue, &v.Notes, &v.CreatedAt, &v.CreatedBy)
	return &v, err
}

func scanOrderLink(row pgx.Row) (*entity.OrderLink, error) {
	var v entity.OrderLink
	err := row.Scan(&v.Code, &v.CallCode, &v.CallItemCode, &v.GeneratedType, &v.SalesOrderCode,
		&v.ProductionOrderID, &v.GeneratedAt, &v.CreatedBy, &v.Notes)
	return &v, err
}

func callSelect() string {
	return `SELECT code, call_number, enterprise_code, customer_code, consumer_name, consumer_document,
		technical_assistant_code, warranty_responsible_code, status, priority, opened_at, promised_date,
		attended_at, closed_at, subject, description, diagnosis, solution, return_note_required,
		sales_order_code, production_order_id, service_invoice_number, close_reason,
		is_active, created_at, updated_at, created_by FROM technical_assistance_calls`
}

const itemColunas = `code, call_code, sequence, item_code, mask, serial_number, quantity, defect_reason_code,
		defect_complement, purchase_invoice_number, purchase_invoice_date, warranty_days, warranty_until,
		in_warranty, generates_revenue, requested_action, status, notes, created_at, updated_at,
		serie_id, garantia_origem, garantia_inicio, cobre_pecas, cobre_mao_obra, cobre_deslocamento`

func itemSelect() string {
	return `SELECT ` + itemColunas + ` FROM technical_assistance_call_items`
}

func returnNoteSelect() string {
	return `SELECT code, call_code, note_number, note_series, emission_date, customer_code, operation_type,
		access_key, total_value, notes, created_at, created_by FROM technical_assistance_return_notes`
}

func trueOrDefault(v bool) bool {
	return v
}

func datePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

func timePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}
