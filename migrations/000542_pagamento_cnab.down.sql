DROP TABLE IF EXISTS payment_remittance_items;
DROP TABLE IF EXISTS payment_remittances;
ALTER TABLE contas_bancarias DROP CONSTRAINT IF EXISTS uq_contas_bancarias_empresa;
ALTER TABLE contas_pagar DROP CONSTRAINT IF EXISTS uq_contas_pagar_empresa;
ALTER TABLE contas_pagar DROP COLUMN IF EXISTS codigo_barras;
