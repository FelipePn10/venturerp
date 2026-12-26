package purchase_order

import (
	"context"
	"errors"
	"fmt"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/transportadora"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
)

func (r *PurchaseOrderRepositorySQLC) NextOrderNumber(ctx context.Context, enterpriseCode int64) (int64, error) {
	ctxEnterprise, err := tenant.Code(ctx)
	if err != nil {
		return 0, err
	}
	if enterpriseCode != ctxEnterprise {
		return 0, fmt.Errorf("empresa do pedido diverge do tenant autenticado")
	}
	var lastNum int64
	err = r.db.QueryRow(ctx,
		`INSERT INTO purchase_order_sequences (enterprise_code, last_number)
		 VALUES ($1, 1)
		 ON CONFLICT (enterprise_code)
		 DO UPDATE SET last_number = purchase_order_sequences.last_number + 1
		 RETURNING last_number`,
		enterpriseCode,
	).Scan(&lastNum)
	if err != nil {
		return 0, fmt.Errorf("next purchase order number: %w", err)
	}
	return lastNum, nil
}

// pgQuerier is satisfied by both *pgxpool.Pool and pgx.Tx, letting the insert
// helpers run either standalone or inside a transaction.
type pgQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (r *PurchaseOrderRepositorySQLC) Create(ctx context.Context, o *entity.PurchaseOrder) (*entity.PurchaseOrder, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)
	created, err := insertOrder(ctx, tx, o)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return created, nil
}

// CreateWithItems creates the order and its items atomically in one transaction.
func (r *PurchaseOrderRepositorySQLC) CreateWithItems(ctx context.Context, o *entity.PurchaseOrder, items []*entity.PurchaseOrderItem) (*entity.PurchaseOrder, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// Os totais da capa saem das linhas: quem gera o pedido (requisição,
	// cotação, sugestão do MRP) não precisa — nem deve — somá-los.
	o.AplicarTotais(entity.CalcularTotais(o, items))
	created, err := insertOrder(ctx, tx, o)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		item.PurchaseOrderCode = created.Code
		ci, ierr := insertItem(ctx, tx, item)
		if ierr != nil {
			return nil, ierr
		}
		created.Items = append(created.Items, ci)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return created, nil
}

// CriarDaSugestao grava o pedido da sugestão do MRP com a ordem planejada
// travada: confere, já sob a trava, que ela ainda não virou pedido. Duas
// conversões juntas (duplo clique) viam a sugestão livre e gravavam duas vezes.
func (r *PurchaseOrderRepositorySQLC) CriarDaSugestao(ctx context.Context, plannedCode int64, o *entity.PurchaseOrder, items []*entity.PurchaseOrderItem) (*entity.PurchaseOrder, error) {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('purchase_suggestion', $1))`, plannedCode); err != nil {
		return nil, fmt.Errorf("travando a sugestão %d: %w", plannedCode, err)
	}
	var jaPedida bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM purchase_order_items poi
		JOIN purchase_orders pc ON pc.code = poi.purchase_order_code AND pc.status <> 'CANCELLED'
		WHERE poi.planned_order_code = $1 AND poi.status <> 'CANCELLED' AND pc.enterprise_code = $2)`,
		plannedCode, enterpriseCode).Scan(&jaPedida); err != nil {
		return nil, fmt.Errorf("conferindo a sugestão %d: %w", plannedCode, err)
	}
	if jaPedida {
		return nil, errorsuc.NewConflictError(fmt.Sprintf("a sugestão %d acabou de virar pedido de compra em outro lançamento: atualize a tela", plannedCode))
	}
	o.AplicarTotais(entity.CalcularTotais(o, items))
	created, err := insertOrder(ctx, tx, o)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		item.PurchaseOrderCode = created.Code
		ci, ierr := insertItem(ctx, tx, item)
		if ierr != nil {
			return nil, ierr
		}
		created.Items = append(created.Items, ci)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return created, nil
}

func insertOrder(ctx context.Context, q pgQuerier, o *entity.PurchaseOrder) (*entity.PurchaseOrder, error) {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	if o.EnterpriseCode != enterpriseCode {
		return nil, fmt.Errorf("empresa do pedido diverge do tenant autenticado")
	}
	// Número do pedido sem buraco: reservado na MESMA transação que grava o
	// pedido. Antes quem gerava o pedido reservava o número logo no início,
	// fora da transação; qualquer recusa depois (fornecedor, unidade sem
	// conversão, linha inválida) queimava o número — a Tecnofer viu 9, 10, 13.
	if o.OrderNumber == 0 {
		if err := q.QueryRow(ctx,
			`INSERT INTO purchase_order_sequences (enterprise_code, last_number)
			 VALUES ($1, 1)
			 ON CONFLICT (enterprise_code)
			 DO UPDATE SET last_number = purchase_order_sequences.last_number + 1
			 RETURNING last_number`, enterpriseCode).Scan(&o.OrderNumber); err != nil {
			return nil, fmt.Errorf("next purchase order number: %w", err)
		}
	}
	var deliveryDate pgtype.Date
	if o.DeliveryDate != nil {
		deliveryDate = pgtype.Date{Time: *o.DeliveryDate, Valid: true}
	}
	freightType := o.FreightType
	if freightType == "" {
		freightType = "SEM_FRETE"
	}
	alcada := o.AlcadaStatus
	if alcada == "" {
		alcada = "N"
	}

	for _, id := range []*int64{o.ShippingCarrierID, o.RedispatchShippingCarrierID} {
		if err := transportadora.Conferir(ctx, q, id); err != nil {
			return nil, err
		}
	}
	if err := conferirComprador(ctx, q, o.BuyerEmployeeCode, 0); err != nil {
		return nil, err
	}
	var row purchaseOrderRow
	err = q.QueryRow(ctx,
		`INSERT INTO public.purchase_orders (
			order_number, enterprise_code, status, origin, emission_date,
			delivery_date, supplier_code, payment_term_code, currency_code,
			shipping_address_code, notes, total_gross, total_net, total_discount,
			is_firm, created_by,
			price_table_code, invoice_type_code, financial_account, request_type_code, currency_date,
			freight_type, freight_value_type, freight_value_mode, freight_value, carrier_code,
			redispatch_carrier_code, redispatch_freight_type, redispatch_freight_value,
			advance_date, advance_value, incoterm_code, shipment_date, talao_number, alcada_status, shipping_carrier_id, redispatch_shipping_carrier_id, buyer_employee_code
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,
			$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38)
		RETURNING code, order_number, enterprise_code, status, origin, emission_date,
			delivery_date, supplier_code, payment_term_code, currency_code,
			shipping_address_code, notes, total_gross, total_net, total_discount,
			is_active, is_firm, created_at, updated_at, created_by,
			price_table_code, invoice_type_code, financial_account, request_type_code, currency_date,
			freight_type, freight_value_type, freight_value_mode, freight_value, carrier_code,
			redispatch_carrier_code, redispatch_freight_type, redispatch_freight_value,
			advance_date, advance_value, incoterm_code, shipment_date, talao_number, alcada_status, shipping_carrier_id, redispatch_shipping_carrier_id, buyer_employee_code`,
		o.OrderNumber, o.EnterpriseCode, string(o.Status), string(o.Origin), o.EmissionDate,
		deliveryDate, o.SupplierCode, o.PaymentTermCode, o.CurrencyCode,
		o.ShippingAddressCode, o.Notes, o.TotalGross, o.TotalNet, o.TotalDiscount,
		o.IsFirm, o.CreatedBy,
		o.PriceTableCode, o.InvoiceTypeCode, pgutil.ToPgTextFromPtr(o.FinancialAccount), o.RequestTypeCode, pgutil.ToPgDateFromPtr(o.CurrencyDate),
		freightType, pgutil.ToPgTextFromPtr(o.FreightValueType), pgutil.ToPgTextFromPtr(o.FreightValueMode), o.FreightValue, o.CarrierCode,
		o.RedispatchCarrierCode, pgutil.ToPgTextFromPtr(o.RedispatchFreightType), o.RedispatchFreightValue,
		pgutil.ToPgDateFromPtr(o.AdvanceDate), o.AdvanceValue, pgutil.ToPgTextFromPtr(o.IncotermCode), pgutil.ToPgDateFromPtr(o.ShipmentDate), pgutil.ToPgTextFromPtr(o.TalaoNumber), alcada, o.ShippingCarrierID, o.RedispatchShippingCarrierID, o.BuyerEmployeeCode,
	).Scan(
		&row.Code, &row.OrderNumber, &row.EnterpriseCode, &row.Status, &row.Origin, &row.EmissionDate,
		&row.DeliveryDate, &row.SupplierCode, &row.PaymentTermCode, &row.CurrencyCode,
		&row.ShippingAddressCode, &row.Notes, &row.TotalGross, &row.TotalNet, &row.TotalDiscount,
		&row.IsActive, &row.IsFirm, &row.CreatedAt, &row.UpdatedAt, &row.CreatedBy,
		&row.PriceTableCode, &row.InvoiceTypeCode, &row.FinancialAccount, &row.RequestTypeCode, &row.CurrencyDate,
		&row.FreightType, &row.FreightValueType, &row.FreightValueMode, &row.FreightValue, &row.CarrierCode,
		&row.RedispatchCarrierCode, &row.RedispatchFreightType, &row.RedispatchFreightValue,
		&row.AdvanceDate, &row.AdvanceValue, &row.IncotermCode, &row.ShipmentDate, &row.TalaoNumber, &row.AlcadaStatus, &row.ShippingCarrierID, &row.RedispatchShippingCarrierID, &row.BuyerEmployeeCode,
	)
	if err != nil {
		return nil, fmt.Errorf("creating purchase order: %w", err)
	}
	return rowToEntity(row), nil
}

