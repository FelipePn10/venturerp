-- QA-111: a conferência do último administrador (000549) sob trava por empresa.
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
    -- Dois desligamentos ao mesmo tempo contariam um ao outro como restante:
    -- a conferência é uma por vez na empresa (a trava vai até o COMMIT).
    PERFORM pg_advisory_xact_lock(hashtextextended('ultimo_admin:' || NEW.enterprise_id, 0));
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
