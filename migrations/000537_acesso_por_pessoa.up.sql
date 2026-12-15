-- Acesso por pessoa (VADM0200): além dos perfis (modelos), o administrador dá
-- módulo × ação direto ao usuário e, dentro de um módulo, pode limitar as telas.
-- Módulo sem tela marcada = todas as telas do módulo.
CREATE TABLE acesso_usuario_permissoes (
    enterprise_id BIGINT      NOT NULL,
    user_id       UUID        NOT NULL,
    modulo        VARCHAR(30) NOT NULL CHECK (modulo ~ '^[a-z_]+$'),
    acao          VARCHAR(20) NOT NULL CHECK (acao IN ('LER', 'INCLUIR_ALTERAR', 'EXCLUIR', 'APROVAR', 'AUTORIZAR', 'EXECUTAR')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by    UUID        NOT NULL REFERENCES users(id),
    PRIMARY KEY (enterprise_id, user_id, modulo, acao),
    FOREIGN KEY (user_id, enterprise_id) REFERENCES user_enterprises(user_id, enterprise_id) ON DELETE CASCADE
);

CREATE TABLE acesso_usuario_telas (
    enterprise_id BIGINT      NOT NULL,
    user_id       UUID        NOT NULL,
    tela          VARCHAR(12) NOT NULL CHECK (tela ~ '^V[A-Z]{3}[0-9]{4}[A-Z]{0,4}$'),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by    UUID        NOT NULL REFERENCES users(id),
    PRIMARY KEY (enterprise_id, user_id, tela),
    FOREIGN KEY (user_id, enterprise_id) REFERENCES user_enterprises(user_id, enterprise_id) ON DELETE CASCADE
);

SELECT instalar_conferencia_de_empresa();
