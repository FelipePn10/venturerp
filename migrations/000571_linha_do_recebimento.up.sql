-- O recebimento pelo pedido (stock_movements, reference_type PURCHASE_ORDER)
-- não guardava a linha do pedido que recebeu: com duas linhas do mesmo item
-- (entregas em datas diferentes), o IQF e o detalhe da VAVF0300 julgavam
-- sempre a primeira. Daqui em diante o recebimento grava a linha; o histórico
-- só é preenchido quando não há dúvida (uma única linha do item no pedido).
CREATE TABLE IF NOT EXISTS purchase_receipt_lines (
    stock_movement_id        BIGINT PRIMARY KEY REFERENCES stock_movements(id) ON DELETE CASCADE,
    purchase_order_item_code BIGINT NOT NULL REFERENCES purchase_order_items(code),
    enterprise_id            BIGINT NOT NULL REFERENCES enterprise(id),
    created_at               TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_purchase_receipt_lines_item ON purchase_receipt_lines(purchase_order_item_code);

-- A entrada, a linha e o pedido são da mesma empresa.
CREATE OR REPLACE FUNCTION erp_confere_linha_do_recebimento() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM stock_movements sm
          JOIN enterprise e ON e.id = sm.enterprise_id
          JOIN purchase_order_items poi ON poi.code = NEW.purchase_order_item_code
          JOIN purchase_orders po ON po.code = poi.purchase_order_code AND po.enterprise_code = e.code
         WHERE sm.id = NEW.stock_movement_id AND sm.enterprise_id = NEW.enterprise_id
           AND sm.reference_type = 'PURCHASE_ORDER' AND sm.reference_code = po.code
           AND sm.item_code = poi.item_code) THEN
        RAISE EXCEPTION 'a entrada % não é do recebimento da linha % do pedido', NEW.stock_movement_id, NEW.purchase_order_item_code
            USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END
$f$;
DROP TRIGGER IF EXISTS trg_confere_linha_do_recebimento ON purchase_receipt_lines;
CREATE TRIGGER trg_confere_linha_do_recebimento BEFORE INSERT OR UPDATE ON purchase_receipt_lines
    FOR EACH ROW EXECUTE FUNCTION erp_confere_linha_do_recebimento();

-- Histórico: só o que não tem dúvida.
INSERT INTO purchase_receipt_lines (stock_movement_id, purchase_order_item_code, enterprise_id)
SELECT sm.id, MIN(poi.code), sm.enterprise_id
  FROM stock_movements sm
  JOIN enterprise e ON e.id = sm.enterprise_id
  JOIN purchase_orders po ON po.code = sm.reference_code AND po.enterprise_code = e.code
  JOIN purchase_order_items poi ON poi.purchase_order_code = po.code AND poi.item_code = sm.item_code
                               AND COALESCE(poi.mask, '') = COALESCE(sm.mask, '')
 WHERE sm.reference_type = 'PURCHASE_ORDER' AND sm.movement_type = 'IN'
 GROUP BY sm.id, sm.enterprise_id
HAVING COUNT(*) = 1
ON CONFLICT DO NOTHING;

SELECT instalar_conferencia_de_empresa();
