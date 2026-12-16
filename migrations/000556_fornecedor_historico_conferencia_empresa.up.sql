-- supplier_history.supplier_code aponta para o fornecedor pelo código: a linha
-- do histórico tem de ser da mesma empresa do fornecedor. A 000555 criou a
-- tabela sem instalar a conferência (a 000553 e a 000554 instalaram).
SELECT instalar_conferencia_de_empresa();
