-- Quanto do saldo da requisição cada linha do pedido de compra levou.
-- O cancelamento devolve no máximo isto: sem a coluna, o pedido devolvia a
-- quantidade da linha, mesmo a que nunca tinha reservado (pedido digitado à
-- mão ou quantidade aumentada), e a requisição voltava a pedir o que outro
-- pedido ainda comprava.
ALTER TABLE public.purchase_order_items
    ADD COLUMN IF NOT EXISTS requisition_reserved_qty NUMERIC(15,4) NOT NULL DEFAULT 0;

ALTER TABLE public.purchase_order_items
    ADD CONSTRAINT ck_poi_requisition_reserved_qty
    CHECK (requisition_reserved_qty >= 0
       AND (requisition_reserved_qty = 0 OR purchase_requisition_item_id IS NOT NULL));

-- Linhas existentes: a reserva de cada linha da requisição não passa do que
-- ela registra como atendido. Antes desta versão o pedido digitado à mão
-- ligava a linha sem tirar saldo (e o atendimento era limitado ao saldo):
-- reservar a quantidade da linha inteira faria o cancelamento devolver o que
-- nunca saiu. O atendido é repartido pelas linhas ativas na ordem do pedido;
-- a linha cancelada ou de pedido cancelado já não reserva nada.
WITH linhas AS (
    SELECT i.code,
           GREATEST(i.requested_qty - i.cancelled_qty, 0) AS q,
           r.attended_qty AS atendido,
           COALESCE(SUM(GREATEST(i.requested_qty - i.cancelled_qty, 0)) OVER (
               PARTITION BY i.purchase_requisition_item_id
               ORDER BY i.purchase_order_code, i.code
               ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0) AS antes
      FROM public.purchase_order_items i
      JOIN public.purchase_orders po ON po.code = i.purchase_order_code
      JOIN public.purchase_requisition_items r ON r.id = i.purchase_requisition_item_id
     WHERE i.is_active AND i.status <> 'CANCELLED'
       AND po.is_active AND po.status <> 'CANCELLED'
)
UPDATE public.purchase_order_items i
   SET requisition_reserved_qty = GREATEST(LEAST(l.q, l.atendido - l.antes), 0)
  FROM linhas l
 WHERE l.code = i.code
   AND GREATEST(LEAST(l.q, l.atendido - l.antes), 0) > 0;
