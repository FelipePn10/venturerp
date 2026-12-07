DELETE FROM public.sales_order_events WHERE event_type = 'PAYMENT_TERM';
ALTER TABLE public.sales_order_events DROP CONSTRAINT sales_order_events_type_chk;
ALTER TABLE public.sales_order_events ADD CONSTRAINT sales_order_events_type_chk CHECK (
    event_type IN ('ANALYZE','RELEASE','BLOCK','UNBLOCK','CANCEL','ATTEND','CONFER','DELAY_REASON')
);
