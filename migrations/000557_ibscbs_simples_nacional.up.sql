-- Simples Nacional na NF-e de 2027 (NT 2026.005): alíquotas efetivas do IBS e
-- da CBS do DAS (em %, informadas pelo contador a cada mês), o código de
-- atividade das linhas tributadas (cAtivSN 01 a 04) e a opção pelo regime
-- regular do IBS/CBS (tpRegimeIBSCBS = 1). Só vale para empresa do Simples.
ALTER TABLE public.ibscbs_parametros
    ADD COLUMN IF NOT EXISTS simples_aliq_ibs NUMERIC(7,4) CHECK (simples_aliq_ibs >= 0 AND simples_aliq_ibs < 100),
    ADD COLUMN IF NOT EXISTS simples_aliq_cbs NUMERIC(7,4) CHECK (simples_aliq_cbs >= 0 AND simples_aliq_cbs < 100),
    ADD COLUMN IF NOT EXISTS simples_atividade VARCHAR(2) NOT NULL DEFAULT '01'
        CHECK (simples_atividade IN ('01', '02', '03', '04')),
    ADD COLUMN IF NOT EXISTS simples_regime_regular BOOLEAN NOT NULL DEFAULT FALSE;
