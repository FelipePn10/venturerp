-- Nota de crédito (finNFe 5) e nota de débito (finNFe 6) da reforma tributária
-- (NT 2025.002): ajustam só o IBS/CBS de uma NF-e de venda já autorizada — o
-- desconto concedido depois da nota (crédito 04, redução de valores) e a multa
-- e os juros cobrados do cliente (débito 04).
--
-- tipo_nota_ajuste: tpNFCredito (finalidade 5) ou tpNFDebito (finalidade 6).
-- nota_ajustada_id: a NF-e de venda ajustada (a chave dela vai em
-- nfe_referenciada). A conferência automática de empresa ignora FK para a
-- própria tabela: o gatilho abaixo faz a mesma conferência (erro 23503).
ALTER TABLE public.fiscal_exits DROP CONSTRAINT IF EXISTS fiscal_exits_finalidade_check;
ALTER TABLE public.fiscal_exits
    ADD CONSTRAINT fiscal_exits_finalidade_check CHECK (finalidade IN (1, 2, 3, 4, 5, 6)),
    ADD COLUMN IF NOT EXISTS tipo_nota_ajuste VARCHAR(2),
    ADD COLUMN IF NOT EXISTS nota_ajustada_id BIGINT REFERENCES public.fiscal_exits(id),
    ADD CONSTRAINT chk_fiscal_exits_tipo_nota_ajuste CHECK (
        (finalidade IN (5, 6)) = (tipo_nota_ajuste IS NOT NULL AND nota_ajustada_id IS NOT NULL));

CREATE INDEX IF NOT EXISTS idx_fiscal_exits_nota_ajustada ON public.fiscal_exits (nota_ajustada_id) WHERE nota_ajustada_id IS NOT NULL;

CREATE OR REPLACE FUNCTION erp_confere_nota_ajustada() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.nota_ajustada_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM public.fiscal_exits p WHERE p.id = NEW.nota_ajustada_id AND p.enterprise_id = NEW.enterprise_id) THEN
        RAISE EXCEPTION 'a nota ajustada % não é da empresa %', NEW.nota_ajustada_id, NEW.enterprise_id
            USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS trg_confere_nota_ajustada ON public.fiscal_exits;
CREATE TRIGGER trg_confere_nota_ajustada BEFORE INSERT OR UPDATE OF nota_ajustada_id, enterprise_id ON public.fiscal_exits
    FOR EACH ROW EXECUTE FUNCTION erp_confere_nota_ajustada();
