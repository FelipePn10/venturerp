package purchase_order

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	poentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// SituacaoParaConferir: por linha ativa do pedido desta empresa, o saldo a
// chegar e o que a nota de entrada lançou sem conferência da doca.
func (r *PurchaseOrderRepositorySQLC) SituacaoParaConferir(ctx context.Context, pedido int64) (map[int64]poentity.SituacaoDaLinha, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT poi.code,
		       GREATEST(poi.requested_qty - poi.received_qty - poi.cancelled_qty, 0),
		       GREATEST(poi.received_qty - poi.conferred_qty, 0)
		  FROM purchase_order_items poi
		  JOIN purchase_orders po ON po.code = poi.purchase_order_code AND po.enterprise_code = $2
		 WHERE poi.purchase_order_code = $1 AND poi.is_active AND poi.status <> 'CANCELLED'`, pedido, empresa)
	if err != nil {
		return nil, fmt.Errorf("lendo a situação do pedido %d: %w", pedido, err)
	}
	defer rows.Close()
	out := map[int64]poentity.SituacaoDaLinha{}
	for rows.Next() {
		var code int64
		var s poentity.SituacaoDaLinha
		if err := rows.Scan(&code, &s.Saldo, &s.PelaNota); err != nil {
			return nil, err
		}
		out[code] = s
	}
	return out, rows.Err()
}

func (r *PurchaseOrderRepositorySQLC) ConferenciaJaGravada(ctx context.Context, chave uuid.UUID) (bool, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return false, err
	}
	var ja bool
	err = r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conferencias_da_doca WHERE enterprise_code = $1 AND chave = $2)`, empresa, chave).Scan(&ja)
	return ja, err
}

