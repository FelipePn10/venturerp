DELETE FROM receiving_divergences WHERE divergence_type = 'QUALITY';
DROP INDEX IF EXISTS receiving_divergences_quality_lot_uk;
ALTER TABLE receiving_divergences DROP COLUMN IF EXISTS quality_lot_id;
ALTER TABLE receiving_divergences DROP CONSTRAINT receiving_divergences_divergence_type_check;
ALTER TABLE receiving_divergences ADD CONSTRAINT receiving_divergences_divergence_type_check
    CHECK (divergence_type IN ('SHORTAGE','EXCESS','DAMAGE','WRONG_ITEM','PRICE','DOCUMENT','LATE','OTHER'));
-- Refaz os gatilhos de conferência de empresa sem a coluna removida.
SELECT instalar_conferencia_de_empresa();
