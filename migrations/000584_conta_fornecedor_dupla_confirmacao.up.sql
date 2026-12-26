-- Dupla confirmação da conta bancária/PIX do fornecedor (VSUP0500). A remessa
-- paga na conta principal: quem pudesse alterá-la sozinho desviaria o
-- pagamento. A conta incluída ou alterada (banco, agência, conta, tipo, titular
-- ou PIX) fica aguardando confirmação, e só outra pessoa confirma.
ALTER TABLE supplier_bank_accounts
    ADD COLUMN alterada_por   UUID REFERENCES users(id),
    ADD COLUMN alterada_em    TIMESTAMPTZ,
    ADD COLUMN confirmada_em  TIMESTAMPTZ,
    ADD COLUMN confirmada_por UUID REFERENCES users(id);

-- As contas que já existem seguem pagando como hoje: ficam confirmadas. O
-- preenchimento não é alteração de cadastro: o histórico fica de fora.
ALTER TABLE supplier_bank_accounts DISABLE TRIGGER trg_supplier_bank_accounts_historico;
UPDATE supplier_bank_accounts
   SET alterada_por = created_by, alterada_em = created_at, confirmada_em = created_at;
ALTER TABLE supplier_bank_accounts ENABLE TRIGGER trg_supplier_bank_accounts_historico;

CREATE OR REPLACE FUNCTION supplier_bank_accounts_confirmacao() RETURNS trigger AS $$
DECLARE
    mudou BOOLEAN;
BEGIN
    IF TG_OP = 'INSERT' THEN
        mudou := TRUE;
    ELSE
        mudou := (NEW.bank_code, NEW.agency, NEW.agency_digit, NEW.account, NEW.account_digit, NEW.account_type,
                  NEW.holder_name, NEW.holder_document, NEW.pix_key_type, NEW.pix_key)
                 IS DISTINCT FROM
                 (OLD.bank_code, OLD.agency, OLD.agency_digit, OLD.account, OLD.account_digit, OLD.account_type,
                  OLD.holder_name, OLD.holder_document, OLD.pix_key_type, OLD.pix_key);
    END IF;
    IF mudou THEN
        NEW.alterada_por := COALESCE(supplier_ator(), NEW.alterada_por, NEW.created_by);
        NEW.alterada_em := NOW();
        NEW.confirmada_em := NULL;
        NEW.confirmada_por := NULL;
    ELSIF NEW.confirmada_em IS NOT NULL AND OLD.confirmada_em IS NULL THEN
        IF NEW.confirmada_por IS NULL THEN
            RAISE EXCEPTION 'a confirmação da conta bancária precisa de quem confirmou' USING ERRCODE = '23514';
        END IF;
        IF NEW.confirmada_por = NEW.alterada_por THEN
            RAISE EXCEPTION 'quem incluiu ou alterou a conta bancária não pode confirmá-la: peça a outra pessoa'
                USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_supplier_bank_accounts_confirmacao BEFORE INSERT OR UPDATE ON supplier_bank_accounts
    FOR EACH ROW EXECUTE FUNCTION supplier_bank_accounts_confirmacao();

SELECT instalar_conferencia_de_empresa();
