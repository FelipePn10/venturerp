package purchase_order

import (
	"context"
	"fmt"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
)

var _ purchase_order_uc.FonteDoAcompanhamento = (*ConsultasPG)(nil)

// AcompanhamentoDoPedido junta avisos, divergências, lotes de inspeção e
// reclamações do pedido. Avisos e divergências são da empresa pelo código
// (enterprise_code); lotes e reclamações, pelo id — cada consulta confere a sua.
func (c *ConsultasPG) AcompanhamentoDoPedido(ctx context.Context, orderCode int64) (*purchase_order_uc.AcompanhamentoDoPedido, error) {
	code, id, err := empresas(ctx)
	if err != nil {
		return nil, err
	}
	out := &purchase_order_uc.AcompanhamentoDoPedido{
		Avisos: []purchase_order_uc.AvisoDoPedido{}, Divergencias: []purchase_order_uc.DivergenciaDoPedido{},
		Lotes: []purchase_order_uc.LoteDoPedido{}, Reclamacoes: []purchase_order_uc.ReclamacaoDoPedido{},
	}

	rows, err := c.db.Query(ctx, `
		SELECT n.id, COALESCE(n.notice_number, n.id), n.status, COALESCE(n.origem, 'MANUAL'), COALESCE(n.invoice_number, ''),
		       COALESCE(n.dock, ''), n.scheduled_at, n.arrived_at
		  FROM receiving_notices n
		 WHERE n.enterprise_code = $1 AND n.purchase_order_code = $2
		 ORDER BY COALESCE(n.arrived_at, n.scheduled_at, n.created_at), n.id`, code, orderCode)
	if err != nil {
		return nil, fmt.Errorf("lendo avisos do pedido: %w", err)
	}
	for rows.Next() {
		var a purchase_order_uc.AvisoDoPedido
		if err := rows.Scan(&a.ID, &a.Numero, &a.Situacao, &a.Origem, &a.NotaFiscal, &a.Local, &a.AgendadoEm, &a.ChegouEm); err != nil {
			rows.Close()
			return nil, err
		}
		out.Avisos = append(out.Avisos, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = c.db.Query(ctx, `
		SELECT d.id, d.notice_id, d.purchase_order_item_code, COALESCE(i.business_code::text, d.item_code::text, ''),
		       d.divergence_type, d.expected_qty, d.actual_qty, d.resolution, d.affects_supplier_score, d.created_at, d.resolved_at,
		       rf.numero, COALESCE(rf.situacao, '')
		  FROM receiving_divergences d
		  LEFT JOIN items i ON i.code = d.item_code AND i.enterprise_id = $3
		  LEFT JOIN recuperacao_divergencias rdv ON rdv.divergence_id = d.id AND rdv.ativa
		  LEFT JOIN recuperacoes_fornecedor rf ON rf.id = rdv.recuperacao_id AND rf.enterprise_id = $3
		 WHERE d.enterprise_code = $1 AND d.purchase_order_code = $2
		 ORDER BY d.created_at, d.id`, code, orderCode, id)
	if err != nil {
		return nil, fmt.Errorf("lendo divergências do pedido: %w", err)
	}
	for rows.Next() {
		var d purchase_order_uc.DivergenciaDoPedido
		if err := rows.Scan(&d.ID, &d.AvisoID, &d.LineCode, &d.Item, &d.Tipo, &d.Esperada, &d.Real, &d.Resolucao, &d.ContaNoIQF, &d.RegistradaEm, &d.ResolvidaEm, &d.Reclamacao, &d.SituacaoReclamacao); err != nil {
			rows.Close()
			return nil, err
		}
		out.Divergencias = append(out.Divergencias, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = c.db.Query(ctx, `
		SELECT l.id, l.numero, l.purchase_order_item_code, COALESCE(i.business_code::text, l.item_code::text),
		       l.quantidade, l.status, COALESCE(q.decisao, ''), COALESCE(q.qtd_aceita + q.qtd_restrita, 0),
		       COALESCE(q.qtd_rejeitada + q.qtd_sucata, 0), COALESCE(q.tratamento, ''), l.created_at, q.decided_at
		  FROM quality_inspection_lots l
		  LEFT JOIN quality_lot_decisions q ON q.lot_id = l.id AND q.enterprise_id = l.enterprise_id
		  LEFT JOIN items i ON i.code = l.item_code AND i.enterprise_id = l.enterprise_id
		 WHERE l.enterprise_id = $1 AND l.purchase_order_code = $2
		 ORDER BY l.created_at, l.id`, id, orderCode)
	if err != nil {
		return nil, fmt.Errorf("lendo inspeção do pedido: %w", err)
	}
	for rows.Next() {
		var l purchase_order_uc.LoteDoPedido
		if err := rows.Scan(&l.ID, &l.Numero, &l.LineCode, &l.Item, &l.Quantidade, &l.Situacao, &l.Decisao, &l.Aceita, &l.Rejeitada, &l.Tratamento, &l.CriadoEm, &l.DecididoEm); err != nil {
			rows.Close()
			return nil, err
		}
		out.Lotes = append(out.Lotes, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = c.db.Query(ctx, `
		SELECT r.id, r.numero, r.situacao, COALESCE(r.origem, ''), COALESCE(r.motivo, ''), r.valor_reclamado,
		       COALESCE(r.valor_recuperado, 0), COALESCE(r.forma, ''), r.prazo_resposta::timestamptz
		  FROM recuperacoes_fornecedor r
		 WHERE r.enterprise_id = $1 AND r.purchase_order_code = $2
		 ORDER BY r.created_at, r.id`, id, orderCode)
	if err != nil {
		return nil, fmt.Errorf("lendo reclamações do pedido: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r purchase_order_uc.ReclamacaoDoPedido
		if err := rows.Scan(&r.ID, &r.Numero, &r.Situacao, &r.Origem, &r.Motivo, &r.ValorReclamado, &r.ValorRecuperado, &r.Forma, &r.PrazoResposta); err != nil {
			return nil, err
		}
		out.Reclamacoes = append(out.Reclamacoes, r)
	}
	return out, rows.Err()
}
