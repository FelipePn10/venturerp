-- Volta à regra da 584: só quem alterou por último fica impedido.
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

ALTER TABLE supplier_bank_accounts DROP COLUMN IF EXISTS alterada_por_todos;
