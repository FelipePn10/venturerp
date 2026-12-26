-- Entrega 3 do fornecedor: IQF calculado da avaliação de cada recebimento.
--
-- O recebimento avaliado é cada entrada de material: a nota de entrada
-- aprovada, o recebimento físico pelo pedido e a divergência da doca que afeta
-- o IQF. Prazo, quantidade, qualidade, preço e documentação saem dos dados; o
-- avaliador pode corrigir a nota de um critério de um recebimento, com motivo
-- (ISO 9001, 8.4.1: registro da avaliação). O atendimento sai do checklist do
-- recebimento; comercial e atendimento do período continuam notas da VAVF0300.

-- Critérios da empresa: pesos (somam 100), tolerância do prazo, perda por % de
-- preço acima do pedido, penalidade por RNC, faixas das classes (A >= faixa_a,
-- B >= faixa_b, C >= faixa_c, D abaixo), mínimo de recebimentos para
-- classificar, ponderação por valor e decaimento mensal, e os efeitos da
-- classe nas compras (aviso na B, autorização na C, bloqueio na D — este
-- desligado: dado antigo não pode bloquear fornecedor). Sem linha, valem os
-- padrões abaixo.
CREATE TABLE supplier_evaluation_settings (
    enterprise_id            BIGINT PRIMARY KEY REFERENCES enterprise(id),
    peso_prazo               NUMERIC(5,2) NOT NULL DEFAULT 30,
    peso_quantidade          NUMERIC(5,2) NOT NULL DEFAULT 10,
    peso_qualidade           NUMERIC(5,2) NOT NULL DEFAULT 35,
    peso_preco               NUMERIC(5,2) NOT NULL DEFAULT 10,
    peso_documentacao        NUMERIC(5,2) NOT NULL DEFAULT 5,
    peso_comercial           NUMERIC(5,2) NOT NULL DEFAULT 5,
    peso_atendimento         NUMERIC(5,2) NOT NULL DEFAULT 5,
    tolerancia_atraso_dias   INTEGER      NOT NULL DEFAULT 0,
    pontos_por_dia_atraso    NUMERIC(5,2) NOT NULL DEFAULT 10,
    pontos_por_pct_preco     NUMERIC(5,2) NOT NULL DEFAULT 5,
    penalidade_rnc           NUMERIC(5,2) NOT NULL DEFAULT 5,
    faixa_a                  NUMERIC(5,2) NOT NULL DEFAULT 85,
    faixa_b                  NUMERIC(5,2) NOT NULL DEFAULT 70,
    faixa_c                  NUMERIC(5,2) NOT NULL DEFAULT 50,
    janela_meses             INTEGER      NOT NULL DEFAULT 12,
    minimo_recebimentos      INTEGER      NOT NULL DEFAULT 3,
    ponderar_por_valor       BOOLEAN      NOT NULL DEFAULT TRUE,
    decaimento_mensal        NUMERIC(5,2) NOT NULL DEFAULT 5,
    efeito_aviso_b           BOOLEAN      NOT NULL DEFAULT TRUE,
    efeito_autorizacao_c     BOOLEAN      NOT NULL DEFAULT TRUE,
    efeito_bloqueio_d        BOOLEAN      NOT NULL DEFAULT FALSE,
    updated_at               TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_by               UUID REFERENCES users(id),
    CONSTRAINT supplier_evaluation_settings_pesos CHECK (
        peso_prazo >= 0 AND peso_quantidade >= 0 AND peso_qualidade >= 0 AND peso_preco >= 0
        AND peso_documentacao >= 0 AND peso_comercial >= 0 AND peso_atendimento >= 0
        AND peso_prazo + peso_quantidade + peso_qualidade + peso_preco + peso_documentacao
            + peso_comercial + peso_atendimento = 100),
    CONSTRAINT supplier_evaluation_settings_faixas CHECK (
        faixa_c >= 0 AND faixa_b > faixa_c AND faixa_a > faixa_b AND faixa_a <= 100),
    CONSTRAINT supplier_evaluation_settings_prazo CHECK (
        tolerancia_atraso_dias >= 0 AND pontos_por_dia_atraso >= 0 AND pontos_por_dia_atraso <= 100),
    CONSTRAINT supplier_evaluation_settings_preco CHECK (pontos_por_pct_preco >= 0 AND pontos_por_pct_preco <= 100),
    CONSTRAINT supplier_evaluation_settings_rnc CHECK (penalidade_rnc >= 0 AND penalidade_rnc <= 100),
    CONSTRAINT supplier_evaluation_settings_janela CHECK (janela_meses BETWEEN 1 AND 36),
    CONSTRAINT supplier_evaluation_settings_minimo CHECK (minimo_recebimentos BETWEEN 0 AND 100),
    CONSTRAINT supplier_evaluation_settings_decaimento CHECK (decaimento_mensal >= 0 AND decaimento_mensal < 100)
);

