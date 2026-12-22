ALTER TABLE public.ibscbs_parametros
    DROP COLUMN IF EXISTS simples_aliq_ibs,
    DROP COLUMN IF EXISTS simples_aliq_cbs,
    DROP COLUMN IF EXISTS simples_atividade,
    DROP COLUMN IF EXISTS simples_regime_regular;
