ALTER TABLE aprovacao_delegacoes DROP CONSTRAINT aprovacao_delegacoes_absence_id_fkey;
ALTER TABLE aprovacao_delegacoes ADD CONSTRAINT aprovacao_delegacoes_absence_id_fkey
    FOREIGN KEY (absence_id) REFERENCES employee_absences (id) ON DELETE CASCADE;
