-- Conferência dos dados de compras antes de liberar a versão do fornecedor
-- (rodadas 13 e 14: duplo clique na compra e saldo da requisição).
--
-- SÓ LEITURA. Rode em cada base de cliente, numa sessão somente leitura:
--   psql "$URL" -v ON_ERROR_STOP=1 -c 'SET default_transaction_read_only = on' -f scripts/conferencia-fornecedor-pre-release.sql
-- Nada aqui altera dado. Cada bloco lista o que precisa de decisão humana;
-- lista vazia = nada a fazer.

\echo '1) Linha de requisição comprada além do pedido (duplo clique antigo na VSUP0300/VSUP0400)'
SELECT r.enterprise_code AS empresa, r.code AS requisicao, i.id AS linha_req, i.item_code,
       i.quantity AS pedida, i.attended_qty AS atendida,
       COALESCE(SUM(l.requested_qty - l.cancelled_qty) FILTER (WHERE po.is_active AND po.status <> 'CANCELLED' AND l.status <> 'CANCELLED'), 0) AS em_pedidos,
       string_agg(DISTINCT po.code::text, ', ') FILTER (WHERE po.is_active AND po.status <> 'CANCELLED') AS pedidos
  FROM purchase_requisition_items i
  JOIN purchase_requisitions r ON r.code = i.requisition_code
  LEFT JOIN purchase_order_items l ON l.purchase_requisition_item_id = i.id
  LEFT JOIN purchase_orders po ON po.code = l.purchase_order_code
 GROUP BY r.enterprise_code, r.code, i.id, i.item_code, i.quantity, i.attended_qty
HAVING COALESCE(SUM(l.requested_qty - l.cancelled_qty) FILTER (WHERE po.is_active AND po.status <> 'CANCELLED' AND l.status <> 'CANCELLED'), 0) > i.quantity
 ORDER BY 1, 2;

\echo '2) Linha de requisição "atendida" sem pedido ativo que a compre (pedido cancelado antes da versão)'
SELECT r.enterprise_code AS empresa, r.code AS requisicao, i.id AS linha_req, i.item_code,
       i.quantity AS pedida, i.attended_qty AS atendida, i.status,
       COALESCE(SUM(l.requested_qty - l.cancelled_qty) FILTER (WHERE po.is_active AND po.status <> 'CANCELLED' AND l.status <> 'CANCELLED'), 0) AS em_pedidos
  FROM purchase_requisition_items i
  JOIN purchase_requisitions r ON r.code = i.requisition_code
  LEFT JOIN purchase_order_items l ON l.purchase_requisition_item_id = i.id
  LEFT JOIN purchase_orders po ON po.code = l.purchase_order_code
 WHERE i.status <> 'CANCELLED' AND i.attended_qty > 0
 GROUP BY r.enterprise_code, r.code, i.id, i.item_code, i.quantity, i.attended_qty, i.status
HAVING i.attended_qty > COALESCE(SUM(l.requested_qty - l.cancelled_qty) FILTER (WHERE po.is_active AND po.status <> 'CANCELLED' AND l.status <> 'CANCELLED'), 0)
                        + COALESCE(SUM(l.received_qty) FILTER (WHERE po.status = 'CANCELLED' OR l.status = 'CANCELLED'), 0)
 ORDER BY 1, 2;

\echo '3) Cotação que gerou mais de um pedido para o mesmo fornecedor'
SELECT po.enterprise_code AS empresa, l.quotation_code AS cotacao, po.supplier_code AS fornecedor,
       string_agg(DISTINCT po.code::text, ', ') AS pedidos
  FROM purchase_order_items l
  JOIN purchase_orders po ON po.code = l.purchase_order_code
 WHERE l.quotation_code IS NOT NULL AND po.is_active AND po.status <> 'CANCELLED' AND l.status <> 'CANCELLED'
 GROUP BY 1, 2, 3
HAVING COUNT(DISTINCT po.code) > 1
 ORDER BY 1, 2;

\echo '4) Sugestão do MRP comprada mais de uma vez (VPDC0200, duplo clique antigo)'
SELECT po.enterprise_code AS empresa, l.planned_order_code AS ordem_planejada, pl.quantity AS sugerida,
       SUM(l.requested_qty - l.cancelled_qty) AS comprada,
       string_agg(DISTINCT po.code::text, ', ') AS pedidos
  FROM purchase_order_items l
  JOIN purchase_orders po ON po.code = l.purchase_order_code
  LEFT JOIN planned_orders pl ON pl.code = l.planned_order_code
 WHERE l.planned_order_code IS NOT NULL AND po.is_active AND po.status <> 'CANCELLED' AND l.status <> 'CANCELLED'
 GROUP BY 1, 2, 3
HAVING COUNT(DISTINCT po.code) > 1
 ORDER BY 1, 2;

\echo '5) Usuários comuns sem perfil de acesso (podem tudo, inclusive aprovar e confirmar conta)'
SELECT ue.enterprise_id AS empresa, u.email, u.role
  FROM users u
  JOIN user_enterprises ue ON ue.user_id = u.id
 WHERE u.is_active AND UPPER(u.role) <> 'ADMIN'
   AND NOT EXISTS (SELECT 1 FROM acesso_usuario_perfis p WHERE p.user_id = u.id AND p.enterprise_id = ue.enterprise_id)
   AND NOT EXISTS (SELECT 1 FROM acesso_usuario_permissoes p WHERE p.user_id = u.id AND p.enterprise_id = ue.enterprise_id)
 ORDER BY 1, 2;

\echo '6) Pedido ligado à requisição além do que ela registra como atendido (o preenchimento da migração 586 reserva só o atendido, na ordem do pedido)'
SELECT r.enterprise_code AS empresa, r.code AS requisicao, i.id AS linha_req, i.item_code,
       i.attended_qty AS atendida,
       SUM(l.requested_qty - l.cancelled_qty) AS em_pedidos,
       string_agg(DISTINCT po.code::text, ', ') AS pedidos
  FROM purchase_requisition_items i
  JOIN purchase_requisitions r ON r.code = i.requisition_code
  JOIN purchase_order_items l ON l.purchase_requisition_item_id = i.id AND l.is_active AND l.status <> 'CANCELLED'
  JOIN purchase_orders po ON po.code = l.purchase_order_code AND po.is_active AND po.status <> 'CANCELLED'
 GROUP BY r.enterprise_code, r.code, i.id, i.item_code, i.attended_qty
HAVING SUM(l.requested_qty - l.cancelled_qty) > i.attended_qty
 ORDER BY 1, 2;

-- Só existe depois da versão (a coluna nasce na migração 584): em base
-- anterior o bloco é pulado em vez de interromper o script.
SELECT EXISTS (SELECT 1 FROM information_schema.columns
                WHERE table_name = 'supplier_bank_accounts' AND column_name = 'confirmada_em') AS tem_confirmacao \gset
\if :tem_confirmacao
\echo '7) Conta bancária de fornecedor aguardando confirmação'
SELECT s.enterprise_id AS empresa, s.code AS fornecedor, s.name, b.id AS conta, b.bank_code, b.alterada_em
  FROM supplier_bank_accounts b
  JOIN suppliers s ON s.id = b.supplier_id AND s.enterprise_id = b.enterprise_id
 WHERE b.is_active AND b.confirmada_em IS NULL
 ORDER BY 1, 2;
\else
\echo '7) Conta bancária aguardando confirmação: só depois da versão (migração 584)'
\endif
