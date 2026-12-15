-- Auditoria de QA de 14/12/2026: referências entre empresas que a 000403 e a
-- 000525 não alcançam, porque a coluna não tem chave estrangeira ou porque a
-- tabela (ou o pai) não tem coluna de empresa:
--   QA-067  machine_downtimes.maintenance_order_id; maintenance_orders.machine_id
--   QA-068  non_conformances, quality_records, inspection_plans (sem empresa:
--           as referências têm de ser da MESMA empresa), quality_inspection_lots
--           (OF e operação de roteiro), receiving_inspection_routes (depósito)
--   QA-085  contas_receber: cliente (código), plano de contas, centro de custo, conta
--   QA-040  shipment_load_shipments, shipment_delivery_instructions.customer_id,
--           shipment_dispatch_boxes.warehouse_id
--   QA-055  sales_goal_items.item_group_code
-- Mesmo critério da 000525: só INSERT e troca das colunas conferidas; linha
-- antiga não é revalidada. erp_recusa_empresa (000525) dá o erro 23503.

-- Empresa de cada referência (NULL quando a referência é nula ou não existe).
CREATE OR REPLACE FUNCTION erp_empresa_do_item(codigo bigint) RETURNS bigint
LANGUAGE sql STABLE AS $$ SELECT enterprise_id FROM items WHERE code = codigo $$;

CREATE OR REPLACE FUNCTION erp_empresa_da_of(ofid bigint) RETURNS bigint
LANGUAGE sql STABLE AS $$ SELECT enterprise_id FROM production_orders WHERE id = ofid $$;

CREATE OR REPLACE FUNCTION erp_empresa_da_operacao(opid bigint) RETURNS bigint
LANGUAGE sql STABLE AS $$
    SELECT r.enterprise_id FROM route_operations o JOIN manufacturing_routes r ON r.id = o.route_id WHERE o.id = opid
$$;

CREATE OR REPLACE FUNCTION erp_empresa_da_ordem_manutencao(ordem bigint) RETURNS bigint
LANGUAGE sql STABLE AS $$
    SELECT m.enterprise_id FROM maintenance_orders o
      JOIN maintenance_plans p ON p.id = o.plan_id
      JOIN machines m ON m.id = p.machine_id
     WHERE o.id = ordem
$$;

-- As referências não nulas de uma linha sem coluna de empresa têm de concordar.
CREATE OR REPLACE FUNCTION erp_empresas_concordam(VARIADIC empresas bigint[]) RETURNS boolean
LANGUAGE sql IMMUTABLE AS $$
    SELECT count(DISTINCT e) <= 1 FROM unnest(empresas) e WHERE e IS NOT NULL
$$;

-- ── Manutenção ──────────────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION erp_confere_empresa_machine_downtimes_ordem() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.maintenance_order_id IS NOT NULL
       AND erp_empresa_da_ordem_manutencao(NEW.maintenance_order_id) IS DISTINCT FROM NEW.enterprise_id THEN
        PERFORM erp_recusa_empresa('machine_downtimes', 'maintenance_order_id', NEW.maintenance_order_id::text);
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_ordem ON machine_downtimes;
CREATE TRIGGER zz_conferir_empresa_ordem
    BEFORE INSERT OR UPDATE OF enterprise_id, maintenance_order_id ON machine_downtimes
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_machine_downtimes_ordem();

CREATE OR REPLACE FUNCTION erp_confere_empresa_maintenance_orders() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.machine_id IS NOT NULL AND NOT erp_empresas_concordam(
         (SELECT m.enterprise_id FROM maintenance_plans p JOIN machines m ON m.id = p.machine_id WHERE p.id = NEW.plan_id),
         (SELECT enterprise_id FROM machines WHERE id = NEW.machine_id)) THEN
        PERFORM erp_recusa_empresa('maintenance_orders', 'machine_id', NEW.machine_id::text);
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON maintenance_orders;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF plan_id, machine_id ON maintenance_orders
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_maintenance_orders();

-- QA-077: duas gerações ao mesmo tempo criavam a mesma preventiva duas vezes e
-- dobravam as horas bloqueadas no CRP.
CREATE UNIQUE INDEX IF NOT EXISTS uq_maintenance_orders_plano_data_planejada
    ON maintenance_orders (plan_id, scheduled_date) WHERE status = 'PLANNED' AND is_active;

