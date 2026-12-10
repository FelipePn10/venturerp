BEGIN;

-- IPI de 2027 em diante (ADCT, art. 126, III, "a"; LC 214/2025, art. 454): as
-- alíquotas ficam zero, salvo os produtos com industrialização incentivada na
-- Zona Franca de Manaus, cuja lista sai em decreto. A marca fica no NCM (a
-- tabela é nacional, como o próprio NCM).
ALTER TABLE public.ncm_tax_table
    ADD COLUMN IF NOT EXISTS ipi_mantido_zfm BOOLEAN NOT NULL DEFAULT FALSE;

COMMENT ON COLUMN public.ncm_tax_table.ipi_mantido_zfm IS
    'Produto da lista de industrialização incentivada na ZFM: mantém o IPI a partir de 2027.';

-- Formação do preço com o IBS/CBS a partir de 2027. Na NF-e o IBS/CBS é sempre
-- "por fora": vItem e vNFTot somam IBS + CBS e o pagamento cobre o vNFTot
-- (NT 2026.008, VB01-10; NT 2025.002, YA03-10). A escolha é do preço:
--   POR_FORA: o preço negociado é o valor do produto; o cliente paga preço +
--             IBS + CBS.
--   EMBUTIDO: o preço negociado já contém o IBS/CBS; a nota do pedido tira o
--             tributo do preço (vProd = preço − IBS − CBS) e o cliente paga o
--             negociado.
-- Em 2026 o IBS/CBS é só informativo (LC 214/2025, art. 348) e não muda total.
ALTER TABLE public.ibscbs_parametros
    ADD COLUMN IF NOT EXISTS cobranca VARCHAR(10) NOT NULL DEFAULT 'POR_FORA';

ALTER TABLE public.ibscbs_parametros
    DROP CONSTRAINT IF EXISTS ibscbs_parametros_cobranca_check;
ALTER TABLE public.ibscbs_parametros
    ADD CONSTRAINT ibscbs_parametros_cobranca_check CHECK (cobranca IN ('POR_FORA', 'EMBUTIDO'));

COMMIT;
