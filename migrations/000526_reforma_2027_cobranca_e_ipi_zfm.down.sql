BEGIN;
ALTER TABLE public.ibscbs_parametros DROP CONSTRAINT IF EXISTS ibscbs_parametros_cobranca_check;
ALTER TABLE public.ibscbs_parametros DROP COLUMN IF EXISTS cobranca;
ALTER TABLE public.ncm_tax_table DROP COLUMN IF EXISTS ipi_mantido_zfm;
COMMIT;
