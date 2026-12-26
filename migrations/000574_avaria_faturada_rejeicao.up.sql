-- O avariado que a doca recusou e o fornecedor faturou entra no almoxarifado
-- de rejeição da empresa (não é estoque utilizável) e espera a devolução.
-- A linha da nota guarda quanto foi para a rejeição e por qual movimento,
-- para o cancelamento da nota e a devolução ao fornecedor saírem de lá.
ALTER TABLE fiscal_entry_items
    ADD COLUMN IF NOT EXISTS qtd_rejeitada        NUMERIC(18,6) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS rejeicao_warehouse_id BIGINT REFERENCES warehouse(id),
    ADD COLUMN IF NOT EXISTS rejeicao_movement_id  BIGINT REFERENCES stock_movements(id);

ALTER TABLE fiscal_entry_items
    ADD CONSTRAINT fiscal_entry_items_qtd_rejeitada_ck CHECK (qtd_rejeitada >= 0);
