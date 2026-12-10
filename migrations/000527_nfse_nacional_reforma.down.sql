BEGIN;

ALTER TABLE public.nfse
    DROP CONSTRAINT IF EXISTS nfse_codigo_tributacao_nacional_ck,
    DROP CONSTRAINT IF EXISTS nfse_codigo_nbs_ck,
    DROP CONSTRAINT IF EXISTS nfse_ibscbs_cst_ck,
    DROP CONSTRAINT IF EXISTS nfse_ibscbs_cclass_trib_ck,
    DROP CONSTRAINT IF EXISTS nfse_ibscbs_indicador_operacao_ck,
    DROP COLUMN IF EXISTS codigo_tributacao_nacional,
    DROP COLUMN IF EXISTS codigo_nbs,
    DROP COLUMN IF EXISTS ibscbs_cst,
    DROP COLUMN IF EXISTS ibscbs_cclass_trib,
    DROP COLUMN IF EXISTS ibscbs_indicador_operacao,
    DROP COLUMN IF EXISTS consumidor_final;
ALTER TABLE public.fiscal_configs DROP COLUMN IF EXISTS nfse_padrao;

COMMIT;
