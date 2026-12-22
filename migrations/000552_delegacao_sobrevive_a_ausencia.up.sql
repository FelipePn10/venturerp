-- QA-099: a delegação é citada pelo histórico imutável das aprovações
-- (aprovacao_eventos.delegacao_id). Apagar a ausência não pode apagá-la: a
-- aplicação cancela a delegação e a ausência só solta o vínculo.
ALTER TABLE aprovacao_delegacoes DROP CONSTRAINT aprovacao_delegacoes_absence_id_fkey;
ALTER TABLE aprovacao_delegacoes ADD CONSTRAINT aprovacao_delegacoes_absence_id_fkey
    FOREIGN KEY (absence_id) REFERENCES employee_absences (id) ON DELETE SET NULL;
