-- O ressarcimento da reclamação ao fornecedor em dinheiro (nota de crédito ou
-- débito em título) abate o título em aberto do pedido; o que não cabe vira
-- crédito a receber do fornecedor. Esta é a trilha: de que reclamação veio cada
-- abatimento e cada crédito.
CREATE TABLE recuperacao_abatimentos (
    id               BIGSERIAL     PRIMARY KEY,
    enterprise_id    BIGINT        NOT NULL REFERENCES enterprise(id),
    recuperacao_id   BIGINT        NOT NULL REFERENCES recuperacoes_fornecedor(id) ON DELETE CASCADE,
    conta_pagar_id   BIGINT        REFERENCES contas_pagar(id),
    conta_receber_id BIGINT        REFERENCES contas_receber(id),
    valor            NUMERIC(15,2) NOT NULL CHECK (valor > 0),
    quitou_titulo    BOOLEAN       NOT NULL DEFAULT FALSE,
    created_at       TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(conta_pagar_id, conta_receber_id) = 1)
);
CREATE INDEX recuperacao_abatimentos_recuperacao_idx ON recuperacao_abatimentos (recuperacao_id);

CREATE OR REPLACE FUNCTION erp_confere_abatimento_da_reclamacao() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM recuperacoes_fornecedor r WHERE r.id = NEW.recuperacao_id AND r.enterprise_id = NEW.enterprise_id)
       OR (NEW.conta_pagar_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM contas_pagar c WHERE c.id = NEW.conta_pagar_id AND c.enterprise_id = NEW.enterprise_id))
       OR (NEW.conta_receber_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM contas_receber c WHERE c.id = NEW.conta_receber_id AND c.enterprise_id = NEW.enterprise_id)) THEN
        RAISE EXCEPTION 'o abatimento da reclamação % mistura empresas', NEW.recuperacao_id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END $f$;
CREATE TRIGGER trg_confere_abatimento_da_reclamacao BEFORE INSERT OR UPDATE ON recuperacao_abatimentos
    FOR EACH ROW EXECUTE FUNCTION erp_confere_abatimento_da_reclamacao();

SELECT instalar_conferencia_de_empresa();
