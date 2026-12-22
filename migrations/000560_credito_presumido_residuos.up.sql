-- Crédito presumido na aquisição de resíduos sólidos de coletor incentivado
-- (pessoa física, cooperativa ou associação de catadores) — LC 214/2025, art.
-- 170, § 2º: CBS 7%; IBS 1,3% (2029), 2,6% (2030), 3,9% (2031), 5,2% (2032) e
-- 13% (2033 em diante). cCredPres 03 da tabela nacional: apropriado por evento
-- (não vai na NF-e). Percentuais da lei, globais.
CREATE TABLE IF NOT EXISTS public.ibscbs_credito_presumido_residuos (
    vigente_desde DATE PRIMARY KEY,
    perc_cbs      NUMERIC(7,4) NOT NULL CHECK (perc_cbs >= 0 AND perc_cbs <= 100),
    perc_ibs      NUMERIC(7,4) NOT NULL CHECK (perc_ibs >= 0 AND perc_ibs <= 100),
    fundamento    TEXT NOT NULL
);
INSERT INTO public.ibscbs_credito_presumido_residuos (vigente_desde, perc_cbs, perc_ibs, fundamento) VALUES
    ('2027-03-01', 7, 0,   'LC 214/2025, art. 170, § 2º (CBS 7% desde o início da cobrança, 01/03/2027 — STF, ADIs 8.053/8.071; IBS a partir de 2029)'),
    ('2029-01-01', 7, 1.3, 'LC 214/2025, art. 170, § 2º, I, a'),
    ('2030-01-01', 7, 2.6, 'LC 214/2025, art. 170, § 2º, I, b'),
    ('2031-01-01', 7, 3.9, 'LC 214/2025, art. 170, § 2º, I, c'),
    ('2032-01-01', 7, 5.2, 'LC 214/2025, art. 170, § 2º, I, d'),
    ('2033-01-01', 7, 13,  'LC 214/2025, art. 170, § 2º, I, e')
ON CONFLICT (vigente_desde) DO NOTHING;
