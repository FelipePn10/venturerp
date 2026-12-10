BEGIN;
ALTER TABLE public.nfse
    DROP CONSTRAINT IF EXISTS nfse_ibscbs_valores_ck,
    DROP COLUMN IF EXISTS valor_cbs,
    DROP COLUMN IF EXISTS valor_ibs;
ALTER TABLE public.fiscal_cte
    DROP CONSTRAINT IF EXISTS fiscal_cte_ibscbs_ck,
    DROP COLUMN IF EXISTS valor_cbs,
    DROP COLUMN IF EXISTS valor_ibs;
COMMIT;