func (r *PurchaseOrderRepositorySQLC) Update(ctx context.Context, o *entity.PurchaseOrder) (*entity.PurchaseOrder, error) {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	var deliveryDate pgtype.Date
	if o.DeliveryDate != nil {
		deliveryDate = pgtype.Date{Time: *o.DeliveryDate, Valid: true}
	}
	freightType := o.FreightType
	if freightType == "" {
		freightType = "SEM_FRETE"
	}
	alcada := o.AlcadaStatus
	if alcada == "" {
		alcada = "N"
	}
	emission := o.EmissionDate
	if emission.IsZero() {
		emission = time.Now()
	}

	// Grava a capa INTEIRA. A versão anterior só regravava parte dela e
	// RETORNAVA menos colunas ainda: o frete, a transportadora e — o que mais
	// doía — a situação de alçada nunca eram gravados, e a autorização de
	// alçada não encontrava pedido bloqueado.
	for _, id := range []*int64{o.ShippingCarrierID, o.RedispatchShippingCarrierID} {
		if err := transportadora.Conferir(ctx, r.db, id); err != nil {
			return nil, err
		}
	}
	if err := conferirComprador(ctx, r.db, o.BuyerEmployeeCode, o.Code); err != nil {
		return nil, err
	}
	var row purchaseOrderRow
	err = r.db.QueryRow(ctx,
		`UPDATE public.purchase_orders SET
			status = $2, origin = $3, delivery_date = $4, supplier_code = $5,
			payment_term_code = $6, currency_code = $7, shipping_address_code = $8,
			notes = $9, total_gross = $10, total_net = $11, total_discount = $12,
			is_firm = $13, emission_date = $15,
			price_table_code = $16, invoice_type_code = $17, financial_account = $18, request_type_code = $19, currency_date = $20,
			freight_type = $21, freight_value_type = $22, freight_value_mode = $23, freight_value = $24, carrier_code = $25,
			redispatch_carrier_code = $26, redispatch_freight_type = $27, redispatch_freight_value = $28,
			advance_date = $29, advance_value = $30, incoterm_code = $31, shipment_date = $32, talao_number = $33,
			alcada_status = $34, shipping_carrier_id = $35, redispatch_shipping_carrier_id = $36, buyer_employee_code = $37, updated_at = NOW()
		WHERE code = $1 AND enterprise_code = $14 AND is_active = true
		RETURNING `+orderColumns,
		o.Code, string(o.Status), string(o.Origin), deliveryDate, o.SupplierCode,
		o.PaymentTermCode, o.CurrencyCode, o.ShippingAddressCode,
		o.Notes, o.TotalGross, o.TotalNet, o.TotalDiscount, o.IsFirm, enterpriseCode, emission,
		o.PriceTableCode, o.InvoiceTypeCode, pgutil.ToPgTextFromPtr(o.FinancialAccount), o.RequestTypeCode, pgutil.ToPgDateFromPtr(o.CurrencyDate),
		freightType, pgutil.ToPgTextFromPtr(o.FreightValueType), pgutil.ToPgTextFromPtr(o.FreightValueMode), o.FreightValue, o.CarrierCode,
		o.RedispatchCarrierCode, pgutil.ToPgTextFromPtr(o.RedispatchFreightType), o.RedispatchFreightValue,
		pgutil.ToPgDateFromPtr(o.AdvanceDate), o.AdvanceValue, pgutil.ToPgTextFromPtr(o.IncotermCode), pgutil.ToPgDateFromPtr(o.ShipmentDate), pgutil.ToPgTextFromPtr(o.TalaoNumber),
		alcada, o.ShippingCarrierID, o.RedispatchShippingCarrierID, o.BuyerEmployeeCode,
	).Scan(row.dest()...)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("pedido de compra %d não encontrado ou inativo", o.Code))
		}
		return nil, fmt.Errorf("updating purchase order: %w", err)
	}
	result := rowToEntity(row)
	r.resolveResponsibleUser(ctx, result)
	return result, nil
}

// orderColumns é a capa completa, na ordem de purchaseOrderRow.dest.
const orderColumns = `code, order_number, enterprise_code, status, origin, emission_date,
			delivery_date, supplier_code, payment_term_code, currency_code,
			shipping_address_code, notes, total_gross, total_net, total_discount,
			is_active, is_firm, created_at, updated_at, created_by,
			price_table_code, invoice_type_code, financial_account, request_type_code, currency_date,
			freight_type, freight_value_type, freight_value_mode, freight_value, carrier_code,
			redispatch_carrier_code, redispatch_freight_type, redispatch_freight_value,
			advance_date, advance_value, incoterm_code, shipment_date, talao_number, alcada_status, shipping_carrier_id, redispatch_shipping_carrier_id, buyer_employee_code`

