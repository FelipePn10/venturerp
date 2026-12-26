package notification

// Alertas da cadeia compra → recebimento → inspeção. Cada um é uma pendência:
// nasce uma vez por motivo (a chave de deduplicação carrega o motivo) e se
// resolve sozinho quando o motivo some. Quem recebe é quem a empresa assinou
// na configuração de notificações (comprador, qualidade, PCP).

// ordensEsperandoSQL lista as OFs abertas que ainda precisam do item: é o que
// diz à compra e à qualidade quem está parado esperando o material.
func ordensEsperandoSQL(empresa, item, mascara string) string {
	return `(SELECT jsonb_agg(jsonb_build_object('of',w.id,'numero',w.order_number,'inicio',w.start_date,'falta',w.falta) ORDER BY w.start_date NULLS LAST, w.id)
	   FROM (SELECT op.id, op.order_number, op.start_date, SUM(GREATEST(m.quantity - m.attended_quantity, 0)) falta
	           FROM production_order_materials m
	           JOIN production_orders op ON op.id = m.production_order_id AND op.enterprise_id = m.enterprise_id
	          WHERE m.enterprise_id = ` + empresa + ` AND m.material_kind = 'DEMAND' AND m.item_code = ` + item + `
	            AND COALESCE(m.mask, '') = COALESCE(` + mascara + `, '') AND m.quantity > m.attended_quantity
	            AND op.is_active AND op.status IN ('OPEN', 'RELEASED', 'IN_PROGRESS')
	          GROUP BY op.id, op.order_number, op.start_date
	          ORDER BY op.start_date NULLS LAST, op.id LIMIT 5) w)`
}

// linhaAtrasadaDe: linha de pedido aprovado com saldo e previsão vencida.
const linhaAtrasadaDe = `
	  FROM purchase_orders po
	  JOIN enterprise e ON e.code = po.enterprise_code
	  JOIN purchase_order_items poi ON poi.purchase_order_code = po.code` + linhaAtrasadaOnde

const linhaAtrasadaOnde = `
	 WHERE po.is_active AND poi.is_active AND po.status IN ('APPROVED', 'PARTIAL') AND poi.status IN ('OPEN', 'PARTIAL')
	   AND poi.requested_qty - poi.received_qty - poi.cancelled_qty > 0
	   AND COALESCE(poi.promised_date, poi.delivery_date, po.delivery_date) < CURRENT_DATE`

// loteReprovadoPendente: lote com parte rejeitada ou sucateada cujo tratamento
// ainda não acabou — a divergência dele segue aberta. Lote sem divergência
// (inspeção sem pedido) fica pendente por 7 dias depois da decisão.
var loteReprovadoPendente = `(q.qtd_rejeitada + q.qtd_sucata > 0
	   AND (EXISTS (SELECT 1 FROM receiving_divergences rd WHERE rd.quality_lot_id = l.id AND rd.resolution = 'PENDING'
	                  AND NOT ` + emReclamacao("rd", "l.enterprise_id") + `)
	        OR (NOT EXISTS (SELECT 1 FROM receiving_divergences rd WHERE rd.quality_lot_id = l.id)
	            AND q.decided_at > NOW() - INTERVAL '7 days')))`

// emReclamacao: a divergência (alias div, empresa pelo id) já foi levada a
// uma reclamação ao fornecedor que não foi recusada — o comprador já a tratou.
// Recusada a reclamação, a divergência volta a ser pendência dele até ele
// tratar a recusa (desfecho) — ou ela passar à reclamação da transportadora.
func emReclamacao(div, empresa string) string {
	return `EXISTS (SELECT 1 FROM recuperacao_divergencias rdv
	           JOIN recuperacoes_fornecedor rf ON rf.id = rdv.recuperacao_id AND rf.enterprise_id = ` + empresa + `
	          WHERE rdv.divergence_id = ` + div + `.id AND rdv.ativa
	            AND (rf.situacao <> 'RECUSADA' OR rf.desfecho IS NOT NULL))`
}

var divergenciaEmReclamacao = emReclamacao("d", "e.id")

