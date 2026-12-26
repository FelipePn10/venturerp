ALTER TABLE fiscal_entry_items DROP CONSTRAINT IF EXISTS fiscal_entry_items_qtd_rejeitada_ck;
ALTER TABLE fiscal_entry_items
    DROP COLUMN IF EXISTS rejeicao_movement_id,
    DROP COLUMN IF EXISTS rejeicao_warehouse_id,
    DROP COLUMN IF EXISTS qtd_rejeitada;