// PedidosParaConferir: pedidos aprovados desta empresa com material a chegar
// ou com o que a nota lançou e a doca ainda não conferiu.
func (r *PurchaseOrderRepositorySQLC) PedidosParaConferir(ctx context.Context, fornecedor *int64) ([]purchase_order_uc.PedidoParaConferir, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	id, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT po.code, COALESCE(po.order_number, po.code), COALESCE(po.supplier_code, 0), COALESCE(s.name, ''), po.status,
		       po.emission_date,
		       -- Entrega efetiva: a promessa reprogramada no follow-up, senão a
		       -- data da linha, senão a do pedido (o gerado pela cotação só tem a da linha).
		       COALESCE(MIN(COALESCE(poi.promised_date, poi.delivery_date)) FILTER (WHERE poi.requested_qty - poi.received_qty - poi.cancelled_qty > 0.0001), po.delivery_date),
		       COALESCE(SUM(GREATEST(poi.received_qty - poi.conferred_qty, 0)), 0) > 0.0001,
		       (SELECT MAX(COALESCE(rn.arrived_at, rn.updated_at)) FROM receiving_notices rn
		         WHERE rn.enterprise_code = $1 AND rn.status IN ('ARRIVED', 'IN_CONFERENCE')
		           AND (rn.purchase_order_code = po.code
		                -- aviso da NF-e de mais de um pedido: vale pelos pedidos das linhas
		                OR (rn.purchase_order_code IS NULL AND rn.supplier_code = po.supplier_code AND EXISTS (
		                    SELECT 1 FROM receiving_notice_items rni JOIN purchase_order_items pl ON pl.code = rni.purchase_order_item_code
		                     WHERE rni.notice_id = rn.id AND pl.purchase_order_code = po.code)))),
		       (SELECT d.numero_nf FROM fiscal_received_documents d
		         WHERE d.enterprise_id = $3 AND s.document_digits IS NOT NULL AND d.cnpj_emitente = s.document_digits
		           AND d.fiscal_entry_id IS NULL AND COALESCE(d.situacao, '') NOT IN ('cancelada', 'denegada')
		           AND COALESCE(d.manifestacao, '') <> 'desconhecimento'
		           AND d.data_emissao >= COALESCE(po.emission_date, po.created_at::date)
		           AND NOT EXISTS (SELECT 1 FROM fiscal_entries fe WHERE fe.enterprise_id = $3 AND fe.chave_acesso = d.chave_acesso AND fe.status <> 'CANCELLED')
		         ORDER BY d.data_emissao DESC, d.id DESC LIMIT 1),
		       COALESCE(MIN(COALESCE(poi.promised_date, poi.delivery_date)) FILTER (WHERE poi.requested_qty - poi.received_qty - poi.cancelled_qty > 0.0001), po.delivery_date)
		         < (now() AT TIME ZONE COALESCE((SELECT ns.timezone FROM enterprise_notification_settings ns WHERE ns.enterprise_id = $3), 'America/Sao_Paulo'))::date
		  FROM purchase_orders po
		  JOIN purchase_order_items poi ON poi.purchase_order_code = po.code AND poi.is_active AND poi.status <> 'CANCELLED'
		  LEFT JOIN suppliers s ON s.code = po.supplier_code AND s.enterprise_id = $3
		 WHERE po.enterprise_code = $1 AND po.is_active AND po.status IN ('APPROVED', 'PARTIAL', 'RECEIVED')
		   AND ($2::bigint IS NULL OR po.supplier_code = $2)
		 GROUP BY po.code, po.order_number, po.supplier_code, s.name, s.document_digits, po.status, po.emission_date, po.delivery_date, po.created_at
		HAVING SUM(GREATEST(poi.requested_qty - poi.received_qty - poi.cancelled_qty, 0)) > 0.0001
		    OR SUM(GREATEST(poi.received_qty - poi.conferred_qty, 0)) > 0.0001
		 ORDER BY 7 NULLS LAST, po.code
		 LIMIT 2000`, empresa, fornecedor, id)
	if err != nil {
		return nil, fmt.Errorf("lendo os pedidos para conferir: %w", err)
	}
	defer rows.Close()
	out := []purchase_order_uc.PedidoParaConferir{}
	for rows.Next() {
		var p purchase_order_uc.PedidoParaConferir
		var atrasado *bool
		if err := rows.Scan(&p.Code, &p.OrderNumber, &p.SupplierCode, &p.SupplierName, &p.Status, &p.EmissionDate, &p.DeliveryDate, &p.AguardandoConferencia,
			&p.ChegouEm, &p.NFeNumero, &atrasado); err != nil {
			return nil, err
		}
		p.Atrasado = atrasado != nil && *atrasado
		out = append(out, p)
	}
	return out, rows.Err()
}

// AlmoxarifadosSugeridos: por linha ativa do pedido desta empresa, o
// almoxarifado da linha; sem ele, o de recebimento do item; sem ele, o de
// estoque do item — só almoxarifado que existe nesta empresa.
func (r *PurchaseOrderRepositorySQLC) AlmoxarifadosSugeridos(ctx context.Context, pedido int64) (map[int64]purchase_order_uc.SugestaoDeAlmoxarifado, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	id, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT poi.code,
		       COALESCE(wp.id, wr.id, we.id),
		       CASE WHEN wp.id IS NOT NULL THEN 'PEDIDO' WHEN wr.id IS NOT NULL THEN 'ITEM_RECEBIMENTO' WHEN we.id IS NOT NULL THEN 'ITEM_ESTOQUE' ELSE '' END,
		       COALESCE(COALESCE(wp.code, wr.code, we.code)::text || ' — ' || COALESCE(wp.description, wr.description, we.description), '')
		  FROM purchase_order_items poi
		  JOIN purchase_orders po ON po.code = poi.purchase_order_code AND po.enterprise_code = $2
		  LEFT JOIN items it ON it.code = poi.item_code AND it.enterprise_id = $3
		  LEFT JOIN warehouse wp ON wp.id = poi.warehouse_id AND wp.enterprise_id = $3
		  LEFT JOIN warehouse wr ON wr.id = it.supplies_warehouse_code AND wr.enterprise_id = $3
		  LEFT JOIN warehouse we ON we.id = it.warehouse_code AND we.enterprise_id = $3
		 WHERE poi.purchase_order_code = $1 AND poi.is_active AND poi.status <> 'CANCELLED'`, pedido, empresa, id)
	if err != nil {
		return nil, fmt.Errorf("almoxarifados sugeridos do pedido %d: %w", pedido, err)
	}
	defer rows.Close()
	out := map[int64]purchase_order_uc.SugestaoDeAlmoxarifado{}
	for rows.Next() {
		var code int64
		var s purchase_order_uc.SugestaoDeAlmoxarifado
		if err := rows.Scan(&code, &s.ID, &s.Origem, &s.Nome); err != nil {
			return nil, err
		}
		out[code] = s
	}
	return out, rows.Err()
}

