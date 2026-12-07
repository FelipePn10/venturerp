-- Texto legal da nota de retorno do beneficiamento SEM serviço: só sobra e sucata
-- (CFOP 5903) voltando ao cliente, sem cobrança. Não há diferimento nessa nota —
-- só a suspensão do material —, então o texto da nota com serviço (Portaria CAT
-- 22/2007 em SP) não serve. Vazio em SP usa o art. 402 do RICMS/SP; nas demais UFs
-- a nota é recusada até a contadora informar o dispositivo.
ALTER TABLE fiscal_configs ADD COLUMN obs_retorno_sem_servico TEXT;