func (row *purchaseOrderRow) dest() []any {
	return []any{
		&row.Code, &row.OrderNumber, &row.EnterpriseCode, &row.Status, &row.Origin, &row.EmissionDate,
		&row.DeliveryDate, &row.SupplierCode, &row.PaymentTermCode, &row.CurrencyCode,
		&row.ShippingAddressCode, &row.Notes, &row.TotalGross, &row.TotalNet, &row.TotalDiscount,
		&row.IsActive, &row.IsFirm, &row.CreatedAt, &row.UpdatedAt, &row.CreatedBy,
		&row.PriceTableCode, &row.InvoiceTypeCode, &row.FinancialAccount, &row.RequestTypeCode, &row.CurrencyDate,
		&row.FreightType, &row.FreightValueType, &row.FreightValueMode, &row.FreightValue, &row.CarrierCode,
		&row.RedispatchCarrierCode, &row.RedispatchFreightType, &row.RedispatchFreightValue,
		&row.AdvanceDate, &row.AdvanceValue, &row.IncotermCode, &row.ShipmentDate, &row.TalaoNumber, &row.AlcadaStatus, &row.ShippingCarrierID, &row.RedispatchShippingCarrierID, &row.BuyerEmployeeCode,
	}
}

func (r *PurchaseOrderRepositorySQLC) GetByCode(ctx context.Context, code int64) (*entity.PurchaseOrder, error) {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	var row purchaseOrderRow
	err = r.db.QueryRow(ctx,
		`SELECT code, order_number, enterprise_code, status, origin, emission_date,
			delivery_date, supplier_code, payment_term_code, currency_code,
			shipping_address_code, notes, total_gross, total_net, total_discount,
			is_active, is_firm, created_at, updated_at, created_by,
			price_table_code, invoice_type_code, financial_account, request_type_code, currency_date,
			freight_type, freight_value_type, freight_value_mode, freight_value, carrier_code,
			redispatch_carrier_code, redispatch_freight_type, redispatch_freight_value,
			advance_date, advance_value, incoterm_code, shipment_date, talao_number, alcada_status, shipping_carrier_id, redispatch_shipping_carrier_id, buyer_employee_code
		FROM public.purchase_orders WHERE code = $1 AND enterprise_code = $2`, code, enterpriseCode,
	).Scan(
		&row.Code, &row.OrderNumber, &row.EnterpriseCode, &row.Status, &row.Origin, &row.EmissionDate,
		&row.DeliveryDate, &row.SupplierCode, &row.PaymentTermCode, &row.CurrencyCode,
		&row.ShippingAddressCode, &row.Notes, &row.TotalGross, &row.TotalNet, &row.TotalDiscount,
		&row.IsActive, &row.IsFirm, &row.CreatedAt, &row.UpdatedAt, &row.CreatedBy,
		&row.PriceTableCode, &row.InvoiceTypeCode, &row.FinancialAccount, &row.RequestTypeCode, &row.CurrencyDate,
		&row.FreightType, &row.FreightValueType, &row.FreightValueMode, &row.FreightValue, &row.CarrierCode,
		&row.RedispatchCarrierCode, &row.RedispatchFreightType, &row.RedispatchFreightValue,
		&row.AdvanceDate, &row.AdvanceValue, &row.IncotermCode, &row.ShipmentDate, &row.TalaoNumber, &row.AlcadaStatus, &row.ShippingCarrierID, &row.RedispatchShippingCarrierID, &row.BuyerEmployeeCode,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("pedido de compra %d não encontrado", code))
		}
		return nil, fmt.Errorf("fetching purchase order: %w", err)
	}
	result := rowToEntity(row)
	r.resolveResponsibleUser(ctx, result)
	return result, nil
}

func (r *PurchaseOrderRepositorySQLC) List(ctx context.Context) ([]*entity.PurchaseOrder, error) {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx,
		`SELECT `+orderColumns+`
		FROM public.purchase_orders WHERE enterprise_code = $1 AND is_active = true ORDER BY code DESC`, enterpriseCode)
	if err != nil {
		return nil, fmt.Errorf("listing purchase orders: %w", err)
	}
	defer rows.Close()

	var result []*entity.PurchaseOrder
	for rows.Next() {
		var row purchaseOrderRow
		if err := rows.Scan(row.dest()...); err != nil {
			return nil, fmt.Errorf("scanning purchase order: %w", err)
		}
		order := rowToEntity(row)
		r.resolveResponsibleUser(ctx, order)
		result = append(result, order)
	}
	return result, rows.Err()
}