// OrigemDaNota: o almoxarifado, a máscara e o custo da última entrada da nota
// (aprovada, não cancelada) na linha do pedido desta empresa.
func (r *PurchaseOrderRepositorySQLC) OrigemDaNota(ctx context.Context, linha int64) (*purchase_order_uc.OrigemDaNota, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	var o purchase_order_uc.OrigemDaNota
	var interno, pedida decimal.Decimal
	err = r.db.QueryRow(ctx, `
		SELECT sm.warehouse_id, COALESCE(sm.mask, ''), sm.unit_price, COALESCE(poi.internal_qty, 0), poi.requested_qty, fi.id,
		       (SELECT w.id FROM warehouse w WHERE w.enterprise_id = fe.enterprise_id AND w.location::text = 'REJEICAO'
		         ORDER BY w.disposition, w.id LIMIT 1)
		  FROM purchase_order_items poi
		  JOIN purchase_orders po ON po.code = poi.purchase_order_code AND po.enterprise_code = $2
		  JOIN fiscal_entry_items fi ON fi.purchase_order_item_code = poi.code AND fi.stock_movement_id IS NOT NULL
		  JOIN fiscal_entries fe ON fe.id = fi.fiscal_entry_id AND fe.status NOT IN ('CANCELLED', 'CANCELADA')
		  JOIN stock_movements sm ON sm.id = fi.stock_movement_id
		 WHERE poi.code = $1
		 ORDER BY fe.id DESC LIMIT 1`, linha, empresa).Scan(&o.Almoxarifado, &o.Mascara, &o.CustoUnitario, &interno, &pedida, &o.ItemDaNota, &o.Rejeicao)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewValidationError(fmt.Sprintf("a linha %d do pedido não tem entrada de nota no estoque para retirar", linha))
	}
	if err != nil {
		return nil, fmt.Errorf("lendo a entrada da nota da linha %d: %w", linha, err)
	}
	o.Fator = decimal.NewFromInt(1)
	if interno.IsPositive() && pedida.IsPositive() {
		o.Fator = interno.Div(pedida)
	}
	return &o, nil
}

// RegistrarRejeicaoDaNota soma na linha da nota (desta empresa) o avariado
// que a conferência mandou para a rejeição.
func (r *PurchaseOrderRepositorySQLC) RegistrarRejeicaoDaNota(ctx context.Context, itemDaNota, almox int64, qtd decimal.Decimal) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `UPDATE fiscal_entry_items fi SET qtd_rejeitada = fi.qtd_rejeitada + $3, rejeicao_warehouse_id = $2
		 WHERE fi.id = $1 AND EXISTS (SELECT 1 FROM fiscal_entries fe WHERE fe.id = fi.fiscal_entry_id AND fe.enterprise_id = $4)
		   AND EXISTS (SELECT 1 FROM warehouse w WHERE w.id = $2 AND w.enterprise_id = $4)`, itemDaNota, almox, qtd, empresa)
	if err != nil {
		return fmt.Errorf("registrando a rejeição na linha da nota: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errorsuc.NewConflictError("a linha da nota de entrada não é desta empresa")
	}
	return nil
}

