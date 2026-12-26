-- Cadastro de fornecedor: o que algum fluxo usa ou a lei exige.
--
--   * tax_regime: o optante do Simples (e o MEI) é dispensado da retenção de
--     PIS/COFINS/CSLL na fonte (Lei 10.833/2003, art. 30). Mesmo domínio do
--     cliente.
--   * registration_status/_checked_at: situação na Receita. Nota de empresa
--     inapta é inidônea (Lei 9.430/1996, art. 82).
--   * default_payment_method: o título da nota de entrada que chega sem forma
--     de pagamento herda a do fornecedor (a remessa ao banco separa PIX de boleto).
--   * block_scope: o que o bloqueio impede — pedido, recebimento, pagamento ou
--     tudo. O bloqueio existente vale para tudo.
--   * supplier_bank_accounts: conta ou chave PIX para pagar o fornecedor pela
--     remessa ao banco, que até aqui não tinha de onde tirar esses dados.

ALTER TABLE suppliers
    ADD COLUMN tax_regime              VARCHAR(10),
    ADD COLUMN registration_status     VARCHAR(40),
    ADD COLUMN registration_checked_at TIMESTAMPTZ,
    ADD COLUMN default_payment_method  VARCHAR(20),
    ADD COLUMN block_scope             VARCHAR(12) NOT NULL DEFAULT 'TUDO',
    ADD CONSTRAINT chk_suppliers_tax_regime
        CHECK (tax_regime IN ('SIMPLES', 'MEI', 'NORMAL')),
    ADD CONSTRAINT chk_suppliers_default_payment_method
        CHECK (default_payment_method IN ('BOLETO', 'PIX', 'TRANSFERENCIA', 'DINHEIRO', 'CARTAO', 'DEBITO_AUTOMATICO')),
    ADD CONSTRAINT chk_suppliers_block_scope
        CHECK (block_scope IN ('PEDIDO', 'RECEBIMENTO', 'PAGAMENTO', 'TUDO'));

-- O MEI já marcado no cadastro é regime MEI.
UPDATE suppliers SET tax_regime = 'MEI' WHERE is_mei AND tax_regime IS NULL;

CREATE TABLE supplier_bank_accounts (
    id              BIGSERIAL    PRIMARY KEY,
    enterprise_id   BIGINT       NOT NULL REFERENCES enterprise(id),
    supplier_id     BIGINT       NOT NULL REFERENCES suppliers(id) ON DELETE CASCADE,
    bank_code       CHAR(3)      CHECK (bank_code ~ '^\d{3}$'),
    agency          VARCHAR(10),
    agency_digit    VARCHAR(2),
    account         VARCHAR(20),
    account_digit   VARCHAR(2),
    account_type    VARCHAR(10)  CHECK (account_type IN ('CORRENTE', 'POUPANCA', 'PAGAMENTO')),
    holder_name     VARCHAR(200),
    holder_document VARCHAR(20),
    pix_key_type    VARCHAR(10)  CHECK (pix_key_type IN ('CNPJ', 'CPF', 'EMAIL', 'TELEFONE', 'ALEATORIA')),
    pix_key         VARCHAR(140),
    is_default      BOOLEAN      NOT NULL DEFAULT FALSE,
    is_active       BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    created_by      UUID,
    -- Conta completa ou chave PIX completa (ou as duas).
    CHECK ((bank_code IS NOT NULL AND agency IS NOT NULL AND account IS NOT NULL)
        OR (pix_key_type IS NOT NULL AND pix_key IS NOT NULL)),
    CHECK ((pix_key_type IS NULL) = (pix_key IS NULL))
);
CREATE INDEX idx_supplier_bank_accounts_supplier ON supplier_bank_accounts (enterprise_id, supplier_id);
CREATE UNIQUE INDEX ux_supplier_bank_accounts_padrao ON supplier_bank_accounts (supplier_id) WHERE is_default AND is_active;

-- A conta é da empresa do fornecedor.
CREATE OR REPLACE FUNCTION supplier_bank_accounts_confere_empresa() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM suppliers s WHERE s.id = NEW.supplier_id AND s.enterprise_id = NEW.enterprise_id) THEN
        RAISE EXCEPTION USING ERRCODE = '23503', MESSAGE = 'a conta bancária aponta para fornecedor de outra empresa ou inexistente';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_supplier_bank_accounts_empresa BEFORE INSERT OR UPDATE OF supplier_id, enterprise_id ON supplier_bank_accounts
    FOR EACH ROW EXECUTE FUNCTION supplier_bank_accounts_confere_empresa();

SELECT instalar_conferencia_de_empresa();
