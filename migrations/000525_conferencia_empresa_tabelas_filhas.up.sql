-- Conferência de empresa nas tabelas filhas SEM coluna de empresa própria e nas
-- que usam a coluna legada `empresa_id` (continua a 000402/000403, que só veem
-- tabelas com enterprise_id/enterprise_code).
--
-- A linha filha herda a empresa do pai (romaneio, meta, chamado, RMA, carga,
-- lançamento). Item, almoxarifado, linha do pedido, nota, série, plano, conta e
-- centro de custo citados por ela têm de ser dessa empresa. Foi por essas
-- tabelas que as auditorias de QA de 09/12/2026 acharam referências cruzadas
-- (QA-040, QA-050, QA-055): o repositório agora confere, e o banco passa a
-- recusar também.
--
-- Mesma regra da 000403 para o item: é violação quando o código NÃO existe na
-- empresa e EXISTE em outra (item global, empresa nula, vale para todas).
-- Só olha INSERT e a troca das colunas conferidas: linha antiga não é revalidada.

CREATE OR REPLACE FUNCTION erp_recusa_empresa(tabela text, coluna text, valor text) RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '%.% aponta para registro de outra empresa (%)', tabela, coluna, valor
        USING ERRCODE = '23503', CONSTRAINT = 'conferencia_empresa_' || tabela || '_' || coluna, TABLE = tabela;
END $$;

-- Item da empresa (ou global)?
CREATE OR REPLACE FUNCTION erp_item_de_outra_empresa(codigo bigint, empresa bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT codigo IS NOT NULL AND empresa IS NOT NULL
       AND NOT EXISTS (SELECT 1 FROM items i WHERE i.code = codigo AND (i.enterprise_id IS NULL OR i.enterprise_id = empresa))
       AND EXISTS (SELECT 1 FROM items i WHERE i.code = codigo)
$$;

-- ── Romaneio: itens ─────────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION erp_confere_empresa_shipment_items() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    emp bigint;
BEGIN
    SELECT s.enterprise_id INTO emp FROM shipments s WHERE s.id = NEW.shipment_id;
    IF emp IS NULL THEN
        RETURN NEW;
    END IF;
    IF erp_item_de_outra_empresa(NEW.item_code, emp) THEN
        PERFORM erp_recusa_empresa('shipment_items', 'item_code', NEW.item_code::text);
    END IF;
    IF NEW.warehouse_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM warehouse w WHERE w.id = NEW.warehouse_id AND w.enterprise_id IS DISTINCT FROM emp) THEN
        PERFORM erp_recusa_empresa('shipment_items', 'warehouse_id', NEW.warehouse_id::text);
    END IF;
    IF NEW.sales_order_item_code IS NOT NULL
       AND EXISTS (SELECT 1 FROM sales_order_items i JOIN sales_orders o ON o.code = i.sales_order_code
                    JOIN enterprise e ON e.code = o.enterprise_code
                   WHERE i.code = NEW.sales_order_item_code AND e.id <> emp) THEN
        PERFORM erp_recusa_empresa('shipment_items', 'sales_order_item_code', NEW.sales_order_item_code::text);
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON shipment_items;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF shipment_id, item_code, warehouse_id, sales_order_item_code ON shipment_items
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_shipment_items();

-- ── Carga: notas fiscais ────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION erp_confere_empresa_shipment_load_fiscal_notes() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    emp bigint;
BEGIN
    SELECT l.enterprise_id INTO emp FROM shipment_loads l WHERE l.id = NEW.load_id;
    IF emp IS NULL THEN
        RETURN NEW;
    END IF;
    IF NEW.fiscal_exit_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM fiscal_exits f WHERE f.id = NEW.fiscal_exit_id AND f.enterprise_id IS DISTINCT FROM emp) THEN
        PERFORM erp_recusa_empresa('shipment_load_fiscal_notes', 'fiscal_exit_id', NEW.fiscal_exit_id::text);
    END IF;
    IF NEW.shipment_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM shipments s WHERE s.id = NEW.shipment_id AND s.enterprise_id IS DISTINCT FROM emp) THEN
        PERFORM erp_recusa_empresa('shipment_load_fiscal_notes', 'shipment_id', NEW.shipment_id::text);
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON shipment_load_fiscal_notes;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF load_id, fiscal_exit_id, shipment_id ON shipment_load_fiscal_notes
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_shipment_load_fiscal_notes();

-- ── Meta de vendas: itens ───────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION erp_confere_empresa_sales_goal_items() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    emp bigint;
BEGIN
    SELECT e.id INTO emp FROM sales_goals g JOIN enterprise e ON e.code = g.enterprise_code WHERE g.code = NEW.goal_code;
    IF erp_item_de_outra_empresa(NEW.item_code, emp) THEN
        PERFORM erp_recusa_empresa('sales_goal_items', 'item_code', NEW.item_code::text);
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON sales_goal_items;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF goal_code, item_code ON sales_goal_items
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_sales_goal_items();

