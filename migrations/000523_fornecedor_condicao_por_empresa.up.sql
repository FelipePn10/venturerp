-- A condição de pagamento do fornecedor é da empresa do fornecedor (QA-024):
-- a 000395 pôs a FK composta no cliente e esqueceu o fornecedor.
-- NOT VALID: vale para toda gravação nova sem travar a migração num vínculo
-- antigo cruzado; o VALIDATE fica para depois de conferido em cada base.
ALTER TABLE public.suppliers
    ADD CONSTRAINT suppliers_payment_condition_id_empresa_fkey
    FOREIGN KEY (enterprise_id, payment_condition_id)
    REFERENCES public.payment_conditions (enterprise_id, id) NOT VALID;
