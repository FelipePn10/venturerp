DROP INDEX IF EXISTS ix_customers_cnpj_root;
CREATE INDEX ix_customers_cnpj_root
    ON customers (enterprise_id, (LEFT(regexp_replace(document_number, '\D', '', 'g'), 8)))
 WHERE document_type = 'CNPJ';
