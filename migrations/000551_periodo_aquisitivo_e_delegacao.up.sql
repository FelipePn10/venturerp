-- Controle de período aquisitivo das férias e delegação de aprovação.
--
-- 1. Período aquisitivo (CLT art. 130, 134 e 137): cada 12 meses desde a
--    admissão dão direito a até 30 dias (menos por faltas injustificadas),
--    gozados em até 3 partes — uma de 14 dias ou mais, as outras de 5 ou mais —
--    nos 12 meses seguintes (período concessivo). As férias passam a apontar o
--    período de que saem; o saldo é calculado, não digitado.
-- 2. Delegação de aprovação: durante a ausência do aprovador (férias, licença),
--    um substituto aprova EM NOME dele, com o nome dos dois no histórico.

-- 1. Período aquisitivo ------------------------------------------------------------
ALTER TABLE employee_absences ADD COLUMN acquisition_start DATE;
ALTER TABLE employee_absences ADD CONSTRAINT ck_employee_absences_periodo_so_ferias
    CHECK (acquisition_start IS NULL OR kind = 'FERIAS');

-- Férias já lançadas: o período mais recente completo antes do início.
UPDATE employee_absences a
   SET acquisition_start = (e.admission_date + make_interval(years => (EXTRACT(YEAR FROM age(a.starts_on - 1, e.admission_date))::int - 1)))::date
  FROM employees e
 WHERE e.id = a.employee_id AND a.kind = 'FERIAS' AND e.admission_date IS NOT NULL
   AND age(a.starts_on - 1, e.admission_date) >= INTERVAL '1 year';

CREATE INDEX idx_employee_absences_periodo_aquisitivo ON employee_absences (enterprise_id, employee_id, acquisition_start)
    WHERE acquisition_start IS NOT NULL;

-- Os períodos da pessoa até p_ate (inclusive o que está em aquisição): direito
-- pela tabela do art. 130 e partes já lançadas (gozadas ou programadas).
-- shortcut: o art. 133 (perda do direito por afastamento > 6 meses, licença
-- remunerada > 30 dias) não é aplicado; o RH ajusta lançando as férias.
CREATE FUNCTION erp_periodos_aquisitivos(p_empresa BIGINT, p_funcionario BIGINT, p_ate DATE)
RETURNS TABLE (inicio DATE, fim DATE, limite DATE, faltas INT, direito INT, fracoes INT[], gozados INT)
LANGUAGE sql STABLE AS $$
    WITH e AS (
        SELECT admission_date, LEAST(p_ate, COALESCE(termination_date, p_ate)) AS ate
          FROM employees WHERE enterprise_id = p_empresa AND id = p_funcionario AND admission_date IS NOT NULL),
    p AS (
        SELECT (e.admission_date + make_interval(years => k))::date AS inicio,
               (e.admission_date + make_interval(years => k + 1))::date - 1 AS fim
          FROM e, generate_series(0, GREATEST(0, EXTRACT(YEAR FROM age(e.ate, e.admission_date))::int)) k
         WHERE e.ate >= e.admission_date)
    SELECT p.inicio, p.fim, (p.fim + INTERVAL '1 year')::date, f.faltas,
           CASE WHEN f.faltas <= 5 THEN 30 WHEN f.faltas <= 14 THEN 24 WHEN f.faltas <= 23 THEN 18
                WHEN f.faltas <= 32 THEN 12 ELSE 0 END,
           COALESCE(g.fracoes, '{}'::int[]), COALESCE(g.gozados, 0)
      FROM p
     CROSS JOIN LATERAL (
        SELECT COALESCE(SUM(LEAST(a.ends_on, p.fim) - GREATEST(a.starts_on, p.inicio) + 1), 0)::int AS faltas
          FROM employee_absences a
         WHERE a.enterprise_id = p_empresa AND a.employee_id = p_funcionario AND a.kind = 'FALTA'
           AND a.starts_on <= p.fim AND a.ends_on >= p.inicio) f
     CROSS JOIN LATERAL (
        SELECT array_agg(a.ends_on - a.starts_on + 1 ORDER BY a.starts_on) AS fracoes,
               SUM(a.ends_on - a.starts_on + 1)::int AS gozados
          FROM employee_absences a
         WHERE a.enterprise_id = p_empresa AND a.employee_id = p_funcionario AND a.kind = 'FERIAS'
           AND a.acquisition_start = p.inicio) g
     ORDER BY p.inicio
$$;

