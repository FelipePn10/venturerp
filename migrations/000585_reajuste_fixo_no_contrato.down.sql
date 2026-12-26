ALTER TABLE supplier_contract_terms DROP CONSTRAINT supplier_contract_terms_adjustment_index_fkey;
ALTER TABLE supplier_contract_terms DROP COLUMN adjustment_index_ref;
-- O FIXO não volta para a chave antiga: quem gravou reajuste fixo fica sem índice.
UPDATE supplier_contract_terms SET adjustment_index = NULL WHERE adjustment_index = 'FIXO';
ALTER TABLE supplier_contract_terms
    ADD CONSTRAINT supplier_contract_terms_adjustment_index_fkey
    FOREIGN KEY (adjustment_index) REFERENCES economic_indices(code);