-- ── Qualidade ───────────────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION erp_confere_empresa_non_conformances() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT erp_empresas_concordam(
         erp_empresa_do_item(NEW.item_code),
         (SELECT enterprise_id FROM quality_inspection_lots WHERE id = NEW.lot_id),
         erp_empresa_da_of(NEW.production_order_id),
         (SELECT COALESCE(erp_empresa_da_of(r.production_order_id), erp_empresa_do_item(r.item_code))
            FROM quality_records r WHERE r.id = NEW.quality_record_id)) THEN
        PERFORM erp_recusa_empresa('non_conformances', 'referencias',
            concat_ws('/', NEW.item_code, NEW.lot_id, NEW.production_order_id, NEW.quality_record_id));
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON non_conformances;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF item_code, lot_id, production_order_id, quality_record_id ON non_conformances
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_non_conformances();

CREATE OR REPLACE FUNCTION erp_confere_empresa_quality_records() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT erp_empresas_concordam(
         erp_empresa_do_item(NEW.item_code),
         erp_empresa_da_of(NEW.production_order_id),
         (SELECT erp_empresa_do_item(p.item_code) FROM inspection_plans p WHERE p.id = NEW.plan_id)) THEN
        PERFORM erp_recusa_empresa('quality_records', 'referencias',
            concat_ws('/', NEW.item_code, NEW.production_order_id, NEW.plan_id));
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON quality_records;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF item_code, production_order_id, plan_id ON quality_records
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_quality_records();

CREATE OR REPLACE FUNCTION erp_confere_empresa_inspection_plans() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.route_operation_id IS NOT NULL AND NOT erp_empresas_concordam(
         erp_empresa_do_item(NEW.item_code), erp_empresa_da_operacao(NEW.route_operation_id)) THEN
        PERFORM erp_recusa_empresa('inspection_plans', 'route_operation_id', NEW.route_operation_id::text);
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON inspection_plans;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF item_code, route_operation_id ON inspection_plans
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_inspection_plans();

CREATE OR REPLACE FUNCTION erp_confere_empresa_quality_inspection_lots_of() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.production_order_id IS NOT NULL
       AND erp_empresa_da_of(NEW.production_order_id) IS DISTINCT FROM NEW.enterprise_id THEN
        PERFORM erp_recusa_empresa('quality_inspection_lots', 'production_order_id', NEW.production_order_id::text);
    END IF;
    IF NEW.route_operation_id IS NOT NULL
       AND erp_empresa_da_operacao(NEW.route_operation_id) IS DISTINCT FROM NEW.enterprise_id THEN
        PERFORM erp_recusa_empresa('quality_inspection_lots', 'route_operation_id', NEW.route_operation_id::text);
    END IF;
    IF NEW.inspection_plan_id IS NOT NULL
       AND (SELECT erp_empresa_do_item(p.item_code) FROM inspection_plans p WHERE p.id = NEW.inspection_plan_id) IS DISTINCT FROM NEW.enterprise_id THEN
        PERFORM erp_recusa_empresa('quality_inspection_lots', 'inspection_plan_id', NEW.inspection_plan_id::text);
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_of ON quality_inspection_lots;
CREATE TRIGGER zz_conferir_empresa_of
    BEFORE INSERT OR UPDATE OF enterprise_id, production_order_id, route_operation_id, inspection_plan_id ON quality_inspection_lots
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_quality_inspection_lots_of();

CREATE OR REPLACE FUNCTION erp_confere_empresa_receiving_routes_deposito() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.inspection_warehouse_id IS NOT NULL AND NOT EXISTS (
         SELECT 1 FROM warehouse w JOIN enterprise e ON e.id = w.enterprise_id
          WHERE w.id = NEW.inspection_warehouse_id AND e.code = NEW.enterprise_code) THEN
        PERFORM erp_recusa_empresa('receiving_inspection_routes', 'inspection_warehouse_id', NEW.inspection_warehouse_id::text);
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_deposito ON receiving_inspection_routes;
CREATE TRIGGER zz_conferir_empresa_deposito
    BEFORE INSERT OR UPDATE OF enterprise_code, inspection_warehouse_id ON receiving_inspection_routes
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_receiving_routes_deposito();

