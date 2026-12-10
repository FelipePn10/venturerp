BEGIN;

-- NFS-e Nacional (DPS) e IBS/CBS na NFS-e.
--
-- A LC 214/2025 (art. 62) obriga os municípios ao padrão nacional de NFS-e a
-- partir de 2026, e na Focus o grupo IBS/CBS da NFS-e só existe no leiaute
-- nacional (POST /v2/nfsen). O padrão municipal (ABRASF, /v2/nfse) continua
-- disponível para a prefeitura que ainda não migrou.
ALTER TABLE public.fiscal_configs
    ADD COLUMN IF NOT EXISTS nfse_padrao VARCHAR(10) NOT NULL DEFAULT 'NACIONAL'
        CHECK (nfse_padrao IN ('NACIONAL', 'MUNICIPAL'));

COMMENT ON COLUMN public.fiscal_configs.nfse_padrao IS
    'NACIONAL: NFS-e pelo Ambiente de Dados Nacional (DPS, com IBS/CBS). MUNICIPAL: padrão ABRASF da prefeitura.';

ALTER TABLE public.nfse
    -- cTribNac: código de tributação nacional do ISSQN (6 dígitos, item+subitem+desdobro).
    ADD COLUMN IF NOT EXISTS codigo_tributacao_nacional VARCHAR(6),
    -- cNBS: Nomenclatura Brasileira de Serviços (9 dígitos).
    ADD COLUMN IF NOT EXISTS codigo_nbs VARCHAR(9),
    -- IBS/CBS (NT 004 SE/CGNFS-e): só os códigos; o ambiente nacional calcula os valores.
    ADD COLUMN IF NOT EXISTS ibscbs_cst VARCHAR(3),
    ADD COLUMN IF NOT EXISTS ibscbs_cclass_trib VARCHAR(6),
    ADD COLUMN IF NOT EXISTS ibscbs_indicador_operacao VARCHAR(6),
    ADD COLUMN IF NOT EXISTS consumidor_final BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE public.nfse
    DROP CONSTRAINT IF EXISTS nfse_codigo_tributacao_nacional_ck,
    DROP CONSTRAINT IF EXISTS nfse_codigo_nbs_ck,
    DROP CONSTRAINT IF EXISTS nfse_ibscbs_cst_ck,
    DROP CONSTRAINT IF EXISTS nfse_ibscbs_cclass_trib_ck,
    DROP CONSTRAINT IF EXISTS nfse_ibscbs_indicador_operacao_ck;
ALTER TABLE public.nfse
    ADD CONSTRAINT nfse_codigo_tributacao_nacional_ck CHECK (codigo_tributacao_nacional IS NULL OR codigo_tributacao_nacional ~ '^[0-9]{6}$'),
    ADD CONSTRAINT nfse_codigo_nbs_ck CHECK (codigo_nbs IS NULL OR codigo_nbs ~ '^[0-9]{9}$'),
    ADD CONSTRAINT nfse_ibscbs_cst_ck CHECK (ibscbs_cst IS NULL OR ibscbs_cst ~ '^[0-9]{3}$'),
    ADD CONSTRAINT nfse_ibscbs_cclass_trib_ck CHECK (ibscbs_cclass_trib IS NULL OR ibscbs_cclass_trib ~ '^[0-9]{6}$'),
    ADD CONSTRAINT nfse_ibscbs_indicador_operacao_ck CHECK (ibscbs_indicador_operacao IS NULL OR ibscbs_indicador_operacao ~ '^[0-9]{6}$');

COMMIT;
