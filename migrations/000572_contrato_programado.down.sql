DROP TABLE IF EXISTS supplier_contract_events;
DROP TABLE IF EXISTS supplier_contract_releases;
ALTER TABLE supplier_contract_items DROP COLUMN IF EXISTS period_qty;
ALTER TABLE supplier_contract_items DROP COLUMN IF EXISTS release_qty;
DROP TABLE IF EXISTS supplier_contract_terms;
DROP TABLE IF EXISTS economic_index_values;
DROP TABLE IF EXISTS economic_indices;
SELECT instalar_conferencia_de_empresa();
