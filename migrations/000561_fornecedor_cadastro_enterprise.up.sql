-- Cadastro de fornecedor: CNPJ/CPF único por empresa.
--
-- O documento era comparado como foi digitado: "52.454.668/0001-02" e
-- "52454668000102" pareciam fornecedores diferentes — a nota de entrada não
-- achava o cadastro e o mesmo CNPJ foi cadastrado duas vezes (Tecnofer,
-- códigos 16 e 22). A coluna gerada guarda o documento sem máscara — dígitos e
-- letras maiúsculas, para o CNPJ alfanumérico (IN RFB 2.229/2024) entrar no
-- mesmo índice sem reescrever a tabela depois — e é por ela que o cadastro, a
-- busca e a nota de entrada comparam.

ALTER TABLE suppliers
    ADD COLUMN document_digits TEXT GENERATED ALWAYS AS (regexp_replace(upper(document_number), '[^0-9A-Z]', '', 'g')) STORED;

-- dedup:inicio
-- Duplicata ativa sem movimento sai de cena (fica inativa, nada se apaga).
-- Fica o cadastro COM movimento; entre iguais, o de menor código. Movimento é
-- qualquer tabela que aponte o fornecedor pelo código (colunas supplier_code /
-- fornecedor_id), varrida no catálogo para não esquecer nenhuma. Se as duas
-- duplicatas têm movimento, a migração para e lista, para alguém escolher.
CREATE TEMP TABLE fornecedor_em_uso (code BIGINT PRIMARY KEY);
DO $$
DECLARE
    c RECORD;
BEGIN
    FOR c IN
        SELECT col.table_name, col.column_name
          FROM information_schema.columns col
          JOIN information_schema.tables tb
            ON tb.table_schema = col.table_schema AND tb.table_name = col.table_name AND tb.table_type = 'BASE TABLE'
         WHERE col.table_schema = current_schema()
           AND col.column_name IN ('supplier_code', 'fornecedor_id')
           AND col.data_type IN ('bigint', 'integer')
           AND col.table_name NOT IN ('suppliers', 'supplier_history')  -- o histórico não é movimento
    LOOP
        EXECUTE format('INSERT INTO fornecedor_em_uso SELECT DISTINCT %1$I FROM %2$I WHERE %1$I IS NOT NULL ON CONFLICT DO NOTHING',
                       c.column_name, c.table_name);
    END LOOP;
END $$;
-- Terceiro de operação externa do roteiro: operations.supplier_id e
-- route_operations.supplier_id guardam o CÓDIGO (a tela grava o código), mesmo
-- com o nome "_id"; a geração da OS de terceiro aceita também o id. Um id que
-- coincida com outro código só faz os dois contarem como usados — a migração
-- para e lista, que é o lado seguro.
INSERT INTO fornecedor_em_uso
SELECT DISTINCT s.code
  FROM suppliers s
  JOIN (SELECT supplier_id AS v FROM operations WHERE supplier_id IS NOT NULL
        UNION SELECT supplier_id FROM route_operations WHERE supplier_id IS NOT NULL) x
    ON x.v = s.code OR x.v = s.id
ON CONFLICT DO NOTHING;

WITH dup AS (
    SELECT s.id, s.code,
           ROW_NUMBER() OVER (PARTITION BY s.enterprise_id, s.document_digits
                              ORDER BY (u.code IS NOT NULL) DESC, s.code) AS ordem
      FROM suppliers s
      LEFT JOIN fornecedor_em_uso u ON u.code = s.code
     WHERE s.is_active AND s.document_type IN ('CNPJ', 'CPF') AND s.document_digits <> ''
)
UPDATE suppliers s
   SET is_active = FALSE, updated_at = NOW()
  FROM dup
 WHERE dup.id = s.id AND dup.ordem > 1
   AND NOT EXISTS (SELECT 1 FROM fornecedor_em_uso u WHERE u.code = s.code);

DROP TABLE fornecedor_em_uso;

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
-- dedup:fim

CREATE UNIQUE INDEX ux_suppliers_documento_ativo
    ON suppliers (enterprise_id, document_digits)
 WHERE is_active AND document_type IN ('CNPJ', 'CPF') AND document_digits <> '';
