-- Desligar ou inativar o funcionário bloqueia o login ligado a ele nesta
-- empresa (repository/user: situation <> ACTIVE ou termination_date vencida).
-- Se esse login for o último administrador ativo da empresa, ninguém mais
-- consegue liberar o acesso: recusa aqui, valendo para qualquer caminho
-- (alterar, inativar, SQL). Data de saída futura também conta: no dia ela trava.
CREATE OR REPLACE FUNCTION erp_confere_ultimo_administrador() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE
    v_restam INT;
BEGIN
    IF NEW.user_id IS NULL
       OR NOT (NEW.situation <> 'ACTIVE' OR NEW.termination_date IS NOT NULL)
       OR (TG_OP = 'UPDATE' AND OLD.user_id IS NOT DISTINCT FROM NEW.user_id
           AND (OLD.situation <> 'ACTIVE' OR OLD.termination_date IS NOT NULL)) THEN
        RETURN NEW;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM user_enterprises ue JOIN users u ON u.id = ue.user_id
                    WHERE ue.user_id = NEW.user_id AND ue.enterprise_id = NEW.enterprise_id
                      AND ue.role = 'ADMIN' AND u.is_active) THEN
        RETURN NEW;
    END IF;
    SELECT count(*) INTO v_restam
      FROM user_enterprises ue JOIN users u ON u.id = ue.user_id
     WHERE ue.enterprise_id = NEW.enterprise_id AND ue.role = 'ADMIN' AND u.is_active
       AND ue.user_id <> NEW.user_id
       AND NOT EXISTS (SELECT 1 FROM employees emp
                        WHERE emp.user_id = ue.user_id AND emp.enterprise_id = ue.enterprise_id AND emp.id <> NEW.id
                          AND (emp.situation <> 'ACTIVE' OR emp.termination_date IS NOT NULL));
    IF v_restam = 0 THEN
        RAISE EXCEPTION 'não é possível desligar nem inativar %: o login ligado a ele é o último administrador ativo desta empresa; dê o papel de administrador a outra pessoa antes', NEW.name;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_employees_ultimo_administrador
    BEFORE INSERT OR UPDATE OF situation, termination_date, user_id ON employees
    FOR EACH ROW EXECUTE FUNCTION erp_confere_ultimo_administrador();

SELECT instalar_conferencia_de_empresa();
