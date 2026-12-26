-- "Percentual fixo combinado" (adjustment_index = 'FIXO') não é índice do Banco
-- Central e não está em economic_indices: a chave estrangeira recusava o FIXO
-- e a programação do contrato com reajuste fixo nunca gravava (VCON0200).
-- A chave passa a valer sobre uma coluna gerada que é nula no FIXO: o índice
-- real continua conferido. O nome da restrição é o mesmo, porque o repositório
-- traduz o erro por ele.
ALTER TABLE supplier_contract_terms DROP CONSTRAINT supplier_contract_terms_adjustment_index_fkey;

ALTER TABLE supplier_contract_terms
    ADD COLUMN adjustment_index_ref TEXT GENERATED ALWAYS AS (NULLIF(adjustment_index, 'FIXO')) STORED;

ALTER TABLE supplier_contract_terms
    ADD CONSTRAINT supplier_contract_terms_adjustment_index_fkey
    FOREIGN KEY (adjustment_index_ref) REFERENCES economic_indices(code);

SELECT instalar_conferencia_de_empresa();
