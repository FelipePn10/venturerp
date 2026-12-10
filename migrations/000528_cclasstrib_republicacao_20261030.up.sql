BEGIN;

-- Tabela cClassTrib (Conformidade Fácil): republicação de 30/10/2026.
-- 410003 e 410026 passaram a abranger as amostras grátis; os indicadores que
-- entram no cálculo (exige tributação, reduções, vigência, aceita NF-e) não
-- mudaram. 410999 foi republicado sem alteração nos campos usados aqui.
UPDATE public.ibscbs_classificacoes SET
    descricao = 'Doações e amostras grátis que não tenham por objeto bens ou serviços que tenham permitido a apropriação de créditos pelo doador, observado o art. 6º da Lei Complementar nº 214, de 2025.',
    versao_tabela = 'IT 2025.002 — Conformidade Fácil, republicação 2026-10-30'
 WHERE cclass_trib = '410003';
UPDATE public.ibscbs_classificacoes SET
    descricao = 'Doações e amostras grátis sem contraprestação em benefício do doador, com anulação de crédito apropriados pelo doador referente ao fornecimento doado, observado o art. 6º da Lei Complementar nº 214, de 2025.',
    versao_tabela = 'IT 2025.002 — Conformidade Fácil, republicação 2026-10-30'
 WHERE cclass_trib = '410026';
UPDATE public.ibscbs_classificacoes SET
    versao_tabela = 'IT 2025.002 — Conformidade Fácil, republicação 2026-10-30'
 WHERE cclass_trib = '410999';

COMMIT;
