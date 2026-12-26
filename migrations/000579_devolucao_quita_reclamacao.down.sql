DELETE FROM recuperacao_abatimentos WHERE tipo IN ('DEVOLUCAO', 'DESCONTADO_NA_DEVOLUCAO');
UPDATE recuperacoes_fornecedor SET forma = 'NOTA_CREDITO' WHERE forma = 'DEVOLUCAO';
DROP INDEX IF EXISTS recuperacao_abatimentos_saida_idx;
ALTER TABLE recuperacao_abatimentos DROP CONSTRAINT IF EXISTS recuperacao_abatimentos_tipo_ck;
ALTER TABLE recuperacao_abatimentos DROP COLUMN IF EXISTS tipo, DROP COLUMN IF EXISTS fiscal_exit_id, DROP COLUMN IF EXISTS purchase_order_item_code,
    DROP COLUMN IF EXISTS quantidade, DROP COLUMN IF EXISTS situacao_anterior, DROP COLUMN IF EXISTS estornado_em;
ALTER TABLE recuperacao_abatimentos ADD CONSTRAINT recuperacao_abatimentos_check CHECK (num_nonnulls(conta_pagar_id, conta_receber_id) = 1);
ALTER TABLE recuperacoes_fornecedor DROP CONSTRAINT recuperacoes_fornecedor_forma_check;
ALTER TABLE recuperacoes_fornecedor ADD CONSTRAINT recuperacoes_fornecedor_forma_check
    CHECK (forma IN ('NOTA_CREDITO', 'DEBITO', 'REPOSICAO', 'DESCONTO'));
SELECT instalar_conferencia_de_empresa();
