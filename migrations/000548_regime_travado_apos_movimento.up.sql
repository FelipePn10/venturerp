-- O regime tributário (fiscal_configs.regime_tributario) decide tributos de
-- pedido e nota, créditos da entrada, CRT da NF-e, NFS-e, CIAP e encargos da
-- folha — e quase todos leem o valor ATUAL. Trocá-lo depois do primeiro
-- movimento recalcula o passado com a regra errada. Fica livre só na
-- implantação; depois, a troca é do suporte (SET LOCAL erp.troca_de_regime =
-- 'autorizada'), e toda troca fica registrada.

-- Mesmo padrão do motor de tributos (engine.RegimeDoCadastro): sem cadastro, Real.
CREATE OR REPLACE FUNCTION erp_regime_normalizado(p_valor TEXT) RETURNS TEXT LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE WHEN r = '1' OR r LIKE '%simples%' THEN 'SIMPLES'
                WHEN r = '2' OR r LIKE '%presumido%' THEN 'PRESUMIDO'
                ELSE 'REAL' END
      FROM (SELECT lower(trim(COALESCE(p_valor, ''))) AS r) x
$$;

CREATE OR REPLACE FUNCTION erp_regime_da_empresa(p_enterprise BIGINT) RETURNS TEXT LANGUAGE sql STABLE AS $$
    SELECT erp_regime_normalizado((SELECT regime_tributario FROM fiscal_configs WHERE enterprise_id = p_enterprise))
$$;

-- Movimento que o regime já decidiu: documento fiscal fora de rascunho, folha,
-- provisão e apuração do CIAP.
CREATE OR REPLACE FUNCTION erp_empresa_tem_movimento_fiscal(p_enterprise BIGINT) RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM fiscal_exits    WHERE enterprise_id = p_enterprise AND upper(status) NOT IN ('DRAFT', 'RASCUNHO'))
        OR EXISTS (SELECT 1 FROM fiscal_entries  WHERE enterprise_id = p_enterprise AND upper(status) NOT IN ('DRAFT', 'RASCUNHO'))
        OR EXISTS (SELECT 1 FROM nfse            WHERE enterprise_id = p_enterprise AND upper(status) NOT IN ('DRAFT', 'RASCUNHO'))
        OR EXISTS (SELECT 1 FROM fiscal_cte      WHERE enterprise_id = p_enterprise AND upper(status) NOT IN ('DRAFT', 'RASCUNHO'))
        OR EXISTS (SELECT 1 FROM payroll_runs       WHERE enterprise_id = p_enterprise)
        OR EXISTS (SELECT 1 FROM payroll_provisions WHERE enterprise_id = p_enterprise)
        OR EXISTS (SELECT 1 FROM ciap_apuracoes     WHERE enterprise_id = p_enterprise)
$$;

CREATE TABLE fiscal_regime_changes (
    id            BIGSERIAL   PRIMARY KEY,
    enterprise_id BIGINT      NOT NULL REFERENCES enterprise (id),
    old_regime    TEXT        NOT NULL,
    new_regime    TEXT        NOT NULL,
    had_movement  BOOLEAN     NOT NULL,
    changed_by    UUID,
    db_user       TEXT        NOT NULL DEFAULT current_user,
    changed_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_fiscal_regime_changes_empresa ON fiscal_regime_changes (enterprise_id, changed_at DESC);

CREATE OR REPLACE FUNCTION erp_trava_regime_tributario() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE
    v_antes TEXT := erp_regime_normalizado(OLD.regime_tributario);
    v_depois TEXT := erp_regime_normalizado(NEW.regime_tributario);
    v_mov BOOLEAN;
BEGIN
    IF v_antes = v_depois THEN
        RETURN NEW;
    END IF;
    v_mov := erp_empresa_tem_movimento_fiscal(NEW.enterprise_id);
    IF v_mov AND COALESCE(current_setting('erp.troca_de_regime', true), '') <> 'autorizada' THEN
        RAISE EXCEPTION 'o regime tributário não pode ser alterado: a empresa já tem movimento (notas, entradas, folha ou provisão) calculado com ele. Uma troca real de regime é feita pelo suporte';
    END IF;
    INSERT INTO fiscal_regime_changes (enterprise_id, old_regime, new_regime, had_movement, changed_by)
    VALUES (NEW.enterprise_id, v_antes, v_depois, v_mov, NEW.updated_by);
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_fiscal_configs_regime_travado
    BEFORE UPDATE OF regime_tributario ON fiscal_configs
    FOR EACH ROW EXECUTE FUNCTION erp_trava_regime_tributario();

SELECT instalar_conferencia_de_empresa();
