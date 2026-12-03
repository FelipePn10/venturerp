-- Volta ao estado da 000513: a cópia do nome fica vazia.
SELECT set_config('venture.item_reason', 'Reversão da migração 000518', true);

UPDATE items
   SET pdm_description_technique = ''
 WHERE pdm_signature IS NULL
   AND btrim(pdm_description_technique) <> ''
   AND btrim(pdm_description_technique) = btrim(name);

SELECT set_config('venture.item_reason', '', true);
