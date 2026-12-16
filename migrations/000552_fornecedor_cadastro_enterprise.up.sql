-- Cadastro de fornecedor: CNPJ/CPF único por empresa.
--
-- O documento era comparado como foi digitado: "52.454.668/0001-02" e
-- "52454668000102" pareciam fornecedores diferentes — a nota de entrada não
-- achava o cadastro e o mesmo CNPJ foi cadastrado duas vezes (Tecnofer,
-- códigos 16 e 22). A coluna gerada guarda só os dígitos e é por ela que o
-- cadastro, a busca e a nota de entrada comparam.

ALTER TABLE suppliers
    ADD COLUMN document_digits TEXT GENERATED ALWAYS AS (regexp_replace(document_number, '\D', '', 'g')) STORED;

-- Duplicata ativa que nunca foi usada sai de cena (fica inativa, nada se
-- apaga): vale o cadastro de menor código. Duplicata com movimento não é
-- decidida aqui — a migração para e lista, para alguém escolher qual fica.
WITH dup AS (
    SELECT s.id, s.code,
           ROW_NUMBER() OVER (PARTITION BY s.enterprise_id, s.document_digits ORDER BY s.code) AS ordem
      FROM suppliers s
     WHERE s.is_active AND s.document_type IN ('CNPJ', 'CPF') AND s.document_digits <> ''
)
UPDATE suppliers s
   SET is_active = FALSE, updated_at = NOW()
  FROM dup
 WHERE dup.id = s.id AND dup.ordem > 1
   AND NOT EXISTS (SELECT 1 FROM purchase_orders o WHERE o.supplier_code = s.code)
   AND NOT EXISTS (SELECT 1 FROM fiscal_entries f WHERE f.supplier_code = s.code)
   AND NOT EXISTS (SELECT 1 FROM item_preferred_suppliers i WHERE i.supplier_code = s.code)
   AND NOT EXISTS (SELECT 1 FROM purchase_quotation_suppliers q WHERE q.supplier_code = s.code)
   AND NOT EXISTS (SELECT 1 FROM contas_pagar c WHERE c.fornecedor_id = s.code);

DO $$
DECLARE
    lista TEXT;
BEGIN
    SELECT string_agg(format('empresa %s, documento %s: códigos %s', enterprise_id, document_digits, codigos), '; ')
      INTO lista
      FROM (SELECT enterprise_id, document_digits, string_agg(code::text, ', ' ORDER BY code) AS codigos
              FROM suppliers
             WHERE is_active AND document_type IN ('CNPJ', 'CPF') AND document_digits <> ''
             GROUP BY 1, 2 HAVING COUNT(*) > 1) d;
    IF lista IS NOT NULL THEN
        RAISE EXCEPTION 'fornecedores ativos com o mesmo CNPJ/CPF e com movimento — inative um de cada antes de atualizar: %', lista;
    END IF;
END $$;

CREATE UNIQUE INDEX ux_suppliers_documento_ativo
    ON suppliers (enterprise_id, document_digits)
 WHERE is_active AND document_type IN ('CNPJ', 'CPF') AND document_digits <> '';