-- Alerta: período completo com saldo e período concessivo terminando em 60 dias
-- (ou já terminado — o que passar disso é pago em dobro, art. 137).
INSERT INTO notification_event_catalog (event_key, version, name_pt_br, description_pt_br, module, event_kind, severity, allowed_cadences,
    template_key, suggested_recipient_roles, producer_status, producer_description)
VALUES
    ('RH_FERIAS_A_VENCER', 1, 'Férias a vencer', 'Funcionário ativo com saldo de férias cujo prazo para gozo (período concessivo) termina em 60 dias ou já terminou.',
     'RH', 'PENDENCIA', 'ATENCAO', ARRAY['IMEDIATO', 'RESUMO_DIARIO'], 'alerta_padrao', ARRAY['ADMIN'],
     'ATIVO', 'Produtor conectado e monitorado pelo backend.');

-- 2. Delegação de aprovação ------------------------------------------------------------
CREATE TABLE aprovacao_delegacoes (
    id            BIGSERIAL   PRIMARY KEY,
    enterprise_id BIGINT      NOT NULL REFERENCES enterprise (id),
    titular       UUID        NOT NULL REFERENCES users (id),
    substituto    UUID        NOT NULL REFERENCES users (id),
    inicio        DATE        NOT NULL,
    fim           DATE        NOT NULL,
    motivo        TEXT,
    -- Delegação criada junto com a ausência do titular: sai com ela.
    absence_id    BIGINT      REFERENCES employee_absences (id) ON DELETE CASCADE,
    created_by    UUID        NOT NULL REFERENCES users (id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    cancelada_at  TIMESTAMPTZ,
    cancelada_by  UUID        REFERENCES users (id),
    CHECK (titular <> substituto),
    CHECK (fim >= inicio),
    CHECK (fim - inicio <= 366),
    CHECK ((cancelada_at IS NULL) = (cancelada_by IS NULL))
);
CREATE INDEX idx_aprovacao_delegacoes_substituto ON aprovacao_delegacoes (enterprise_id, substituto, inicio, fim) WHERE cancelada_at IS NULL;
CREATE INDEX idx_aprovacao_delegacoes_titular ON aprovacao_delegacoes (enterprise_id, titular, inicio, fim) WHERE cancelada_at IS NULL;
CREATE INDEX idx_aprovacao_delegacoes_ausencia ON aprovacao_delegacoes (absence_id) WHERE absence_id IS NOT NULL;

-- Os dois têm de ser usuários da empresa e o titular só tem um substituto por
-- vez (a trava serializa gravações simultâneas do mesmo titular).
CREATE FUNCTION erp_confere_delegacao() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    x record;
BEGIN
    IF NEW.cancelada_at IS NOT NULL THEN
        RETURN NEW;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM user_enterprises WHERE user_id = NEW.titular AND enterprise_id = NEW.enterprise_id) THEN
        RAISE EXCEPTION 'o aprovador titular não é usuário desta empresa' USING ERRCODE = 'P0001';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM user_enterprises ue JOIN users u ON u.id = ue.user_id
                    WHERE ue.user_id = NEW.substituto AND ue.enterprise_id = NEW.enterprise_id AND u.is_active) THEN
        RAISE EXCEPTION 'o substituto não é usuário ativo desta empresa' USING ERRCODE = 'P0001';
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('aprovacao_delegacao:' || NEW.enterprise_id || ':' || NEW.titular::text, 0));
    SELECT d.inicio, d.fim, COALESCE(NULLIF(u.name, ''), u.email) AS nome INTO x
      FROM aprovacao_delegacoes d JOIN users u ON u.id = d.substituto
     WHERE d.enterprise_id = NEW.enterprise_id AND d.titular = NEW.titular AND d.cancelada_at IS NULL
       AND d.id <> NEW.id AND d.inicio <= NEW.fim AND d.fim >= NEW.inicio
     LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'já há delegação deste aprovador para % de % a %: cancele-a antes',
            x.nome, to_char(x.inicio, 'DD/MM/YYYY'), to_char(x.fim, 'DD/MM/YYYY') USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER trg_aprovacao_delegacoes_confere
    BEFORE INSERT OR UPDATE ON aprovacao_delegacoes
    FOR EACH ROW EXECUTE FUNCTION erp_confere_delegacao();

-- No histórico: aprovou o substituto (ator) em nome do titular.
ALTER TABLE aprovacao_eventos ADD COLUMN em_nome_de UUID REFERENCES users (id);
ALTER TABLE aprovacao_eventos ADD COLUMN delegacao_id BIGINT REFERENCES aprovacao_delegacoes (id);

SELECT instalar_conferencia_de_empresa();
