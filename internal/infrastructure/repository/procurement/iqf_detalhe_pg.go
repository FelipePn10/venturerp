package procurement

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/procurement/iqf"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

func dec(n decimal.NullDecimal) *decimal.Decimal {
	if !n.Valid {
		return nil
	}
	v := n.Decimal
	return &v
}

func registro(nome *string, em *time.Time) *iqf.Registro {
	if em == nil {
		return nil
	}
	r := &iqf.Registro{Em: *em}
	if nome != nil {
		r.Usuario = *nome
	}
	return r
}

// Detalhe lê o recebimento da empresa pela chave do evento.
func (r *IQFRepository) Detalhe(ctx context.Context, chave string) (*iqf.Detalhe, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tipo, a, b, ok := chaveDoRecebimento(chave)
	if !ok {
		return nil, iqf.ErrRecebimentoNaoEncontrado
	}
	d := &iqf.Detalhe{Chave: chave}
	switch tipo {
	case "NF":
		err = r.detalheDaNota(ctx, empresa, a, d)
	case "PC":
		err = r.detalheDoPedido(ctx, empresa, a, b, d)
	case "DV":
		err = r.detalheDaDivergencia(ctx, empresa, a, d)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, iqf.ErrRecebimentoNaoEncontrado
	}
	if err != nil {
		return nil, err
	}
	if d.Trilha, err = r.trilha(ctx, empresa, chave); err != nil {
		return nil, err
	}
	return d, nil
}

