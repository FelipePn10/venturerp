-- Contrato de fornecedor (VCON0200) ligado ao pedido de compra.
--
-- Antes: a linha do pedido guardava o contrato sem conferir nada (outra
-- empresa, outro fornecedor, contrato suspenso ou vencido, item fora do
-- contrato) e o saldo do contrato só baixava pelo consumo manual — o pedido
-- comprava além do contratado sem ninguém saber.
--
-- Agora:
--   * contrato_item_comprometido(): quanto do item de contrato está em
--     pedidos aprovados (o pedido em aberto conta o pedido menos o
--     cancelado; o entregue/encerrado conta o recebido).
--   * a linha do pedido só aponta para contrato ATIVO, vigente, da mesma
--     empresa e do mesmo fornecedor do pedido, com o item e a unidade do
--     contrato;
--   * aprovar o pedido trava o item de contrato e recusa passar do saldo
--     (consumo manual + outros pedidos + este pedido). A trava serializa duas
--     aprovações do mesmo contrato ao mesmo tempo;
--   * trocar o fornecedor do pedido com linhas de contrato é recusado.
--
-- Mensagens em RAISE EXCEPTION (P0001) chegam ao usuário como regra de negócio.

BEGIN;

-- Vínculos que faltavam. NOT VALID + VALIDATE tolerante: base antiga com
-- órfão não trava a migração; linha nova é conferida sempre.
ALTER TABLE supplier_contracts
    ADD CONSTRAINT fk_supplier_contracts_supplier FOREIGN KEY (supplier_code) REFERENCES suppliers(code) NOT VALID;
ALTER TABLE supplier_contract_items
    ADD CONSTRAINT fk_supplier_contract_items_item FOREIGN KEY (item_code) REFERENCES items(code) NOT VALID;
UPDATE purchase_order_items p SET contract_code = NULL
 WHERE contract_code IS NOT NULL AND NOT EXISTS (SELECT 1 FROM supplier_contracts c WHERE c.id = p.contract_code);
ALTER TABLE purchase_order_items
    ADD CONSTRAINT fk_purchase_order_items_contract FOREIGN KEY (contract_code) REFERENCES supplier_contracts(id);
DO $v$
BEGIN
    BEGIN
        ALTER TABLE supplier_contracts VALIDATE CONSTRAINT fk_supplier_contracts_supplier;
    EXCEPTION WHEN foreign_key_violation THEN
        RAISE NOTICE 'contrato com fornecedor inexistente: a chave fica sem validar o legado';
    END;
    BEGIN
        ALTER TABLE supplier_contract_items VALIDATE CONSTRAINT fk_supplier_contract_items_item;
    EXCEPTION WHEN foreign_key_violation THEN
        RAISE NOTICE 'item de contrato com item inexistente: a chave fica sem validar o legado';
    END;
END
$v$;

CREATE INDEX IF NOT EXISTS idx_purchase_order_items_contract ON purchase_order_items(contract_code) WHERE contract_code IS NOT NULL;

-- Quanto do item de contrato está comprometido em pedidos (fora o pedido
-- p_exceto, para a aprovação somar o dele à parte).
CREATE OR REPLACE FUNCTION contrato_item_comprometido(p_item bigint, p_exceto bigint DEFAULT NULL)
RETURNS numeric LANGUAGE sql STABLE AS $f$
    SELECT COALESCE(SUM(
             CASE WHEN NOT poi.is_active OR poi.status IN ('CANCELLED', 'RECEIVED') OR po.status IN ('RECEIVED', 'CANCELLED')
                  THEN poi.received_qty
                  ELSE GREATEST(poi.requested_qty - poi.cancelled_qty, poi.received_qty) END), 0)
      FROM supplier_contract_items ci
      JOIN purchase_order_items poi ON poi.contract_code = ci.contract_id
                                   AND poi.item_code = ci.item_code
                                   AND COALESCE(poi.mask, '') = ci.mask
      JOIN purchase_orders po ON po.code = poi.purchase_order_code
     WHERE ci.id = p_item
       AND po.status IN ('APPROVED', 'PARTIAL', 'RECEIVED', 'CANCELLED')
       AND po.code IS DISTINCT FROM p_exceto
