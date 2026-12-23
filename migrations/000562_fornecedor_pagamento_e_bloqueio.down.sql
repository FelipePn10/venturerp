DROP TABLE IF EXISTS supplier_bank_accounts;
DROP FUNCTION IF EXISTS supplier_bank_accounts_confere_empresa();
ALTER TABLE suppliers
    DROP CONSTRAINT IF EXISTS chk_suppliers_tax_regime,
    DROP CONSTRAINT IF EXISTS chk_suppliers_default_payment_method,
    DROP CONSTRAINT IF EXISTS chk_suppliers_block_scope,
    DROP COLUMN IF EXISTS tax_regime,
    DROP COLUMN IF EXISTS registration_status,
    DROP COLUMN IF EXISTS registration_checked_at,
    DROP COLUMN IF EXISTS default_payment_method,
    DROP COLUMN IF EXISTS block_scope;