// faltaNaOFLiberada: linha de material de OF liberada (ou em andamento) que
// começa dentro do horizonte (parâmetro "dias", padrão 7) e cujo pendente não
// é coberto pela reserva da própria OF mais o estoque livre do item.
const faltaNaOFLiberada = `
	  FROM production_order_materials m
	  JOIN production_orders op ON op.id = m.production_order_id AND op.enterprise_id = m.enterprise_id
	  JOIN enterprise_notification_subscriptions s ON s.enterprise_id = m.enterprise_id AND s.event_key = 'PRODUCAO_FALTA_MATERIAL_OF_LIBERADA' AND s.enabled
	  LEFT JOIN items i ON i.code = m.item_code AND i.enterprise_id = m.enterprise_id
	  CROSS JOIN LATERAL (
	        SELECT m.quantity - m.attended_quantity
	               - COALESCE((SELECT SUM(r.quantity) FROM stock_reservations r
	                            WHERE r.enterprise_id = m.enterprise_id AND r.reference_type = 'OF_COMPONENTE'
	                              AND r.reference_code = op.id AND r.reference_item_code = m.id AND r.status = 'ACTIVE'), 0)
	               - GREATEST(COALESCE((SELECT SUM(b.quantity - b.reserved_qty) FROM stock_balances b
	                                      JOIN warehouse w ON w.id = b.warehouse_id AND w.enterprise_id = b.enterprise_id
	                                     WHERE b.enterprise_id = m.enterprise_id AND b.item_code = m.item_code
	                                       AND COALESCE(b.mask, '') = COALESCE(m.mask, '')
	                                       AND (b.warehouse_id = m.warehouse_id
	                                            OR (m.warehouse_id IS NULL AND w.disposition
	                                                AND w.location::text NOT IN ('INSPECAO', 'REJEICAO', 'TRANSITO', 'TERCEIRO')))), 0), 0) AS falta) f
	 WHERE m.material_kind = 'DEMAND' AND m.quantity > m.attended_quantity AND f.falta > 0
	   AND op.is_active AND op.status IN ('RELEASED', 'IN_PROGRESS')
	   AND (op.start_date IS NULL OR op.start_date <= CURRENT_DATE + COALESCE(NULLIF(s.thresholds->>'dias', '')::int, 7))`

// laudoAusente: lote do recebimento, aberto, de item que exige certificado e
// sem laudo do fornecedor (pendente ou aprovado) ligado ao lote ou à linha do
// pedido/lote recebido.
const laudoAusente = `l.origem = 'RECEBIMENTO' AND l.status = 'ABERTO' AND it.supplies_requires_certificate
	   AND NOT EXISTS (SELECT 1 FROM quality_lot_supplier_reports qr
	                     JOIN item_supplier_quality_reports r ON r.id = qr.quality_report_id AND r.enterprise_id = l.enterprise_id
	                    WHERE qr.lot_id = l.id AND r.status IN ('PENDENTE', 'APROVADO'))
	   AND NOT EXISTS (SELECT 1 FROM item_supplier_quality_reports r
	                    WHERE r.enterprise_id = l.enterprise_id AND l.purchase_order_item_code IS NOT NULL
	                      AND r.purchase_order_item_code = l.purchase_order_item_code AND r.status IN ('PENDENTE', 'APROVADO')
	                      AND (r.lot IS NULL OR l.lote IS NULL OR r.lot = l.lote))`

