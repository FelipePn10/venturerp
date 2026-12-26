package fiscal

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// AbrirAvisoDaNota abre o aviso de recebimento previsto pela nota do
// fornecedor importada: uma linha por linha de pedido da nota (o que
// movimenta estoque), com a quantidade da nota convertida para a unidade do
// pedido. Se já há aviso desta nota, devolve ele (com as linhas que a
// conciliação ligou depois); se há aviso aberto à mão
// para o mesmo pedido, ainda agendado e sem nota, a nota se junta a ele (as
// linhas que ele não tinha entram). Tudo da empresa da nota.
func (r *FiscalRepositoryPG) AbrirAvisoDaNota(ctx context.Context, entryID int64) (*repository.AvisoDaNota, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	empresaCode, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var fornecedor *int64
	var numero int64
	var chave *string
	err = tx.QueryRow(ctx, `SELECT supplier_code, numero_nf, NULLIF(chave_acesso, '') FROM fiscal_entries
		WHERE id=$1 AND enterprise_id=$2 AND status <> 'CANCELLED' FOR UPDATE`, entryID, empresa).Scan(&fornecedor, &numero, &chave)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("nota fiscal de entrada %d não encontrada", entryID))
	}
	if err != nil {
		return nil, err
	}
	if fornecedor == nil {
		return nil, nil
	}

	type linha struct {
		codigo, item, pedido int64
		mascara, unidade     string
		qtd                  decimal.Decimal
	}
	rows, err := tx.Query(ctx, `
		SELECT poi.code, poi.item_code, poi.purchase_order_code, COALESCE(poi.mask, ''), COALESCE(poi.purchase_uom::text, i.warehouse_unit_of_measurement::text, ''),
		       SUM(COALESCE(fi.quantidade_estoque, fi.quantity)) /
		       CASE WHEN COALESCE(poi.internal_qty, 0) > 0 AND poi.requested_qty > 0 THEN poi.internal_qty / poi.requested_qty ELSE 1 END
		  FROM fiscal_entry_items fi
		  JOIN purchase_order_items poi ON poi.code = fi.purchase_order_item_code
		  JOIN purchase_orders po ON po.code = poi.purchase_order_code AND po.enterprise_code = $2 AND po.supplier_code = $3
		  LEFT JOIN items i ON i.code = poi.item_code AND i.enterprise_id = $4
		 WHERE fi.fiscal_entry_id = $1 AND fi.movimenta_estoque
		 GROUP BY poi.code, poi.item_code, poi.purchase_order_code, poi.mask, poi.purchase_uom, i.warehouse_unit_of_measurement, poi.internal_qty, poi.requested_qty
		 ORDER BY poi.purchase_order_code, poi.code`, entryID, empresaCode, *fornecedor, empresa)
	if err != nil {
		return nil, fmt.Errorf("lendo as linhas de pedido da nota: %w", err)
	}
	var linhas []linha
	pedidos := map[int64]bool{}
	for rows.Next() {
		var l linha
		if err := rows.Scan(&l.codigo, &l.item, &l.pedido, &l.mascara, &l.unidade, &l.qtd); err != nil {
			rows.Close()
			return nil, err
		}
		linhas = append(linhas, l)
		pedidos[l.pedido] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(linhas) == 0 {
		return nil, nil
	}
	var pedido *int64
	if len(pedidos) == 1 {
		pedido = &linhas[0].pedido
	}

	out := &repository.AvisoDaNota{}
	// Já há aviso desta nota (importar de novo não duplica).
	err = tx.QueryRow(ctx, `SELECT id, notice_number FROM receiving_notices
		WHERE enterprise_code=$1 AND status <> 'CANCELLED' AND (fiscal_entry_id=$2 OR ($3::varchar IS NOT NULL AND chave_nfe=$3::varchar))
		ORDER BY id LIMIT 1`, empresaCode, entryID, chave).Scan(&out.ID, &out.Numero)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	// Aviso aberto à mão para o mesmo pedido, ainda agendado e sem nota.
	if out.ID == 0 && pedido != nil {
		err = tx.QueryRow(ctx, `SELECT id, notice_number FROM receiving_notices
			WHERE enterprise_code=$1 AND purchase_order_code=$2 AND status='SCHEDULED' AND fiscal_entry_id IS NULL AND chave_nfe IS NULL
			ORDER BY id LIMIT 1 FOR UPDATE`, empresaCode, *pedido).Scan(&out.ID, &out.Numero)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			if _, err := tx.Exec(ctx, `UPDATE receiving_notices SET fiscal_entry_id=$3, chave_nfe=$4, invoice_number=COALESCE(invoice_number, $5), updated_at=now()
				WHERE id=$1 AND enterprise_code=$2`, out.ID, empresaCode, entryID, chave, fmt.Sprint(numero)); err != nil {
				return nil, fmt.Errorf("juntando a nota ao aviso %d: %w", out.Numero, err)
			}
		}
	}
	if out.ID == 0 {
		out.Novo = true
		nota := fmt.Sprintf("Aberto pela NF-e %d do fornecedor: registre a chegada no recebimento", numero)
		if err := tx.QueryRow(ctx, `INSERT INTO receiving_notices
				(enterprise_code, supplier_code, purchase_order_code, status, invoice_number, blocked, notes, origem, chave_nfe, fiscal_entry_id,
				 created_by, shipping_carrier_id)
			SELECT $1, $2, $3, 'SCHEDULED', $4, FALSE, $5, 'NFE', $6, $7, fe.created_by,
			       (SELECT po.shipping_carrier_id FROM purchase_orders po WHERE po.code = $3 AND po.enterprise_code = $1)
			  FROM fiscal_entries fe WHERE fe.id = $7 AND fe.enterprise_id = $8
			RETURNING id, notice_number`,
			empresaCode, *fornecedor, pedido, fmt.Sprint(numero), nota, chave, entryID, empresa).Scan(&out.ID, &out.Numero); err != nil {
			return nil, fmt.Errorf("abrindo o aviso de recebimento da nota: %w", err)
		}
	}
	for _, l := range linhas {
		if _, err := tx.Exec(ctx, `INSERT INTO receiving_notice_items (notice_id, purchase_order_item_code, item_code, mask, expected_qty, received_qty, unit)
			SELECT $1, $2, $3, $4, $5, 0, NULLIF($6, '')
			 WHERE NOT EXISTS (SELECT 1 FROM receiving_notice_items WHERE notice_id = $1 AND purchase_order_item_code = $2)`,
			out.ID, l.codigo, l.item, l.mascara, l.qtd.Round(6), l.unidade); err != nil {
			return nil, fmt.Errorf("gravando a linha %d no aviso: %w", l.codigo, err)
		}
	}
	return out, tx.Commit(ctx)
}
