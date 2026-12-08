CREATE OR REPLACE FUNCTION public.has_cycle(start_code bigint, target_code bigint)
 RETURNS boolean
 LANGUAGE sql
AS $function$
WITH RECURSIVE descendants AS (
    SELECT child_code
    FROM item_structures
    WHERE parent_code = start_code
      AND is_active = TRUE

    UNION ALL

    SELECT s.child_code
    FROM item_structures s
    JOIN descendants d ON s.parent_code = d.child_code
    WHERE s.is_active = TRUE
)
SELECT EXISTS (
    SELECT 1 FROM descendants WHERE child_code = target_code
);
$function$;
