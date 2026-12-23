DROP TRIGGER IF EXISTS trg_supplier_bank_accounts_historico ON supplier_bank_accounts;
DROP TRIGGER IF EXISTS trg_suppliers_historico ON suppliers;
DROP FUNCTION IF EXISTS supplier_bank_accounts_historico();
DROP FUNCTION IF EXISTS supplier_registrar_historico();
DROP FUNCTION IF EXISTS supplier_ator();
DROP TABLE IF EXISTS supplier_history;
DROP FUNCTION IF EXISTS supplier_history_imutavel();
