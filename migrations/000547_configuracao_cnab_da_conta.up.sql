-- Configuração CNAB por conta bancária (VFIN0610): o que é combinado com o
-- banco não se digita a cada remessa. O número sequencial (NSA) da remessa de
-- cobrança fica gravado: o banco recusa arquivo com número repetido. A remessa
-- de pagamento já numera pela própria tabela (migração 542) e só lembra aqui o
-- convênio e o dígito da agência.
CREATE TABLE bank_account_cnab_settings (
    enterprise_id       BIGINT      NOT NULL,
    conta_bancaria_id   BIGINT      NOT NULL,
    convenio            VARCHAR(20) NOT NULL DEFAULT '',
    agencia_dv          VARCHAR(1)  NOT NULL DEFAULT '',
    carteira            VARCHAR(3)  NOT NULL DEFAULT '1',
    especie             VARCHAR(2)  NOT NULL DEFAULT '02' CHECK (especie IN ('02', '04', '12', '17')),
    ultimo_nsa_cobranca INT         NOT NULL DEFAULT 0 CHECK (ultimo_nsa_cobranca BETWEEN 0 AND 999999),
    updated_by          UUID        NOT NULL REFERENCES users (id),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (enterprise_id, conta_bancaria_id),
    FOREIGN KEY (enterprise_id, conta_bancaria_id) REFERENCES contas_bancarias (enterprise_id, id) ON DELETE CASCADE
);

SELECT instalar_conferencia_de_empresa();