-- ── Contas a receber ────────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION erp_confere_empresa_contas_receber_cadastros() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    -- O cliente vai pelo CÓDIGO, que se repete entre empresas: recusa o que só existe noutra.
    IF NEW.cliente_id IS NOT NULL
       AND NOT EXISTS (SELECT 1 FROM customers c WHERE c.code = NEW.cliente_id AND c.enterprise_id = NEW.enterprise_id)
       AND EXISTS (SELECT 1 FROM customers c WHERE c.code = NEW.cliente_id) THEN
        PERFORM erp_recusa_empresa('contas_receber', 'cliente_id', NEW.cliente_id::text);
    END IF;
    IF NEW.plano_contas_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM plano_contas p WHERE p.id = NEW.plano_contas_id AND p.enterprise_id IS DISTINCT FROM NEW.enterprise_id) THEN
        PERFORM erp_recusa_empresa('contas_receber', 'plano_contas_id', NEW.plano_contas_id::text);
    END IF;
    IF NEW.centro_custo_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM cost_centers c WHERE c.id = NEW.centro_custo_id AND c.enterprise_id IS DISTINCT FROM NEW.enterprise_id) THEN
        PERFORM erp_recusa_empresa('contas_receber', 'centro_custo_id', NEW.centro_custo_id::text);
    END IF;
    IF NEW.conta_bancaria_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM contas_bancarias c WHERE c.id = NEW.conta_bancaria_id AND c.enterprise_id IS DISTINCT FROM NEW.enterprise_id) THEN
        PERFORM erp_recusa_empresa('contas_receber', 'conta_bancaria_id', NEW.conta_bancaria_id::text);
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_cadastros ON contas_receber;
CREATE TRIGGER zz_conferir_empresa_cadastros
    BEFORE INSERT OR UPDATE OF enterprise_id, cliente_id, plano_contas_id, centro_custo_id, conta_bancaria_id ON contas_receber
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_contas_receber_cadastros();

-- ── Expedição ───────────────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION erp_confere_empresa_shipment_load_shipments() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT erp_empresas_concordam(
         (SELECT enterprise_id FROM shipment_loads WHERE id = NEW.load_id),
         (SELECT enterprise_id FROM shipments WHERE id = NEW.shipment_id)) THEN
        PERFORM erp_recusa_empresa('shipment_load_shipments', 'shipment_id', NEW.shipment_id::text);
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON shipment_load_shipments;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF load_id, shipment_id ON shipment_load_shipments
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_shipment_load_shipments();

CREATE OR REPLACE FUNCTION erp_confere_empresa_delivery_instructions_cliente() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.customer_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM customers c WHERE c.id = NEW.customer_id AND c.enterprise_id IS DISTINCT FROM NEW.enterprise_id) THEN
        PERFORM erp_recusa_empresa('shipment_delivery_instructions', 'customer_id', NEW.customer_id::text);
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_cliente ON shipment_delivery_instructions;
CREATE TRIGGER zz_conferir_empresa_cliente
    BEFORE INSERT OR UPDATE OF enterprise_id, customer_id ON shipment_delivery_instructions
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_delivery_instructions_cliente();

CREATE OR REPLACE FUNCTION erp_confere_empresa_dispatch_boxes_deposito() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.warehouse_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM warehouse w WHERE w.id = NEW.warehouse_id AND w.enterprise_id IS DISTINCT FROM NEW.enterprise_id) THEN
        PERFORM erp_recusa_empresa('shipment_dispatch_boxes', 'warehouse_id', NEW.warehouse_id::text);
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_deposito ON shipment_dispatch_boxes;
CREATE TRIGGER zz_conferir_empresa_deposito
    BEFORE INSERT OR UPDATE OF enterprise_id, warehouse_id ON shipment_dispatch_boxes
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_dispatch_boxes_deposito();

-- ── Meta de vendas: grupo de itens (a classificação é cadastro global) ───────
CREATE OR REPLACE FUNCTION erp_confere_empresa_sales_goal_items_grupo() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    emp bigint;
BEGIN
    IF NEW.item_group_code IS NULL THEN
        RETURN NEW;
    END IF;
    SELECT e.id INTO emp FROM sales_goals g JOIN enterprise e ON e.code = g.enterprise_code WHERE g.code = NEW.goal_code;
    IF NOT EXISTS (SELECT 1 FROM groups g WHERE g.code = NEW.item_group_code AND g.enterprise_id = emp)
       AND EXISTS (SELECT 1 FROM groups g WHERE g.code = NEW.item_group_code) THEN
        PERFORM erp_recusa_empresa('sales_goal_items', 'item_group_code', NEW.item_group_code::text);
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS zz_conferir_empresa_grupo ON sales_goal_items;
CREATE TRIGGER zz_conferir_empresa_grupo
    BEFORE INSERT OR UPDATE OF goal_code, item_group_code ON sales_goal_items
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_sales_goal_items_grupo();

-- QA-064: a apuração pela tela gravava a competência como AAAA-MM com tudo
-- zerado e sem título. Esses registros não representam apuração nenhuma.
DELETE FROM tax_assessments
 WHERE competencia ~ '^\d{4}-\d{2}$' AND cp_id IS NULL AND saldo_devedor = 0 AND debitos = 0 AND creditos = 0;

SELECT instalar_conferencia_de_empresa();
