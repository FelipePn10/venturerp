-- Foto do funcionário (fase A da reforma) e o alerta de troca de EPI vencida
-- (fase D) na Central de Alertas.

-- A foto é pequena (a tela reduz para 256 px antes de enviar): fica no banco,
-- junto do cadastro, sem passar pelo armazenamento de documentos.
CREATE TABLE employee_photos (
    employee_id   BIGINT      PRIMARY KEY,
    enterprise_id BIGINT      NOT NULL REFERENCES enterprise (id),
    content       BYTEA       NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 262144),
    content_type  VARCHAR(20) NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by    UUID        NOT NULL REFERENCES users (id),
    FOREIGN KEY (enterprise_id, employee_id) REFERENCES employees (enterprise_id, id) ON DELETE CASCADE
);

INSERT INTO notification_event_catalog (event_key, version, name_pt_br, description_pt_br, module, event_kind, severity, allowed_cadences,
    template_key, suggested_recipient_roles, producer_status, producer_description)
VALUES
    ('RH_EPI_TROCA_VENCIDA', 1, 'Troca de EPI vencida', 'EPI entregue a um funcionário ativo passou do prazo de troca.',
     'RH', 'PENDENCIA', 'ATENCAO', ARRAY['IMEDIATO', 'RESUMO_DIARIO'], 'alerta_padrao', ARRAY['ADMIN'],
     'ATIVO', 'Produtor conectado e monitorado pelo backend.');

SELECT instalar_conferencia_de_empresa();
