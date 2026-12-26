-- O fornecedor ressarce a avaria uma vez só.
--
-- A devolução de compra do material avariado (ou reprovado na inspeção) que a
-- reclamação cobra QUITA a reclamação — forma DEVOLUCAO — sem abater o título
-- de novo; o débito ou a nota de crédito só abatem o que a devolução ainda não
-- cobriu. Se a reclamação já foi ressarcida em dinheiro, a devolução do mesmo
-- material não abate o título outra vez.
--
-- A trilha (recuperacao_abatimentos) passa a ter o tipo de cada passo:
--   TITULO / CREDITO          ressarcimento em dinheiro (migração 575);
--   DEVOLUCAO                 a devolução cobriu esta quantidade da linha;
--   DESCONTADO_NA_DEVOLUCAO   a devolução deixou de abater porque a reclamação
--                             já tinha ressarcido esta quantidade em dinheiro.
ALTER TABLE recuperacoes_fornecedor DROP CONSTRAINT recuperacoes_fornecedor_forma_check;
ALTER TABLE recuperacoes_fornecedor ADD CONSTRAINT recuperacoes_fornecedor_forma_check
    CHECK (forma IN ('NOTA_CREDITO', 'DEBITO', 'REPOSICAO', 'DESCONTO', 'DEVOLUCAO'));

ALTER TABLE recuperacao_abatimentos
    ADD COLUMN tipo                     VARCHAR(24),
    ADD COLUMN fiscal_exit_id           BIGINT REFERENCES fiscal_exits(id),
    ADD COLUMN purchase_order_item_code BIGINT REFERENCES purchase_order_items(code),
    ADD COLUMN quantidade               NUMERIC(18,6),
    ADD COLUMN situacao_anterior        VARCHAR(12),
    ADD COLUMN estornado_em             TIMESTAMPTZ;
UPDATE recuperacao_abatimentos SET tipo = CASE WHEN conta_pagar_id IS NOT NULL THEN 'TITULO' ELSE 'CREDITO' END;
ALTER TABLE recuperacao_abatimentos ALTER COLUMN tipo SET NOT NULL;
ALTER TABLE recuperacao_abatimentos DROP CONSTRAINT recuperacao_abatimentos_check;
ALTER TABLE recuperacao_abatimentos ADD CONSTRAINT recuperacao_abatimentos_tipo_ck CHECK (
       (tipo = 'TITULO'  AND conta_pagar_id IS NOT NULL AND conta_receber_id IS NULL AND fiscal_exit_id IS NULL)
    OR (tipo = 'CREDITO' AND conta_receber_id IS NOT NULL AND conta_pagar_id IS NULL AND fiscal_exit_id IS NULL)
    OR (tipo IN ('DEVOLUCAO', 'DESCONTADO_NA_DEVOLUCAO') AND fiscal_exit_id IS NOT NULL
        AND conta_pagar_id IS NULL AND conta_receber_id IS NULL AND quantidade > 0 AND purchase_order_item_code IS NOT NULL));
CREATE INDEX recuperacao_abatimentos_saida_idx ON recuperacao_abatimentos (fiscal_exit_id) WHERE fiscal_exit_id IS NOT NULL;

CREATE OR REPLACE FUNCTION erp_confere_abatimento_da_reclamacao() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM recuperacoes_fornecedor r WHERE r.id = NEW.recuperacao_id AND r.enterprise_id = NEW.enterprise_id)
       OR (NEW.conta_pagar_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM contas_pagar c WHERE c.id = NEW.conta_pagar_id AND c.enterprise_id = NEW.enterprise_id))
       OR (NEW.conta_receber_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM contas_receber c WHERE c.id = NEW.conta_receber_id AND c.enterprise_id = NEW.enterprise_id))
       OR (NEW.fiscal_exit_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM fiscal_exits s WHERE s.id = NEW.fiscal_exit_id AND s.enterprise_id = NEW.enterprise_id)) THEN
        RAISE EXCEPTION 'o abatimento da reclamação % mistura empresas', NEW.recuperacao_id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END $f$;

SELECT instalar_conferencia_de_empresa();