-- Correção da nota de um critério de um recebimento, com motivo. O recebimento
-- avaliado é a nota de entrada ("NF:<id>"), o recebimento físico pelo pedido
-- ("PC:<pedido>:<microssegundos da gravação>") ou a divergência da doca
-- ("DV:<id>"); fiscal_entry_id vai junto quando é nota (apaga em cascata).
CREATE TABLE supplier_receipt_evaluation_overrides (
    id              BIGSERIAL PRIMARY KEY,
    enterprise_id   BIGINT       NOT NULL REFERENCES enterprise(id),
    recebimento     VARCHAR(60)  NOT NULL CHECK (recebimento ~ '^(NF:[0-9]+|PC:[0-9]+:[0-9]+|DV:[0-9]+)$'),
    fiscal_entry_id BIGINT       REFERENCES fiscal_entries(id) ON DELETE CASCADE,
    criterio        VARCHAR(12)  NOT NULL CHECK (criterio IN ('PRAZO', 'QUANTIDADE', 'QUALIDADE', 'PRECO', 'DOCUMENTACAO')),
    nota            NUMERIC(5,2) NOT NULL CHECK (nota >= 0 AND nota <= 100),
    motivo          TEXT         NOT NULL CHECK (btrim(motivo) <> ''),
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    created_by      UUID         NOT NULL REFERENCES users(id),
    UNIQUE (enterprise_id, recebimento, criterio),
    CHECK ((recebimento LIKE 'NF:%') = (fiscal_entry_id IS NOT NULL))
);

-- Checklist do atendimento de um recebimento (embalagem, identificação,
-- agendamento: TRUE = conforme). Uma resposta por recebimento; responder de
-- novo substitui. Mesma chave das correções.
CREATE TABLE supplier_receipt_checklists (
    id              BIGSERIAL PRIMARY KEY,
    enterprise_id   BIGINT       NOT NULL REFERENCES enterprise(id),
    recebimento     VARCHAR(60)  NOT NULL CHECK (recebimento ~ '^(NF:[0-9]+|PC:[0-9]+:[0-9]+)$'),
    fiscal_entry_id BIGINT       REFERENCES fiscal_entries(id) ON DELETE CASCADE,
    embalagem       BOOLEAN      NOT NULL,
    identificacao   BOOLEAN      NOT NULL,
    agendamento     BOOLEAN      NOT NULL,
    observacao      TEXT,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    created_by      UUID         NOT NULL REFERENCES users(id),
    UNIQUE (enterprise_id, recebimento),
    CHECK ((recebimento LIKE 'NF:%') = (fiscal_entry_id IS NOT NULL))
);

-- O histórico do IQF (snapshot do período) guarda também os critérios novos, a
-- classe e se foi gravado sozinho (foto mensal). Critério sem avaliação no
-- período (sem inspeção, sem checklist, sem pedido) fica NULO — "100" num
-- registro da qualificação do fornecedor (ISO 9001 8.4) afirmaria uma
-- avaliação que não houve. Snapshots antigos guardam os valores que tinham e
-- ficam sem os critérios novos e sem classe.
ALTER TABLE supplier_scorecard_snapshots
    ALTER COLUMN quality_score    DROP NOT NULL,
    ALTER COLUMN delivery_score   DROP NOT NULL,
    ALTER COLUMN commercial_score DROP NOT NULL,
    ALTER COLUMN service_score    DROP NOT NULL,
    ADD COLUMN quantity_score      NUMERIC(7,4),
    ADD COLUMN documentation_score NUMERIC(7,4),
    ADD COLUMN price_score         NUMERIC(7,4),
    ADD COLUMN rnc_count           INTEGER      NOT NULL DEFAULT 0,
    ADD COLUMN classe              CHAR(1) CHECK (classe IN ('A', 'B', 'C', 'D')),
    ADD COLUMN automatico          BOOLEAN      NOT NULL DEFAULT FALSE;

-- Laboratório de calibração externo ligado ao cadastro de fornecedor. O texto
-- livre (laboratorio) continua para o histórico e para quem não é fornecedor.
ALTER TABLE quality_calibrations ADD COLUMN supplier_code BIGINT;
CREATE INDEX idx_quality_calibrations_supplier ON quality_calibrations (enterprise_id, supplier_code)
    WHERE supplier_code IS NOT NULL;

-- Conferência de empresa: fiscal_entry_id (FK) e supplier_code (pelo código).
SELECT instalar_conferencia_de_empresa();
