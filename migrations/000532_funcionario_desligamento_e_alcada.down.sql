DROP TABLE IF EXISTS employee_handovers;
DELETE FROM aprovacao_niveis WHERE gestor;
ALTER TABLE aprovacao_niveis DROP CONSTRAINT IF EXISTS aprovacao_niveis_aprovador_check;
ALTER TABLE aprovacao_niveis DROP COLUMN IF EXISTS gestor;
ALTER TABLE aprovacao_niveis ADD CONSTRAINT aprovacao_niveis_check CHECK ((perfil_id IS NULL) <> (user_id IS NULL));
