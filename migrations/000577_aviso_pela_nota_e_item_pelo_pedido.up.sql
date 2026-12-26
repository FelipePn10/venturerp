-- A NF-e do fornecedor é a fonte do aviso de recebimento: a nota importada
-- (XML, chave ou SEFAZ) com linhas de pedido abre o aviso previsto. O aviso
-- guarda de que nota veio, para não duplicar e para cair junto com ela.
ALTER TABLE receiving_notices
    ADD COLUMN origem          VARCHAR(10) NOT NULL DEFAULT 'MANUAL' CHECK (origem IN ('MANUAL', 'NFE')),
    ADD COLUMN chave_nfe       VARCHAR(44),
    ADD COLUMN fiscal_entry_id BIGINT REFERENCES fiscal_entries(id) ON DELETE SET NULL;
CREATE UNIQUE INDEX receiving_notices_chave_nfe_uk ON receiving_notices (enterprise_code, chave_nfe)
    WHERE chave_nfe IS NOT NULL AND status <> 'CANCELLED';

-- O item da nota sem vínculo pelo código do fornecedor pode vir da linha do
-- pedido que o fornecedor citou no XML (xPed/nItemPed).
ALTER TABLE fiscal_entry_items DROP CONSTRAINT IF EXISTS chk_fiscal_item_resolution_strategy;
ALTER TABLE fiscal_entry_items ADD CONSTRAINT chk_fiscal_item_resolution_strategy
    CHECK (resolution_strategy IS NULL OR resolution_strategy IN
        ('CODIGO_EXATO','DESCRICAO','MANUAL','NAO_RESOLVIDO','EAN','HISTORICO','PEDIDO'));
