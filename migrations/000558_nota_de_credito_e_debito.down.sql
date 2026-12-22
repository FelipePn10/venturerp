-- Notas de crédito/débito já emitidas são documento fiscal: o down não as
-- apaga nem as converte. Recusa com mensagem clara em vez de falhar no CHECK.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM public.fiscal_exits WHERE finalidade IN (5, 6)) THEN
        RAISE EXCEPTION 'há notas de crédito/débito (finalidade 5/6) gravadas: o down da 000554 não pode removê-las';
    END IF;
END $$;

DROP TRIGGER IF EXISTS trg_confere_nota_ajustada ON public.fiscal_exits;
DROP FUNCTION IF EXISTS erp_confere_nota_ajustada();
ALTER TABLE public.fiscal_exits DROP CONSTRAINT IF EXISTS chk_fiscal_exits_tipo_nota_ajuste;
DROP INDEX IF EXISTS public.idx_fiscal_exits_nota_ajustada;
ALTER TABLE public.fiscal_exits
    DROP COLUMN IF EXISTS nota_ajustada_id,
    DROP COLUMN IF EXISTS tipo_nota_ajuste;
ALTER TABLE public.fiscal_exits DROP CONSTRAINT IF EXISTS fiscal_exits_finalidade_check;
ALTER TABLE public.fiscal_exits ADD CONSTRAINT fiscal_exits_finalidade_check CHECK (finalidade IN (1, 2, 3, 4));
