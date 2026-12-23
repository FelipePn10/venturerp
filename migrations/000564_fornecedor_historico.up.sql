-- Histórico do cadastro de fornecedor, gravado pelo banco em toda alteração
-- (tela, importação ou outro processo), no molde do item_historico (mig 439).
-- Inclui a conta bancária/PIX: trocar a conta de pagamento é o golpe clássico
-- contra o contas a pagar, e precisa ficar rastreado com o autor.
-- Autor e motivo vêm de venture.supplier_actor / venture.supplier_reason.

CREATE TABLE supplier_history (
    id            BIGSERIAL   PRIMARY KEY,
    enterprise_id BIGINT      NOT NULL,
    supplier_code BIGINT      NOT NULL,
    evento        VARCHAR(12) NOT NULL CHECK (evento IN ('CRIACAO', 'ALTERACAO', 'BLOQUEIO', 'DESBLOQUEIO')),
    campo         VARCHAR(80),
    antes         JSONB,
    depois        JSONB,
    motivo        TEXT,
    por           UUID,
    ocorrido_em   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_supplier_history_fornecedor ON supplier_history (enterprise_id, supplier_code, ocorrido_em DESC, id DESC);

CREATE OR REPLACE FUNCTION supplier_history_imutavel() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'o histórico do cadastro de fornecedor não pode ser alterado nem apagado';
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_supplier_history_imutavel BEFORE UPDATE OR DELETE ON supplier_history
    FOR EACH ROW WHEN (pg_trigger_depth() = 0) EXECUTE FUNCTION supplier_history_imutavel();

-- Valor que não é UUID (sessão de serviço, teste) vira autor desconhecido.
CREATE OR REPLACE FUNCTION supplier_ator() RETURNS UUID AS $$
    SELECT CASE WHEN v ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN v::uuid END
      FROM (SELECT current_setting('venture.supplier_actor', true) AS v) s
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION supplier_registrar_historico() RETURNS trigger AS $$
DECLARE
    -- Colunas de sistema (carimbos, coluna calculada, consulta à SEFAZ/Receita)
    -- não são alteração de cadastro.
    ignorar CONSTANT TEXT[] := ARRAY['id', 'updated_at', 'created_at', 'document_digits', 'last_sefaz_query',
                                     'last_sefaz_update', 'sefaz_update_user', 'registration_checked_at'];
    bloqueio CONSTANT TEXT[] := ARRAY['blocked', 'block_reason', 'block_scope'];
    antes  JSONB;
    depois JSONB;
    k      TEXT;
    motivo TEXT := NULLIF(current_setting('venture.supplier_reason', true), '');
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO supplier_history (enterprise_id, supplier_code, evento, por, motivo)
        VALUES (NEW.enterprise_id, NEW.code, 'CRIACAO', COALESCE(supplier_ator(), NEW.created_by), motivo);
        RETURN NEW;
    END IF;
    antes  := to_jsonb(OLD) - ignorar;
    depois := to_jsonb(NEW) - ignorar;
    IF OLD.blocked IS DISTINCT FROM NEW.blocked THEN
        INSERT INTO supplier_history (enterprise_id, supplier_code, evento, antes, depois, por, motivo)
        VALUES (NEW.enterprise_id, NEW.code, CASE WHEN NEW.blocked THEN 'BLOQUEIO' ELSE 'DESBLOQUEIO' END,
                jsonb_build_object('motivo', OLD.block_reason, 'abrangencia', OLD.block_scope),
                jsonb_build_object('motivo', NEW.block_reason, 'abrangencia', NEW.block_scope),
                supplier_ator(), COALESCE(motivo, CASE WHEN NEW.blocked THEN NEW.block_reason ELSE OLD.block_reason END));
        antes  := antes - bloqueio;
        depois := depois - bloqueio;
    END IF;
    FOR k IN SELECT jsonb_object_keys(depois) LOOP
        IF antes -> k IS DISTINCT FROM depois -> k THEN
            INSERT INTO supplier_history (enterprise_id, supplier_code, evento, campo, antes, depois, por, motivo)
            VALUES (NEW.enterprise_id, NEW.code, 'ALTERACAO', k, antes -> k, depois -> k, supplier_ator(), motivo);
        END IF;
    END LOOP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_suppliers_historico AFTER INSERT OR UPDATE ON suppliers
    FOR EACH ROW EXECUTE FUNCTION supplier_registrar_historico();

-- Conta bancária/PIX: um registro por inclusão ou alteração, campo
-- "conta_bancaria:<id>", com a conta inteira antes e depois.
CREATE OR REPLACE FUNCTION supplier_bank_accounts_historico() RETURNS trigger AS $$
DECLARE
    ignorar CONSTANT TEXT[] := ARRAY['id', 'enterprise_id', 'supplier_id', 'created_at', 'created_by'];
    antes  JSONB := CASE WHEN TG_OP = 'UPDATE' THEN to_jsonb(OLD) - ignorar END;
    depois JSONB := to_jsonb(NEW) - ignorar;
BEGIN
    IF antes IS NOT DISTINCT FROM depois THEN
        RETURN NEW;
    END IF;
    INSERT INTO supplier_history (enterprise_id, supplier_code, evento, campo, antes, depois, por, motivo)
    SELECT NEW.enterprise_id, s.code, 'ALTERACAO', 'conta_bancaria:' || NEW.id, antes, depois,
           COALESCE(supplier_ator(), NEW.created_by), NULLIF(current_setting('venture.supplier_reason', true), '')
      FROM suppliers s WHERE s.id = NEW.supplier_id;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_supplier_bank_accounts_historico AFTER INSERT OR UPDATE ON supplier_bank_accounts
    FOR EACH ROW EXECUTE FUNCTION supplier_bank_accounts_historico();
