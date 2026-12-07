-- A troca da condição de pagamento de um pedido já gravado entra no histórico do
-- pedido (quem trocou, de qual para qual). A condição decide parcelas, títulos e
-- análise de crédito: mudar sem rastro não é aceitável.
ALTER TABLE public.sales_order_events DROP CONSTRAINT sales_order_events_type_chk;
ALTER TABLE public.sales_order_events ADD CONSTRAINT sales_order_events_type_chk CHECK (
    event_type IN ('ANALYZE','RELEASE','BLOCK','UNBLOCK','CANCEL','ATTEND','CONFER','DELAY_REASON','PAYMENT_TERM')
);