var recebimentoStatements = []string{
	`INSERT INTO notification_outbox(enterprise_id,event_key,event_version,aggregate_type,aggregate_internal_id,aggregate_public_id,payload,deduplication_key)
	 SELECT m.enterprise_id,'PRODUCAO_FALTA_MATERIAL_OF_LIBERADA',1,'ORDEM_PRODUCAO',op.id::text,op.order_number::text,
	        jsonb_strip_nulls(jsonb_build_object(
	          'descricao','A OF ' || op.order_number || ' está liberada e falta ' || replace(trim_scale(f.falta::numeric(18,4))::text, '.', ',') || ' ' || COALESCE(m.uom, '')
	                      || ' de ' || COALESCE(NULLIF(i.name, ''), NULLIF(i.pdm_description_technique, ''), i.business_code::text, m.item_code::text) || ': confira o que está a caminho e em inspeção (VPRO0900).',
	          'of',op.order_number,'inicio',op.start_date,'falta',f.falta,'pendente',m.quantity - m.attended_quantity,'unidade',m.uom,
	          'item',jsonb_build_object('codigo',i.business_code,'descricao',COALESCE(NULLIF(i.name, ''), i.pdm_description_technique),'mascara',NULLIF(m.mask,'')),
	          'em_inspecao',(SELECT SUM(q.quantidade) FROM quality_inspection_lots q
	                          WHERE q.enterprise_id = m.enterprise_id AND q.item_code = m.item_code AND q.mask = COALESCE(m.mask, '')
	                            AND q.origem = 'RECEBIMENTO' AND q.status = 'ABERTO'),
	          'a_caminho',(SELECT jsonb_build_object('pedido',x.order_number,'previsao',x.previsao,'pedidos',x.n) FROM (
	                         SELECT (ARRAY_AGG(pc.order_number ORDER BY COALESCE(poi.promised_date, poi.delivery_date, pc.delivery_date) NULLS LAST, pc.code))[1] AS order_number,
	                                MIN(COALESCE(poi.promised_date, poi.delivery_date, pc.delivery_date)) AS previsao, COUNT(*) AS n
	                           FROM purchase_orders pc
	                           JOIN enterprise e ON e.code = pc.enterprise_code AND e.id = m.enterprise_id
	                           JOIN purchase_order_items poi ON poi.purchase_order_code = pc.code
	                          WHERE pc.is_active AND poi.is_active AND pc.status IN ('APPROVED', 'PARTIAL') AND poi.status IN ('OPEN', 'PARTIAL')
	                            AND poi.item_code = m.item_code AND COALESCE(poi.mask, '') = COALESCE(m.mask, '')
	                            AND poi.requested_qty - poi.received_qty - poi.cancelled_qty > 0) x WHERE x.n > 0))),
	        'falta:' || m.id::text
	 ` + faltaNaOFLiberada + `
	 ON CONFLICT(enterprise_id,event_key,deduplication_key) DO NOTHING`,
	`UPDATE notification_alerts a SET state='RESOLVIDO',resolved_at=NOW(),resolution_reason='Material coberto, OF encerrada ou fora do horizonte'
	  WHERE a.state='ABERTO' AND a.event_key='PRODUCAO_FALTA_MATERIAL_OF_LIBERADA'
	    AND NOT EXISTS (SELECT 1 ` + faltaNaOFLiberada + `
	                       AND m.enterprise_id = a.enterprise_id AND a.deduplication_key = 'falta:' || m.id::text)`,

	`INSERT INTO notification_outbox(enterprise_id,event_key,event_version,aggregate_type,aggregate_internal_id,aggregate_public_id,payload,deduplication_key)
	 SELECT l.enterprise_id,'COMPRAS_LAUDO_AUSENTE_RECEBIMENTO',1,'LOTE_INSPECAO',l.id::text,l.numero::text,
	        jsonb_strip_nulls(jsonb_build_object(
	          'descricao','O lote ' || l.numero || ' de ' || COALESCE(NULLIF(it.name, ''), NULLIF(it.pdm_description_technique, ''), it.business_code::text, l.item_code::text)
	                      || ' chegou sem o laudo do fornecedor, que o item exige: peça o laudo e junte-o na inspeção (VINS0300).',
	          'lote',l.numero,'lote_fornecedor',l.lote,'quantidade',l.quantidade,
	          'item',jsonb_build_object('codigo',it.business_code,'descricao',COALESCE(NULLIF(it.name, ''), it.pdm_description_technique),'mascara',NULLIF(l.mask,'')),
	          'fornecedor',CASE WHEN l.supplier_code IS NOT NULL THEN jsonb_build_object('codigo',l.supplier_code,'nome',COALESCE(NULLIF(sp.trade_name,''),sp.name)) END,
	          'pedido',po.order_number)),
	        'laudo:' || l.id::text
	   FROM quality_inspection_lots l
	   JOIN items it ON it.code = l.item_code AND it.enterprise_id = l.enterprise_id
	   LEFT JOIN suppliers sp ON sp.code = l.supplier_code AND sp.enterprise_id = l.enterprise_id
	   LEFT JOIN enterprise e ON e.id = l.enterprise_id
	   LEFT JOIN purchase_orders po ON po.code = l.purchase_order_code AND po.enterprise_code = e.code
	  WHERE ` + laudoAusente + ` AND ` + alertaLigado("l.enterprise_id", "'COMPRAS_LAUDO_AUSENTE_RECEBIMENTO'") + `
	 ON CONFLICT(enterprise_id,event_key,deduplication_key) DO NOTHING`,
	`UPDATE notification_alerts a SET state='RESOLVIDO',resolved_at=NOW(),resolution_reason='Laudo juntado ou lote decidido'
	  WHERE a.state='ABERTO' AND a.event_key='COMPRAS_LAUDO_AUSENTE_RECEBIMENTO'
	    AND NOT EXISTS (SELECT 1 FROM quality_inspection_lots l
	                      JOIN items it ON it.code = l.item_code AND it.enterprise_id = l.enterprise_id
	                     WHERE l.enterprise_id = a.enterprise_id AND ` + laudoAusente + ` AND a.deduplication_key = 'laudo:' || l.id::text)`,

	`INSERT INTO notification_outbox(enterprise_id,event_key,event_version,aggregate_type,aggregate_internal_id,aggregate_public_id,payload,deduplication_key)
	 SELECT e.id,'COMPRAS_PEDIDO_ATRASADO',1,'PEDIDO_COMPRA',poi.code::text,po.order_number::text,
	        jsonb_strip_nulls(jsonb_build_object(
	          'descricao','O pedido de compra ' || po.order_number || ' passou da data de entrega com saldo a receber: cobre o fornecedor ou registre a nova previsão.',
	          'pedido',po.order_number,'linha',poi.sequence,
	          'fornecedor',jsonb_build_object('codigo',po.supplier_code,'nome',COALESCE(NULLIF(s.trade_name,''),s.name)),
	          'item',jsonb_build_object('codigo',i.business_code,'descricao',COALESCE(NULLIF(i.name, ''), i.pdm_description_technique),'mascara',NULLIF(poi.mask,'')),
	          'saldo',poi.requested_qty - poi.received_qty - poi.cancelled_qty,'unidade',poi.purchase_uom,
	          'previsao',COALESCE(poi.promised_date, poi.delivery_date, po.delivery_date),
	          'atraso_dias',CURRENT_DATE - COALESCE(poi.promised_date, poi.delivery_date, po.delivery_date),
	          'ordens_esperando',` + ordensEsperandoSQL("e.id", "poi.item_code", "poi.mask") + `)),
	        'pedido:' || poi.code::text || ':' || COALESCE(poi.promised_date, poi.delivery_date, po.delivery_date)::text
	   FROM purchase_orders po
	   JOIN enterprise e ON e.code = po.enterprise_code
	   JOIN purchase_order_items poi ON poi.purchase_order_code = po.code
	   LEFT JOIN suppliers s ON s.code = po.supplier_code AND s.enterprise_id = e.id
	   LEFT JOIN items i ON i.code = poi.item_code AND i.enterprise_id = e.id` + linhaAtrasadaOnde + `
	    AND ` + alertaLigado("e.id", "'COMPRAS_PEDIDO_ATRASADO'") + `
	 ON CONFLICT(enterprise_id,event_key,deduplication_key) DO NOTHING`,
	`UPDATE notification_alerts a SET state='RESOLVIDO',resolved_at=NOW(),resolution_reason='Pedido recebido, cancelado ou com nova previsão'
	  WHERE a.state='ABERTO' AND a.event_key='COMPRAS_PEDIDO_ATRASADO'
	    AND NOT EXISTS (SELECT 1 ` + linhaAtrasadaDe + `
	                       AND e.id = a.enterprise_id
	                       AND a.deduplication_key = 'pedido:' || poi.code::text || ':' || COALESCE(poi.promised_date, poi.delivery_date, po.delivery_date)::text)`,

	`INSERT INTO notification_outbox(enterprise_id,event_key,event_version,aggregate_type,aggregate_internal_id,aggregate_public_id,payload,deduplication_key)
	 SELECT e.id,'COMPRAS_RECEBIMENTO_DIVERGENCIA',1,'DIVERGENCIA_RECEBIMENTO',d.id::text,COALESCE(po.order_number::text, d.id::text),
	        jsonb_strip_nulls(jsonb_build_object(
	          'descricao',CASE d.divergence_type WHEN 'SHORTAGE' THEN 'Faltou material no recebimento'
	                                             WHEN 'EXCESS' THEN 'Veio material a mais no recebimento'
	                                             WHEN 'DAMAGE' THEN 'Material avariado no recebimento'
	                                             WHEN 'WRONG_ITEM' THEN 'Veio item errado no recebimento'
	                                             WHEN 'PRICE' THEN 'O preço da nota difere do pedido'
	                                             WHEN 'DOCUMENT' THEN 'Problema no documento do fornecedor'
	                                             WHEN 'LATE' THEN 'Entrega fora do prazo'
	                                             WHEN 'QUALITY' THEN 'Material reprovado na inspeção'
	                                             ELSE 'Divergência no recebimento' END
	                      || ': decida na VAVR0200 (aba Avisos e divergências) se devolve, aceita, debita do fornecedor ou dispensa.',
	          'tipo',d.divergence_type,'pedido',po.order_number,'aviso',d.notice_id,
	          'fornecedor',jsonb_build_object('codigo',d.supplier_code,'nome',COALESCE(NULLIF(s.trade_name,''),s.name)),
	          'item',CASE WHEN d.item_code IS NOT NULL THEN jsonb_build_object('codigo',i.business_code,'descricao',COALESCE(NULLIF(i.name, ''), i.pdm_description_technique),'mascara',NULLIF(d.mask,'')) END,
	          'esperado',d.expected_qty,'real',d.actual_qty,'preco_pedido',d.expected_price,'preco_nota',d.actual_price,
	          'afeta_iqf',d.affects_supplier_score,'registrada_em',d.created_at)),
	        'divergencia:' || d.id::text
	   FROM receiving_divergences d
	   JOIN enterprise e ON e.code = d.enterprise_code
	   LEFT JOIN purchase_orders po ON po.code = d.purchase_order_code AND po.enterprise_code = d.enterprise_code
	   LEFT JOIN suppliers s ON s.code = d.supplier_code AND s.enterprise_id = e.id
	   LEFT JOIN items i ON i.code = d.item_code AND i.enterprise_id = e.id
	  WHERE d.resolution = 'PENDING' AND NOT ` + divergenciaEmReclamacao + ` AND ` + alertaLigado("e.id", "'COMPRAS_RECEBIMENTO_DIVERGENCIA'") + `
	 ON CONFLICT(enterprise_id,event_key,deduplication_key) DO NOTHING`,
	`UPDATE notification_alerts a SET state='RESOLVIDO',resolved_at=NOW(),resolution_reason='Divergência resolvida'
	  WHERE a.state='ABERTO' AND a.event_key='COMPRAS_RECEBIMENTO_DIVERGENCIA'
	    AND NOT EXISTS (SELECT 1 FROM receiving_divergences d JOIN enterprise e ON e.code = d.enterprise_code
	                     WHERE e.id = a.enterprise_id AND d.resolution = 'PENDING' AND NOT ` + divergenciaEmReclamacao + `
	                       AND a.deduplication_key = 'divergencia:' || d.id::text)`,

	`INSERT INTO notification_outbox(enterprise_id,event_key,event_version,aggregate_type,aggregate_internal_id,aggregate_public_id,payload,deduplication_key)
	 SELECT l.enterprise_id,'QUALIDADE_INSPECAO_RECEBIMENTO_PENDENTE',1,'LOTE_INSPECAO',l.id::text,l.numero::text,
	        jsonb_strip_nulls(jsonb_build_object(
	          'descricao','O lote de inspeção ' || l.numero || ' chegou do recebimento há ' || FLOOR(EXTRACT(EPOCH FROM NOW() - l.created_at) / 3600)::int
	                      || ' h e ainda não foi decidido: o material não pode ser usado até a decisão (VINS0300).',
	          'lote',l.numero,'quantidade',l.quantidade,'aguardando_horas',FLOOR(EXTRACT(EPOCH FROM NOW() - l.created_at) / 3600)::int,
	          'item',jsonb_build_object('codigo',i.business_code,'descricao',COALESCE(NULLIF(i.name, ''), i.pdm_description_technique),'mascara',NULLIF(l.mask,'')),
	          'fornecedor',CASE WHEN l.supplier_code IS NOT NULL THEN jsonb_build_object('codigo',l.supplier_code,'nome',COALESCE(NULLIF(sp.trade_name,''),sp.name)) END,
	          'pedido',po.order_number,
	          'ordens_esperando',` + ordensEsperandoSQL("l.enterprise_id", "l.item_code", "l.mask") + `)),
	        'inspecao:' || l.id::text
	   FROM quality_inspection_lots l
	   JOIN enterprise_notification_subscriptions s ON s.enterprise_id = l.enterprise_id AND s.event_key = 'QUALIDADE_INSPECAO_RECEBIMENTO_PENDENTE' AND s.enabled
	   LEFT JOIN items i ON i.code = l.item_code AND i.enterprise_id = l.enterprise_id
	   LEFT JOIN suppliers sp ON sp.code = l.supplier_code AND sp.enterprise_id = l.enterprise_id
	   LEFT JOIN enterprise e ON e.id = l.enterprise_id
	   LEFT JOIN purchase_orders po ON po.code = l.purchase_order_code AND po.enterprise_code = e.code
	  WHERE l.origem = 'RECEBIMENTO' AND l.status = 'ABERTO'
	    AND l.created_at <= NOW() - make_interval(hours => COALESCE(NULLIF(s.thresholds->>'horas', '')::int, 24))
	 ON CONFLICT(enterprise_id,event_key,deduplication_key) DO NOTHING`,
	`UPDATE notification_alerts a SET state='RESOLVIDO',resolved_at=NOW(),resolution_reason='Lote decidido ou cancelado'
	  WHERE a.state='ABERTO' AND a.event_key='QUALIDADE_INSPECAO_RECEBIMENTO_PENDENTE'
	    AND NOT EXISTS (SELECT 1 FROM quality_inspection_lots l
	                     WHERE l.enterprise_id = a.enterprise_id AND l.status = 'ABERTO' AND a.deduplication_key = 'inspecao:' || l.id::text)`,

	`INSERT INTO notification_outbox(enterprise_id,event_key,event_version,aggregate_type,aggregate_internal_id,aggregate_public_id,payload,deduplication_key)
	 SELECT l.enterprise_id,'QUALIDADE_LOTE_BLOQUEADO_REPROVADO',1,'LOTE_INSPECAO',l.id::text,l.numero::text,
	        jsonb_strip_nulls(jsonb_build_object(
	          'descricao','O lote ' || l.numero || ' foi reprovado na inspeção (' || (q.qtd_rejeitada + q.qtd_sucata)::text
	                      || ' fora de uso): trate o material e a reclamação ao fornecedor.',
	          'lote',l.numero,'decisao',q.decisao,'tratamento',q.tratamento,'motivo',q.motivo,
	          'rejeitada',q.qtd_rejeitada,'sucata',q.qtd_sucata,'aceita',q.qtd_aceita,'decidido_em',q.decided_at,
	          'item',jsonb_build_object('codigo',i.business_code,'descricao',COALESCE(NULLIF(i.name, ''), i.pdm_description_technique),'mascara',NULLIF(l.mask,'')),
	          'fornecedor',CASE WHEN l.supplier_code IS NOT NULL THEN jsonb_build_object('codigo',l.supplier_code,'nome',COALESCE(NULLIF(sp.trade_name,''),sp.name)) END,
	          'pedido',po.order_number,
	          'ordens_esperando',` + ordensEsperandoSQL("l.enterprise_id", "l.item_code", "l.mask") + `)),
	        'lote:' || l.id::text || ':reprovado'
	   FROM quality_inspection_lots l
	   JOIN quality_lot_decisions q ON q.lot_id = l.id AND q.enterprise_id = l.enterprise_id
	   LEFT JOIN items i ON i.code = l.item_code AND i.enterprise_id = l.enterprise_id
	   LEFT JOIN suppliers sp ON sp.code = l.supplier_code AND sp.enterprise_id = l.enterprise_id
	   LEFT JOIN enterprise e ON e.id = l.enterprise_id
	   LEFT JOIN purchase_orders po ON po.code = l.purchase_order_code AND po.enterprise_code = e.code
	  WHERE l.status = 'DECIDIDO' AND ` + loteReprovadoPendente + `
	    AND ` + alertaLigado("l.enterprise_id", "'QUALIDADE_LOTE_BLOQUEADO_REPROVADO'") + `
	 ON CONFLICT(enterprise_id,event_key,deduplication_key) DO NOTHING`,
	`UPDATE notification_alerts a SET state='RESOLVIDO',resolved_at=NOW(),resolution_reason='Material reprovado tratado'
	  WHERE a.state='ABERTO' AND a.event_key='QUALIDADE_LOTE_BLOQUEADO_REPROVADO'
	    AND NOT EXISTS (SELECT 1 FROM quality_inspection_lots l
	                      JOIN quality_lot_decisions q ON q.lot_id = l.id AND q.enterprise_id = l.enterprise_id
	                     WHERE l.enterprise_id = a.enterprise_id AND l.status = 'DECIDIDO' AND ` + loteReprovadoPendente + `
	                       AND a.deduplication_key = 'lote:' || l.id::text || ':reprovado')`,
}
