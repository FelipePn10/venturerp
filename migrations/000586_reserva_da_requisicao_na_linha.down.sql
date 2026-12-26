ALTER TABLE public.purchase_order_items DROP CONSTRAINT IF EXISTS ck_poi_requisition_reserved_qty;
ALTER TABLE public.purchase_order_items DROP COLUMN IF EXISTS requisition_reserved_qty;
