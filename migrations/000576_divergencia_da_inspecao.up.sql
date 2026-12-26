-- O material reprovado na inspeção de recebimento pode ser cobrado do
-- fornecedor: a decisão do lote registra a divergência de qualidade (uma por
-- lote), que entra em "divergências a reclamar" da VATC0320.
ALTER TABLE receiving_divergences DROP CONSTRAINT receiving_divergences_divergence_type_check;
ALTER TABLE receiving_divergences ADD CONSTRAINT receiving_divergences_divergence_type_check
    CHECK (divergence_type IN ('SHORTAGE','EXCESS','DAMAGE','WRONG_ITEM','PRICE','DOCUMENT','LATE','OTHER','QUALITY'));
ALTER TABLE receiving_divergences ADD COLUMN quality_lot_id BIGINT REFERENCES quality_inspection_lots(id) ON DELETE CASCADE;
CREATE UNIQUE INDEX receiving_divergences_quality_lot_uk ON receiving_divergences (quality_lot_id) WHERE quality_lot_id IS NOT NULL;