// GravarConferencia grava, na transação do recebimento, o registro da
// conferência (a chave recusa o mesmo envio duas vezes), o que a nota lançou e
// a doca confirmou ou retirou, as divergências, as fotos e laudos e o que
// chegou em cada linha do aviso. O aviso tem de ser desta empresa, não
// cancelado e deste pedido (ou do mesmo fornecedor, quando foi aberto sem
// pedido); confere-se travando a linha dele.
func (r *PurchaseOrderRepositorySQLC) GravarConferencia(ctx context.Context, c purchase_order_uc.ConferenciaGravada) (*purchase_order_uc.ConferenciaRegistrada, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	empresaID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	if c.Aviso != nil {
		var ok bool
		err := r.db.QueryRow(ctx, `SELECT (n.purchase_order_code = $3 OR (n.purchase_order_code IS NULL AND n.supplier_code IS NOT DISTINCT FROM $4))
			FROM receiving_notices n WHERE n.id = $1 AND n.enterprise_code = $2 AND n.status <> 'CANCELLED' FOR UPDATE`,
			*c.Aviso, empresa, c.Pedido, c.Fornecedor).Scan(&ok)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("aviso de recebimento %d não encontrado nesta empresa (ou cancelado)", *c.Aviso))
		}
		if err != nil {
			return nil, fmt.Errorf("lendo o aviso de recebimento %d: %w", *c.Aviso, err)
		}
		if !ok {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("o aviso de recebimento %d é de outro pedido ou fornecedor", *c.Aviso))
		}
	}
	reg := &purchase_order_uc.ConferenciaRegistrada{}
	// Savepoint: a chave repetida vira conflito sem abortar a transação de quem chamou.
	sp, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	err = sp.QueryRow(ctx, `INSERT INTO conferencias_da_doca (enterprise_code, chave, purchase_order_code, notice_id, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, empresa, c.Chave, c.Pedido, c.Aviso, c.Observacao, c.Ator).Scan(&reg.ID)
	if err != nil {
		_ = sp.Rollback(ctx)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return nil, purchase_order_uc.ErrConferenciaRepetida()
		}
		return nil, fmt.Errorf("registrando a conferência: %w", err)
	}
	if err := sp.Commit(ctx); err != nil {
		return nil, err
	}

	// O que a nota lançou: confirmado passa a conferido; retirado sai do
	// recebido. A trava confere que ninguém conferiu a mesma linha nesse meio-tempo.
	linhas := map[int64]bool{}
	for l := range c.Confirmar {
		linhas[l] = true
	}
	for l := range c.Retirar {
		linhas[l] = true
	}
	for l := range linhas {
		conf, ret := c.Confirmar[l], c.Retirar[l]
		tag, err := r.db.Exec(ctx, `UPDATE purchase_order_items poi
			   SET conferred_qty = conferred_qty + $2::numeric, received_qty = received_qty - $3::numeric, updated_at = NOW()
			 WHERE poi.code = $1 AND poi.purchase_order_code = $4
			   AND poi.received_qty - poi.conferred_qty >= $2::numeric + $3::numeric - 0.000001
			   AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code = poi.purchase_order_code AND po.enterprise_code = $5)`,
			l, conf, ret, c.Pedido, empresa)
		if err != nil {
			return nil, fmt.Errorf("gravando o conferido da linha %d: %w", l, err)
		}
		if tag.RowsAffected() != 1 {
			return nil, errorsuc.NewConflictError(fmt.Sprintf(
				"a linha %d do pedido %d mudou enquanto a conferência era feita: atualize a tela e confira de novo", l, c.Pedido))
		}
	}
	if len(c.Retirar) > 0 {
		if err := recalcularSituacaoDoPedido(ctx, r.db, c.Pedido, empresa); err != nil {
			return nil, err
		}
	}

	if c.Aviso != nil {
		for linha, q := range c.Chegou {
			if _, err := r.db.Exec(ctx, `UPDATE receiving_notice_items SET received_qty = received_qty + $3
				WHERE notice_id = $1 AND purchase_order_item_code = $2`, *c.Aviso, linha, q); err != nil {
				return nil, fmt.Errorf("gravando o que chegou no aviso %d: %w", *c.Aviso, err)
			}
		}
		// Conferido: o aviso fica liberado (bloqueado continua bloqueado).
		if _, err := r.db.Exec(ctx, `UPDATE receiving_notices
			SET status = CASE WHEN blocked THEN status ELSE 'RELEASED' END, arrived_at = COALESCE(arrived_at, now()), updated_at = now()
			WHERE id = $1 AND enterprise_code = $2`, *c.Aviso, empresa); err != nil {
			return nil, fmt.Errorf("liberando o aviso de recebimento %d: %w", *c.Aviso, err)
		}
	}
	for _, d := range c.Divergencias {
		var id int64
		if err := r.db.QueryRow(ctx, `INSERT INTO receiving_divergences
			(enterprise_code, notice_id, purchase_order_code, purchase_order_item_code, supplier_code, item_code, mask,
			 divergence_type, expected_qty, actual_qty, resolution, affects_supplier_score, notes, created_by, conferencia_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'PENDING',TRUE,$11,$12,$13) RETURNING id`,
			empresa, c.Aviso, c.Pedido, d.Linha, c.Fornecedor, d.Item, d.Mascara, d.Tipo, d.Esperado, d.Encontrado, d.Observacao, c.Ator, reg.ID).Scan(&id); err != nil {
			return nil, fmt.Errorf("gravando a divergência da linha %d: %w", d.Linha, err)
		}
		reg.Divergencias = append(reg.Divergencias, id)
	}
	for _, a := range c.Arquivos {
		if _, err := r.db.Exec(ctx, `INSERT INTO conferencia_arquivos (enterprise_id, conferencia_id, purchase_order_item_code, arquivo_id, tipo, legenda)
			VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (conferencia_id, arquivo_id) DO NOTHING`,
			empresaID, reg.ID, a.Linha, a.ArquivoID, a.Tipo, a.Legenda); err != nil {
			return nil, arquivoDaConferencia(err, a.Linha)
		}
		if a.Tipo != "LAUDO" || c.Fornecedor == nil {
			continue
		}
		// O laudo que veio com a entrega fica com o item e o fornecedor, para
		// a inspeção e a consulta da VSUP0130 — pendente até a qualidade avaliar.
		if _, err := r.db.Exec(ctx, `INSERT INTO item_supplier_quality_reports
			(enterprise_id, item_supplier_id, registered_on, status, notes, created_by, supplier_code, item_code, mask, origem,
			 arquivo_id, purchase_order_code, purchase_order_item_code, lot, conferencia_id)
			VALUES ($1, (SELECT s.id FROM item_preferred_suppliers s
			              WHERE s.enterprise_id = $1 AND s.item_code = $6 AND s.supplier_code = $5 AND COALESCE(s.mask, '') = $7
			              ORDER BY s.id LIMIT 1),
			        CURRENT_DATE, 'PENDENTE', $3, $4, $5, $6, $7, 'RECEBIMENTO', $8, $9, $10, $11, $2)`,
			empresaID, reg.ID, a.Legenda, c.Ator, *c.Fornecedor, a.Item, a.Mascara, a.ArquivoID, c.Pedido, a.Linha, a.Lote); err != nil {
			return nil, arquivoDaConferencia(err, a.Linha)
		}
	}
	return reg, nil
}

func arquivoDaConferencia(err error, linha int64) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return errorsuc.NewValidationError(fmt.Sprintf("linha %d: o arquivo não foi encontrado nesta empresa — envie de novo", linha))
	}
	return fmt.Errorf("gravando o arquivo da linha %d: %w", linha, err)
}

// recalcularSituacaoDoPedido refaz a situação das linhas e da capa pelo
// recebido (mesma regra do recebimento físico e da nota de entrada).
func recalcularSituacaoDoPedido(ctx context.Context, db conexao, pedido, empresa int64) error {
	if _, err := db.Exec(ctx, `UPDATE purchase_order_items poi
		   SET status = CASE WHEN poi.received_qty > 0 AND poi.received_qty + poi.cancelled_qty >= poi.requested_qty - 0.0001 THEN 'RECEIVED'
		                     WHEN poi.received_qty > 0 THEN 'PARTIAL' ELSE 'OPEN' END,
		       updated_at = NOW()
		 WHERE poi.purchase_order_code = $1 AND poi.is_active AND poi.status IN ('OPEN', 'PARTIAL', 'RECEIVED')
		   AND EXISTS (SELECT 1 FROM purchase_orders po WHERE po.code = $1 AND po.enterprise_code = $2)`, pedido, empresa); err != nil {
		return fmt.Errorf("recalculando as linhas do pedido %d: %w", pedido, err)
	}
	_, err := db.Exec(ctx, `UPDATE purchase_orders po
		   SET status = CASE WHEN x.todas AND x.alguma THEN 'RECEIVED' WHEN x.alguma THEN 'PARTIAL' ELSE 'APPROVED' END, updated_at = NOW()
		  FROM (SELECT COALESCE(bool_and(status IN ('RECEIVED', 'CANCELLED')), false) AS todas, COALESCE(bool_or(received_qty > 0), false) AS alguma
		          FROM purchase_order_items WHERE purchase_order_code = $1 AND is_active) x
		 WHERE po.code = $1 AND po.enterprise_code = $2 AND po.status IN ('APPROVED', 'PARTIAL', 'RECEIVED')`, pedido, empresa)
	if err != nil {
		return fmt.Errorf("recalculando a situação do pedido %d: %w", pedido, err)
	}
	return nil
}
