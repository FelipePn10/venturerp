-- CFOP de entrada corrigido à mão na conferência da nota.
--
-- A preparação da nota recalcula o CFOP de entrada a cada gravação (operação,
-- finalidade da compra e UFs). Sem esta marca, a correção manual (1556 para uso
-- e consumo, por exemplo) voltava ao automático na próxima gravação da
-- conferência ou na resolução de uma unidade, e ia errada para o livro fiscal.
ALTER TABLE fiscal_entry_items
    ADD COLUMN cfop_entrada_manual BOOLEAN NOT NULL DEFAULT false;

COMMENT ON COLUMN fiscal_entry_items.cfop_entrada_manual IS
    'O CFOP de entrada foi informado na conferência: a preparação da nota não o recalcula.';
