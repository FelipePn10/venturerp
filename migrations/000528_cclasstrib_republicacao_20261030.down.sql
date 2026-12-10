BEGIN;

UPDATE public.ibscbs_classificacoes SET
    descricao = 'Doações que não tenham por objeto bens ou serviços que tenham permitido a apropriação de créditos pelo doador, observado o art. 6º da Lei Complementar nº 214, de 2025.',
    versao_tabela = 'IT 2025.002 — Conformidade Fácil, publicação 2026-10-01'
 WHERE cclass_trib = '410003';
UPDATE public.ibscbs_classificacoes SET
    descricao = 'Doações sem contraprestação em benefício do doador, com anulação de crédito apropriados pelo doador referente ao fornecimento doado, observado o art. 6º da Lei Complementar nº 214, de 2025.',
    versao_tabela = 'IT 2025.002 — Conformidade Fácil, publicação 2026-10-01'
 WHERE cclass_trib = '410026';
UPDATE public.ibscbs_classificacoes SET
    versao_tabela = 'IT 2025.002 — Conformidade Fácil, publicação 2026-10-01'
 WHERE cclass_trib = '410999';

COMMIT;
