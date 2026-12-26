package procurement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"

	"github.com/FelipePn10/panossoerp/internal/domain/procurement/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/transportadora"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---- Receiving notices + divergences (FAVR) ----

// conferirFornecedorDoRecebimento resolve o fornecedor do aviso ou da
// divergência: o do aviso informado, senão o do pedido de compra, senão o
// digitado. Aviso e pedido têm de ser desta empresa, o fornecedor digitado tem
// de ser o mesmo deles e estar no cadastro desta empresa. Sem isso a divergência
// ficava sem fornecedor (fora do IQF), contava para o fornecedor errado ou
// apontava cadastro de outra empresa.
func conferirFornecedorDoRecebimento(ctx context.Context, q pgx.Tx, emp int64, aviso, pedido, fornecedor *int64) (*int64, *int64, error) {
	pegar := func(sql, oque string, codigo int64) (*int64, *int64, error) {
		var forn, ped *int64
		err := q.QueryRow(ctx, sql, codigo, emp).Scan(&forn, &ped)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, errorsuc.NewValidationError(fmt.Sprintf("%s %d não encontrado nesta empresa", oque, codigo))
		}
		if err != nil {
			return nil, nil, fmt.Errorf("lendo o %s %d: %w", oque, codigo, err)
		}
		return forn, ped, nil
	}
	mesmo := func(origem *int64, oque string, codigo int64) error {
		if origem == nil {
			return nil
		}
		if fornecedor == nil {
			fornecedor = origem
			return nil
		}
		if *fornecedor != *origem {
			return errorsuc.NewValidationError(fmt.Sprintf("o %s %d é do fornecedor %d, não do %d", oque, codigo, *origem, *fornecedor))
		}
		return nil
	}
	if aviso != nil {
		forn, ped, err := pegar(`SELECT supplier_code, purchase_order_code FROM receiving_notices WHERE id=$1 AND enterprise_code=$2`, "aviso de recebimento", *aviso)
		if err != nil {
			return nil, nil, err
		}
		if err := mesmo(forn, "aviso de recebimento", *aviso); err != nil {
			return nil, nil, err
		}
		if pedido == nil {
			pedido = ped
		}
	}
	if pedido != nil {
		forn, _, err := pegar(`SELECT supplier_code, code FROM purchase_orders WHERE code=$1 AND enterprise_code=$2`, "pedido de compra", *pedido)
		if err != nil {
			return nil, nil, err
		}
		if err := mesmo(forn, "pedido de compra", *pedido); err != nil {
			return nil, nil, err
		}
	}
	if fornecedor != nil {
		var existe bool
		if err := q.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM suppliers s JOIN enterprise e ON e.id = s.enterprise_id WHERE s.code=$1 AND e.code=$2)`,
			*fornecedor, emp).Scan(&existe); err != nil {
			return nil, nil, fmt.Errorf("conferindo o fornecedor %d: %w", *fornecedor, err)
		}
		if !existe {
			return nil, nil, errorsuc.NewValidationError(fmt.Sprintf("fornecedor %d não encontrado no cadastro desta empresa", *fornecedor))
		}
	}
	return fornecedor, pedido, nil
}

func (r *Repository) CreateReceivingNotice(ctx context.Context, n *entity.ReceivingNotice) (*entity.ReceivingNotice, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	n.EnterpriseCode = emp
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("beginning receiving notice tx: %w", err)
	}
	defer tx.Rollback(ctx)

	if n.ShippingCarrierID == nil && n.PurchaseOrderCode != nil {
		// Sem transportadora informada, herda a do pedido de compra — só se ainda ativa.
		err = tx.QueryRow(ctx, `
			SELECT po.shipping_carrier_id FROM purchase_orders po
			JOIN shipping_carriers sc ON sc.id = po.shipping_carrier_id AND sc.is_active
			WHERE po.code = $1 AND po.enterprise_code = $2`,
			*n.PurchaseOrderCode, emp).Scan(&n.ShippingCarrierID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("lendo a transportadora do pedido de compra: %w", err)
		}
	}
	if err := transportadora.Conferir(ctx, tx, n.ShippingCarrierID); err != nil {
		return nil, err
	}
	if n.SupplierCode, _, err = conferirFornecedorDoRecebimento(ctx, tx, emp, nil, n.PurchaseOrderCode, n.SupplierCode); err != nil {
		return nil, err
	}
	if n.SupplierCode == nil {
		return nil, errorsuc.NewValidationError("informe o fornecedor ou o pedido de compra do aviso")
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO receiving_notices
			(enterprise_code, supplier_code, purchase_order_code, carrier_code, status, dock,
			 scheduled_at, arrived_at, invoice_number, blocked, notes, created_by, shipping_carrier_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING id, notice_number, status, blocked, created_at, updated_at`,
		n.EnterpriseCode, n.SupplierCode, n.PurchaseOrderCode, n.CarrierCode, n.Status, n.Dock,
		n.ScheduledAt, n.ArrivedAt, n.InvoiceNumber, n.Blocked, n.Notes, n.CreatedBy, n.ShippingCarrierID,
	).Scan(&n.ID, &n.NoticeNumber, &n.Status, &n.Blocked, &n.CreatedAt, &n.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("creating receiving notice: %w", err)
	}
	for _, it := range n.Items {
		err = tx.QueryRow(ctx, `
			INSERT INTO receiving_notice_items
				(notice_id, purchase_order_item_code, item_code, mask, expected_qty, received_qty, unit, notes)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			RETURNING id`,
			n.ID, it.PurchaseOrderItemCode, it.ItemCode, it.Mask, it.ExpectedQty, it.ReceivedQty, it.Unit, it.Notes,
		).Scan(&it.ID)
		if err != nil {
			return nil, fmt.Errorf("creating receiving notice item: %w", err)
		}
		it.NoticeID = n.ID
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("committing receiving notice tx: %w", err)
	}
	return r.GetReceivingNotice(ctx, n.ID)
}

