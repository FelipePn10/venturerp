BEGIN;

-- IBS/CBS do CT-e e da NFS-e emitidos (LC 214/2025). Gravado antes da
-- transmissão, como o retrato da NF-e: é a base do débito na apuração de 2027
-- em diante (em 2026 o destaque é só informativo, art. 348).
ALTER TABLE public.fiscal_cte
    ADD COLUMN IF NOT EXISTS valor_ibs NUMERIC(15,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS valor_cbs NUMERIC(15,2) NOT NULL DEFAULT 0;
ALTER TABLE public.fiscal_cte
    DROP CONSTRAINT IF EXISTS fiscal_cte_ibscbs_ck;
ALTER TABLE public.fiscal_cte
    ADD CONSTRAINT fiscal_cte_ibscbs_ck CHECK (valor_ibs >= 0 AND valor_cbs >= 0);

ALTER TABLE public.nfse
    ADD COLUMN IF NOT EXISTS valor_ibs NUMERIC(15,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS valor_cbs NUMERIC(15,2) NOT NULL DEFAULT 0;
ALTER TABLE public.nfse
    DROP CONSTRAINT IF EXISTS nfse_ibscbs_valores_ck;
ALTER TABLE public.nfse
    ADD CONSTRAINT nfse_ibscbs_valores_ck CHECK (valor_ibs >= 0 AND valor_cbs >= 0);

COMMENT ON COLUMN public.fiscal_cte.valor_ibs IS 'IBS (UF + município) do CT-e emitido, gravado na transmissão.';
COMMENT ON COLUMN public.nfse.valor_ibs IS 'IBS (UF + município) da NFS-e, gravado na transmissão.';

COMMIT;