func (r *IQFRepository) detalheDaNota(ctx context.Context, empresa, id int64, d *iqf.Detalhe) error {
	d.Tipo = iqf.TipoNota
	var pedido *int64
	var pedidoNum *int64
	var criadoPor, aprovadoPor *string
	var criadoEm time.Time
	var aprovadoEm *time.Time
	var emissao *time.Time
	err := r.pool.QueryRow(ctx, `
		SELECT fe.id, fe.supplier_code, fe.numero_nf, COALESCE(fe.serie, ''), COALESCE(fe.modelo, ''),
		       COALESCE(fe.chave_acesso, ''), fe.data_emissao, fe.data_entrada, COALESCE(fe.valor_total, 0),
		       (fe.xml_content IS NOT NULL OR NULLIF(fe.xml_path, '') IS NOT NULL),
		       fe.purchase_order_code, po.order_number,
		       fe.created_at, uc.name, fe.approved_at, ua.name
		  FROM fiscal_entries fe
		  LEFT JOIN enterprise e ON e.id = fe.enterprise_id
		  LEFT JOIN purchase_orders po ON po.code = fe.purchase_order_code AND po.enterprise_code = e.code
		  LEFT JOIN users uc ON uc.id = fe.created_by
		  LEFT JOIN users ua ON ua.id = fe.approved_by
		 WHERE fe.id = $2 AND fe.enterprise_id = $1 AND fe.supplier_code IS NOT NULL
		   AND fe.status IN ('APPROVED', 'WRITTEN_OFF')`, empresa, id).Scan(
		&d.FiscalEntryID, &d.SupplierCode, &d.NumeroNF, &d.Serie, &d.Modelo, &d.ChaveAcesso, &emissao, &d.Data, &d.Valor,
		&d.TemXML, &pedido, &pedidoNum, &criadoEm, &criadoPor, &aprovadoEm, &aprovadoPor)
	if err != nil {
		return err
	}
	d.Emissao = emissao
	d.Lancamento = *registro(criadoPor, &criadoEm)
	d.Aprovacao = registro(aprovadoPor, aprovadoEm)
	if pedido != nil {
		d.PedidoCode = *pedido
	}
	if pedidoNum != nil {
		d.PedidoNumero = strconv.FormatInt(*pedidoNum, 10)
	}

	rows, err := r.pool.Query(ctx, `
		SELECT COALESCE(i.item_code, 0), COALESCE(NULLIF(it.name, ''), i.description, ''), COALESCE(sm.mask, poi.mask, ''),
		       i.quantity, COALESCE(i.uom, ''), i.unit_price, COALESCE(i.qtd_recebida_antes, 0),
		       COALESCE(poi.code, 0), poi.requested_qty - COALESCE(poi.cancelled_qty, 0), COALESCE(poi.purchase_uom, ''),
		       poi.unit_price, COALESCE(poi.promised_date, poi.delivery_date, po.delivery_date), COALESCE(poi.tolerance_pct, 0),
		       COALESCE(sm.lot, ''), COALESCE(sl.certificate, ''), COALESCE(it.supplies_requires_certificate, FALSE),
		       COALESCE(sm.warehouse_id, i.warehouse_id, 0)
		  FROM fiscal_entry_items i
		  LEFT JOIN items it ON it.code = i.item_code
		  LEFT JOIN stock_movements sm ON sm.id = i.stock_movement_id AND sm.enterprise_id = $1
		  LEFT JOIN LATERAL (SELECT l.certificate FROM stock_lots l
		         WHERE l.enterprise_id = $1 AND l.item_code = sm.item_code AND l.lot = sm.lot
		           AND COALESCE(l.mask, '') = COALESCE(sm.mask, '') LIMIT 1) sl ON TRUE
		  LEFT JOIN purchase_order_items poi ON poi.code = i.purchase_order_item_code
		  LEFT JOIN purchase_orders po ON po.code = poi.purchase_order_code
		 WHERE i.fiscal_entry_id = $2
		 ORDER BY i.sequence, i.id`, empresa, id)
	if err != nil {
		return fmt.Errorf("lendo os itens da nota: %w", err)
	}
	for rows.Next() {
		var it iqf.ItemRecebido
		var preco, qtdPedida, precoPedido decimal.NullDecimal
		if err := rows.Scan(&it.ItemCode, &it.Descricao, &it.Mascara, &it.Quantidade, &it.Unidade, &preco, &it.RecebidoAntes,
			&it.PedidoLinha, &qtdPedida, &it.UnidadePedido, &precoPedido, &it.Prometida, &it.ToleranciaPct,
			&it.Lote, &it.Certificado, &it.ExigeCertificado, &it.Almoxarifado); err != nil {
			rows.Close()
			return err
		}
		it.PrecoNota, it.QtdPedida, it.PrecoPedido = dec(preco), dec(qtdPedida), dec(precoPedido)
		if it.PedidoLinha == 0 {
			it.QtdPedida, it.PrecoPedido = nil, nil
		}
		d.Itens = append(d.Itens, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	d.Inspecoes, err = r.inspecoes(ctx, empresa, `l.fiscal_entry_code = $2`, id)
	return err
}

func (r *IQFRepository) detalheDoPedido(ctx context.Context, empresa, pedido, micros int64, d *iqf.Detalhe) error {
	d.Tipo = iqf.TipoRecebimento
	var criadoPor *string
	var criadoEm time.Time
	var numero int64
	err := r.pool.QueryRow(ctx, `
		WITH fuso AS (SELECT COALESCE((SELECT timezone FROM enterprise_notification_settings WHERE enterprise_id = $1),
		                              'America/Sao_Paulo') AS tz)
		SELECT po.code, COALESCE(po.order_number, po.code), po.supplier_code,
		       MIN(COALESCE(sm.movement_date, (sm.created_at AT TIME ZONE fuso.tz)::date)),
		       COALESCE(SUM(sm.total_price), 0), MIN(sm.created_at), MIN(u.name)
		  FROM stock_movements sm
		  CROSS JOIN fuso
		  JOIN enterprise e ON e.id = sm.enterprise_id
		  JOIN purchase_orders po ON po.code = sm.reference_code AND po.enterprise_code = e.code
		  LEFT JOIN users u ON u.id = sm.created_by
		 WHERE sm.enterprise_id = $1 AND sm.reference_type = 'PURCHASE_ORDER' AND sm.movement_type = 'IN'
		   AND sm.reversed_by_movement_id IS NULL
		   AND po.code = $2 AND (extract(epoch FROM sm.created_at) * 1000000)::bigint = $3
		 GROUP BY po.code, po.order_number, po.supplier_code`, empresa, pedido, micros).Scan(
		&d.PedidoCode, &numero, &d.SupplierCode, &d.Data, &d.Valor, &criadoEm, &criadoPor)
	if err != nil {
		return err
	}
	d.PedidoNumero = strconv.FormatInt(numero, 10)
	d.Lancamento = *registro(criadoPor, &criadoEm)

	// O que chegou (sm.quantity) está na unidade de estoque; o pedido da linha
	// vai convertido para ela (interna/pedida), para comparar o igual com o igual.
	rows, err := r.pool.Query(ctx, `
		SELECT sm.item_code, COALESCE(it.name, ''), COALESCE(sm.mask, ''), sm.quantity, COALESCE(NULLIF(poi.internal_uom, ''), poi.purchase_uom, ''),
		       COALESCE(poi.code, 0),
		       (poi.requested_qty - COALESCE(poi.cancelled_qty, 0))
		         * CASE WHEN COALESCE(poi.internal_qty, 0) > 0 AND poi.requested_qty > 0 THEN poi.internal_qty / poi.requested_qty ELSE 1 END,
		       COALESCE(NULLIF(poi.internal_uom, ''), poi.purchase_uom, ''),
		       poi.unit_price, COALESCE(poi.promised_date, poi.delivery_date, po.delivery_date), COALESCE(poi.tolerance_pct, 0),
		       COALESCE(sm.lot, ''), COALESCE(sl.certificate, ''), COALESCE(it.supplies_requires_certificate, FALSE),
		       COALESCE(sm.warehouse_id, 0),
		       rl.stock_movement_id IS NULL AND (SELECT count(*) FROM purchase_order_items x
		              WHERE x.purchase_order_code = po.code AND x.item_code = sm.item_code
		                AND COALESCE(x.mask, '') = COALESCE(sm.mask, '')) > 1
		  FROM stock_movements sm
		  JOIN enterprise e ON e.id = sm.enterprise_id
		  JOIN purchase_orders po ON po.code = sm.reference_code AND po.enterprise_code = e.code
		  LEFT JOIN items it ON it.code = sm.item_code
		  LEFT JOIN purchase_receipt_lines rl ON rl.stock_movement_id = sm.id
		  LEFT JOIN LATERAL (SELECT poi.* FROM purchase_order_items poi
		         WHERE poi.purchase_order_code = po.code
		           AND (poi.code = rl.purchase_order_item_code
		                OR (rl.stock_movement_id IS NULL AND poi.item_code = sm.item_code
		                    AND COALESCE(poi.mask, '') = COALESCE(sm.mask, '') AND poi.is_active))
		         ORDER BY poi.sequence LIMIT 1) poi ON TRUE
		  LEFT JOIN LATERAL (SELECT l.certificate FROM stock_lots l
		         WHERE l.enterprise_id = $1 AND l.item_code = sm.item_code AND l.lot = sm.lot
		           AND COALESCE(l.mask, '') = COALESCE(sm.mask, '') LIMIT 1) sl ON TRUE
		 WHERE sm.enterprise_id = $1 AND sm.reference_type = 'PURCHASE_ORDER' AND sm.movement_type = 'IN'
		   AND sm.reversed_by_movement_id IS NULL
		   AND po.code = $2 AND (extract(epoch FROM sm.created_at) * 1000000)::bigint = $3
		 ORDER BY sm.id`, empresa, pedido, micros)
	if err != nil {
		return fmt.Errorf("lendo os itens do recebimento: %w", err)
	}
	for rows.Next() {
		var it iqf.ItemRecebido
		var qtdPedida, precoPedido decimal.NullDecimal
		if err := rows.Scan(&it.ItemCode, &it.Descricao, &it.Mascara, &it.Quantidade, &it.Unidade,
			&it.PedidoLinha, &qtdPedida, &it.UnidadePedido, &precoPedido, &it.Prometida, &it.ToleranciaPct,
			&it.Lote, &it.Certificado, &it.ExigeCertificado, &it.Almoxarifado, &it.LinhaPresumida); err != nil {
			rows.Close()
			return err
		}
		it.QtdPedida, it.PrecoPedido = dec(qtdPedida), dec(precoPedido)
		d.Itens = append(d.Itens, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// O lote de inspeção do recebimento pelo pedido é o aberto depois dele e
	// antes do recebimento seguinte do mesmo pedido (a regra do IQF).
	d.Inspecoes, err = r.inspecoes(ctx, empresa, `l.fiscal_entry_code IS NULL AND l.purchase_order_code = $2
		AND l.origem = 'RECEBIMENTO' AND l.created_at >= $3
		AND NOT EXISTS (SELECT 1 FROM stock_movements s2
		                 WHERE s2.enterprise_id = $1 AND s2.reference_type = 'PURCHASE_ORDER' AND s2.movement_type = 'IN'
		                   AND s2.reference_code = $2 AND s2.reversed_by_movement_id IS NULL
		                   AND s2.created_at > $3 AND s2.created_at <= l.created_at)`, pedido, criadoEm)
	return err
}

func (r *IQFRepository) detalheDaDivergencia(ctx context.Context, empresa, id int64, d *iqf.Detalhe) error {
	d.Tipo = iqf.TipoDivergencia
	dv := &iqf.DivergenciaDaDoca{}
	var pedido, pedidoNum, fornecedor, aviso *int64
	var criadoPor *string
	var criadoEm time.Time
	var esperada, real, precoEsp, precoReal decimal.NullDecimal
	err := r.pool.QueryRow(ctx, `
		WITH fuso AS (SELECT COALESCE((SELECT timezone FROM enterprise_notification_settings WHERE enterprise_id = $1),
		                              'America/Sao_Paulo') AS tz)
		SELECT dv.supplier_code, (dv.created_at AT TIME ZONE fuso.tz)::date, dv.purchase_order_code, po.order_number,
		       n.notice_number, dv.divergence_type, COALESCE(dv.item_code, 0), COALESCE(it.name, ''),
		       dv.expected_qty, dv.actual_qty, dv.expected_price, dv.actual_price,
		       COALESCE(dv.resolution, ''), dv.resolved_at, COALESCE(dv.notes, ''), dv.created_at, u.name
		  FROM receiving_divergences dv
		  CROSS JOIN fuso
		  JOIN enterprise e ON e.code = dv.enterprise_code AND e.id = $1
		  LEFT JOIN receiving_notices n ON n.id = dv.notice_id AND n.enterprise_code = dv.enterprise_code
		  LEFT JOIN purchase_orders po ON po.code = dv.purchase_order_code AND po.enterprise_code = dv.enterprise_code
		  LEFT JOIN items it ON it.code = dv.item_code
		  LEFT JOIN users u ON u.id = dv.created_by
		 WHERE dv.id = $2 AND dv.affects_supplier_score`, empresa, id).Scan(
		&fornecedor, &d.Data, &pedido, &pedidoNum, &aviso, &dv.Tipo, &dv.ItemCode, &dv.Descricao,
		&esperada, &real, &precoEsp, &precoReal, &dv.Resolucao, &dv.ResolvidaEm, &dv.Observacao, &criadoEm, &criadoPor)
	if err != nil {
		return err
	}
	if fornecedor == nil {
		return pgx.ErrNoRows
	}
	d.SupplierCode = *fornecedor
	if pedido != nil {
		d.PedidoCode = *pedido
	}
	if pedidoNum != nil {
		d.PedidoNumero = strconv.FormatInt(*pedidoNum, 10)
	}
	if aviso != nil {
		dv.Aviso = strconv.FormatInt(*aviso, 10)
	}
	dv.Esperada, dv.Real, dv.PrecoEsperado, dv.PrecoReal = dec(esperada), dec(real), dec(precoEsp), dec(precoReal)
	d.Divergencia = dv
	d.Lancamento = *registro(criadoPor, &criadoEm)
	return nil
}

// inspecoes: os lotes de inspeção (não cancelados) que o filtro liga ao
// recebimento, com a decisão; $1 é a empresa.
func (r *IQFRepository) inspecoes(ctx context.Context, empresa int64, filtro string, args ...any) ([]iqf.InspecaoDoRecebimento, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT l.numero::text, l.status, COALESCE(l.item_code, 0), COALESCE(l.lote, ''), COALESCE(l.quantidade, 0),
		       COALESCE(emp.name, ''), COALESCE(d.decisao, ''),
		       COALESCE(d.qtd_aceita, 0), COALESCE(d.qtd_retrabalho, 0), COALESCE(d.qtd_rejeitada, 0), COALESCE(d.qtd_sucata, 0),
		       d.aceito_amostragem, d.afeta_iqf, COALESCE(d.motivo, ''), d.decided_at, ud.name
		  FROM quality_inspection_lots l
		  LEFT JOIN quality_lot_decisions d ON d.lot_id = l.id AND d.enterprise_id = l.enterprise_id
		  LEFT JOIN employees emp ON emp.id = l.inspector_employee_id AND emp.enterprise_id = l.enterprise_id
		  LEFT JOIN users ud ON ud.id = d.decided_by
		 WHERE l.enterprise_id = $1 AND l.status <> 'CANCELADO' AND `+filtro+`
		 ORDER BY l.created_at, l.id`, append([]any{empresa}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("lendo a inspeção do recebimento: %w", err)
	}
	defer rows.Close()
	var out []iqf.InspecaoDoRecebimento
	for rows.Next() {
		var in iqf.InspecaoDoRecebimento
		var decididaEm *time.Time
		var decididaPor *string
		if err := rows.Scan(&in.Numero, &in.Situacao, &in.ItemCode, &in.Lote, &in.Quantidade, &in.Inspetor, &in.Decisao,
			&in.Aceita, &in.Retrabalho, &in.Rejeitada, &in.Sucata, &in.Amostragem, &in.AfetaIQF, &in.Motivo,
			&decididaEm, &decididaPor); err != nil {
			return nil, err
		}
		in.DecididaPor = registro(decididaPor, decididaEm)
		out = append(out, in)
	}
	return out, rows.Err()
}

func (r *IQFRepository) trilha(ctx context.Context, empresa int64, chave string) ([]iqf.EventoDaTrilha, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT g.acao, COALESCE(g.criterio, ''), g.nota, COALESCE(g.motivo, ''), g.embalagem, g.identificacao,
		       g.agendamento, COALESCE(u.name, ''), g.created_at
		  FROM supplier_receipt_evaluation_log g
		  LEFT JOIN users u ON u.id = g.created_by
		 WHERE g.enterprise_id = $1 AND g.recebimento = $2
		 ORDER BY g.created_at, g.id`, empresa, chave)
	if err != nil {
		return nil, fmt.Errorf("lendo a trilha da avaliação: %w", err)
	}
	defer rows.Close()
	var out []iqf.EventoDaTrilha
	for rows.Next() {
		var e iqf.EventoDaTrilha
		var nota decimal.NullDecimal
		if err := rows.Scan(&e.Acao, &e.Criterio, &nota, &e.Motivo, &e.Embalagem, &e.Identificacao, &e.Agendamento,
			&e.Usuario, &e.Em); err != nil {
			return nil, err
		}
		e.Nota = dec(nota)
		out = append(out, e)
	}
	return out, rows.Err()
}
