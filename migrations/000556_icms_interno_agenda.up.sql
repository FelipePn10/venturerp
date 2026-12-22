-- Alíquota interna de ICMS com data de vigência. icms_internal tem uma linha
-- por UF, sem data: trocar MS para 19% antes de 11/03/2027 errava as notas de
-- 01 a 10/03, e trocar depois errava as do dia. A agenda guarda a mudança
-- futura; a nota usa a mais recente com vigente_desde <= data da nota e, sem
-- nenhuma, a de icms_internal. Tabela global, como icms_internal.
-- aliq_fcp vazio herda o FCP vigente na data (o da agenda anterior que tenha
-- FCP, ou o de icms_internal): corrigir o FCP na tela antes da data da mudança
-- não é desfeito por ela. A alteração manual com agenda já em vigor grava uma
-- linha com a data do dia, sem reescrever os documentos de antes.
CREATE TABLE IF NOT EXISTS public.icms_internal_agenda (
    uf            VARCHAR(2)   NOT NULL,
    vigente_desde DATE         NOT NULL,
    aliq_icms     NUMERIC(7,4) NOT NULL,
    aliq_fcp      NUMERIC(7,4),
    fonte         TEXT,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (uf, vigente_desde)
);

-- MS: 17% → 19% a partir de 11/03/2027 (Lei 6.666/2026). O FCP segue o vigente.
INSERT INTO public.icms_internal_agenda (uf, vigente_desde, aliq_icms, fonte)
VALUES ('MS', DATE '2027-03-11', 0.19, 'Lei 6.666/2026 de MS')
ON CONFLICT (uf, vigente_desde) DO NOTHING;
