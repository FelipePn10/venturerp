-- has_cycle com UNION (sem repetição): a busca termina mesmo se já houver um
-- ciclo gravado (carga, corrida entre dois cadastros). Com UNION ALL ela girava
-- para sempre (QA-038).
CREATE OR REPLACE FUNCTION public.has_cycle(start_code bigint, target_code bigint)
 RETURNS boolean
 LANGUAGE sql
AS $function$
WITH RECURSIVE descendants AS (
    SELECT child_code
    FROM item_structures
    WHERE parent_code = start_code
      AND is_active = TRUE

    UNION

    SELECT s.child_code
    FROM item_structures s
    JOIN descendants d ON s.parent_code = d.child_code
    WHERE s.is_active = TRUE
)
SELECT EXISTS (
    SELECT 1 FROM descendants WHERE child_code = target_code
);
$function$;