$f$;

-- "Hoje" no fuso da empresa (como o resto do sistema), não no da sessão.
CREATE OR REPLACE FUNCTION contrato_hoje(p_empresa bigint) RETURNS date LANGUAGE sql STABLE AS $f$
    SELECT (NOW() AT TIME ZONE COALESCE(
             (SELECT NULLIF(ns.timezone, '') FROM enterprise e JOIN enterprise_notification_settings ns ON ns.enterprise_id = e.id
               WHERE e.code = p_empresa), 'America/Sao_Paulo'))::date
$f$;

CREATE OR REPLACE FUNCTION situacao_do_contrato(p text) RETURNS text LANGUAGE sql IMMUTABLE AS $f$
    SELECT CASE p WHEN 'DRAFT' THEN 'rascunho' WHEN 'ACTIVE' THEN 'ativo' WHEN 'SUSPENDED' THEN 'suspenso'
                  WHEN 'CLOSED' THEN 'encerrado' WHEN 'CANCELLED' THEN 'cancelado' ELSE p END
$f$;

-- A linha do pedido aponta para um contrato que vale para ela.
CREATE OR REPLACE FUNCTION erp_confere_contrato_da_linha() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    po  record;
    c   record;
    ci  record;
BEGIN
    IF NEW.contract_code IS NULL THEN
        RETURN NEW;
    END IF;
    SELECT pp.enterprise_code, pp.supplier_code INTO po FROM purchase_orders pp WHERE pp.code = NEW.purchase_order_code;
    SELECT * INTO c FROM supplier_contracts WHERE id = NEW.contract_code;
    IF NOT FOUND OR c.enterprise_code IS DISTINCT FROM po.enterprise_code THEN
        RAISE EXCEPTION 'o contrato % não existe nesta empresa', NEW.contract_code;
    END IF;
    IF po.supplier_code IS DISTINCT FROM c.supplier_code THEN
        RAISE EXCEPTION 'o contrato % é do fornecedor %, e o pedido é do fornecedor %',
            c.contract_number, c.supplier_code, COALESCE(po.supplier_code::text, '(nenhum)');
    END IF;
    IF c.status <> 'ACTIVE' THEN
        RAISE EXCEPTION 'o contrato % não está ativo (situação: %)', c.contract_number, situacao_do_contrato(c.status);
    END IF;
    IF contrato_hoje(c.enterprise_code) < c.valid_from OR (c.valid_to IS NOT NULL AND contrato_hoje(c.enterprise_code) > c.valid_to) THEN
        RAISE EXCEPTION 'o contrato % não está vigente (de % a %)', c.contract_number,
            to_char(c.valid_from, 'DD/MM/YYYY'), COALESCE(to_char(c.valid_to, 'DD/MM/YYYY'), 'sem fim');
    END IF;
    SELECT * INTO ci FROM supplier_contract_items
     WHERE contract_id = c.id AND item_code = NEW.item_code AND mask = COALESCE(NEW.mask, '');
    IF NOT FOUND THEN
        RAISE EXCEPTION 'o item % não faz parte do contrato %', NEW.item_code || CASE WHEN COALESCE(NEW.mask, '') <> '' THEN ' (' || NEW.mask || ')' ELSE '' END,
            c.contract_number;
    END IF;
    IF NULLIF(btrim(ci.unit), '') IS NOT NULL AND NULLIF(btrim(NEW.purchase_uom), '') IS NOT NULL
       AND upper(btrim(ci.unit)) <> upper(btrim(NEW.purchase_uom)) THEN
        RAISE EXCEPTION 'o contrato % é em %, e a linha do pedido está em %', c.contract_number, ci.unit, NEW.purchase_uom;
    END IF;
    RETURN NEW;
END
$f$;

CREATE TRIGGER trg_contrato_da_linha
    BEFORE INSERT OR UPDATE OF contract_code, item_code, mask, purchase_uom ON purchase_order_items
    FOR EACH ROW WHEN (NEW.contract_code IS NOT NULL)
    EXECUTE FUNCTION erp_confere_contrato_da_linha();

