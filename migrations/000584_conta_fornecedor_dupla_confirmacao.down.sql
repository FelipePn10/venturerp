DROP TRIGGER IF EXISTS trg_supplier_bank_accounts_confirmacao ON supplier_bank_accounts;
DROP FUNCTION IF EXISTS supplier_bank_accounts_confirmacao();
ALTER TABLE supplier_bank_accounts
    DROP COLUMN IF EXISTS confirmada_por,
    DROP COLUMN IF EXISTS confirmada_em,
    DROP COLUMN IF EXISTS alterada_em,
    DROP COLUMN IF EXISTS alterada_por;
