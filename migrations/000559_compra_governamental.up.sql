-- Venda a ente governamental (NT 2025.002, grupo BB gCompraGov; LC 214/2025,
-- art. 370 e 473). O ente vem do cadastro do cliente; o redutor das compras
-- governamentais é nacional e vale por ano (global, como a agenda do ICMS).
ALTER TABLE public.customers
    ADD COLUMN IF NOT EXISTS ente_governamental SMALLINT
        CHECK (ente_governamental BETWEEN 1 AND 4);
COMMENT ON COLUMN public.customers.ente_governamental IS
    'tpEnteGov: 1 União, 2 Estado, 3 Distrito Federal, 4 Município (administração direta, autarquias e fundações); NULL = não é ente governamental';

CREATE TABLE IF NOT EXISTS public.ibscbs_redutor_compra_gov (
    ano            INTEGER PRIMARY KEY CHECK (ano >= 2027),
    redutor        NUMERIC(7,4) NOT NULL CHECK (redutor > 0 AND redutor < 100),
    observacao     TEXT,
    atualizado_em  TIMESTAMPTZ NOT NULL DEFAULT now(),
    atualizado_por UUID REFERENCES public.users(id)
);
COMMENT ON TABLE public.ibscbs_redutor_compra_gov IS
    'pRedutor da compra governamental por ano (art. 370 da LC 214/2025): percentual de redução das alíquotas de IBS/CBS nas vendas a entes governamentais';