-- Aprovar o pedido não passa do saldo do contrato; trocar o fornecedor não
-- deixa linha presa a contrato de outro fornecedor.
CREATE OR REPLACE FUNCTION erp_confere_saldo_do_contrato() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    l      record;
    ci     record;
    usado  numeric;
BEGIN
    IF NEW.supplier_code IS DISTINCT FROM OLD.supplier_code THEN
        SELECT sc.contract_number, sc.supplier_code INTO l
          FROM purchase_order_items poi JOIN supplier_contracts sc ON sc.id = poi.contract_code
         WHERE poi.purchase_order_code = NEW.code AND poi.is_active AND poi.status <> 'CANCELLED'
           AND sc.supplier_code IS DISTINCT FROM NEW.supplier_code
         LIMIT 1;
        IF FOUND THEN
            RAISE EXCEPTION 'o pedido tem linhas do contrato %, do fornecedor %: tire o contrato das linhas antes de trocar o fornecedor',
                l.contract_number, l.supplier_code;
        END IF;
    END IF;

    IF NEW.status <> 'APPROVED' OR OLD.status IN ('APPROVED', 'PARTIAL', 'RECEIVED') THEN
        RETURN NEW;
    END IF;
    FOR l IN
        SELECT sci.id AS item_id, SUM(poi.requested_qty - poi.cancelled_qty) AS qtd
          FROM purchase_order_items poi
          JOIN supplier_contract_items sci ON sci.contract_id = poi.contract_code
                                          AND sci.item_code = poi.item_code AND sci.mask = COALESCE(poi.mask, '')
         WHERE poi.purchase_order_code = NEW.code AND poi.is_active AND poi.status <> 'CANCELLED'
         GROUP BY sci.id
         ORDER BY sci.id   -- mesma ordem de trava em toda aprovação: sem deadlock
    LOOP
        -- A trava: outra aprovação do mesmo item de contrato espera esta terminar.
        SELECT ci2.*, sc.contract_number, sc.status AS situacao, sc.valid_from, sc.valid_to, sc.enterprise_code AS empresa INTO ci
          FROM supplier_contract_items ci2 JOIN supplier_contracts sc ON sc.id = ci2.contract_id
         WHERE ci2.id = l.item_id
           FOR UPDATE OF ci2;
        IF ci.situacao <> 'ACTIVE' THEN
            RAISE EXCEPTION 'o contrato % não está ativo (situação: %): tire o contrato das linhas ou reative-o',
                ci.contract_number, situacao_do_contrato(ci.situacao);
        END IF;
        IF contrato_hoje(ci.empresa) < ci.valid_from OR (ci.valid_to IS NOT NULL AND contrato_hoje(ci.empresa) > ci.valid_to) THEN
            RAISE EXCEPTION 'o contrato % não está vigente (de % a %)', ci.contract_number,
                to_char(ci.valid_from, 'DD/MM/YYYY'), COALESCE(to_char(ci.valid_to, 'DD/MM/YYYY'), 'sem fim');
        END IF;
        usado := ci.consumed_qty + contrato_item_comprometido(ci.id, NEW.code);
        IF usado + l.qtd > ci.contracted_qty THEN
            RAISE EXCEPTION 'o pedido passa do saldo do contrato %: o item % tem saldo de % e o pedido pede %',
                ci.contract_number, ci.item_code || CASE WHEN ci.mask <> '' THEN ' (' || ci.mask || ')' ELSE '' END,
                trim_scale(GREATEST(ci.contracted_qty - usado, 0)), trim_scale(l.qtd);
        END IF;
    END LOOP;
    RETURN NEW;
END
$f$;

CREATE TRIGGER trg_saldo_do_contrato
    BEFORE UPDATE OF status, supplier_code ON purchase_orders
    FOR EACH ROW EXECUTE FUNCTION erp_confere_saldo_do_contrato();

SELECT instalar_conferencia_de_empresa();

COMMIT;
