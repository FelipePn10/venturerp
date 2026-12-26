DROP TABLE IF EXISTS recuperacao_tratativas;

DELETE FROM recuperacao_divergencias WHERE NOT ativa;
DROP INDEX IF EXISTS uq_recuperacao_divergencia_ativa;
ALTER TABLE recuperacao_divergencias ADD CONSTRAINT recuperacao_divergencias_divergence_id_key UNIQUE (divergence_id);
ALTER TABLE recuperacao_divergencias DROP COLUMN ativa;

CREATE OR REPLACE FUNCTION erp_confere_divergencia_da_reclamacao() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM recuperacoes_fornecedor r
          JOIN enterprise e ON e.id = r.enterprise_id
          JOIN receiving_divergences d ON d.id = NEW.divergence_id AND d.enterprise_code = e.code
         WHERE r.id = NEW.recuperacao_id AND d.supplier_code = r.supplier_code) THEN
        RAISE EXCEPTION 'a divergência % não é deste fornecedor nesta empresa', NEW.divergence_id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END
$f$;

DELETE FROM recuperacoes_fornecedor WHERE origem = 'TRANSPORTE';
ALTER TABLE recuperacoes_fornecedor
    DROP CONSTRAINT IF EXISTS recuperacoes_fornecedor_transporte_check,
    DROP CONSTRAINT recuperacoes_fornecedor_origem_check,
    DROP CONSTRAINT IF EXISTS recuperacoes_fornecedor_desfecho_check,
    DROP CONSTRAINT IF EXISTS recuperacoes_fornecedor_desfecho_so_na_recusa,
    DROP CONSTRAINT IF EXISTS recuperacoes_fornecedor_contestacoes_check;
ALTER TABLE recuperacoes_fornecedor
    ADD CONSTRAINT recuperacoes_fornecedor_origem_check CHECK (origem IN ('GARANTIA', 'DOCA', 'INSPECAO'));
ALTER TABLE recuperacoes_fornecedor
    DROP COLUMN shipping_carrier_id,
    DROP COLUMN origem_recuperacao_id,
    DROP COLUMN contestacoes,
    DROP COLUMN desfecho;

SELECT instalar_conferencia_de_empresa();
