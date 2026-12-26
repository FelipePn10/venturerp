UPDATE fiscal_entry_items SET resolution_strategy = 'MANUAL' WHERE resolution_strategy = 'PEDIDO';
ALTER TABLE fiscal_entry_items DROP CONSTRAINT IF EXISTS chk_fiscal_item_resolution_strategy;
ALTER TABLE fiscal_entry_items ADD CONSTRAINT chk_fiscal_item_resolution_strategy
    CHECK (resolution_strategy IS NULL OR resolution_strategy IN
        ('CODIGO_EXATO','DESCRICAO','MANUAL','NAO_RESOLVIDO','EAN','HISTORICO'));
DROP INDEX IF EXISTS receiving_notices_chave_nfe_uk;
ALTER TABLE receiving_notices DROP COLUMN IF EXISTS fiscal_entry_id, DROP COLUMN IF EXISTS chave_nfe, DROP COLUMN IF EXISTS origem;
-- Refaz os gatilhos de conferência de empresa sem a coluna removida.
SELECT instalar_conferencia_de_empresa();
