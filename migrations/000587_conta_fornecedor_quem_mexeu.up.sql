-- Dupla confirmação da conta bancária/PIX (VSUP0500): bastava não ser "quem
-- alterou por último". A incluía a conta, B corrigia só o titular e A
-- confirmava sozinho o número que digitou. Agora ninguém que mexeu nos dados
-- de pagamento desde a última confirmação confirma.
ALTER TABLE supplier_bank_accounts ADD COLUMN alterada_por_todos UUID[] NOT NULL DEFAULT '{}';

ALTER TABLE supplier_bank_accounts DISABLE TRIGGER trg_supplier_bank_accounts_historico;
ALTER TABLE supplier_bank_accounts DISABLE TRIGGER trg_supplier_bank_accounts_confirmacao;
UPDATE supplier_bank_accounts
   SET alterada_por_todos = ARRAY[alterada_por]
 WHERE confirmada_em IS NULL AND alterada_por IS NOT NULL;
ALTER TABLE supplier_bank_accounts ENABLE TRIGGER trg_supplier_bank_accounts_confirmacao;
ALTER TABLE supplier_bank_accounts ENABLE TRIGGER trg_supplier_bank_accounts_historico;

CREATE OR REPLACE FUNCTION supplier_bank_accounts_confirmacao() RETURNS trigger AS $$
DECLARE
    mudou BOOLEAN;
    ator  UUID;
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
        ator := COALESCE(supplier_ator(), NEW.alterada_por, NEW.created_by);
        NEW.alterada_por := ator;
        NEW.alterada_em := NOW();
        -- Conta confirmada recomeça a lista; pendente acumula quem mexeu.
        IF TG_OP = 'INSERT' OR OLD.confirmada_em IS NOT NULL THEN
            NEW.alterada_por_todos := ARRAY[ator];
        ELSIF NOT (ator = ANY (OLD.alterada_por_todos)) THEN
            NEW.alterada_por_todos := OLD.alterada_por_todos || ator;
        ELSE
            NEW.alterada_por_todos := OLD.alterada_por_todos;
        END IF;
        NEW.confirmada_em := NULL;
        NEW.confirmada_por := NULL;
    ELSE
        IF TG_OP = 'UPDATE' THEN
            NEW.alterada_por_todos := OLD.alterada_por_todos;
        END IF;
        IF NEW.confirmada_em IS NOT NULL AND OLD.confirmada_em IS NULL THEN
            IF NEW.confirmada_por IS NULL THEN
                RAISE EXCEPTION 'a confirmação da conta bancária precisa de quem confirmou' USING ERRCODE = '23514';
            END IF;
            IF NEW.confirmada_por = NEW.alterada_por OR NEW.confirmada_por = ANY (NEW.alterada_por_todos) THEN
                RAISE EXCEPTION 'quem incluiu ou alterou a conta bancária não pode confirmá-la: peça a outra pessoa'
                    USING ERRCODE = '23514';
            END IF;
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

SELECT instalar_conferencia_de_empresa();