func (r *PurchaseOrderRepositorySQLC) Cancel(ctx context.Context, code int64) error {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin cancel tx: %w", err)
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx,
		`UPDATE public.purchase_orders SET status = 'CANCELLED', is_active = false, updated_at = NOW()
		 WHERE code = $1 AND enterprise_code = $2 AND is_active AND status <> 'CANCELLED'`, code, enterpriseCode)
	if err != nil {
		return fmt.Errorf("cancelling purchase order %d: %w", code, err)
	}
	if tag.RowsAffected() == 0 {
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM purchase_orders WHERE code = $1 AND enterprise_code = $2)`, code, enterpriseCode).Scan(&existe); err != nil {
			return err
		}
		if existe {
			// Duplo clique: o outro cancelamento já passou (e já devolveu o saldo).
			return errorsuc.NewConflictError(fmt.Sprintf("o pedido %d já foi cancelado", code))
		}
		return pgx.ErrNoRows
	}
	// O que o pedido ia comprar volta para a requisição, na mesma transação:
	// no máximo o que cada linha reservou.
	if err := devolverReservas(ctx, tx, enterpriseCode, code, nil); err != nil {
		return err
	}
	// As linhas caem junto. Sem isto uma nota de entrada ainda ligada a uma
	// linha "aberta" do pedido cancelado dava baixa nela ao ser aprovada e
	// ressuscitava o pedido como recebido em parte.
	if _, err := tx.Exec(ctx,
		`UPDATE public.purchase_order_items SET status = 'CANCELLED', updated_at = NOW()
		 WHERE purchase_order_code = $1 AND status <> 'CANCELLED'`, code); err != nil {
		return fmt.Errorf("cancelling purchase order %d lines: %w", code, err)
	}
	// Títulos a pagar ligados ao pedido (adiantamento, título lançado à mão
	// com o pedido) caem junto; com pagamento, o cancelamento é recusado.
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id, numero_documento, UPPER(status), COALESCE(valor_pago,0), COALESCE(valor_adiantamento_abatido,0), fiscal_entry_id IS NOT NULL
		 FROM contas_pagar WHERE purchase_order_id=$1 AND enterprise_id=$2 AND is_active AND UPPER(status) <> 'CANCELADO' FOR UPDATE`, code, empresa)
	if err != nil {
		return err
	}
	var titulos []int64
	for rows.Next() {
		var id int64
		var doc, st string
		var pago, abatido decimal.Decimal
		var daNota bool
		if err := rows.Scan(&id, &doc, &st, &pago, &abatido, &daNota); err != nil {
			rows.Close()
			return err
		}
		// Título da nota de entrada é da nota: cai com o cancelamento dela.
		if daNota {
			rows.Close()
			return errorsuc.NewValidationError(fmt.Sprintf("o título %s do pedido %d veio da nota de entrada: cancele a entrada da nota, que cancela o título", doc, code))
		}
		if pago.IsPositive() || abatido.IsPositive() || st == "PAGO" {
			rows.Close()
			return errorsuc.NewValidationError(fmt.Sprintf("o título %s do pedido %d já teve pagamento: estorne o pagamento antes de cancelar o pedido", doc, code))
		}
		titulos = append(titulos, id)
	}
	rows.Close()
	if len(titulos) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE contas_pagar SET status='CANCELADO', is_active=FALSE, updated_at=NOW() WHERE id = ANY($1) AND enterprise_id=$2`, titulos, empresa); err != nil {
			return fmt.Errorf("cancelando os títulos do pedido %d: %w", code, err)
		}
	}
	return tx.Commit(ctx)
}

// UnidadeDeEstoqueDoItem é a unidade em que o item é estocado. Itens são da
// convenção enterprise_id.
func (r *PurchaseOrderRepositorySQLC) UnidadeDeEstoqueDoItem(ctx context.Context, itemCode int64) (string, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return "", err
	}
	var u string
	err = r.db.QueryRow(ctx,
		`SELECT COALESCE(it.warehouse_unit_of_measurement::text, '') FROM items it WHERE it.enterprise_id = $1 AND it.code = $2`,
		enterpriseID, itemCode).Scan(&u)
	if err == pgx.ErrNoRows {
		return "", errorsuc.NewNotFoundError(fmt.Sprintf("item %d não encontrado nesta empresa", itemCode))
	}
	if err != nil {
		return "", fmt.Errorf("unidade de estoque do item %d: %w", itemCode, err)
	}
	return u, nil
}

// AlmoxarifadoPadraoDoItem é o almoxarifado de suprimentos do cadastro do
// item (ou, sem ele, o de estoque). Itens são da convenção enterprise_id.
func (r *PurchaseOrderRepositorySQLC) AlmoxarifadoPadraoDoItem(ctx context.Context, itemCode int64) (*int64, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var id *int64
	err = r.db.QueryRow(ctx,
		`SELECT COALESCE(it.supplies_warehouse_code, it.warehouse_code)
		   FROM items it
		  WHERE it.enterprise_id = $1 AND it.code = $2
		    AND EXISTS (SELECT 1 FROM warehouse w WHERE w.id = COALESCE(it.supplies_warehouse_code, it.warehouse_code) AND w.enterprise_id = $1)`,
		enterpriseID, itemCode).Scan(&id)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("almoxarifado padrão do item %d: %w", itemCode, err)
	}
	return id, nil
}

func (r *PurchaseOrderRepositorySQLC) ListBySupplier(ctx context.Context, supplierCode int64) ([]*entity.PurchaseOrder, error) {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx,
		`SELECT `+orderColumns+`
		FROM public.purchase_orders WHERE supplier_code = $1 AND enterprise_code = $2 AND is_active = true ORDER BY code DESC`,
		supplierCode, enterpriseCode)
	if err != nil {
		return nil, fmt.Errorf("listing purchase orders by supplier: %w", err)
	}
	defer rows.Close()

	var result []*entity.PurchaseOrder
	for rows.Next() {
		var row purchaseOrderRow
		if err := rows.Scan(row.dest()...); err != nil {
			return nil, fmt.Errorf("scanning purchase order: %w", err)
		}
		order := rowToEntity(row)
		r.resolveResponsibleUser(ctx, order)
		result = append(result, order)
	}
	return result, rows.Err()
}

func (r *PurchaseOrderRepositorySQLC) ListByStatus(ctx context.Context, status entity.PurchaseOrderStatus) ([]*entity.PurchaseOrder, error) {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx,
		`SELECT `+orderColumns+`
		FROM public.purchase_orders WHERE status = $1 AND enterprise_code = $2 AND is_active = true ORDER BY code DESC`,
		string(status), enterpriseCode)
	if err != nil {
		return nil, fmt.Errorf("listing purchase orders by status: %w", err)
	}
	defer rows.Close()

	var result []*entity.PurchaseOrder
	for rows.Next() {
		var row purchaseOrderRow
		if err := rows.Scan(row.dest()...); err != nil {
			return nil, fmt.Errorf("scanning purchase order: %w", err)
		}
		order := rowToEntity(row)
		r.resolveResponsibleUser(ctx, order)
		result = append(result, order)
	}
	return result, rows.Err()
}

func (r *PurchaseOrderRepositorySQLC) CreateItem(ctx context.Context, item *entity.PurchaseOrderItem) (*entity.PurchaseOrderItem, error) {
	if _, err := r.GetByCode(ctx, item.PurchaseOrderCode); err != nil {
		return nil, err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := travarCapaAtiva(ctx, tx, item.PurchaseOrderCode); err != nil {
		return nil, err
	}
	criado, err := insertItem(ctx, tx, item)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return criado, nil
}

func insertItem(ctx context.Context, q pgQuerier, item *entity.PurchaseOrderItem) (*entity.PurchaseOrderItem, error) {
	var deliveryDate pgtype.Date
	if item.DeliveryDate != nil {
		deliveryDate = pgtype.Date{Time: *item.DeliveryDate, Valid: true}
	}

	var notes pgtype.Text
	if item.Notes != nil {
		notes = pgtype.Text{String: *item.Notes, Valid: true}
	}

	var promisedDate pgtype.Date
	if item.PromisedDate != nil {
		promisedDate = pgtype.Date{Time: *item.PromisedDate, Valid: true}
	}

	if err := reservarNaGravacao(ctx, q, item); err != nil {
		return nil, err
	}
	var result purchaseOrderItemRow
	err := q.QueryRow(ctx,
		`INSERT INTO public.purchase_order_items (
			purchase_order_code, sequence, item_code, mask, requested_qty,
			received_qty, cancelled_qty, unit_price, total_price, discount_pct,
			ipi_pct, icms_pct, status, delivery_date, notes,
			icms_st_pct, promised_date, purchase_uom, internal_uom, internal_qty, internal_price,
			tolerance_pct, cancelled_tolerance_qty, operation_type_code, invoice_type_code,
			accounting_account, cost_center_code, requester_employee_code, contract_code,
			quotation_code, utilization_type, fiscal_classification_code,
			warehouse_id, planned_order_code, demand_type, demand_code, sales_order_code,
			production_order_id, purchase_requisition_code, purchase_requisition_item_id,
			requisition_reserved_qty
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,
			$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,
			$33,$34,$35,$36,$37,$38,$39,$40,$41)
		RETURNING `+itemColumns,
		item.PurchaseOrderCode, item.Sequence, item.ItemCode, item.Mask,
		item.RequestedQty, item.ReceivedQty, item.CancelledQty,
		item.UnitPrice, item.TotalPrice, item.DiscountPct,
		item.IPIPct, item.ICMSPct, string(item.Status), deliveryDate, notes,
		item.ICMSSTPct, promisedDate, pgutil.ToPgTextFromPtr(item.PurchaseUOM), pgutil.ToPgTextFromPtr(item.InternalUOM), item.InternalQty, item.InternalPrice,
		item.TolerancePct, item.CancelledToleranceQty, item.OperationTypeCode, item.InvoiceTypeCode,
		pgutil.ToPgTextFromPtr(item.AccountingAccount), item.CostCenterCode, item.RequesterEmployeeCode, item.ContractCode,
		item.QuotationCode, pgutil.ToPgTextFromPtr(item.UtilizationType), item.FiscalClassificationCode,
		item.WarehouseID, item.PlannedOrderCode, pgutil.ToPgTextFromPtr(item.DemandType), item.DemandCode, item.SalesOrderCode,
		item.ProductionOrderID, item.PurchaseRequisitionCode, item.PurchaseRequisitionItemID,
		item.ReservadoDaRequisicao,
	).Scan(result.dest()...)
	if err != nil {
		return nil, fmt.Errorf("creating purchase order item: %w", err)
	}
	return rowItemToEntity(result), nil
}

func (r *PurchaseOrderRepositorySQLC) UpdateItem(ctx context.Context, item *entity.PurchaseOrderItem) (*entity.PurchaseOrderItem, error) {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	var deliveryDate pgtype.Date
	if item.DeliveryDate != nil {
		deliveryDate = pgtype.Date{Time: *item.DeliveryDate, Valid: true}
	}

	var notes pgtype.Text
	if item.Notes != nil {
		notes = pgtype.Text{String: *item.Notes, Valid: true}
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := travarCapaAtiva(ctx, tx, item.PurchaseOrderCode); err != nil {
		return nil, err
	}
	if err := ajustarReservaPelaQuantidade(ctx, tx, enterpriseCode, item); err != nil {
		return nil, err
	}
	// A linha que sai do pedido (pedido em digitação) devolve o que reservou da
	// requisição na mesma transação: em duas, uma falha entre elas tirava a
	// linha e deixava o saldo preso. Eliminar o saldo (linha ativa) não devolve.
	if !item.IsActive && item.PurchaseRequisitionItemID != nil {
		if err := devolverReservas(ctx, tx, enterpriseCode, item.PurchaseOrderCode, &item.Code); err != nil {
			return nil, err
		}
	}
	var result purchaseOrderItemRow
	err = tx.QueryRow(ctx,
		`UPDATE public.purchase_order_items SET
			sequence = $2, item_code = $3, mask = $4, requested_qty = $5,
			received_qty = $6, cancelled_qty = $7, unit_price = $8, total_price = $9,
			discount_pct = $10, ipi_pct = $11, icms_pct = $12, status = $13,
			delivery_date = $14, notes = $15,
			icms_st_pct = $17, promised_date = $18, purchase_uom = $19, internal_qty = $20, internal_price = $21,
			tolerance_pct = $22, invoice_type_code = $23, cost_center_code = $24, requester_employee_code = $25,
			utilization_type = $26, fiscal_classification_code = $27, warehouse_id = $28,
			is_active = $29, updated_at = NOW()
		WHERE code = $1 AND is_active = true
		  AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code=purchase_order_items.purchase_order_code AND po.enterprise_code=$16)
		RETURNING `+itemColumns,
		item.Code, item.Sequence, item.ItemCode, item.Mask,
		item.RequestedQty, item.ReceivedQty, item.CancelledQty,
		item.UnitPrice, item.TotalPrice, item.DiscountPct,
		item.IPIPct, item.ICMSPct, string(item.Status), deliveryDate, notes, enterpriseCode,
		item.ICMSSTPct, pgutil.ToPgDateFromPtr(item.PromisedDate), pgutil.ToPgTextFromPtr(item.PurchaseUOM), item.InternalQty, item.InternalPrice,
		item.TolerancePct, item.InvoiceTypeCode, item.CostCenterCode, item.RequesterEmployeeCode,
		pgutil.ToPgTextFromPtr(item.UtilizationType), item.FiscalClassificationCode, item.WarehouseID,
		item.IsActive,
	).Scan(result.dest()...)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("item %d do pedido de compra não encontrado", item.Code))
		}
		return nil, fmt.Errorf("updating purchase order item: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return rowItemToEntity(result), nil
}

// itemColumns é a linha completa, na ordem de purchaseOrderItemRow.dest.
const itemColumns = `code, purchase_order_code, sequence, item_code, mask,
			requested_qty, received_qty, cancelled_qty, unit_price, total_price,
			discount_pct, ipi_pct, icms_pct, status, delivery_date, notes,
			is_active, created_at, updated_at,
			icms_st_pct, promised_date, purchase_uom, internal_uom, internal_qty, internal_price,
			tolerance_pct, cancelled_tolerance_qty, operation_type_code, invoice_type_code,
			accounting_account, cost_center_code, requester_employee_code, contract_code,
			quotation_code, utilization_type, fiscal_classification_code,
			warehouse_id, planned_order_code, demand_type, demand_code, sales_order_code,
			production_order_id, purchase_requisition_code, purchase_requisition_item_id, invoiced_qty, requisition_reserved_qty`

func (row *purchaseOrderItemRow) dest() []any {
	return []any{
		&row.Code, &row.PurchaseOrderCode, &row.Sequence, &row.ItemCode, &row.Mask,
		&row.RequestedQty, &row.ReceivedQty, &row.CancelledQty,
		&row.UnitPrice, &row.TotalPrice, &row.DiscountPct,
		&row.IPIPct, &row.ICMSPct, &row.Status, &row.DeliveryDate,
		&row.Notes, &row.IsActive, &row.CreatedAt, &row.UpdatedAt,
		&row.ICMSSTPct, &row.PromisedDate, &row.PurchaseUOM, &row.InternalUOM, &row.InternalQty, &row.InternalPrice,
		&row.TolerancePct, &row.CancelledToleranceQty, &row.OperationTypeCode, &row.InvoiceTypeCode,
		&row.AccountingAccount, &row.CostCenterCode, &row.RequesterEmployeeCode, &row.ContractCode,
		&row.QuotationCode, &row.UtilizationType, &row.FiscalClassificationCode,
		&row.WarehouseID, &row.PlannedOrderCode, &row.DemandType, &row.DemandCode, &row.SalesOrderCode,
		&row.ProductionOrderID, &row.PurchaseRequisitionCode, &row.PurchaseRequisitionItemID, &row.InvoicedQty, &row.ReservadoDaRequisicao,
	}
}

func (r *PurchaseOrderRepositorySQLC) ListItems(ctx context.Context, purchaseOrderCode int64) ([]*entity.PurchaseOrderItem, error) {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx,
		`SELECT `+itemColumns+`
		FROM public.purchase_order_items
		WHERE purchase_order_code = $1 AND is_active = true
		  AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code=purchase_order_items.purchase_order_code AND po.enterprise_code=$2)
		ORDER BY sequence`, purchaseOrderCode, enterpriseCode)
	if err != nil {
		return nil, fmt.Errorf("listing purchase order items: %w", err)
	}
	defer rows.Close()

	var result []*entity.PurchaseOrderItem
	for rows.Next() {
		var row purchaseOrderItemRow
		if err := rows.Scan(row.dest()...); err != nil {
			return nil, fmt.Errorf("scanning purchase order item: %w", err)
		}
		result = append(result, rowItemToEntity(row))
	}
	return result, rows.Err()
}

func (r *PurchaseOrderRepositorySQLC) RegisterReceipts(ctx context.Context, purchaseOrderCode int64, receivedByItemCode map[int64]decimal.Decimal) (int, error) {
	return r.registerReceipts(ctx, purchaseOrderCode, receivedByItemCode, true, func(l receiptLineState) int64 {
		return l.itemCode
	})
}

func (r *PurchaseOrderRepositorySQLC) RegisterItemReceipts(ctx context.Context, purchaseOrderCode int64, receivedByOrderItemCode map[int64]decimal.Decimal) (int, error) {
	return r.registerReceipts(ctx, purchaseOrderCode, receivedByOrderItemCode, false, func(l receiptLineState) int64 {
		return l.code
	})
}

// TravarRecebido trava a capa e as linhas do pedido (até o fim da transação
// de quem chama) e devolve o recebido de cada linha.
func (r *PurchaseOrderRepositorySQLC) TravarRecebido(ctx context.Context, pedido int64) (map[int64]decimal.Decimal, error) {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	var situacao string
	if err := r.db.QueryRow(ctx, `SELECT status FROM purchase_orders WHERE code=$1 AND enterprise_code=$2 FOR UPDATE`,
		pedido, enterpriseCode).Scan(&situacao); err != nil {
		if err == pgx.ErrNoRows {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("pedido de compra %d não encontrado", pedido))
		}
		return nil, fmt.Errorf("travando o pedido de compra %d: %w", pedido, err)
	}
	rows, err := r.db.Query(ctx, `SELECT code, received_qty FROM public.purchase_order_items
		 WHERE purchase_order_code = $1 AND is_active
		   AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code = $1 AND po.enterprise_code = $2)
		 FOR UPDATE`, pedido, enterpriseCode)
	if err != nil {
		return nil, fmt.Errorf("travando as linhas do pedido de compra %d: %w", pedido, err)
	}
	defer rows.Close()
	recebido := map[int64]decimal.Decimal{}
	for rows.Next() {
		var code int64
		var qtd decimal.Decimal
		if err := rows.Scan(&code, &qtd); err != nil {
			return nil, err
		}
		recebido[code] = qtd
	}
	return recebido, rows.Err()
}

type receiptLineState struct {
	code      int64
	itemCode  int64
	requested decimal.Decimal
	received  decimal.Decimal
	cancelled decimal.Decimal
}

func (r *PurchaseOrderRepositorySQLC) registerReceipts(
	ctx context.Context,
	purchaseOrderCode int64,
	receivedByKey map[int64]decimal.Decimal,
	distributeByRemaining bool,
	keyForLine func(receiptLineState) int64,
) (int, error) {
	if len(receivedByKey) == 0 {
		return 0, nil
	}
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return 0, err
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin receipt tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// Guarda da invariante "só pedido aprovado recebe", com a capa travada.
	var situacao string
	if err := tx.QueryRow(ctx, `SELECT status FROM purchase_orders WHERE code=$1 AND enterprise_code=$2 FOR UPDATE`,
		purchaseOrderCode, enterpriseCode).Scan(&situacao); err != nil {
		if err == pgx.ErrNoRows {
			return 0, errorsuc.NewNotFoundError(fmt.Sprintf("pedido de compra %d não encontrado", purchaseOrderCode))
		}
		return 0, fmt.Errorf("travando pedido de compra: %w", err)
	}
	if err := entity.SituacaoAceitaRecebimento(purchaseOrderCode, entity.PurchaseOrderStatus(situacao)); err != nil {
		return 0, errorsuc.NewValidationError(err.Error())
	}

	rows, err := tx.Query(ctx,
		`SELECT code, item_code, requested_qty, received_qty, cancelled_qty
		 FROM public.purchase_order_items
		 WHERE purchase_order_code = $1 AND is_active = true AND status <> 'CANCELLED'
		   AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code=purchase_order_items.purchase_order_code AND po.enterprise_code=$2)
		 FOR UPDATE`, purchaseOrderCode, enterpriseCode)
	if err != nil {
		return 0, fmt.Errorf("loading purchase order items for receipt: %w", err)
	}

	var lines []receiptLineState
	for rows.Next() {
		var l receiptLineState
		if err := rows.Scan(&l.code, &l.itemCode, &l.requested, &l.received, &l.cancelled); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scanning purchase order line: %w", err)
		}
		lines = append(lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	eps := decimal.New(1, -4)
	matched := 0
	allReceived := len(lines) > 0
	anyReceived := false

	for _, l := range lines {
		key := keyForLine(l)
		add, ok := receivedByKey[key]
		if distributeByRemaining && add.IsPositive() {
			lineRemaining := l.requested.Sub(l.cancelled).Sub(l.received)
			if !lineRemaining.IsPositive() {
				add = decimal.Zero
			} else if add.GreaterThan(lineRemaining) {
				add = lineRemaining
			}
			receivedByKey[key] = receivedByKey[key].Sub(add)
		}
		newReceived := l.received
		if ok && add.IsPositive() {
			newReceived = l.received.Add(add)
			matched++
		}

		status := entity.PurchaseOrderItemStatusOPEN
		switch {
		case !newReceived.Add(l.cancelled).LessThan(l.requested.Sub(eps)) && newReceived.IsPositive():
			status = entity.PurchaseOrderItemStatusRECEIVED
		case newReceived.IsPositive():
			status = entity.PurchaseOrderItemStatusPARTIAL
		}
		if status != entity.PurchaseOrderItemStatusRECEIVED {
			allReceived = false
		}
		if newReceived.IsPositive() {
			anyReceived = true
		}

		if ok && add.IsPositive() {
			if _, err := tx.Exec(ctx,
				// O recebimento físico é conferência: soma no recebido e no conferido.
				`UPDATE public.purchase_order_items
				 SET received_qty = $2, conferred_qty = conferred_qty + $5, status = $3, updated_at = NOW()
				 WHERE code = $1
				   AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code=purchase_order_items.purchase_order_code AND po.enterprise_code=$4)`,
				l.code, newReceived, string(status), enterpriseCode, add); err != nil {
				return 0, fmt.Errorf("updating received qty: %w", err)
			}
		}
	}

	headerStatus := ""
	switch {
	case allReceived:
		headerStatus = string(entity.PurchaseOrderStatusRECEIVED)
	case anyReceived:
		headerStatus = string(entity.PurchaseOrderStatusPARTIAL)
	}
	if headerStatus != "" {
		if _, err := tx.Exec(ctx,
			`UPDATE public.purchase_orders SET status = $2, updated_at = NOW() WHERE code = $1 AND enterprise_code=$3`,
			purchaseOrderCode, headerStatus, enterpriseCode); err != nil {
			return 0, fmt.Errorf("updating purchase order status: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("committing receipt tx: %w", err)
	}
	return matched, nil
}

func (r *PurchaseOrderRepositorySQLC) CancelItem(ctx context.Context, itemCode int64) error {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx,
		`UPDATE public.purchase_order_items SET status = 'CANCELLED', is_active = false, updated_at = NOW()
		 WHERE code = $1
		   AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code=purchase_order_items.purchase_order_code AND po.enterprise_code=$2)`, itemCode, enterpriseCode)
	if err != nil {
		return fmt.Errorf("cancelling purchase order item %d: %w", itemCode, err)
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

type purchaseOrderRow struct {
	Code                int64
	OrderNumber         int64
	EnterpriseCode      int64
	Status              string
	Origin              string
	EmissionDate        time.Time
	DeliveryDate        pgtype.Date
	SupplierCode        *int64
	PaymentTermCode     *int64
	CurrencyCode        string
	ShippingAddressCode *int64
	Notes               pgtype.Text
	TotalGross          decimal.Decimal
	TotalNet            decimal.Decimal
	TotalDiscount       decimal.Decimal
	IsActive            bool
	IsFirm              bool
	CreatedAt           time.Time
	UpdatedAt           time.Time
	CreatedBy           [16]byte
	// extended (migration 000140)
	PriceTableCode              *int64
	InvoiceTypeCode             *int64
	FinancialAccount            pgtype.Text
	RequestTypeCode             *int64
	CurrencyDate                pgtype.Date
	FreightType                 string
	FreightValueType            pgtype.Text
	FreightValueMode            pgtype.Text
	FreightValue                decimal.Decimal
	CarrierCode                 *int64
	RedispatchCarrierCode       *int64
	RedispatchFreightType       pgtype.Text
	RedispatchFreightValue      decimal.Decimal
	AdvanceDate                 pgtype.Date
	AdvanceValue                decimal.Decimal
	IncotermCode                pgtype.Text
	ShipmentDate                pgtype.Date
	TalaoNumber                 pgtype.Text
	AlcadaStatus                string
	ShippingCarrierID           *int64
	RedispatchShippingCarrierID *int64
	BuyerEmployeeCode           *int64
}

type purchaseOrderItemRow struct {
	Code              int64
	PurchaseOrderCode int64
	Sequence          int32
	ItemCode          int64
	Mask              string
	RequestedQty      decimal.Decimal
	ReceivedQty       decimal.Decimal
	CancelledQty      decimal.Decimal
	UnitPrice         decimal.Decimal
	TotalPrice        decimal.Decimal
	DiscountPct       decimal.Decimal
	IPIPct            decimal.Decimal
	ICMSPct           decimal.Decimal
	Status            string
	DeliveryDate      pgtype.Date
	Notes             pgtype.Text
	IsActive          bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
	// extended (migration 000140)
	ICMSSTPct                 decimal.Decimal
	PromisedDate              pgtype.Date
	PurchaseUOM               pgtype.Text
	InternalUOM               pgtype.Text
	InternalQty               decimal.Decimal
	InternalPrice             decimal.Decimal
	TolerancePct              decimal.Decimal
	CancelledToleranceQty     decimal.Decimal
	OperationTypeCode         *int64
	InvoiceTypeCode           *int64
	AccountingAccount         pgtype.Text
	CostCenterCode            *int64
	RequesterEmployeeCode     *int64
	ContractCode              *int64
	QuotationCode             *int64
	UtilizationType           pgtype.Text
	FiscalClassificationCode  *int64
	WarehouseID               *int64
	PlannedOrderCode          *int64
	DemandType                pgtype.Text
	DemandCode                *int64
	SalesOrderCode            *int64
	ProductionOrderID         *int64
	PurchaseRequisitionCode   *int64
	PurchaseRequisitionItemID *int64
	InvoicedQty               decimal.Decimal
	ReservadoDaRequisicao     decimal.Decimal
}

func rowToEntity(row purchaseOrderRow) *entity.PurchaseOrder {
	e := &entity.PurchaseOrder{
		Code:                row.Code,
		OrderNumber:         row.OrderNumber,
		EnterpriseCode:      row.EnterpriseCode,
		Status:              entity.PurchaseOrderStatus(row.Status),
		Origin:              entity.PurchaseOrderOrigin(row.Origin),
		EmissionDate:        row.EmissionDate,
		SupplierCode:        row.SupplierCode,
		PaymentTermCode:     row.PaymentTermCode,
		CurrencyCode:        row.CurrencyCode,
		ShippingAddressCode: row.ShippingAddressCode,
		TotalGross:          row.TotalGross,
		TotalNet:            row.TotalNet,
		TotalDiscount:       row.TotalDiscount,
		IsActive:            row.IsActive,
		IsFirm:              row.IsFirm,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}

	if row.DeliveryDate.Valid {
		e.DeliveryDate = &row.DeliveryDate.Time
	}
	if row.Notes.Valid {
		e.Notes = &row.Notes.String
	}

	// extended fields
	e.PriceTableCode = row.PriceTableCode
	e.InvoiceTypeCode = row.InvoiceTypeCode
	e.FinancialAccount = pgutil.FromPgTextPtr(row.FinancialAccount)
	e.RequestTypeCode = row.RequestTypeCode
	e.CurrencyDate = pgutil.FromPgDateToPtr(row.CurrencyDate)
	e.FreightType = row.FreightType
	e.FreightValueType = pgutil.FromPgTextPtr(row.FreightValueType)
	e.FreightValueMode = pgutil.FromPgTextPtr(row.FreightValueMode)
	e.FreightValue = row.FreightValue
	e.CarrierCode = row.CarrierCode
	e.RedispatchCarrierCode = row.RedispatchCarrierCode
	e.RedispatchFreightType = pgutil.FromPgTextPtr(row.RedispatchFreightType)
	e.RedispatchFreightValue = row.RedispatchFreightValue
	e.AdvanceDate = pgutil.FromPgDateToPtr(row.AdvanceDate)
	e.AdvanceValue = row.AdvanceValue
	e.IncotermCode = pgutil.FromPgTextPtr(row.IncotermCode)
	e.ShipmentDate = pgutil.FromPgDateToPtr(row.ShipmentDate)
	e.TalaoNumber = pgutil.FromPgTextPtr(row.TalaoNumber)
	e.AlcadaStatus = row.AlcadaStatus
	e.ShippingCarrierID = row.ShippingCarrierID
	e.RedispatchShippingCarrierID = row.RedispatchShippingCarrierID
	e.BuyerEmployeeCode = row.BuyerEmployeeCode

	copy(e.CreatedBy[:], row.CreatedBy[:])

	return e
}

func (r *PurchaseOrderRepositorySQLC) resolveResponsibleUser(ctx context.Context, order *entity.PurchaseOrder) {
	if order == nil {
		return
	}
	if err := r.db.QueryRow(ctx, `SELECT name FROM users WHERE id=$1`, order.CreatedBy).Scan(&order.ResponsibleUserName); err != nil {
		order.ResponsibleUserName = "Usuário " + order.CreatedBy.String()
	}
}

func rowItemToEntity(row purchaseOrderItemRow) *entity.PurchaseOrderItem {
	item := &entity.PurchaseOrderItem{
		Code:              row.Code,
		PurchaseOrderCode: row.PurchaseOrderCode,
		Sequence:          int(row.Sequence),
		ItemCode:          row.ItemCode,
		Mask:              row.Mask,
		RequestedQty:      row.RequestedQty,
		ReceivedQty:       row.ReceivedQty,
		CancelledQty:      row.CancelledQty,
		UnitPrice:         row.UnitPrice,
		TotalPrice:        row.TotalPrice,
		DiscountPct:       row.DiscountPct,
		IPIPct:            row.IPIPct,
		ICMSPct:           row.ICMSPct,
		Status:            entity.PurchaseOrderItemStatus(row.Status),
		IsActive:          row.IsActive,
		CreatedAt:         row.CreatedAt,
		UpdatedAt:         row.UpdatedAt,
	}

	if row.DeliveryDate.Valid {
		item.DeliveryDate = &row.DeliveryDate.Time
	}
	if row.Notes.Valid {
		item.Notes = &row.Notes.String
	}

	// extended fields
	item.ICMSSTPct = row.ICMSSTPct
	item.PromisedDate = pgutil.FromPgDateToPtr(row.PromisedDate)
	item.PurchaseUOM = pgutil.FromPgTextPtr(row.PurchaseUOM)
	item.InternalUOM = pgutil.FromPgTextPtr(row.InternalUOM)
	item.InternalQty = row.InternalQty
	item.InternalPrice = row.InternalPrice
	item.TolerancePct = row.TolerancePct
	item.CancelledToleranceQty = row.CancelledToleranceQty
	item.OperationTypeCode = row.OperationTypeCode
	item.InvoiceTypeCode = row.InvoiceTypeCode
	item.AccountingAccount = pgutil.FromPgTextPtr(row.AccountingAccount)
	item.CostCenterCode = row.CostCenterCode
	item.RequesterEmployeeCode = row.RequesterEmployeeCode
	item.ContractCode = row.ContractCode
	item.QuotationCode = row.QuotationCode
	item.UtilizationType = pgutil.FromPgTextPtr(row.UtilizationType)
	item.FiscalClassificationCode = row.FiscalClassificationCode
	item.WarehouseID = row.WarehouseID
	item.PlannedOrderCode = row.PlannedOrderCode
	item.DemandType = pgutil.FromPgTextPtr(row.DemandType)
	item.DemandCode = row.DemandCode
	item.SalesOrderCode = row.SalesOrderCode
	item.ProductionOrderID = row.ProductionOrderID
	item.PurchaseRequisitionCode = row.PurchaseRequisitionCode
	item.PurchaseRequisitionItemID = row.PurchaseRequisitionItemID
	item.InvoicedQty = row.InvoicedQty
	item.ReservadoDaRequisicao = row.ReservadoDaRequisicao

	return item
}

// RegraDeRecebimento lê o que o cadastro do item define para o recebimento.
func (r *PurchaseOrderRepositorySQLC) RegraDeRecebimento(ctx context.Context, itemCode int64) (purchase_order_uc.RegraDoItem, error) {
	var regra purchase_order_uc.RegraDoItem
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return regra, err
	}
	err = r.db.QueryRow(ctx, `SELECT COALESCE(NULLIF(TRIM(business_code), ''), code::text), supplies_receipt_routing, supplies_over_delivery_tolerance_pct, supplies_under_delivery_tolerance_pct,
			warehouse_shelf_life_days, warehouse_min_remaining_life_days, supplies_receiving_checklist, supplies_requires_certificate
		  FROM items WHERE code = $1 AND enterprise_id = $2`, itemCode, empresa).
		Scan(&regra.Codigo, &regra.Roteiro, &regra.ToleranciaExcessoPct, &regra.ToleranciaFaltaPct, &regra.ValidadeDias, &regra.VidaMinimaDias, &regra.ExigeChecklist, &regra.ExigeCertificado)
	if errors.Is(err, pgx.ErrNoRows) {
		return regra, nil
	}
	if err != nil {
		return regra, fmt.Errorf("lendo as regras de recebimento do item %d: %w", itemCode, err)
	}
	return regra, nil
}

// EncerrarSaldoPorTolerancia cancela o saldo das linhas. O recebimento que vem em
// seguida conta esse cancelado e fecha a linha e o pedido.
func (r *PurchaseOrderRepositorySQLC) EncerrarSaldoPorTolerancia(ctx context.Context, pedido int64, porLinha map[int64]decimal.Decimal) error {
	enterpriseCode, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	for linha, q := range porLinha {
		if _, err := r.db.Exec(ctx, `UPDATE public.purchase_order_items SET cancelled_qty = cancelled_qty + $3, updated_at = NOW()
			 WHERE code = $1 AND purchase_order_code = $2
			   AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code = $2 AND po.enterprise_code = $4)`, linha, pedido, q, enterpriseCode); err != nil {
			return fmt.Errorf("encerrando a linha %d pela tolerância: %w", linha, err)
		}
	}
	return nil
}

// ClassificacaoFiscalDoItem é a classificação de compra do cadastro do item (a
// de venda quando a de compra está vazia), só quando é desta empresa e está
// ativa. nil quando o item não tem nenhuma.
func (r *PurchaseOrderRepositorySQLC) ClassificacaoFiscalDoItem(ctx context.Context, itemCode int64) (*int64, error) {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var code *int64
	err = r.db.QueryRow(ctx,
		`SELECT fc.code
		   FROM items it
		   JOIN fiscal_classifications fc
		     ON fc.enterprise_id = $1
		    AND fc.code::text = COALESCE(NULLIF(btrim(it.accounting_purchase_fiscal_classification_code), ''), NULLIF(btrim(it.accounting_sale_fiscal_classification_code), ''))
		    AND COALESCE(fc.is_active, TRUE)
		  WHERE it.enterprise_id = $1 AND it.code = $2`,
		enterpriseID, itemCode).Scan(&code)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lendo a classificação fiscal do item %d: %w", itemCode, err)
	}
	return code, nil
}

// conferirComprador: o comprador é funcionário desta empresa (employees é por
// enterprise_id; o pedido de compra, por enterprise_code) e está ativo — o
// comprador já gravado no pedido (código do pedido > 0) passa mesmo desligado: ele sai
// pela passagem de pendências do desligamento.
func conferirComprador(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, code *int64, pedido int64) error {
	if code == nil {
		return nil
	}
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	empresaCode, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	var aceito bool
	err = q.QueryRow(ctx, `SELECT e.situation = 'ACTIVE' OR EXISTS (SELECT 1 FROM purchase_orders p WHERE p.code = $3 AND p.enterprise_code = $4 AND p.buyer_employee_code = e.code)
		  FROM employees e WHERE e.code = $1 AND e.enterprise_id = $2`, *code, empresa, pedido, empresaCode).Scan(&aceito)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewValidationError(fmt.Sprintf("comprador %d não é funcionário desta empresa", *code))
	}
	if err != nil {
		return err
	}
	if !aceito {
		return errorsuc.NewValidationError(fmt.Sprintf("o comprador %d está desligado: escolha um funcionário ativo", *code))
	}
	return nil
}

// RegistrarLinhaDaEntrada guarda a linha do pedido que a entrada recebeu (o
// movimento de estoque não tem a coluna). A empresa vem da sessão; o gatilho
// confere que a entrada e a linha são do mesmo pedido e da mesma empresa.
func (r *PurchaseOrderRepositorySQLC) RegistrarLinhaDaEntrada(ctx context.Context, movimento, linha int64) error {
	enterpriseID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err := r.db.Exec(ctx, `INSERT INTO purchase_receipt_lines (stock_movement_id, purchase_order_item_code, enterprise_id)
		VALUES ($1, $2, $3)`, movimento, linha, enterpriseID); err != nil {
		return fmt.Errorf("gravando a linha %d do recebimento: %w", linha, err)
	}
	return nil
}

// travarCapaAtiva segura a capa do pedido (FOR SHARE) até o fim da transação
// e recusa mexer em linha de pedido cancelado: a tela aberta antes do
// cancelamento ressuscitava a linha e tirava saldo da requisição para um
// pedido que não compra mais. O cancelamento espera esta transação.
func travarCapaAtiva(ctx context.Context, tx pgx.Tx, pedido int64) error {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	var ativo bool
	err = tx.QueryRow(ctx, `SELECT is_active AND status <> 'CANCELLED' FROM purchase_orders
		WHERE code = $1 AND enterprise_code = $2 FOR SHARE`, pedido, empresa).Scan(&ativo)
	if errors.Is(err, pgx.ErrNoRows) {
		return errorsuc.NewNotFoundError(fmt.Sprintf("pedido de compra %d não encontrado", pedido))
	}
	if err != nil {
		return err
	}
	if !ativo {
		return errorsuc.NewConflictError(fmt.Sprintf("o pedido %d foi cancelado: atualize a tela", pedido))
	}
	return nil
}
