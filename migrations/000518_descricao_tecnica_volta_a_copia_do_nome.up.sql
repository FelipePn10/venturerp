-- A descrição técnica volta a ficar sempre preenchida: sem padrão do PDM, ela
-- é a cópia do nome.
--
-- A 000513 (v1.19.23) esvaziou a cópia para dizer "use o nome", mas a
-- estrutura de produto (VENT0210) e várias consultas leem só a descrição
-- técnica: a descrição dos componentes e do item pai sumiu. A troca de nome
-- continua acompanhando — agora a cópia é atualizada junto com o nome.
--
-- O motivo vai ao histórico do item (item_historico).
SELECT set_config('venture.item_reason', 'Descrição técnica volta a ser a cópia do nome (migração 000518)', true);

UPDATE items
   SET pdm_description_technique = btrim(name)
 WHERE pdm_signature IS NULL
   AND btrim(COALESCE(pdm_description_technique, '')) = ''
   AND btrim(COALESCE(name, '')) <> '';

SELECT set_config('venture.item_reason', '', true);
