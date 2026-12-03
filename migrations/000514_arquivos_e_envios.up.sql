-- Arquivos guardados pelo ERP (desenho, modelo 3D, instrução, foto, certificado).
--
-- O banco guarda os metadados; o conteúdo fica no armazenamento (disco do
-- servidor), endereçado pelo sha256 dentro da pasta da empresa: o mesmo conteúdo
-- enviado duas vezes ocupa espaço uma vez. O backup do banco continua leve; a
-- pasta de arquivos entra no backup por snapshot incremental.

CREATE TABLE arquivos (
    id             UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    enterprise_id  BIGINT       NOT NULL REFERENCES enterprise(id),
    nome           VARCHAR(255) NOT NULL CHECK (length(btrim(nome)) > 0),
    tipo_conteudo  VARCHAR(120) NOT NULL,
    formato        VARCHAR(20)  NOT NULL CHECK (formato IN ('PDF', 'IMAGEM', 'VIDEO', 'DXF', 'DWG', 'STEP', 'IGES', 'STL',
                                                            'OBJ', 'GLTF', 'CAD_NATIVO', 'OFFICE', 'TEXTO', 'ZIP')),
    tamanho        BIGINT       NOT NULL CHECK (tamanho > 0),
    sha256         CHAR(64)     NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    created_by     UUID         NOT NULL REFERENCES users(id),
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    UNIQUE (enterprise_id, id)
);
CREATE INDEX idx_arquivos_sha ON arquivos (enterprise_id, sha256);
CREATE INDEX idx_arquivos_criados ON arquivos (created_at);

COMMENT ON TABLE arquivos IS
    'Metadados do arquivo guardado; o conteúdo está no armazenamento em <empresa>/<sha256>. Arquivo sem vínculo há mais de 24 h é apagado pela varredura (arquivo_em_uso).';

-- Upload em andamento, em partes de até 8 MB, retomável: "recebido" é a verdade
-- do quanto chegou; a parte que cai no meio é reenviada.
CREATE TABLE arquivo_envios (
    id                UUID         PRIMARY KEY,
    enterprise_id     BIGINT       NOT NULL REFERENCES enterprise(id),
    nome              VARCHAR(255) NOT NULL,
    tamanho           BIGINT       NOT NULL CHECK (tamanho > 0),
    recebido          BIGINT       NOT NULL DEFAULT 0,
    sha256_informado  CHAR(64)     CHECK (sha256_informado ~ '^[0-9a-f]{64}$'),
    created_by        UUID         NOT NULL REFERENCES users(id),
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),
    expira_em         TIMESTAMPTZ  NOT NULL,
    -- Reserva da parte em gravação: duas requisições não escrevem o mesmo
    -- envio ao mesmo tempo (vale entre instâncias da API).
    gravando_ate      TIMESTAMPTZ,
    CHECK (recebido BETWEEN 0 AND tamanho)
);
CREATE INDEX idx_arquivo_envios_empresa ON arquivo_envios (enterprise_id);
CREATE INDEX idx_arquivo_envios_expira ON arquivo_envios (expira_em);

-- Cota de espaço e tamanho máximo por arquivo, por empresa. Sem linha valem os
-- padrões da aplicação (20 GB e 500 MB).
CREATE TABLE arquivo_parametros (
    enterprise_id   BIGINT      PRIMARY KEY REFERENCES enterprise(id) ON DELETE CASCADE,
    cota_bytes      BIGINT      NOT NULL CHECK (cota_bytes > 0),
    tamanho_maximo  BIGINT      NOT NULL CHECK (tamanho_maximo > 0 AND tamanho_maximo <= cota_bytes),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by      UUID        NOT NULL REFERENCES users(id)
);

-- arquivo_em_uso: true quando alguma tabela do ERP referencia o arquivo. Cada
-- tabela nova que guarda arquivo_id entra aqui (CREATE OR REPLACE), senão a
-- varredura apaga o arquivo como órfão depois de 24 h.
CREATE FUNCTION arquivo_em_uso(p_arquivo UUID) RETURNS boolean
LANGUAGE sql STABLE AS $$ SELECT false $$;

SELECT instalar_conferencia_de_empresa();
