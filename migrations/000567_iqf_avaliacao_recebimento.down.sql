DROP INDEX IF EXISTS idx_quality_calibrations_supplier;
ALTER TABLE quality_calibrations DROP COLUMN IF EXISTS supplier_code;
UPDATE supplier_scorecard_snapshots
   SET quality_score = COALESCE(quality_score, 100), delivery_score = COALESCE(delivery_score, 100),
       commercial_score = COALESCE(commercial_score, 100), service_score = COALESCE(service_score, 100)
 WHERE quality_score IS NULL OR delivery_score IS NULL OR commercial_score IS NULL OR service_score IS NULL;
ALTER TABLE supplier_scorecard_snapshots
    ALTER COLUMN quality_score    SET NOT NULL,
    ALTER COLUMN delivery_score   SET NOT NULL,
    ALTER COLUMN commercial_score SET NOT NULL,
    ALTER COLUMN service_score    SET NOT NULL,
    DROP COLUMN IF EXISTS automatico,
    DROP COLUMN IF EXISTS price_score,
    DROP COLUMN IF EXISTS classe,
    DROP COLUMN IF EXISTS rnc_count,
    DROP COLUMN IF EXISTS documentation_score,
    DROP COLUMN IF EXISTS quantity_score;
DROP TABLE IF EXISTS supplier_receipt_checklists;
DROP TABLE IF EXISTS supplier_receipt_evaluation_overrides;
DROP TABLE IF EXISTS supplier_evaluation_settings;
SELECT instalar_conferencia_de_empresa();