func (r *Repository) GetReceivingNotice(ctx context.Context, id int64) (*entity.ReceivingNotice, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	var n entity.ReceivingNotice
	err = r.pool.QueryRow(ctx, `
		SELECT id, enterprise_code, notice_number, supplier_code, purchase_order_code, carrier_code, status,
		       dock, scheduled_at, arrived_at, invoice_number, blocked, notes, created_by, created_at, updated_at, shipping_carrier_id, origem
		FROM receiving_notices WHERE id=$1 AND enterprise_code=$2`, id, emp).Scan(
		&n.ID, &n.EnterpriseCode, &n.NoticeNumber, &n.SupplierCode, &n.PurchaseOrderCode, &n.CarrierCode, &n.Status,
		&n.Dock, &n.ScheduledAt, &n.ArrivedAt, &n.InvoiceNumber, &n.Blocked, &n.Notes, &n.CreatedBy, &n.CreatedAt, &n.UpdatedAt, &n.ShippingCarrierID, &n.Origem)
	if err != nil {
		return nil, naoEncontrado(fmt.Errorf("fetching receiving notice: %w", err), fmt.Sprintf("aviso de recebimento %d não encontrado", id))
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, notice_id, purchase_order_item_code, item_code, mask, expected_qty, received_qty, unit, notes
		FROM receiving_notice_items WHERE notice_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("listing receiving notice items: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var it entity.ReceivingNoticeItem
		if err := rows.Scan(&it.ID, &it.NoticeID, &it.PurchaseOrderItemCode, &it.ItemCode, &it.Mask,
			&it.ExpectedQty, &it.ReceivedQty, &it.Unit, &it.Notes); err != nil {
			return nil, fmt.Errorf("scanning receiving notice item: %w", err)
		}
		n.Items = append(n.Items, &it)
	}
	return &n, rows.Err()
}

func (r *Repository) ListReceivingNotices(ctx context.Context, status string) ([]*entity.ReceivingNotice, error) {
	query := `
		SELECT id, enterprise_code, notice_number, supplier_code, purchase_order_code, carrier_code, status,
		       dock, scheduled_at, arrived_at, invoice_number, blocked, notes, created_by, created_at, updated_at, shipping_carrier_id, origem
		FROM receiving_notices WHERE enterprise_code=$1`
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	args := []any{emp}
	if status != "" {
		query += ` AND status=$2`
		args = append(args, status)
	}
	query += ` ORDER BY COALESCE(scheduled_at, created_at) DESC, id DESC LIMIT 200`
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing receiving notices: %w", err)
	}
	defer rows.Close()
	var out []*entity.ReceivingNotice
	for rows.Next() {
		var n entity.ReceivingNotice
		if err := rows.Scan(&n.ID, &n.EnterpriseCode, &n.NoticeNumber, &n.SupplierCode, &n.PurchaseOrderCode,
			&n.CarrierCode, &n.Status, &n.Dock, &n.ScheduledAt, &n.ArrivedAt, &n.InvoiceNumber, &n.Blocked,
			&n.Notes, &n.CreatedBy, &n.CreatedAt, &n.UpdatedAt, &n.ShippingCarrierID, &n.Origem); err != nil {
			return nil, fmt.Errorf("scanning receiving notice: %w", err)
		}
		out = append(out, &n)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateReceivingNoticeStatus(ctx context.Context, id int64, status string, blocked bool) (*entity.ReceivingNotice, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	tag, err := r.pool.Exec(ctx, `
		UPDATE receiving_notices
		SET status=$2, blocked=$3,
		    arrived_at = CASE WHEN $2='ARRIVED' AND arrived_at IS NULL THEN NOW() ELSE arrived_at END,
		    updated_at=NOW()
		WHERE id=$1 AND enterprise_code=$4`, id, status, blocked, emp)
	if err != nil {
		return nil, fmt.Errorf("updating receiving notice status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("aviso de recebimento %d não encontrado", id))
	}
	return r.GetReceivingNotice(ctx, id)
}

func (r *Repository) CreateReceivingDivergence(ctx context.Context, d *entity.ReceivingDivergence) (*entity.ReceivingDivergence, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("beginning receiving divergence tx: %w", err)
	}
	defer tx.Rollback(ctx)
	// Aviso e pedido informados têm de ser da mesma empresa; o fornecedor é o deles.
	if d.SupplierCode, d.PurchaseOrderCode, err = conferirFornecedorDoRecebimento(ctx, tx, emp, d.NoticeID, d.PurchaseOrderCode, d.SupplierCode); err != nil {
		return nil, err
	}
	if d.SupplierCode == nil && d.AffectsSupplierScore {
		return nil, errorsuc.NewValidationError("informe o fornecedor, o aviso ou o pedido de compra para a divergência contar no IQF")
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO receiving_divergences
			(notice_id, purchase_order_code, purchase_order_item_code, supplier_code, item_code, mask,
			 divergence_type, expected_qty, actual_qty, expected_price, actual_price, resolution,
			 affects_supplier_score, notes, created_by, enterprise_code)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16
		 WHERE $1::bigint IS NULL OR EXISTS (SELECT 1 FROM receiving_notices n WHERE n.id=$1 AND n.enterprise_code=$16)
		RETURNING id, resolution, created_at`,
		d.NoticeID, d.PurchaseOrderCode, d.PurchaseOrderItemCode, d.SupplierCode, d.ItemCode, d.Mask,
		d.DivergenceType, d.ExpectedQty, d.ActualQty, d.ExpectedPrice, d.ActualPrice, d.Resolution,
		d.AffectsSupplierScore, d.Notes, d.CreatedBy, emp,
	).Scan(&d.ID, &d.Resolution, &d.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("aviso de recebimento não encontrado")
	}
	if err != nil {
		return nil, fmt.Errorf("creating receiving divergence: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("committing receiving divergence tx: %w", err)
	}
	return d, nil
}

func (r *Repository) ListReceivingDivergences(ctx context.Context, supplierCode, noticeID *int64, resolution string) ([]*entity.ReceivingDivergence, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	// A reclamação que tem a divergência agora (vínculo ativo: a da
	// transportadora, se a recusa foi cobrada dela), da
	// mesma empresa: a tela mostra "em reclamação nº X" no lugar da decisão.
	query := "SELECT " + divergenceColumns() + `,
		(SELECT rf.numero FROM recuperacao_divergencias rdv JOIN recuperacoes_fornecedor rf ON rf.id = rdv.recuperacao_id
		   JOIN enterprise e ON e.id = rf.enterprise_id AND e.code = receiving_divergences.enterprise_code
		  WHERE rdv.divergence_id = receiving_divergences.id AND rdv.ativa ORDER BY rf.id DESC LIMIT 1),
		COALESCE((SELECT rf.situacao FROM recuperacao_divergencias rdv JOIN recuperacoes_fornecedor rf ON rf.id = rdv.recuperacao_id
		   JOIN enterprise e ON e.id = rf.enterprise_id AND e.code = receiving_divergences.enterprise_code
		  WHERE rdv.divergence_id = receiving_divergences.id AND rdv.ativa ORDER BY rf.id DESC LIMIT 1), '')
		FROM receiving_divergences`
	args := []any{emp}
	conds := []string{"enterprise_code=$1"}
	if supplierCode != nil {
		args = append(args, *supplierCode)
		conds = append(conds, fmt.Sprintf("supplier_code=$%d", len(args)))
	}
	if noticeID != nil {
		args = append(args, *noticeID)
		conds = append(conds, fmt.Sprintf("notice_id=$%d", len(args)))
	}
	if resolution != "" {
		args = append(args, resolution)
		conds = append(conds, fmt.Sprintf("resolution=$%d", len(args)))
	}
	if len(conds) > 0 {
		query += " WHERE " + conds[0]
		for _, c := range conds[1:] {
			query += " AND " + c
		}
	}
	query += " ORDER BY created_at DESC, id DESC LIMIT 200"
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing receiving divergences: %w", err)
	}
	defer rows.Close()
	var out []*entity.ReceivingDivergence
	for rows.Next() {
		var d entity.ReceivingDivergence
		if err := rows.Scan(&d.ID, &d.NoticeID, &d.PurchaseOrderCode, &d.PurchaseOrderItemCode, &d.SupplierCode,
			&d.ItemCode, &d.Mask, &d.DivergenceType, &d.ExpectedQty, &d.ActualQty, &d.ExpectedPrice, &d.ActualPrice,
			&d.Resolution, &d.AffectsSupplierScore, &d.Notes, &d.CreatedBy, &d.CreatedAt, &d.ResolvedAt,
			&d.ComplaintNumber, &d.ComplaintStatus); err != nil {
			return nil, fmt.Errorf("scanning receiving divergence: %w", err)
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}

func (r *Repository) ResolveReceivingDivergence(ctx context.Context, id int64, resolution string) (*entity.ReceivingDivergence, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	// A divergência que está numa reclamação ao fornecedor (vínculo ativo) é
	// decidida pela reclamação: aberta, ela espera a resposta; recusada, a
	// recusa se trata na VATC0320 (que grava a decisão aqui).
	var numero int64
	var situacao string
	err = r.pool.QueryRow(ctx, `SELECT rf.numero, rf.situacao FROM receiving_divergences d
		  JOIN recuperacao_divergencias x ON x.divergence_id = d.id AND x.ativa
		  JOIN recuperacoes_fornecedor rf ON rf.id = x.recuperacao_id
		 WHERE d.id = $1 AND d.enterprise_code = $2`, id, emp).Scan(&numero, &situacao)
	switch {
	case err == nil && situacao == "RECUSADA":
		return nil, errorsuc.NewValidationError(fmt.Sprintf("a divergência está na reclamação nº %d, recusada pelo fornecedor: trate a recusa na VATC0320", numero))
	case err == nil:
		return nil, errorsuc.NewValidationError(fmt.Sprintf("a divergência está na reclamação nº %d (%s): ela é decidida pela reclamação, na VATC0320", numero, strings.ToLower(situacao)))
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		UPDATE receiving_divergences
		SET resolution=$2, resolved_at = CASE WHEN $2='PENDING' THEN NULL ELSE NOW() END
		WHERE id=$1 AND enterprise_code=$3
		  AND NOT EXISTS (SELECT 1 FROM recuperacao_divergencias x WHERE x.divergence_id = $1 AND x.ativa)
		RETURNING `+divergenceColumns(), id, resolution, emp)
	if err != nil {
		return nil, fmt.Errorf("resolving receiving divergence: %w", err)
	}
	defer rows.Close()
	list, err := scanDivergences(rows)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("divergência %d não encontrada", id))
	}
	return list[0], nil
}

