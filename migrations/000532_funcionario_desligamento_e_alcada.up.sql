-- Fase C do cadastro de funcionário: desligamento assistido e alçada pelo gestor.

-- Alçada: o nível pode ser o GESTOR de quem pediu (hierarquia do cadastro de
-- funcionário). Gestor desligado ou sem login sobe para o gestor dele; sem
-- ninguém na cadeia, vale o perfil substituto do nível (opcional).
ALTER TABLE aprovacao_niveis ADD COLUMN gestor BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE aprovacao_niveis DROP CONSTRAINT aprovacao_niveis_check;
ALTER TABLE aprovacao_niveis ADD CONSTRAINT aprovacao_niveis_aprovador_check CHECK (
    (gestor AND user_id IS NULL) OR (NOT gestor AND (perfil_id IS NULL) <> (user_id IS NULL)));

-- Transferências do desligamento: quem passou o quê para quem (auditoria).
CREATE TABLE employee_handovers (
    id               BIGSERIAL   PRIMARY KEY,
    enterprise_id    BIGINT      NOT NULL REFERENCES enterprise (id),
    from_employee_id BIGINT      NOT NULL,
    to_employee_id   BIGINT      NOT NULL,
    kind             VARCHAR(40) NOT NULL,
    rows_moved       INT         NOT NULL CHECK (rows_moved >= 0),
    created_by       UUID        NOT NULL REFERENCES users (id),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (enterprise_id, from_employee_id) REFERENCES employees (enterprise_id, id),
    FOREIGN KEY (enterprise_id, to_employee_id) REFERENCES employees (enterprise_id, id),
    CHECK (from_employee_id <> to_employee_id)
);
CREATE INDEX idx_employee_handovers_from ON employee_handovers (enterprise_id, from_employee_id, created_at DESC);

SELECT instalar_conferencia_de_empresa();
