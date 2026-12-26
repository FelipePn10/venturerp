-- As migrações 576 (divergência da inspeção → lote de inspeção) e 577 (aviso
-- de recebimento → nota de entrada) criaram vínculos novos sem a conferência
-- de empresa no banco. Reinstala os gatilhos: o lote e a nota têm de ser da
-- mesma empresa da divergência/aviso (erro 23503 se não forem).
SELECT instalar_conferencia_de_empresa();
