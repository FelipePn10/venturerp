-- As duplicatas inativadas pela subida continuam inativas: reativar às cegas
-- traria de volta o cadastro em dobro.
DROP INDEX IF EXISTS ux_suppliers_documento_ativo;
ALTER TABLE suppliers DROP COLUMN IF EXISTS document_digits;