func baseDivergenceSelect() string {
	return "SELECT " + divergenceColumns() + " FROM receiving_divergences"
}

func divergenceColumns() string {
	return `id, notice_id, purchase_order_code, purchase_order_item_code, supplier_code, item_code, mask,
		divergence_type, expected_qty, actual_qty, expected_price, actual_price, resolution,
		affects_supplier_score, notes, created_by, created_at, resolved_at`
}

func scanDivergences(rows pgx.Rows) ([]*entity.ReceivingDivergence, error) {
	var out []*entity.ReceivingDivergence
	for rows.Next() {
		var d entity.ReceivingDivergence
		if err := rows.Scan(&d.ID, &d.NoticeID, &d.PurchaseOrderCode, &d.PurchaseOrderItemCode, &d.SupplierCode,
			&d.ItemCode, &d.Mask, &d.DivergenceType, &d.ExpectedQty, &d.ActualQty, &d.ExpectedPrice, &d.ActualPrice,
			&d.Resolution, &d.AffectsSupplierScore, &d.Notes, &d.CreatedBy, &d.CreatedAt, &d.ResolvedAt); err != nil {
			return nil, fmt.Errorf("scanning receiving divergence: %w", err)
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}

// ---- Supplier EDI (FEDS) ----

func (r *Repository) CreateEDIMessage(ctx context.Context, m *entity.SupplierEDIMessage) (*entity.SupplierEDIMessage, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	m.EnterpriseCode = emp
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("beginning edi tx: %w", err)
	}
	defer tx.Rollback(ctx)

	payload := m.Payload
	if len(payload) == 0 || !json.Valid(payload) {
		payload = []byte(`{}`)
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO supplier_edi_messages
			(enterprise_code, supplier_code, direction, message_type, purchase_order_code, external_reference,
			 status, divergence_count, payload, notes, created_by, processed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING id, status, created_at`,
		m.EnterpriseCode, m.SupplierCode, m.Direction, m.MessageType, m.PurchaseOrderCode, m.ExternalReference,
		m.Status, m.DivergenceCount, payload, m.Notes, m.CreatedBy, m.ProcessedAt,
	).Scan(&m.ID, &m.Status, &m.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("creating edi message: %w", err)
	}
	for _, l := range m.Lines {
		err = tx.QueryRow(ctx, `
			INSERT INTO supplier_edi_lines
				(message_id, purchase_order_item_code, item_code, mask, confirmed_qty, confirmed_price, confirmed_date, divergence, notes)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			RETURNING id`,
			m.ID, l.PurchaseOrderItemCode, l.ItemCode, l.Mask, l.ConfirmedQty, l.ConfirmedPrice, l.ConfirmedDate, l.Divergence, l.Notes,
		).Scan(&l.ID)
		if err != nil {
			return nil, fmt.Errorf("creating edi line: %w", err)
		}
		l.MessageID = m.ID
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("committing edi tx: %w", err)
	}
	return r.GetEDIMessage(ctx, m.ID)
}

func (r *Repository) GetEDIMessage(ctx context.Context, id int64) (*entity.SupplierEDIMessage, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	var m entity.SupplierEDIMessage
	err = r.pool.QueryRow(ctx, `
		SELECT id, enterprise_code, supplier_code, direction, message_type, purchase_order_code, external_reference,
		       status, divergence_count, payload, notes, created_by, created_at, processed_at
		FROM supplier_edi_messages WHERE id=$1 AND enterprise_code=$2`, id, emp).Scan(
		&m.ID, &m.EnterpriseCode, &m.SupplierCode, &m.Direction, &m.MessageType, &m.PurchaseOrderCode, &m.ExternalReference,
		&m.Status, &m.DivergenceCount, &m.Payload, &m.Notes, &m.CreatedBy, &m.CreatedAt, &m.ProcessedAt)
	if err != nil {
		return nil, naoEncontrado(fmt.Errorf("fetching edi message: %w", err), fmt.Sprintf("mensagem EDI %d não encontrada", id))
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, message_id, purchase_order_item_code, item_code, mask, confirmed_qty, confirmed_price, confirmed_date, divergence, notes
		FROM supplier_edi_lines WHERE message_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("listing edi lines: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var l entity.SupplierEDILine
		if err := rows.Scan(&l.ID, &l.MessageID, &l.PurchaseOrderItemCode, &l.ItemCode, &l.Mask,
			&l.ConfirmedQty, &l.ConfirmedPrice, &l.ConfirmedDate, &l.Divergence, &l.Notes); err != nil {
			return nil, fmt.Errorf("scanning edi line: %w", err)
		}
		m.Lines = append(m.Lines, &l)
	}
	return &m, rows.Err()
}

func (r *Repository) ListEDIMessages(ctx context.Context, supplierCode *int64) ([]*entity.SupplierEDIMessage, error) {
	query := `
		SELECT id, enterprise_code, supplier_code, direction, message_type, purchase_order_code, external_reference,
		       status, divergence_count, payload, notes, created_by, created_at, processed_at
		FROM supplier_edi_messages WHERE enterprise_code=$1`
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	args := []any{emp}
	if supplierCode != nil {
		query += ` AND supplier_code=$2`
		args = append(args, *supplierCode)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT 200`
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing edi messages: %w", err)
	}
	defer rows.Close()
	var out []*entity.SupplierEDIMessage
	for rows.Next() {
		var m entity.SupplierEDIMessage
		if err := rows.Scan(&m.ID, &m.EnterpriseCode, &m.SupplierCode, &m.Direction, &m.MessageType,
			&m.PurchaseOrderCode, &m.ExternalReference, &m.Status, &m.DivergenceCount, &m.Payload,
			&m.Notes, &m.CreatedBy, &m.CreatedAt, &m.ProcessedAt); err != nil {
			return nil, fmt.Errorf("scanning edi message: %w", err)
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

// ---- Import processes (FREC0203 / FIMP) ----

func (r *Repository) CreateImportProcess(ctx context.Context, p *entity.ImportProcess) (*entity.ImportProcess, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	p.EnterpriseCode = emp
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("beginning import tx: %w", err)
	}
	defer tx.Rollback(ctx)

	err = tx.QueryRow(ctx, `
		INSERT INTO import_processes
			(enterprise_code, supplier_code, purchase_order_code, reference, incoterm, currency,
			 exchange_rate, apportion_basis, status, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING id, process_number, status, created_at, updated_at`,
		p.EnterpriseCode, p.SupplierCode, p.PurchaseOrderCode, p.Reference, p.Incoterm, p.Currency,
		p.ExchangeRate, p.ApportionBasis, p.Status, p.Notes, p.CreatedBy,
	).Scan(&p.ID, &p.ProcessNumber, &p.Status, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("creating import process: %w", err)
	}
	for _, e := range p.Expenses {
		err = tx.QueryRow(ctx, `
			INSERT INTO import_expenses (process_id, expense_type, amount, in_item_cost, notes)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			p.ID, e.ExpenseType, e.Amount, e.InItemCost, e.Notes,
		).Scan(&e.ID)
		if err != nil {
			return nil, fmt.Errorf("creating import expense: %w", err)
		}
		e.ProcessID = p.ID
	}
	for _, it := range p.Items {
		err = tx.QueryRow(ctx, `
			INSERT INTO import_process_items
				(process_id, item_code, mask, quantity, weight, fob_unit_price, apportioned_expenses, landed_unit_cost, notes)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
			p.ID, it.ItemCode, it.Mask, it.Quantity, it.Weight, it.FobUnitPrice, it.ApportionedExpenses, it.LandedUnitCost, it.Notes,
		).Scan(&it.ID)
		if err != nil {
			return nil, fmt.Errorf("creating import process item: %w", err)
		}
		it.ProcessID = p.ID
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("committing import tx: %w", err)
	}
	return r.GetImportProcess(ctx, p.ID)
}

func (r *Repository) GetImportProcess(ctx context.Context, id int64) (*entity.ImportProcess, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	var p entity.ImportProcess
	err = r.pool.QueryRow(ctx, `
		SELECT id, enterprise_code, process_number, supplier_code, purchase_order_code, reference, incoterm,
		       currency, exchange_rate, apportion_basis, status, notes, created_by, created_at, updated_at, nationalized_at
		FROM import_processes WHERE id=$1 AND enterprise_code=$2`, id, emp).Scan(
		&p.ID, &p.EnterpriseCode, &p.ProcessNumber, &p.SupplierCode, &p.PurchaseOrderCode, &p.Reference, &p.Incoterm,
		&p.Currency, &p.ExchangeRate, &p.ApportionBasis, &p.Status, &p.Notes, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt, &p.NationalizedAt)
	if err != nil {
		return nil, naoEncontrado(fmt.Errorf("fetching import process: %w", err), fmt.Sprintf("processo de importação %d não encontrado", id))
	}
	items, err := r.pool.Query(ctx, `
		SELECT id, process_id, item_code, mask, quantity, weight, fob_unit_price, apportioned_expenses, landed_unit_cost, notes
		FROM import_process_items WHERE process_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("listing import process items: %w", err)
	}
	defer items.Close()
	for items.Next() {
		var it entity.ImportProcessItem
		if err := items.Scan(&it.ID, &it.ProcessID, &it.ItemCode, &it.Mask, &it.Quantity, &it.Weight,
			&it.FobUnitPrice, &it.ApportionedExpenses, &it.LandedUnitCost, &it.Notes); err != nil {
			return nil, fmt.Errorf("scanning import process item: %w", err)
		}
		p.Items = append(p.Items, &it)
	}
	if err := items.Err(); err != nil {
		return nil, err
	}
	exps, err := r.pool.Query(ctx, `
		SELECT id, process_id, expense_type, amount, in_item_cost, notes
		FROM import_expenses WHERE process_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("listing import expenses: %w", err)
	}
	defer exps.Close()
	for exps.Next() {
		var e entity.ImportExpense
		if err := exps.Scan(&e.ID, &e.ProcessID, &e.ExpenseType, &e.Amount, &e.InItemCost, &e.Notes); err != nil {
			return nil, fmt.Errorf("scanning import expense: %w", err)
		}
		p.Expenses = append(p.Expenses, &e)
	}
	return &p, exps.Err()
}

func (r *Repository) ListImportProcesses(ctx context.Context, status string) ([]*entity.ImportProcess, error) {
	query := `
		SELECT id, enterprise_code, process_number, supplier_code, purchase_order_code, reference, incoterm,
		       currency, exchange_rate, apportion_basis, status, notes, created_by, created_at, updated_at, nationalized_at
		FROM import_processes WHERE enterprise_code=$1`
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	args := []any{emp}
	if status != "" {
		query += ` AND status=$2`
		args = append(args, status)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT 200`
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing import processes: %w", err)
	}
	defer rows.Close()
	var out []*entity.ImportProcess
	for rows.Next() {
		var p entity.ImportProcess
		if err := rows.Scan(&p.ID, &p.EnterpriseCode, &p.ProcessNumber, &p.SupplierCode, &p.PurchaseOrderCode,
			&p.Reference, &p.Incoterm, &p.Currency, &p.ExchangeRate, &p.ApportionBasis, &p.Status, &p.Notes,
			&p.CreatedBy, &p.CreatedAt, &p.UpdatedAt, &p.NationalizedAt); err != nil {
			return nil, fmt.Errorf("scanning import process: %w", err)
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

// UpdateImportItemCosts persists recomputed landed costs for the given items.
func (r *Repository) UpdateImportItemCosts(ctx context.Context, items []*entity.ImportProcessItem) error {
	emp, err := empresa(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("beginning import cost tx: %w", err)
	}
	defer tx.Rollback(ctx)
	for _, it := range items {
		tag, err := tx.Exec(ctx, `
			UPDATE import_process_items
			SET apportioned_expenses=$2, landed_unit_cost=$3
			WHERE id=$1
			  AND EXISTS (SELECT 1 FROM import_processes p WHERE p.id = import_process_items.process_id AND p.enterprise_code = $4)`,
			it.ID, it.ApportionedExpenses, it.LandedUnitCost, emp)
		if err != nil {
			return fmt.Errorf("updating import item cost: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errorsuc.NewNotFoundError(fmt.Sprintf("item %d do processo de importação não encontrado", it.ID))
		}
	}
	return tx.Commit(ctx)
}

func (r *Repository) UpdateImportProcessStatus(ctx context.Context, id int64, status string) (*entity.ImportProcess, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	tag, err := r.pool.Exec(ctx, `
		UPDATE import_processes
		SET status=$2,
		    nationalized_at = CASE WHEN $2='NATIONALIZED' AND nationalized_at IS NULL THEN NOW() ELSE nationalized_at END,
		    updated_at=NOW()
		WHERE id=$1 AND enterprise_code=$3`, id, status, emp)
	if err != nil {
		return nil, fmt.Errorf("updating import process status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("processo de importação %d não encontrado", id))
	}
	return r.GetImportProcess(ctx, id)
}

// ---- Procurement parameters (FUTL0125) ----

func (r *Repository) UpsertParameter(ctx context.Context, p *entity.ProcurementParameter) (*entity.ProcurementParameter, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	p.EnterpriseCode = emp
	err = r.pool.QueryRow(ctx, `
		INSERT INTO procurement_parameters (enterprise_code, domain, param_key, param_value, value_type, description, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (enterprise_code, domain, param_key)
		DO UPDATE SET param_value=EXCLUDED.param_value, value_type=EXCLUDED.value_type,
		              description=EXCLUDED.description, updated_by=EXCLUDED.updated_by, updated_at=NOW()
		RETURNING id, updated_at`,
		p.EnterpriseCode, p.Domain, p.Key, p.Value, p.ValueType, p.Description, p.UpdatedBy,
	).Scan(&p.ID, &p.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("upserting procurement parameter: %w", err)
	}
	return p, nil
}

func (r *Repository) ListParameters(ctx context.Context, enterpriseCode int64, domain string) ([]*entity.ProcurementParameter, error) {
	query := `
		SELECT id, enterprise_code, domain, param_key, param_value, value_type, description, updated_by, updated_at
		FROM procurement_parameters WHERE enterprise_code=$1`
	args := []any{enterpriseCode}
	if domain != "" {
		query += ` AND domain=$2`
		args = append(args, domain)
	}
	query += ` ORDER BY domain, param_key`
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing procurement parameters: %w", err)
	}
	defer rows.Close()
	var out []*entity.ProcurementParameter
	for rows.Next() {
		var p entity.ProcurementParameter
		if err := rows.Scan(&p.ID, &p.EnterpriseCode, &p.Domain, &p.Key, &p.Value, &p.ValueType,
			&p.Description, &p.UpdatedBy, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning procurement parameter: %w", err)
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

// GenerateItemSuppliersFromHistory (FFOR0204) creates item_preferred_suppliers
// links for every item purchased from the supplier that is not linked yet, in one
// statement. Returns how many links were created.
func (r *Repository) GenerateItemSuppliersFromHistory(ctx context.Context, supplierCode int64, actor uuid.UUID) (int, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return 0, err
	}
	empresaID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	// Só o histórico desta empresa, gravado nesta empresa. O ON CONFLICT antigo
	// apontava para uma unicidade (item, fornecedor) que não existe — a rotina
	// falhava sempre. E o ator precisa do tipo explícito: no SELECT DISTINCT o
	// parâmetro sem tipo vira texto e a coluna created_by é uuid.
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO item_preferred_suppliers (enterprise_id, item_code, supplier_code, mask, ranking, is_active, created_by)
		SELECT DISTINCT $3::bigint, i.item_code, o.supplier_code, COALESCE(i.mask, ''), 99, TRUE, $2::uuid
		FROM purchase_order_items i
		JOIN purchase_orders o ON o.code = i.purchase_order_code AND o.enterprise_code = $4
		WHERE o.supplier_code = $1 AND i.is_active
		ON CONFLICT (enterprise_id, item_code, supplier_code, mask) WHERE enterprise_id IS NOT NULL DO NOTHING`,
		supplierCode, actor, empresaID, emp)
	if err != nil {
		return 0, fmt.Errorf("generating item suppliers from history: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// ---- Supplier homologation (FAVF0203) ----

func (r *Repository) CreateHomologation(ctx context.Context, h *entity.SupplierHomologation) (*entity.SupplierHomologation, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	err = r.pool.QueryRow(ctx, `
		INSERT INTO supplier_homologations (supplier_code, status, iqf_score, category, valid_until, notes, decided_by, enterprise_code)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, decided_at`,
		h.SupplierCode, h.Status, h.IQFScore, h.Category, h.ValidUntil, h.Notes, h.DecidedBy, emp,
	).Scan(&h.ID, &h.DecidedAt)
	if err != nil {
		return nil, fmt.Errorf("creating supplier homologation: %w", err)
	}
	return h, nil
}

func (r *Repository) ListHomologations(ctx context.Context, supplierCode int64) ([]*entity.SupplierHomologation, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, supplier_code, status, iqf_score, category, valid_until, notes, decided_by, decided_at
		FROM supplier_homologations WHERE supplier_code=$1 AND enterprise_code=$2 ORDER BY decided_at DESC`, supplierCode, emp)
	if err != nil {
		return nil, fmt.Errorf("listing supplier homologations: %w", err)
	}
	defer rows.Close()
	var out []*entity.SupplierHomologation
	for rows.Next() {
		var h entity.SupplierHomologation
		if err := rows.Scan(&h.ID, &h.SupplierCode, &h.Status, &h.IQFScore, &h.Category, &h.ValidUntil,
			&h.Notes, &h.DecidedBy, &h.DecidedAt); err != nil {
			return nil, fmt.Errorf("scanning supplier homologation: %w", err)
		}
		out = append(out, &h)
	}
	return out, rows.Err()
}

// JanelaDeRecebimento lê a janela de recebimento do fornecedor (o primeiro
// vencimento, por ordem, que tem horário) e a hora de parede de `em` no fuso
// da empresa da sessão. achou=false quando o fornecedor não é desta empresa
// ou não tem janela.
func (r *Repository) JanelaDeRecebimento(ctx context.Context, fornecedor int64, em time.Time) (entity.JanelaDeRecebimento, string, bool, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return entity.JanelaDeRecebimento{}, "", false, err
	}
	var j entity.JanelaDeRecebimento
	var hora string
	err = r.pool.QueryRow(ctx, `
		SELECT COALESCE(d.receipt_start_time, ''), COALESCE(d.receipt_end_time, ''), COALESCE(d.avg_unload_minutes, 0),
		       to_char($3::timestamptz AT TIME ZONE COALESCE(
		           (SELECT NULLIF(ns.timezone, '') FROM enterprise_notification_settings ns WHERE ns.enterprise_id = e.id),
		           'America/Sao_Paulo'), 'HH24:MI')
		  FROM enterprise e
		  JOIN suppliers s ON s.enterprise_id = e.id AND s.code = $1
		  JOIN supplier_due_dates d ON d.supplier_id = s.id
		 WHERE e.code = $2
		   AND (NULLIF(btrim(d.receipt_start_time), '') IS NOT NULL OR NULLIF(btrim(d.receipt_end_time), '') IS NOT NULL)
		 ORDER BY d.ranking, d.id
		 LIMIT 1`, fornecedor, emp, em).Scan(&j.Inicio, &j.Fim, &j.DescargaMin, &hora)
	if errors.Is(err, pgx.ErrNoRows) {
		return entity.JanelaDeRecebimento{}, "", false, nil
	}
	if err != nil {
		return entity.JanelaDeRecebimento{}, "", false, err
	}
	return j, hora, true, nil
}