-- ── Chamado de assistência: itens (o motivo de defeito já tem gatilho próprio) ──
CREATE OR REPLACE FUNCTION erp_confere_empresa_ta_call_items() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    emp bigint;
BEGIN
    SELECT e.id INTO emp FROM technical_assistance_calls c JOIN enterprise e ON e.code = c.enterprise_code WHERE c.code = NEW.call_code;
    IF erp_item_de_outra_empresa(NEW.item_code, emp) THEN
        PERFORM erp_recusa_empresa('technical_assistance_call_items', 'item_code', NEW.item_code::text);
    END IF;
    IF NEW.serie_id IS NOT NULL AND emp IS NOT NULL
       AND EXISTS (SELECT 1 FROM numeros_serie s WHERE s.id = NEW.serie_id AND s.enterprise_id IS DISTINCT FROM emp) THEN
        PERFORM erp_recusa_empresa('technical_assistance_call_items', 'serie_id', NEW.serie_id::text);
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON technical_assistance_call_items;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF call_code, item_code, serie_id ON technical_assistance_call_items
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_ta_call_items();

-- ── RMA: itens ──────────────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION erp_confere_empresa_ta_rma_items() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    emp bigint;
BEGIN
    SELECT r.enterprise_id INTO emp FROM technical_assistance_rmas r WHERE r.code = NEW.rma_code;
    IF erp_item_de_outra_empresa(NEW.item_code, emp) THEN
        PERFORM erp_recusa_empresa('technical_assistance_rma_items', 'item_code', NEW.item_code::text);
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON technical_assistance_rma_items;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF rma_code, item_code ON technical_assistance_rma_items
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_ta_rma_items();

-- ── Contabilidade (coluna legada empresa_id) ────────────────────────────────
CREATE OR REPLACE FUNCTION erp_confere_empresa_journal_entries() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM accounting_plans p WHERE p.id = NEW.plan_id AND p.enterprise_id = NEW.empresa_id) THEN
        PERFORM erp_recusa_empresa('accounting_journal_entries', 'plan_id', NEW.plan_id::text);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM accounting_accounts a WHERE a.id = NEW.debit_account_id AND a.plan_id = NEW.plan_id) THEN
        PERFORM erp_recusa_empresa('accounting_journal_entries', 'debit_account_id', NEW.debit_account_id::text);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM accounting_accounts a WHERE a.id = NEW.credit_account_id AND a.plan_id = NEW.plan_id) THEN
        PERFORM erp_recusa_empresa('accounting_journal_entries', 'credit_account_id', NEW.credit_account_id::text);
    END IF;
    IF NEW.debit_cc_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM cost_centers c WHERE c.id = NEW.debit_cc_id AND c.enterprise_id IS DISTINCT FROM NEW.empresa_id) THEN
        PERFORM erp_recusa_empresa('accounting_journal_entries', 'debit_cc_id', NEW.debit_cc_id::text);
    END IF;
    IF NEW.credit_cc_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM cost_centers c WHERE c.id = NEW.credit_cc_id AND c.enterprise_id IS DISTINCT FROM NEW.empresa_id) THEN
        PERFORM erp_recusa_empresa('accounting_journal_entries', 'credit_cc_id', NEW.credit_cc_id::text);
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON accounting_journal_entries;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF plan_id, empresa_id, debit_account_id, credit_account_id, debit_cc_id, credit_cc_id ON accounting_journal_entries
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_journal_entries();

CREATE OR REPLACE FUNCTION erp_confere_empresa_account_refs() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM accounting_accounts a JOIN accounting_plans p ON p.id = a.plan_id
                    WHERE a.id = NEW.account_id AND p.enterprise_id = NEW.empresa_id) THEN
        PERFORM erp_recusa_empresa('accounting_account_refs', 'account_id', NEW.account_id::text);
    END IF;
    IF NEW.cost_center_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM cost_centers c WHERE c.id = NEW.cost_center_id AND c.enterprise_id IS DISTINCT FROM NEW.empresa_id) THEN
        PERFORM erp_recusa_empresa('accounting_account_refs', 'cost_center_id', NEW.cost_center_id::text);
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS zz_conferir_empresa_filha ON accounting_account_refs;
CREATE TRIGGER zz_conferir_empresa_filha
    BEFORE INSERT OR UPDATE OF account_id, empresa_id, cost_center_id ON accounting_account_refs
    FOR EACH ROW EXECUTE FUNCTION erp_confere_empresa_account_refs();
