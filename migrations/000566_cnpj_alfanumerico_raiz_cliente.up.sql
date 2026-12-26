-- CNPJ alfanumérico (IN RFB 2.229/2024): a raiz do CNPJ do cliente (8 primeiras
-- posições, usada para o grupo econômico no crédito) passa a guardar as letras.
-- A consulta (lifecycle_pg) compara com a mesma expressão — o índice antigo, que
-- apagava tudo que não era número, deixou de servir.
DROP INDEX IF EXISTS ix_customers_cnpj_root;
CREATE INDEX ix_customers_cnpj_root
    ON customers (enterprise_id, (LEFT(regexp_replace(upper(document_number), '[^0-9A-Z]', '', 'g'), 8)))
 WHERE document_type = 'CNPJ';
