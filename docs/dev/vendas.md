# Vendas e Expedição — Documentação técnica

Cobre Pedido de Venda, Divisão de Vendas, Promessa de Entrega, Reprogramação de
Entrega e Expedição (romaneio). A versão de negócio está em
[`../apresentacao/vendas.md`](../apresentacao/vendas.md). Detalhe aprofundado do
Pedido de Venda também em [`visao-geral.md`](visao-geral.md) §4.

> Convenções: `Authorization: Bearer <JWT>`, `Content-Type: application/json`.
> Salvo indicação, todas as rotas exigem papel `ADMIN` ou `USER`.

---

## 1. Pedido de Venda (`/api/sales-order`)

O módulo de Pedido de Venda controla o compromisso comercial firmado com o
cliente. Ele recebe dados comerciais, financeiros, fiscais, logísticos e de
planejamento, e é o ponto de partida para crédito, reserva de estoque, MRP,
expedição e faturamento.

Use o pedido quando a proposta já foi aceita ou quando uma venda precisa entrar no
fluxo operacional. Antes da confirmação, o pedido pode ficar em rascunho, análise
comercial/financeira, bloqueio ou conferência. Depois da confirmação, a alteração
para status `P` alimenta demanda de planejamento e reserva ATP; depois do
faturamento, o pedido passa para `F`.

### Onde É Usado

- Comercial: registro da venda, negociação final, análise de bloqueios,
  acompanhamento da carteira e cancelamento/atendimento.
- Financeiro: análise de crédito, liberação financeira, condição de pagamento,
  portador e exposição do cliente.
- Logística/expedição: conferência do pedido, datas de entrega, transportadora,
  frete, volume, peso, lote e integração com romaneio.
- Fiscal/faturamento: tipo de nota, NFC-e, dados do consumidor, impostos
  informativos do item e emissão de NF-e/NFC-e no fluxo fiscal.
- Planejamento: confirmação do pedido gera demanda independente por item e pode
  acionar MRP/APS.

### Conceitos Principais

- **Capa do pedido:** empresa, número sequencial, status, origem, cliente,
  representante, divisão comercial, datas, condição de pagamento, tabela de
  preço, comissão, dados fiscais, transportadora, frete, volumes, projeto e
  observações.
- **Itens:** produto, máscara, quantidade solicitada, quantidade atendida,
  quantidade cancelada, saldo, preço, desconto, impostos informativos, data de
  entrega, lote, entrega com cupom, pagamento no caixa, pesos e situação.
- **Análise comercial/financeira:** estados independentes que indicam se o pedido
  ainda precisa passar por revisão, se foi aprovado ou rejeitado.
- **Liberação:** controle operacional que diferencia pedido liberado, bloqueado
  ou liberado manualmente por alçada.
- **Conferência:** controle logístico para marcar o pedido como pendente,
  conferido ou divergente antes do faturamento/expedição.
- **Histórico:** análise, liberação, bloqueio, cancelamento, atendimento,
  conferência e motivo de atraso geram eventos em `sales_order_events`.

| Método | Rota | Ação |
|---|---|---|
| POST | `/create` | Cria a capa do pedido |
| GET | `/list` | Lista pedidos |
| GET | `/search` | Consulta carteira com filtros avançados |
| GET | `/report` | Relatório gerencial da carteira |
| GET | `/{code}` | Consulta por código |
| PUT | `/{code}` | Atualiza a capa |
| DELETE | `/{code}/cancel` | Cancela o pedido com motivo/complemento. Os títulos a receber ligados ao pedido (sinal, adiantamento, título lançado à mão) são cancelados e saem da lista; título com recebimento — ou que veio da NF de saída — impede o cancelamento |
| POST | `/{code}/analyze` | Registra análise comercial ou financeira |
| POST | `/{code}/release` | Libera, libera manualmente ou bloqueia |
| POST | `/{code}/attend` | Registra atendimento manual |
| POST | `/{code}/conference` | Atualiza conferência logística |
| POST | `/{code}/delay-reason` | Registra motivo e ação para atraso |
| PATCH | `/{code}/block` | Bloqueia (crédito/manual) |
| PATCH | `/{code}/unblock` | Desbloqueia |
| PATCH | `/{code}/status` | Muda o status |
| GET | `/customer/{customerCode}` | Lista por cliente |
| GET | `/status/{status}` | Lista por status |

### Itens (`/api/sales-order/items`)

| Método | Rota | Ação |
|---|---|---|
| POST | `/create` | Adiciona item (item, qtd, data de entrega) |
| GET | `/{code}` | Lista itens do pedido |
| PUT | `/{itemCode}` | Atualiza item |
| DELETE | `/{itemCode}/cancel` | Cancela item |

**Status do pedido:** `R` (rascunho) → `P` (pedido/confirmado) → `F` (faturado);
`CANCELLED`; estado **bloqueado** ortogonal (crédito/manual). A coluna `status`
comporta os 20 caracteres de `CANCELLED` (migration `000170`); antes era
`VARCHAR(5)` e o cancelamento estourava com *value too long*.

**Análise comercial/financeira:** `NOT_ANALYZED`, `APPROVED`, `REJECTED`.

**Liberação:** `BLOCKED`, `MANUAL_RELEASED`, `RELEASED`.

**Conferência:** `PENDING`, `CONFERRED`, `DIVERGENT`.

**Datas.** `emission_date`/`delivery_date` (capa) e `delivery_date` (item) aceitam
`YYYY-MM-DD` ou ISO-8601 com hora; `emission_date` omitido assume **hoje** (não mais
`0001-01-01`). `enterprise_code` é obrigatório no `POST /create` (422 se ausente).

### Consulta E Relatório

`GET /api/sales-order/search` aceita filtros por `customer_code`,
`representative_code`, `payment_term_code`, `status`,
`commercial_analysis_status`, `financial_analysis_status`, `release_status`,
`conference_status`, `is_blocked`, `emission_from`, `emission_to`,
`delivery_from` e `delivery_to`.

`GET /api/sales-order/report` consolida total de pedidos, valor bruto, valor
líquido, pedidos abertos, confirmados, faturados, cancelados, bloqueados,
pendências de análise comercial/financeira, pendências de conferência e pedidos em
atraso. A consulta de atraso considera pedido com `delivery_date` menor que a data
atual e status diferente de `F`/`CANCELLED`.

### Regras Operacionais

O cancelamento exige motivo e mantém o pedido consultável para preservar histórico.
Na mesma transação ele fecha as linhas em aberto (`cancelled_qty` = solicitado −
atendido; a linha vira `CANCELLED`, ou `DELIVERED` se já teve atendimento) e
cancela as reservas de estoque `SALES_ORDER` ativas do pedido — sem isso o MRP e
o saldo disponível continuavam enxergando a demanda. Pedido já cancelado ou
faturado (`F`) é recusado: o faturado volta à carteira cancelando a NF-e. Se a
NF-e de um pedido cancelado for cancelada depois, o que ela deixa de atender
volta como quantidade cancelada e a linha não reabre.

Cancelar a NF-e de um pedido em carteira devolve a mercadoria ao estoque, o
saldo à linha e o pedido `F` a `P` — e agora também a **reserva** que a nota
consumiu (`sales_order_uc/repor_reservas.go`): cada linha `OPEN`/`PARTIAL` é
completada até o saldo em aberto, descontando as reservas ativas que já tem,
limitada ao disponível do depósito. Antes a reserva não voltava e o estoque
devolvido ficava livre para outro pedido. Pedido bloqueado, rascunho ou
cancelado não reserva aqui (o bloqueado reserva no desbloqueio). A reposição
roda depois dos efeitos do cancelamento (também no reprocesso da pendência) e,
se falhar, volta como aviso — a nota já caiu na SEFAZ.

Cancelar uma linha (`DELETE /items/{itemCode}/cancel`) cancela só o saldo não
atendido (a linha parcialmente faturada fecha `DELIVERED` e continua visível),
solta a reserva da linha e recalcula os totais na mesma transação; linha já
cancelada ou atendida e pedido cancelado ou faturado são recusados. A reserva
da confirmação guarda a **linha** do pedido em `reference_item_code` (gravava o
produto, e a reprogramação da entrega e o cancelamento da linha não a achavam;
migration `000488` corrige as reservas ativas sem ambiguidade). Pedidos
cancelados antes desta versão tiveram linhas fechadas e reservas soltas pela
migration `000487`.

Alterar uma linha (`PUT /items/{itemCode}`) não mexe no atendido (vem das
notas) nem desfaz cancelamento; a quantidade não fica abaixo de atendido +
cancelado e o preço é reconferido na tabela. A reserva acompanha o saldo em
aberto na mesma transação: a linha que diminuiu apara a reserva, a que aumentou
reserva o acréscimo dentro do disponível (pedido confirmado e liberado). Os
campos opcionais de texto/data (`delivery_date`, `lot`, `customer_delivery`,
`coupon_delivery`, `notes`) ausentes no corpo mantêm o valor da linha; `""`
limpa — antes o PUT só com a quantidade apagava a data de entrega e o lote. A
onda de separação devolve a reserva ao pedido repartida pelas linhas do produto
(gravava o código do produto). A NF-e autorizada consome primeiro a reserva da
própria linha faturada (`sales_order_item_code` da linha da nota), depois a
sem linha e só então a de outra linha — consumia na ordem das reservas, e com
o produto em duas linhas a nota da linha B gastava a reserva da A, que ficava
presa na linha já atendida.

A troca de status (`PATCH /{code}/status`) não cancela nem fatura: `CANCELLED`
exige o cancelamento acima (motivo, reservas, títulos) e `F` vem da NF-e
autorizada. Status desconhecido e saída de `CANCELLED`/`F` também são recusados.
O atendimento manual registra motivo e data de atendimento e marca o pedido como
faturado/atendido no fluxo operacional. A conferência marca o resultado logístico;
quando houver divergência, o motivo deve ser informado pelo operador. Pedidos em
atraso podem receber motivo e ação planejada para acompanhamento da carteira.

> ✅ **Automação:** mudar o status para `P` cria, por item, uma **demanda
> independente** (item, qtd, data) de forma **idempotente** — código derivado da linha
> (`código_pedido × 100000 + sequência`). Ver `sales_order_uc/manage_sales_order_uc.go`
> e [`00-fluxo-geral.md`](00-fluxo-geral.md).
>
> ✅ **Automação (crédito):** confirmar (`P`) roda a **checagem de limite de
> crédito** (exposição = contas a receber em aberto + outros pedidos em aberto).
> Excedeu o limite (ou cliente bloqueado) → pedido **bloqueado** automaticamente,
> sem gerar demanda nem reserva. Ver `sales_order_uc/credit_check.go`.
>
> ✅ **Aprovação de crédito (migration 000413):** com política
> `LIBERACAO_CREDITO` ativa (VAPR0100), o bloqueio abre uma solicitação no motor
> de aprovação (`/api/aprovacoes`) e o `PATCH /{code}/unblock` é recusado
> enquanto ela estiver pendente. Aprovada no último nível, o pedido é
> desbloqueado **e termina a confirmação** (demanda do MRP e reserva, na mesma
> transação). Sem política, o desbloqueio manual também termina a confirmação —
> antes o pedido liberado nunca gerava demanda nem reserva.
>
> ✅ **Automação (ATP/reserva):** aprovado no crédito, cada linha **reserva o
> estoque disponível** no depósito da linha (limitado ao disponível). ATP em
> `GET /api/stock/balances/atp/{itemCode}`. Ver `sales_order_uc/order_reserve.go`.
>
> ✅ **Automação (faturamento):** a autorização da NF-e de saída posta `OUT` por item,
> consome reservas do pedido e marca o pedido como `F`. Ver
> `fiscal_uc/authorize_fiscal_exit_uc.go` e [`fiscal-financeiro.md`](fiscal-financeiro.md).

### Testes

Teste automatizado focado: `scripts/test-comercial-pedido-venda.sh`. Com
`BASE_URL` e `TOKEN`, o script também executa smoke HTTP de criação, item,
consulta avançada, relatório, análise, liberação, conferência, motivo de atraso e
cancelamento.

---

## 2. Divisão de Vendas (`/api/sales-division`)

Organização comercial (equipe/região/unidade) associável ao pedido para análise de
resultado e regras comerciais.

| Método | Rota | Ação |
|---|---|---|
| POST | `/create` · GET `/list` · GET `/{code}` · PUT `/{code}` · DELETE `/{code}` | CRUD completo |
| PATCH | `/{code}/status` | Ativa/desativa sem apagar vínculos históricos (`ADMIN`) |

A exclusão física permanece restrita a `ADMIN` e retorna conflito quando houver
vínculos. A desativação preserva pedidos/orçamentos históricos; consultas de
seleção usam somente divisões ativas. Ambas as operações respeitam o tenant e
passam pelo middleware de auditoria HTTP.

**Campos de análise (enum `sales_division_analysis_enum`).** Tanto `commercial_analysis`
quanto `financial_analysis` só aceitam os valores abaixo (case-sensitive). São
opcionais — quando omitidos ou vazios assumem `FREE` (default da coluna). Um valor
inválido retorna **422** com a lista de valores aceitos (não mais 500):

| Valor | Significado |
|---|---|
| `FREE` | Livre — sem análise/bloqueio |
| `BLOCK_ALWAYS` | Bloqueia sempre |
| `ALWAYS_ANALYZE` | Sempre passa por análise |

Exemplo de corpo do `POST /create`:

```json
{
  "code": 10,
  "description": "Divisão Interna",
  "commercial_analysis": "ALWAYS_ANALYZE",
  "financial_analysis": "FREE",
  "consider_mrp": true
}
```

---

## 3. Orçamentos (`/api/sales-quotation`)

O módulo de orçamentos registra a negociação comercial antes da emissão de um
pedido de venda. Ele deve ser usado quando a empresa precisa formalizar uma
proposta, simular condições comerciais, manter histórico de propostas perdidas ou
atendidas e converter somente propostas aprovadas em pedidos reais.

O orçamento não substitui o pedido de venda. Ele é uma etapa anterior: guarda a
intenção comercial, valores negociados, itens, datas, frete, descontos,
acréscimos, retenções, probabilidade de fechamento e bloqueios comerciais. Quando
o cliente aprova a proposta, a conversão cria um pedido de venda e o fluxo passa a
ser controlado pelo módulo de pedidos, onde entram crédito, reserva, ATP/MRP,
expedição e faturamento.

### Onde É Usado

- Equipe comercial: cadastro de propostas, renegociação, consulta de carteira e
  acompanhamento de oportunidades.
- Gestão comercial: análise de valor em aberto, valor ponderado por
  probabilidade, propostas canceladas, atendidas e expiradas.
- Backoffice: validação de condições comerciais, frete, comissão, ordem de compra
  e observações do cliente antes de virar pedido.
- Integração com pedidos: conversão do saldo aberto dos itens para pedido de
  venda, preservando rastreabilidade pelo campo `converted_sales_order_code`.

### Conceitos Principais

- **Capa do orçamento:** dados gerais da proposta, empresa, cliente, status,
  validade, ordem de compra, datas, representante, divisão comercial, tabela de
  preço, condição de pagamento, moeda, comissão, liberação comercial e totais.
- **Itens:** produtos negociados, quantidade solicitada, preço unitário,
  descontos, impostos informativos, data de entrega e saldo ainda não atendido.
- **Transporte:** transportadora, tipo de frete, verificação de frete, valor de
  frete, redespacho e seguro.
- **Valores comerciais:** desconto, acréscimo, retenções, total bruto, total
  líquido e valor ponderado pela probabilidade de fechamento.
- **Histórico operacional:** cancelamento, descancelamento, atendimento e
  conversão registram eventos para manter rastreabilidade da decisão comercial.
- **Anexos:** documentos binários vinculados ao orçamento, com inclusão multipart,
  listagem, download, exclusão e limite de 10 MB por arquivo.
- **Parâmetros:** prompts de ordem de compra/autorização de entrega, cliente
  consumidor final, defaults NFC-e e regras de frete são configurados por empresa.
- **DAV/Pré-Venda:** a geração é idempotente e, depois dela, a API bloqueia as
  permissões de cupom fiscal, impressão de pedido e e-mail, mantendo apenas o
  relatório DAV permitido.

### Rotas

| Método | Rota | Ação |
|---|---|---|
| POST | `/api/sales-quotation/create` | Cria a capa do orçamento |
| GET | `/api/sales-quotation/list` | Lista orçamentos com filtros e paginação (`limit`/`offset`) |
| GET | `/api/sales-quotation/report` | Consolida totais, status, retenções e valor ponderado por probabilidade |
| GET | `/api/sales-quotation/{code}` | Consulta orçamento com itens |
| PUT | `/api/sales-quotation/{code}` | Atualiza capa, validade, condições, transporte e valores comerciais |
| DELETE | `/api/sales-quotation/{code}/cancel` | Cancela o orçamento com motivo e complemento |
| POST | `/api/sales-quotation/{code}/uncancel` | Descancela orçamento mantendo histórico |
| POST | `/api/sales-quotation/{code}/attend` | Registra atendimento manual do orçamento com motivo/data |
| PATCH | `/api/sales-quotation/{code}/status` | Altera status |
| PATCH | `/api/sales-quotation/{code}/release` | Bloqueia/libera com motivo |
| GET | `/api/sales-quotation/{code}/events` | Lista histórico do mais recente ao mais antigo |
| POST | `/api/sales-quotation/{code}/convert-to-order` | Converte saldo aberto para pedido de venda |
| GET/PUT/DELETE | `/api/sales-quotation/parameters` | Consulta, atualiza ou restaura os padrões da empresa |
| GET/POST | `/api/sales-quotation/commission-patterns` | Lista/grava padrões de comissão |
| PATCH | `/api/sales-quotation/commission-patterns/{code}/status` | Ativa/desativa padrão de comissão (ADMIN) |
| GET/POST | `/api/sales-quotation/cancellation-reasons` | Lista/grava motivos com regras D/C |
| PATCH | `/api/sales-quotation/cancellation-reasons/{code}/status` | Ativa/desativa motivo (ADMIN) |
| POST | `/api/sales-quotation/{code}/dav` | Registra a geração do DAV/Pré-Venda |
| GET/POST | `/api/sales-quotation/{code}/attachments` | Lista/inclui anexo multipart (`file`) |
| GET/DELETE | `/api/sales-quotation/{code}/attachments/{attachmentID}` | Baixa/exclui anexo |
| POST | `/api/sales-quotation/items/create` | Inclui item |
| GET | `/api/sales-quotation/items/{code}` | Lista itens do orçamento |
| PUT | `/api/sales-quotation/items/{itemCode}` | Atualiza item, atendimento e cancelamento parcial |
| DELETE | `/api/sales-quotation/items/{itemCode}/cancel` | Cancela item com `reason_code` e complemento exigido pelo motivo |

`list` e `report` aceitam `quotation_number`, `customer_code`, `status`,
`sales_division_code`, `quotation_type`, `from`, `to`,
`purchase_order_number` e `freight_type`. A listagem também aceita `limit` (máximo
500; padrão 100) e `offset`.

A conversão para pedido é atômica: pedido, itens, vínculo do pedido no orçamento e
evento de conversão são confirmados na mesma transação. Uma falha em qualquer
etapa desfaz todo o conjunto.

O `DELETE /parameters` não elimina a configuração funcional: remove o override
da empresa e devolve imediatamente os padrões definidos pelo domínio. Apoios
inativos permanecem legíveis nos documentos históricos. Um motivo usado por
orçamento cancelado e ainda descancelável, ou um padrão ligado a representante
ativo, não pode ser desativado.

### Ciclo De Vida

| Status | Uso |
|---|---|
| `R` | Rascunho em montagem, ainda sem compromisso comercial |
| `P` | Registro originado de canal externo ou venda prévia |
| `A` | Pedido em análise comercial/financeira |
| `OA` | Orçamento em análise comercial/financeira |
| `F` | Pedido confirmado no ERP |
| `OF` | Orçamento confirmado no ERP e pronto para negociação/conversão |
| `V` | Pedido VentureERP |
| `OV` | Orçamento VentureERP (padrão para novos orçamentos) |
| `CANCELLED` | Proposta encerrada por perda, desistência ou erro operacional |
| `ATTENDED` | Orçamento atendido manualmente ou convertido em pedido |
| `EXPIRED` | Orçamento vencido por validade expirada |

**Tipos de orçamento:** `API_TERCEIROS`, `CONSULTA`, `FOCCOPORTAL`, `IMPORTADO`,
`NEGOCIACAO`, `VENDA`.

**Liberação:** `BLOCKED`, `MANUAL_RELEASED`, `RELEASED`.

**Status do item:** `OPEN`, `PARTIAL`, `DELIVERED`, `CANCELLED`.

### Regras De Negócio

O orçamento guarda validade (`valid_until`), data de digitação (`digit_date`),
ordem de compra, tipo, liberação comercial, probabilidade de fechamento
(`probability_pct`), comissão, NFC-e, endereço do consumidor, transportadora, tipo
de frete, verificação de frete, redespacho, seguro, descontos, acréscimos,
retenções, autorização de entrega, observações e vínculo com o pedido convertido
(`converted_sales_order_code`). Itens guardam quantidade solicitada, atendida e
cancelada, permitindo saldo aberto antes da conversão.

O cancelamento exige um motivo cadastrado. Motivos com indicador C exigem
complemento; somente motivos com indicador D permitem descancelamento. O registro permanece
consultável para preservar histórico comercial. O descancelamento reabre a
proposta e registra o motivo da reversão. O atendimento manual encerra a proposta
sem gerar pedido, útil quando a decisão comercial precisa ser registrada mesmo sem
conversão automática.

Na conversão, o sistema cria um pedido de venda com a numeração de pedido existente
e copia somente o saldo aberto dos itens ativos. Orçamentos cancelados, expirados,
atendidos, de tipo `CONSULTA`, bloqueados comercialmente ou já convertidos são
bloqueados. A confirmação operacional do pedido continua no fluxo de Pedido de
Venda, onde entram crédito, reserva/ATP e MRP.

### NFC-e No Orçamento

O campo `is_nfce` indica que a proposta deve ser tratada como venda destinada a
cupom fiscal eletrônico quando for convertida para pedido. Nesta fase, ele foi
implementado como atributo comercial/fiscal do orçamento:

- existe na tabela `sales_quotations`;
- entra nos DTOs de criação, atualização e resposta;
- é retornado nas consultas;
- é copiado para o pedido de venda no momento da conversão.

Esta fase não emite NFC-e e não autoriza documento fiscal. A emissão continua no
módulo fiscal/faturamento. Também não foi implementada nesta fase uma regra
automática de emissão fiscal dentro do orçamento; o campo prepara a intenção
fiscal para o pedido/faturamento consumir depois. `delivery_with_receipt` força
NFC-e e zera o IPI de novos itens, conforme a configuração comercial.

### Relatórios E Consultas

A listagem permite localizar propostas por cliente, status, período de emissão,
ordem de compra e tipo de frete. O relatório consolida quantidade de orçamentos,
total bruto, total líquido, propostas abertas, atendidas, canceladas, expiradas,
retenções e valor ponderado pela probabilidade de fechamento.

### Testes

Teste automatizado: `scripts/test-comercial-orcamentos.sh`. Sem `BASE_URL`, o
script executa os testes Go focados. Com `BASE_URL`, executa também o smoke HTTP;
aceita `TOKEN` pronto ou autentica com `USER_EMAIL`/`USER_PASS`. O smoke cobre
parâmetros, orçamento/item, consultas, relatório, anexos, liberação, cancelamento,
descancelamento, atendimento, eventos e DAV. Os testes PostgreSQL de isolamento e
conversão atômica são executados com:

```bash
TEST_DATABASE_URL=<postgres-de-testes> \
  go test -tags=integration ./internal/infrastructure/repository/sales_quotation
```

---

## 4. Precificação (`/api/customers/sales-tables`)

O módulo de precificação mantém tabelas comerciais de venda, preços por item,
políticas de formação de preço, cálculo de preço sugerido e histórico de
reprecificação. A implementação usa os cadastros comerciais abaixo:

- `sales_tables`: cabeçalho da tabela de vendas, com vigência, formação de preço,
  tolerância, composição, tipo e casas decimais.
- `sales_table_prices`: preço por item dentro da tabela, com UME/UMC, situação,
  bloqueio, fórmula e observação.
- `sales_price_policies`: política persistente de formação de preço, com
  prioridade/sequência, escopo operacional, tipos de regra, fonte de custo,
  margem mínima/máxima/ideal, incidências em JSON, vigência e tabela padrão.
- `sales_table_price_history`: histórico de alteração/reprecificação de preços.

| Método | Rota | Ação |
|---|---|---|
| POST | `/api/customers/sales-tables` | Cria tabela de vendas |
| GET | `/api/customers/sales-tables` | Lista tabelas |
| GET | `/api/customers/sales-tables/{tableCode}` | Consulta tabela por código |
| PUT | `/api/customers/sales-tables/{tableCode}` | Atualiza tabela por código |
| POST | `/api/customers/sales-tables/{tableCode}/prices` | Inclui preço na tabela |
| GET | `/api/customers/sales-tables/{tableCode}/prices` | Lista preços da tabela |
| GET | `/api/customers/sales-tables/{tableCode}/prices/{itemCode}` | Consulta preço do item |
| PUT | `/api/customers/sales-tables/prices` | Atualiza preço por ID |
| DELETE | `/api/customers/sales-tables/prices/{id}` | Remove preço |
| POST | `/api/customers/sales-tables/pricing` | Resolve preço de venda por tabela/item |
| GET | `/api/customers/support/sales-tables/resolve-by-item` | Lista e prioriza tabelas válidas para item/cliente/quantidade/unidade/moeda/data |
| POST | `/api/customers/sales-tables/price-formation` | Calcula preço sugerido por custo/markup/margem |
| POST | `/api/customers/sales-tables/generate-prices` | Reprecifica itens da tabela por política |
| GET | `/api/customers/sales-tables/{tableCode}/price-history` | Histórico da tabela, filtrável por `item_code` |
| POST | `/api/customers/sales-price-policies` | Cria política de formação de preço |
| GET | `/api/customers/sales-price-policies` | Lista políticas |
| GET | `/api/customers/sales-price-policies/{code}` | Consulta política |
| PUT | `/api/customers/sales-price-policies/{code}` | Atualiza política |

`POST /pricing` valida tabela ativa/vigente, preço não bloqueado e situação
diferente de `INATIVO`; retorna preço unitário, quantidade e total bruto.
Na inclusão e alteração de itens de pedido e orçamento, o backend também resolve
o preço vigente pela tabela informada na linha ou na capa e substitui qualquer
`unit_price` livre recebido. Item sem preço positivo, preço bloqueado/inativo ou
tabela fora da vigência produz erro de negócio em português.

`GET /resolve-by-item` elimina a descoberta N+1: devolve somente preços ativos e
desbloqueados em tabelas vigentes. A ordenação prioriza vínculo do cliente,
política comercial aplicável, tabela promocional e demais tabelas; `auto_selected`
só é verdadeiro quando existe uma única candidata ou uma prioridade vencedora.

Inclusão e alteração de item do orçamento gravam `ITEM_CREATE`/`ITEM_UPDATE` na
mesma transação do item. O evento contém ator do JWT, sequência, estado anterior
e novo, tabela, preço aplicado e origem. Cancelamento permanece transacional com
o evento `CANCEL`.
`POST /price-formation` calcula preço sugerido por:

```text
preco = custo_independente / (1 - ((percentual_despesas_venda + percentual_lucro) / 100))
```

No ERP, `percentual_lucro` é `margin_pct` ou `ideal_margin_pct` da política, e
`percentual_despesas_venda` é a soma de `expenses_pct`, `taxes_pct`,
`freight_pct`, `commission_pct` e `discount_pct`. As casas decimais da tabela são
respeitadas quando informadas.

Na manutenção manual de preços, tabelas com formação `CUSTO_MEDIO`,
`CUSTO_STANDARD_TOTAL` ou `CUSTO_STANDARD_MATERIAL` não aceitam preço digitado.
Também é bloqueado preço menor que `0.01` quando a tabela não permite itens abaixo
de um centavo.

`POST /generate-prices` usa a política para buscar o custo do item e gravar/upsertar
o preço na tabela, mantendo histórico. A política usa `priority`/`sequence` para
ordenar regras comerciais: menor prioridade tem precedência e sequências da mesma
prioridade permitem organizar incidências acumuláveis. Nesta fase, `incidences_json`
guarda as incidências estruturadas para evolução da fase 2. Fontes de custo aceitas:

| Fonte | Origem |
|---|---|
| `INFORMED` | custo informado no cálculo manual |
| `STANDARD_TOTAL` | `item_standard_costs.total_cost` |
| `STANDARD_MATERIAL` | `item_standard_costs.material_cost` |
| `PURCHASE` | `item_purchase_costs.unit_cost` |
| `STOCK_AVG` | `stock_balances.avg_cost` |
| `STOCK_LAST` | `stock_balances.last_cost` |

Teste automatizado: `scripts/test-comercial-pricing.sh` roda os testes unitários e,
com `BASE_URL` definido, faz smoke HTTP de criação de tabela, preço, política,
resolução e formação.

### Política comercial (`/api/customers/support/commercial-policies`)

Política comercial é o motor que transforma preço de tabela em condição comercial
negociada. Ela responde perguntas que não pertencem ao cadastro simples de preço:
quanto desconto pode ser concedido, quando aplicar acréscimo, qual frete comercial
deve entrar na venda, qual comissão futura será provisionada e quando a negociação
precisa de aprovação.

A política é usada em simulações, orçamentos, pedidos, análises comerciais,
comissionamento e relatórios gerenciais. Nesta fase o motor está disponível como
API independente; as próximas fases devem chamá-lo ao gravar orçamento/pedido para
persistir os efeitos calculados na transação.

#### Quando usar cada tipo

| Tipo | Uso principal | Exemplo |
|---|---|---|
| `DISCOUNT` | Reduzir o valor vendido por volume, cliente, segmento, campanha ou item | 8% para cliente estratégico comprando linha premium acima de 10 unidades |
| `SURCHARGE` | Acrescentar valor por condição comercial mais onerosa | 3% para venda com prazo longo ou lote especial |
| `FREIGHT` | Compor frete comercial sem depender só do fiscal/logístico | R$ 250 fixos para entrega em região remota |
| `COMMISSION` | Calcular comissão futura do representante/equipe | 5% sobre valor líquido da venda |

#### Estrutura da política

A política possui uma capa e linhas. A capa define identidade, abrangência,
prioridade e comportamento geral. As linhas representam as faixas aplicáveis dentro
da política.

Campos de capa mais importantes:

| Campo | Para que serve |
|---|---|
| `kind` | Define se a política é desconto, acréscimo, frete ou comissão |
| `choice_type` | Define se a condição é informativa, escolhível ou opcional na negociação |
| `priority` / `sequence` | Ordena a aplicação; menor prioridade vem antes e sequência desempata |
| `stackable` | Permite ou impede acumular políticas do mesmo tipo |
| `requires_approval` | Sinaliza que a venda precisa passar por liberação comercial |
| `allow_manual_change` | Indica se o usuário pode alterar o valor sugerido |
| `allow_higher_values` | Permite negociar valor maior que o calculado |
| `used_in_commission` | Permite usar a política na base de cálculo da comissão |
| `applies_to_items` | Indica que a regra deve ser avaliada também em nível de item |
| `subtract_commission_base` | Indica que o valor da política reduz a base de comissão |
| `commission_discount_mode` | Controla se o desconto de comissão é real ou nominal |
| `data_types_json` | Lista até seis dimensões comerciais que formam a chave da regra |
| `rule_json` | Guarda critérios estruturados complementares para automações |

As dimensões de `data_types_json` tornam a política combinatória sem criar uma
tabela nova para cada variação. Exemplos de dimensões: cliente, tipo de cliente,
segmento, região, tabela de venda, condição de pagamento, transportadora, item,
máscara, linha de produto e classificação.

#### Linhas e faixas

As linhas (`/{code}/lines`) são a parte efetiva do cálculo. Elas permitem criar
faixas por combinação comercial, vigência própria e limites de valor. Uma política
de desconto pode, por exemplo, ter três linhas para o mesmo cliente e item:

| Linha | Condição | Resultado |
|---|---|---|
| 1 | até R$ 10.000 | 3% |
| 2 | de R$ 10.000 a R$ 50.000 | 5% |
| 3 | acima de R$ 50.000 | 8% com aprovação |

No estado atual do motor, quando uma política possui linhas, a avaliação usa a
primeira linha ativa e vigente retornada por ordem de linha/sequência. Se a
política não possuir linhas, o cálculo usa o valor definido na capa como fallback.
Esse fallback evita bloquear operações simples e mantém compatibilidade com
políticas de baixa complexidade.

#### Itens e classificações específicas

O cadastro `/{code}/specific-items` controla exceções por item, máscara, linha de
produto ou classificação. Ele existe para resolver casos em que a política de capa
não deve valer integralmente para uma família de produtos.

Flags disponíveis:

| Flag | Efeito operacional |
|---|---|
| `block_discount` | Bloqueia desconto de capa para o item/classificação |
| `block_surcharge` | Bloqueia acréscimo de capa para o item/classificação |
| `ignore_item_policies` | Ignora políticas específicas do item |
| `block_manual_change` | Impede alteração manual da condição calculada |

Exemplo: uma campanha concede 10% para todo o segmento industrial, mas itens de
linha premium só podem receber preço de tabela. Registre a política de desconto na
capa e vincule a classificação premium com `block_discount=true` e
`block_manual_change=true`.

#### Ordem de aplicação

1. O chamador informa contexto: valor bruto, quantidade, cliente, tabela, condição,
   transportadora, item e demais atributos disponíveis.
2. O repositório busca políticas ativas por prioridade/sequência.
3. O domínio valida vigência, faixa de valor, faixa de quantidade e filtros.
4. Para cada política compatível, o motor calcula valor percentual ou fixo.
5. Descontos reduzem o líquido; acréscimos e fretes aumentam; comissões são
   provisionadas sem alterar o líquido.
6. Se a política não for acumulável, novas políticas do mesmo tipo são ignoradas
   após a primeira aplicação.
7. A resposta informa totais por tipo, valor líquido, necessidade de aprovação e a
   lista de efeitos aplicados.

#### Exemplos de configuração

**Desconto por volume**

- `kind=DISCOUNT`
- `choice_type=INFORMATION`
- `stackable=true`
- `data_types_json=["CUSTOMER","ITEM","PAYMENT_TERM"]`
- linhas por faixa de valor/quantidade

Uso: simular preço final em orçamento e pedido, evidenciando desconto aplicado e
se a negociação precisa de aprovação.

**Acréscimo por prazo**

- `kind=SURCHARGE`
- filtro por condição de pagamento
- `applies_on_net_value=true`
- linha percentual para prazo longo

Uso: compensar custo financeiro de venda parcelada ou condição especial.

**Frete comercial**

- `kind=FREIGHT`
- `calc_type=VALUE`
- filtro por região/transportadora

Uso: compor preço vendido com custo de entrega negociado antes da expedição.

**Comissão futura**

- `kind=COMMISSION`
- `used_in_commission=true`
- `commission_discount_mode=REAL`

Uso: prever comissão do representante e permitir relatórios de comissão futura.

Endpoints:

| Método | Rota | Ação |
|---|---|---|
| POST | `/` | Cria política comercial |
| GET | `/` | Lista políticas; aceita `kind` e `only_active`; aceita exportação |
| GET | `/{code}` | Consulta política |
| PUT | `/{code}` | Atualiza política |
| POST | `/evaluate` | Simula/apura políticas aplicáveis para um contexto de venda |
| POST | `/{code}/lines` | Cria linha/faixa de regra da política |
| GET | `/{code}/lines` | Lista linhas/faixas da política |
| POST | `/{code}/specific-items` | Vincula exceção por item/linha/classificação |
| GET | `/{code}/specific-items` | Lista vínculos específicos |

A avaliação recebe valor bruto, quantidade e os atributos comerciais do contexto.
O resultado retorna totais separados (`discount_value`, `surcharge_value`,
`freight_value`, `commission_value`), valor líquido, flag de aprovação e a lista
das políticas aplicadas. Políticas não acumuláveis impedem novas regras do mesmo
tipo depois da primeira aplicação efetiva.

#### Integração com outros fluxos

- **Precificação**: preço de tabela e política de formação definem preço base; a
  política comercial calcula a negociação sobre esse preço.
- **Orçamento**: deve chamar `/evaluate` para mostrar preço líquido, frete,
  descontos/acréscimos e necessidade de aprovação antes da conversão em pedido.
- **Pedido de venda**: deve reavaliar a política na gravação e na liberação
  comercial, evitando que uma condição expirada seja usada.
- **Representantes/metas**: comissão calculada alimenta comissão futura e análise
  de rentabilidade por representante.
- **Faturamento/expedição**: frete comercial calculado pode orientar o frete
  faturado e a composição final da nota, respeitando regras fiscais.

#### Validações e cuidados

- Percentuais, valores e faixas não aceitam números negativos.
- `max_gross_value` e `max_quantity` iguais a zero significam "sem limite máximo".
- `rule_json`, `data_types_json` e `variables_json` precisam ser JSON válido.
- Política inativa ou fora da vigência não é aplicada.
- Linha fora da vigência é ignorada.
- Política não acumulável bloqueia novas políticas do mesmo `kind` após aplicada.
- O motor retorna `requires_approval=true` quando qualquer política aplicada exigir
  aprovação; a decisão de bloquear avanço fica no fluxo chamador.

Persistência: migration `000187_commercial_policies` cria
`commercial_policies`, `commercial_policy_lines` e
`commercial_policy_specific_items`. O cadastro de itens/classificações específicos
permite bloquear política de desconto de capa, acréscimo de capa, políticas do
nível do item e alteração manual por item ou classificação.

Teste automatizado: `scripts/test-comercial-politicas.sh` cobre o motor de domínio
e, com `BASE_URL` definido, faz smoke HTTP de cadastro, vínculo específico,
avaliação e listagem.

---

## 5. Representantes

O módulo de representantes centraliza o cadastro de vendedores externos,
vendedores internos, gerentes comerciais e prepostos que participam da venda. Ele
existe para evitar que o representante seja tratado apenas como texto livre no
pedido: cada venda passa a apontar para um cadastro com documento, território,
empresa de atuação, comissão, dados de contato e histórico comercial.

### Rotas principais (`/api/representatives`)

| Método | Rota | Ação |
|---|---|---|
| POST | `/create` | Cria representante |
| GET | `/list` | Lista representantes com filtros |
| GET | `/{code}` | Consulta cadastro completo com pastas |
| PUT | `/{code}` | Atualiza dados principais |
| PATCH | `/{code}/block` | Bloqueia representante com motivo |
| PATCH | `/{code}/unblock` | Remove bloqueio |
| GET | `/report` | Relatório cadastral por representante, UF, região e status |

Novos pedidos, orçamentos, metas e recorrências rejeitam representantes
bloqueados, inativos ou não vinculados à empresa autenticada, inclusive em
alterações, conversão do orçamento e geração recorrente. A regra é centralizada
no backend e retorna erro de negócio em português; documentos históricos
continuam disponíveis para leitura e relatórios. Bloqueio e desbloqueio também
filtram o vínculo com o tenant antes do `UPDATE`.
| GET | `/follow-up` | Ficha de acompanhamento comercial |

### Tipos de representantes

| Método | Rota | Ação |
|---|---|---|
| POST | `/types/` | Cria tipo |
| GET | `/types/` | Lista tipos |
| GET | `/types/{code}` | Consulta tipo |
| PUT | `/types/{code}` | Atualiza tipo |

O tipo possui `description`, `is_free` e `ignores_direct_billing`. O campo
`is_free` indica se o representante fica disponível para clientes sem restrição
de carteira. `ignores_direct_billing` permite separar operações de faturamento
direto em análises comerciais.

### Pastas do cadastro

| Rota | Uso |
|---|---|
| `/enterprises` | Empresas de atuação, comissão padrão, percentual e situação ativa/inativa |
| `/accounting` | Contas, centros de custo e histórico para comissões geradas ou estornadas |
| `/regions` | Regiões e microrregiões de atendimento |
| `/segments` | Segmentos de mercado por representante ou microrregião |
| `/sales-plans` | Planos comerciais usados pela equipe de venda |
| `/interests` | Classificações de itens de interesse do representante |
| `/phones` | Telefones com DDI, DDD, tipo e ranking |
| `/emails` | E-mails com ranking |
| `/correspondence-addresses` | Endereço de correspondência |
| `/contacts` | Contatos/prepostos do representante |

Ao cadastrar telefone ou e-mail, o sistema atualiza automaticamente o contato
principal do representante pelo menor ranking. Ao informar logradouro e número,
o endereço completo é montado quando não vier preenchido.

### Relatório cadastral

`GET /api/representatives/report` aceita:

- `codes=1,2,3`
- `description=texto`
- `type_code=10`
- `state=RS`
- `region_code=5`
- `active_status=ACTIVE|INACTIVE|ALL`
- `sort_by=CODE|NAME|STATE|REGION`
- `with_accounts=true`

O relatório retorna identificação, tipo, UF, cidade, contatos principais,
regiões, situação ativa/inativa, comissão da empresa e, quando solicitado,
contas contábeis de comissão gerada.

### Ficha de acompanhamento

`GET /api/representatives/follow-up` consolida a evolução comercial do
representante a partir de orçamentos e pedidos. Filtros:

- `representative_codes=1,2`
- `customer_codes=100,200`
- `from=2026-01-01`
- `to=2026-12-31`

O retorno mostra quantidade de clientes atendidos, orçamentos, pedidos, valor
orçado, valor vendido, ticket médio, base de comissão, comissão calculada,
últimas datas e detalhamento por cliente. Isso permite acompanhar carteira,
atividade comercial e geração futura de comissão sem planilhas paralelas.

### Persistência e validações

Migration `000190_sales_representatives` cria as tabelas
`representative_types`, `representatives` e as tabelas das pastas do cadastro.
O cadastro exige nome e documento, rejeita quantidade negativa de dispositivos e
normaliza UF em maiúsculas. O representante pode ser vinculado a um cliente e/ou
fornecedor existente sem duplicar esses cadastros.

Teste automatizado: `scripts/test-comercial-representantes.sh` cobre a camada Go
e, com `BASE_URL`/`TOKEN`, executa smoke HTTP de tipo, cadastro, pastas,
relatório e ficha de acompanhamento.

---

## 6. Metas de Vendas (`/api/sales-goals`)

O módulo de metas controla objetivos comerciais por período, representante,
grupo comercial e cliente. Ele permite definir metas por valor ou quantidade,
acompanhar realizado contra previsto e registrar saldos excedentes para o
período seguinte.

Use metas quando a gestão precisa acompanhar carteira e remuneração variável com
base em venda ou faturamento. A base `SALES` calcula realizado por pedidos de
venda dentro do período; a base `INVOICING` fica registrada para metas que serão
fechadas por faturamento conforme a integração fiscal evoluir.

### Onde É Usado

- Comercial: definição de metas mensais, semanais ou customizadas.
- Representantes: acompanhamento de desempenho por carteira e região.
- Gestão de vendas: relatório previsto x realizado, percentual de atingimento e
  bônus.
- Políticas comerciais: base para descontos, premiações e comissões futuras.
- Planejamento: comparação entre meta, previsão de vendas e pedidos efetivos.

### Rotas

| Método | Rota | Ação |
|---|---|---|
| POST | `/create` | Cria meta por representante e período |
| GET | `/list` | Lista metas por representante, período e base |
| GET | `/report` | Relatório previsto x realizado |
| GET | `/{code}` | Consulta meta com itens |
| PUT | `/{code}` | Atualiza meta |
| POST | `/periods/` | Cria período mensal, semanal ou customizado |
| GET | `/periods/` | Lista períodos |
| POST | `/items` | Adiciona meta por item, classificação ou grupo |
| POST | `/group-targets` | Cria/atualiza meta por grupo comercial |
| POST | `/group-customers` | Vincula cliente à meta do grupo |
| POST | `/balances` | Registra saldo excedente de meta |

### Conceitos

- **Período:** janela da meta, com tipo `MONTH`, `WEEK` ou `CUSTOM`, data inicial
  e data final.
- **Meta por representante:** cabeçalho por representante, período e base de
  análise (`SALES` ou `INVOICING`), com percentual de premiação.
- **Itens da meta:** cada linha deve apontar exatamente um alvo: item,
  classificação de item ou grupo de item. A linha pode ter quantidade, valor,
  unidade de venda e bônus.
- **Meta por grupo comercial:** define meta mínima, provável e ideal, cada uma
  com percentual de bônus.
- **Clientes do grupo:** detalha metas mínima, provável e ideal por cliente,
  opcionalmente vinculadas ao representante responsável.
- **Saldos:** registram excedentes quando a realização supera a meta ideal e
  podem ser considerados no período subsequente.

### Relatório

`GET /api/sales-goals/report` aceita:

- `representative_code`
- `customer_code`
- `region_code`
- `microregion_code`
- `period_code`
- `from=YYYY-MM-DD`
- `to=YYYY-MM-DD`
- `analysis_base=SALES|INVOICING`
- `layout`
- `break_by`
- `include_missed_items=true`

O retorno mostra escopo da meta, representante ou grupo comercial, período, base
de análise, valor/quantidade prevista, valor/quantidade realizada, saldo,
percentual de atingimento, bônus e situação (`OPEN`, `ACHIEVED` ou `NO_TARGET`).

### Persistência e validações

Migration `000191_sales_goals` cria `sales_goal_periods`, `sales_goals`,
`sales_goal_items`, `sales_goal_group_targets`, `sales_goal_group_customers` e
`sales_goal_balances`. As validações impedem período invertido, percentuais
negativos e linhas de meta com mais de um alvo informado. O relatório respeita
filtros de representante, cliente, região, microrregião e período.

Teste automatizado: `scripts/test-comercial-metas.sh` cobre a camada Go,
validação estática de migração/rotas e, com `BASE_URL`/`TOKEN`, executa smoke HTTP
de período, meta, item, grupo, cliente, saldo e relatório.

---

## 7. Previsão de Vendas (`/api/sales-forecast`)

O módulo de previsão de vendas registra demanda futura por item e máscara. A
entrada operacional é mensal e o sistema distribui a quantidade em semanas ISO
conforme os dias úteis do calendário industrial. Ele é usado quando a empresa
precisa planejar compra, produção e capacidade antes de existir pedido confirmado.
A previsão alimenta o MRP como demanda de planejamento, enquanto pedidos
confirmados continuam entrando como demanda firme.

### Onde É Usado

- Comercial: mantém visão antecipada de volume por item e período.
- Planejamento: antecipa necessidade de produção e compra antes da carteira
  formal.
- Gestão: compara meta, previsão e pedido real para ajustar carteira e campanhas.
- MRP/MPS: previsões entram como demanda independente do tipo previsão.

### Rotas

| Método | Rota | Ação |
|---|---|---|
| POST | `/create` | Cadastra previsão semanal manual |
| POST | `/create-monthly` | Cadastra previsão mensal e distribui em semanas por calendário industrial |
| POST | `/generate` | Gera previsão por média de histórico de pedidos/faturamento; também aceita modelo estatístico como melhoria |
| GET | `/actuals?year=&item_code=&source=` | Realizado mensal por item/ano; `source=ORDERS`, `INVOICING` ou `BOTH` |
| GET | `/list/{year}` | Lista previsões do ano |
| GET | `/item/{itemCode}` | Lista previsões por item |
| POST | `/blocks/create` | Bloqueia período de previsão |
| GET | `/blocks/list` | Lista bloqueios de período |
| POST | `/appropriation/create` | Cria tabela de apropriação diária |
| GET | `/appropriation/list` | Lista tabelas de apropriação |
| POST | `/appropriation/set-default` | Define tabela padrão |

### Cadastro Manual E Mensal

`POST /api/sales-forecast/create` recebe `item_code`, `mask`, `week`, `year` e
`quantity`. A semana deve estar entre 1 e 53, o ano deve ser maior que 2000 e a
quantidade deve ser positiva. Antes de gravar, o sistema verifica se a segunda-feira
da semana ISO está em período bloqueado.

`POST /api/sales-forecast/create-monthly` recebe `item_code`, `mask`, `year`,
`month`, `quantity`, `accepts_fraction` e `update_existing`. O sistema busca os
dias úteis do mês no calendário industrial; se o mês não estiver cadastrado,
aplica fallback de segunda a sexta. A quantidade mensal é rateada entre as semanas
proporcionalmente aos dias úteis. Quando o item não aceita quantidade fracionada,
as semanas são arredondadas para baixo e o saldo fica na última semana do mês.

### Geração Por Histórico

`POST /api/sales-forecast/generate` com `history_source` usa o histórico do ERP,
calcula a média mensal do período selecionado, aplica `projection_pct` e grava o
resultado no cadastro de previsão. Fontes aceitas:

| Fonte | Origem |
|---|---|
| `ORDERS` | Itens de pedidos de venda liberados, sem bloqueio comercial/financeiro |
| `INVOICING` | Itens de notas fiscais de saída autorizadas |
| `BOTH` | Soma pedidos e faturamento no mesmo cálculo |

Campos principais:

- `history_source`: `ORDERS`, `INVOICING` ou `BOTH`;
- `history_from` e `history_to`: período usado para calcular a média;
- `item_codes`: itens selecionados; se omitido, usa `item_code` quando informado;
- `start_week`/`start_year` e `target_end_week`/`target_end_year`: período em que
  a previsão será gerada;
- `projection_pct`: índice de crescimento/redução aplicado sobre a média;
- `accepts_fraction`: controla arredondamento semanal;
- `update_existing`: permite atualizar previsões já existentes.

Pedidos usados como histórico precisam estar liberados e sem bloqueio. Pedidos
cancelados, itens cancelados, pedidos bloqueados ou reprovados nas análises
comercial/financeira são ignorados. No faturamento, somente notas de saída
autorizadas entram no cálculo.

A geração respeita meses cheios no sentido operacional: cada mês tocado pelo
período alvo recebe a média mensal projetada; se o alvo pega só parte do mês, a
quantidade é concentrada/rateada nas semanas disponíveis daquele recorte. Quando
há arredondamento, o saldo da geração fica na primeira semana disponível do mês,
mantendo o comportamento usado na geração automática.

Períodos bloqueados são ignorados com motivo explícito. Previsões existentes para
o mesmo item/máscara/semana/ano só são atualizadas quando `update_existing=true`;
caso contrário, aparecem como ignoradas para evitar duplicidade operacional.

### Geração Estatística Complementar

Sem `history_source`, o mesmo endpoint aceita histórico informado no payload e
roda modelos estatísticos complementares:

- `item_code` e `mask`;
- `start_week` e `start_year`, que definem o primeiro período a gravar;
- `history`, com períodos históricos ordenados e quantidades;
- `periods`, número de semanas futuras;
- `model`: `AUTO`, `MOVING_AVERAGE`, `EXP_SMOOTHING` ou `HOLT_WINTERS`;
- parâmetros opcionais `ma_window`, `alpha`, `beta`, `gamma` e `season_len`;
- `update_existing`, que permite atualizar previsões já existentes.

Quando `model=AUTO`, o sistema calcula os modelos disponíveis e escolhe o menor
MAPE. A resposta informa modelo escolhido, MAPE, previsões criadas, previsões
atualizadas, períodos ignorados e total gravado.

### Apropriação Diária

As tabelas de apropriação distribuem a previsão semanal nos dias da semana por
percentual. Elas aceitam percentuais de segunda a domingo e uma marcação de tabela
padrão. A soma não pode exceder 100%. Essa base permite evoluir a previsão semanal
para consumo diário por MRP/APS e análises de capacidade.

### Integração Com Planejamento

O serviço de MRP carrega previsões do ano corrente e do ano seguinte e converte
cada semana em demanda de planejamento pelo item/máscara. Isso permite que o
planejamento considere demanda prevista mesmo antes de pedidos confirmados,
mantendo pedidos reais como sinal mais forte quando eles existirem.

### Testes

Testes automatizados focados em `internal/application/usecase/sales_forecast_uc`:

- criação de previsões geradas;
- manutenção mensal com distribuição por dias úteis e saldo na última semana;
- geração por média histórica e índice de projeção;
- atualização de previsão existente quando permitido;
- bloqueio de período;
- não duplicação quando atualização está desabilitada.

Comando usado nesta fase:

```bash
env GOCACHE=/tmp/panossoerp-go-build go test ./...
```

---

## 8. Promessa de Entrega (`/api/delivery-promise`)

Cálculo e manutenção da data prometida com base em estoque disponível, calendário
por item, ocupação diária de tanque/setor produtivo e reservas comerciais
temporárias.

### Ocupação de Tanques/Setores

`GET /api/delivery-promise/occupation?from_date=2026-07-01&to_date=2026-07-31&daily_capacity=50`

Retorna a ocupação diária agrupada por `planning_tank_code` do item:

- pedidos abertos/confirmados com data de entrega no período;
- reservas comerciais ativas de tanque;
- quantidade alocada, capacidade informada, saldo livre e percentual de ocupação;
- valor previsto por dia, calculado por quantidade × preço unitário;
- avisos quando item não tem tanque de planejamento cadastrado.

`daily_capacity` é usado como capacidade diária padrão enquanto não houver um
cadastro formal de tanques/capacidades. Se não for informado, a API ainda lista a
ocupação, mas marca o saldo/capacidade como indicativos.

### Reserva Comercial de Tanque

`POST /api/delivery-promise/tank-reservations`

Cria ou simula uma reserva de capacidade para venda futura, sem transformar a
reserva em pedido nem demanda de MRP. O payload aceita:

- `requested_delivery_date`: data prometida desejada;
- `firm_days`: prazo de validade da reserva;
- `daily_capacity`: capacidade diária disponível para quebrar a necessidade;
- `verify_stock`: desconta ATP antes de reservar capacidade produtiva;
- `commit`: quando `false`, simula; quando `true`, grava em
  `delivery_tank_reservations`;
- `lines`: item, máscara, quantidade e preço.

O cálculo quebra a quantidade de trás para frente a partir da data solicitada,
respeitando o calendário de promessa do item. Se não houver calendário cadastrado
para o dia, o fallback operacional considera segunda a sexta como úteis.

Reservas gravadas podem ser canceladas por:

```http
DELETE /api/delivery-promise/tank-reservations/{code}
```

Reservas vencidas podem ser expiradas por:

```http
POST /api/delivery-promise/tank-reservations/expire?now=2026-07-20
```

### Reprogramação em Lote

`POST /api/delivery-promise/reschedule`

Reprograma pedidos ou itens por filtro de período, cliente, representante, lista
de pedidos e/ou lista de itens. Regras:

- pedidos com `delivery_date_firm=true` são ignorados;
- itens com `delivery_date_firm=true` são ignorados;
- quando reprograma itens, atualiza as linhas e ajusta a data do pedido conforme
  a maior nova data;
- quando reprograma sem filtro de item, fixa a nova data do pedido;
- a resposta informa quantos pedidos/itens foram alterados e quais foram
  ignorados por data firme.

### Persistência

Migration `000192_delivery_promise` cria:

- `delivery_tank_reservation_sequences`: sequência simples dos códigos de reserva;
- `delivery_tank_reservations`: reservas ativas, canceladas ou expiradas por
  item/máscara/tanque/data.

### Parâmetros (`/api/delivery-promise-params`)
| Método | Rota | Ação |
|---|---|---|
| GET | `/` | Lê os parâmetros |
| PUT | `/update` | Atualiza os parâmetros |

> ℹ️ Se os parâmetros ainda não foram configurados, o `GET` retorna **404
> `not configured`** — é o estado "ainda não configurado", não um erro. Configure
> com o `PUT /update` antes de usar o cálculo de promessa.

### Calendário de promessa por item (`/api/item-calendar-promise`)
Disponibilidade operacional por item/variante, dia a dia.

| Método | Rota | Ação |
|---|---|---|
| POST | `/create` | Upsert de um dia |
| GET | `/{item_code}/{mask}/{year}/{month}` | Lista o mês |
| GET | `/{item_code}/{mask}/{year}/{month}/workdays` | Dias úteis |
| GET | `/{item_code}/{mask}/{year}/{month}/{day}` | Consulta um dia |
| DELETE | `/{item_code}/{mask}/{year}/{month}/{day}` | Remove um dia |

---

## 9. Reprogramação de Entrega (`/api/delivery-reschedule`)

Histórico de remarcações de data vinculado ao pedido (data original × nova × motivo).

| Método | Rota | Ação |
|---|---|---|
| POST | `/create` | Registra a reprogramação |
| GET | `/list/{sales_order_code}` | Lista as reprogramações do pedido |
| GET | `/preview/{sales_order_code}` | Consolida saldo, reservas, MRP, OF/OC, CRP, APS e fiscal por item |
| POST | `/batch` | Reprograma apenas as linhas selecionadas, atomicamente e com idempotência |

O lote exige `idempotency_key`, `sales_order_code` e `items` com `item_code`,
`sales_order_item_code`, `item_code`, `old_date`, `new_date` e motivo. O código
da linha elimina ambiguidade quando um produto aparece mais de uma vez. A data anterior funciona como controle de
concorrência. Qualquer linha inválida desfaz todo o lote. Itens sem saldo ou com
nota autorizada são bloqueados em português; o backend não altera documentos
fiscais. O ator e a empresa vêm exclusivamente do JWT. A atualização alcança a
demanda MRP e reservas do saldo selecionado, preservando OF/OC firmes para decisão
do planejamento.

---

## 10. Assistencia Tecnica (`/api/technical-assistance`) — migration 000193

Modulo comercial para registrar chamados de garantia/assistencia, controlar
defeitos, responsaveis pela garantia, notas de devolucao/remessa e gerar
pedidos ou ordens de producao de assistencia.

### Cadastros auxiliares

| Método | Rota | Ação |
|---|---|---|
| POST | `/defect-groups` | Cria grupo de defeitos |
| GET | `/defect-groups` | Lista grupos |
| POST | `/defect-reasons` | Cria motivo de defeito |
| GET | `/defect-reasons?group_code=1` | Lista motivos |
| POST | `/warranty-responsibles` | Cria responsável pela garantia |
| GET | `/warranty-responsibles` | Lista responsáveis |

O motivo controla as regras do item do chamado: complemento obrigatório,
geração de receita, exigência de nota de devolução/remessa, geração de pedido de
venda e geração de ordem de produção.

### Chamados

| Método | Rota | Ação |
|---|---|---|
| POST | `/calls` | Abre chamado com itens |
| GET | `/calls` | Consulta chamados por status, cliente e período |
| GET | `/calls/{code}` | Consulta detalhada |
| POST | `/calls/{code}/items` | Inclui item no chamado |
| POST | `/calls/{code}/return-notes` | Vincula nota de devolução/remessa/serviço |
| POST | `/calls/{code}/generate-orders` | Gera pedido/ordem de assistência |
| PATCH | `/calls/{code}/status` | Altera status/diagnóstico/solução |
| GET | `/calls/report` | Indicadores de chamados |

Status: `PENDING`, `IN_ANALYSIS`, `WAITING_RETURN`, `WAITING_ORDER`,
`ATTENDED`, `CLOSED`, `CANCELLED`.

### Regras principais

- O chamado numera por empresa em `call_number`.
- O item calcula `warranty_until` e `in_warranty` a partir da data da nota de
  compra e dos dias de garantia informados.
- Motivo com `allows_complement=true` exige `defect_complement` no item.
- Atendimento/fechamento é bloqueado se uma nota obrigatória ainda não estiver
  vinculada.
- Atendimento/fechamento é bloqueado se um motivo exige pedido de venda ou ordem
  de produção e a geração ainda não foi feita.
- Pedido gerado usa origem `ASSISTANCE` e mantém vínculo em
  `technical_assistance_order_links`.
- Ordem gerada usa `production_orders` e fica rastreada como ordem de assistência
  no vínculo do chamado.

### Persistência

Migration `000193_technical_assistance` cria:

- `technical_assistance_defect_groups`;
- `technical_assistance_defect_reasons`;
- `technical_assistance_warranty_responsibles`;
- `technical_assistance_calls`;
- `technical_assistance_call_items`;
- `technical_assistance_return_notes`;
- `technical_assistance_order_links`.

### Testes

- `go test ./internal/application/usecase/technical_assistance_uc`
- `scripts/test-comercial-assistencia-tecnica.sh`

---

## 10.1 Número de série e base instalada (`/api/pos-venda`) — migration 000434

Pós-venda Fase 3.1 (plano em `.ai/tasks/pos-venda-fase3.md`). O equipamento é
seguido pelo número de série, do estoque ao cliente — o equipamento/número de
série do SAP, a Base de Atendimento do TOTVS. Domínio em
`internal/domain/posvenda/serie`, caso de uso `serie_uc`, repositório
`repository/serie` (pool ou transação: `New` / `NewTx`).

**Tabelas.** `item_pos_venda` (perfil por empresa e item: `controla_serie`,
`mascara_serie_id` → `lot_masks`), `numeros_serie` (única por empresa + item +
série; situação `EM_ESTOQUE`, `NO_CLIENTE`, `EM_ASSISTENCIA`, `BAIXADO`; origem
`PRODUCAO`, `COMPRA`, `CADASTRO`), `numeros_serie_eventos` (histórico imutável por
gatilho) e `fiscal_exit_item_series` (séries da linha da NF; índice único parcial
`ativo` impede a mesma série em duas notas vivas).

| Método | Rota | Ação |
|---|---|---|
| GET | `/perfis` · `/perfis/{item}` | Perfis / perfil do item (código de negócio) |
| PUT | `/perfis/{item}` | Grava o perfil |
| GET | `/series?item=&cliente=&situacao=&busca=&limite=` | Base instalada |
| POST | `/series` | Cadastro manual (uma ou várias séries do item) |
| GET | `/series/{id}` | Série com o histórico |
| POST | `/series/{id}/instalacao` · `/transferencia` · `/baixa` | Transições (baixa = EXCLUIR no catálogo de acesso) |
| GET | `/api/fiscal/exits/{id}/series` | Linhas da nota de item com série |
| PUT | `/api/fiscal/exits/{id}/itens/{itemId}/series` | Séries da linha (nota em rascunho/rejeitada; só série em estoque) |

**Integrações.**
- **Entrega da OF:** `RegisterDeliveryWithMovements` chama
  `serie.EntradaPelaProducaoTx` na mesma transação. `numeros_serie` do corpo, ou,
  vazio, geradas pela máscara do perfil com as partes travadas (`FOR UPDATE`) — a
  sequência não repete nem pula. Quantidade inteira, uma série por unidade.
- **Prévia da NF:** `PreviaNFeUseCase.Series` → pendência IMPEDE
  (`itens.numero_serie`) sem uma série em estoque por unidade, ou sem cliente do
  cadastro.
- **Transmissão:** `anexarSeries` grava as séries no `informacoes_adicionais_item`
  (infAdProd) — na prévia e na autorização.
- **Efeitos da NF:** `EfeitosRepos.Series` — autorização leva as séries ao cliente
  (`VENDA`, com NF e data); cancelamento volta ao estoque (`ESTORNO_VENDA`) e solta
  a nota.

Telas: VATC0110 (perfil), VATC0100 (base instalada), VPRO0900 (séries na entrega),
VFIS0200 (séries na prévia). Teste: `serie_uc/serie_integration_test.go`.

---

## 10.2 Garantia automática (`/api/pos-venda/garantia`) — migration 000435

Pós-venda Fase 3.2. Regra pura em `internal/domain/posvenda/garantia`
(`Determinar`): começa na venda — ou na instalação, se o perfil manda e ela foi
registrada —, vale até o último dia do prazo (inclusive) e a garantia estendida
da série prevalece quando vai além. Sem meses no perfil, vale
`items.commercial_warranty_days`. Vencida, a cobertura sai toda falsa.

- **Perfil** (`item_pos_venda`): `garantia_meses` (0–240), `garantia_inicio`
  (`VENDA`/`INSTALACAO`), `cobre_pecas`, `cobre_mao_obra`, `cobre_deslocamento`.
- **Série** (`numeros_serie`): `garantia_estendida_ate/_motivo`
  (`POST /series/{id}/garantia-estendida`, evento `GARANTIA_ESTENDIDA`).
- **Fonte da data** (`serie_uc.Determinar`): série da base instalada > NF de
  saída **autorizada** do cliente com o número informado (`NotaDoCliente`) > data
  informada. Avisos: série de outro cliente, série baixada, série ou NF não
  encontrada.
- **Item do chamado** (`technical_assistance_uc.AddCallItem`, campo `Garantia`):
  grava `serie_id`, `garantia_origem` (`SERIE`/`NF`/`INFORMADA`),
  `garantia_inicio`, a cobertura e `warranty_until`/`in_warranty`. Só sem decisão
  do pós-venda vale o cálculo antigo (data da compra + dias digitados).
- `GET /api/pos-venda/garantia?item=&serie=&cliente=&nf=&data_compra=` é a
  consulta que a VATC0280 mostra antes de incluir o item.

Teste: `serie_uc/garantia_integration_test.go`.

---

## 10.3 Ordem de serviço (`/api/pos-venda/os`) — migration 000436

Pós-venda Fase 3.3. Atendimento do chamado **no cliente** (`CLIENTE`, técnico de
campo) ou **na fábrica** (`FABRICA`, RMA). Regras puras em
`internal/domain/posvenda/ordem` (transições, cobertura, totais); caso de uso
`ordem_servico_uc`; repositório `repository/ordemservico`.

- **Tabelas:** `os_parametros` (custo/preço da hora e do km, almoxarifado,
  `item_servico_code`), `ordens_servico` (número por empresa, chamado, item do
  chamado, série, cobertura copiada do item do chamado), `os_horas`, `os_pecas`,
  `os_despesas` e `os_eventos` (imutável).
- **Situações:** `ABERTA → AGENDADA → EM_EXECUCAO → CONCLUIDA → FATURADA`;
  `CANCELADA` antes da conclusão; `CONCLUIDA → EM_EXECUCAO` (reabertura com
  motivo). Iniciar exige técnico (`employees.code`); concluir exige hora
  apontada, defeito constatado e solução.
- **Série:** na OS `FABRICA`, iniciar leva a série a `EM_ASSISTENCIA` (evento
  `ASSISTENCIA`) e concluir/cancelar a devolve a `NO_CLIENTE`
  (`RETORNO_ASSISTENCIA`), na transação da OS (`serierepository.AssistenciaTx`).
  Série que não está com o cliente no sistema não muda.
- **Cobrado × garantia:** decidido pela cobertura (`Cobertura.PecaCobrada`,
  `HoraCobrada(tipo)`, `DespesaCobrada`). Deslocamento (horas `DESLOCAMENTO` e
  despesas) segue `cobre_deslocamento`.
- **Estoque:** peça em garantia sai na hora (`OUT`, referência
  `ASSISTENCIA_OS`, custo médio) e volta com `IN` ao mesmo custo se removida.
  Peça **cobrada não movimenta estoque na OS**: o custo é estimado pela média e
  ela sai pela NF do pedido do faturamento (a NF de saída sempre baixa estoque —
  baixar na OS seria em dobro). OS com peça baixada só cancela depois de
  removê-la.
- **Faturamento** (`POST /os/{id}/faturamento`, só `CONCLUIDA` com valor a
  cobrar): pedido de venda em rascunho, origem `ASSISTANCE`, uma linha por peça
  cobrada e uma linha do item de serviço com o total das horas e despesas
  cobradas. A OS fica `FATURADA` com `sales_order_code`. Tudo numa transação
  com a OS travada (`ordemservico.PG.Faturar`): número, capa, linhas, totais
  e a passagem a `FATURADA`. Falha numa linha não deixa pedido pela metade, e
  dois cliques não faturam a mesma OS duas vezes. As linhas recalculam o total
  e o pedido é totalizado (antes nasciam com total zero).
- **Rotas:** `GET|PUT /os-parametros` (PUT só ADMIN), `GET|POST /os`,
  `GET /os/{id}`, `POST /os/{id}/{agenda|inicio|conclusao|reabertura|cancelamento|faturamento|horas|pecas|despesas}`,
  `DELETE /os/{id}/{horas|pecas|despesas}/{lancamento}`. Acesso: módulo
  Assistência; cancelamento = Excluir, faturamento = Aprovar.
- O item de serviço dos parâmetros e o item da peça vêm pelo **código de
  negócio** (`item_servico`, `item_code`).

Teste: `ordem_servico_uc/ordem_servico_integration_test.go`.

---

## 10.4 SLA da assistência (`/api/pos-venda/sla`) — migration 000437

Pós-venda Fase 3.4. Regras puras em `internal/domain/posvenda/sla` (`Conferir`,
`Prazos`, `Escolher`, `Situacao`); caso de uso `sla_uc`; repositório
`repository/slaassistencia`.

- **Regra** (`sla_assistencia`, por `enterprise_id`): prioridade
  (`LOW`/`NORMAL`/`HIGH`/`CRITICAL`), `customer_code` opcional (acordo do
  cliente, vence a geral), `horas_resposta`, `horas_solucao` (≥ resposta),
  `alerta_pct` (1–99, padrão 80), `ativo`. Única por empresa + prioridade +
  cliente (`NULLS NOT DISTINCT`). `customer_code` sem FK (o código do cliente
  não é único sozinho); o repositório confere a empresa.
- **Chamado** (`technical_assistance_calls`, empresa pelo `enterprise_code`):
  `sla_id`, `sla_resposta_ate`, `sla_solucao_ate`, `sla_alerta_pct` gravados
  na abertura (`CreateCall` → `SLA.AplicarAoChamado`). Mudar a regra não
  reescreve chamado aberto. A tela manda só a data de
  abertura: se é hoje, vale a hora real (`momentoDaAbertura`); data
  retroativa fica como informada.
- **Primeira resposta** (`respondido_em`, gravada uma vez): `UpdateStatus`
  para qualquer situação diferente de `PENDING`/`CANCELLED`, ou a abertura de
  OS (`ordem_servico_uc.Abrir`). **Solução**: `attended_at` (ou `closed_at`).
- **Horas úteis** (migration 000444): a regra com `horas_uteis` conta só o
  expediente da empresa (`sla_expediente`, intervalos por dia da semana; sem
  cadastro, seg–sex 08–12 e 13–18) no fuso da empresa
  (`enterprise_notification_settings.timezone`, padrão America/Sao_Paulo),
  menos as folgas do calendário industrial (`is_workday = false`). O chamado
  guarda `sla_horas_uteis`. Domínio: `sla.Calendario` (`Somar`, `Entre`).
  Rotas `GET|PUT /sla/expediente` (PUT só ADMIN).
- **Relógio parado:** em `WAITING_RETURN` ou `WAITING_ORDER` (aguardando o
  cliente), `sla_pausado_desde` é preenchido e uma linha abre em `sla_pausas`.
  Ao sair da espera para qualquer situação, inclusive atendido, os prazos em
  aberto andam o tempo parado, no mesmo relógio da regra. A resposta só anda
  se ainda não respondida. A pausa fecha com as horas paradas e
  `sla_horas_pausadas` acumula. Ir de uma espera a outra não reinicia a pausa.
  Gancho: `UpdateStatus` → `SLA.MudouStatus(de, para)`.
- **Momento de risco** gravado no chamado (`sla_resposta_risco_em`,
  `sla_solucao_risco_em`): o percentual de alerta no mesmo relógio. Com horas
  úteis ele não é o percentual do intervalo corrido. Chamados anteriores foram
  preenchidos pela conta corrida.
- **Situação de cada prazo:** `NO_PRAZO`, `EM_RISCO` (passou do momento de
  risco), `VENCIDO`, `CUMPRIDO`, `ESTOURADO` (concluído depois do prazo),
  `PAUSADO` (relógio parado), `SEM_PRAZO`.
- **Alertas** (`ScheduleOperationalAlerts`, `slaAssistenciaStatements`):
  eventos `ASSISTENCIA_SLA_EM_RISCO` (ATENCAO) e `ASSISTENCIA_SLA_VENCIDO`
  (CRITICO), pendências do módulo `ASSISTENCIA`. Só para empresa com
  assinatura ativa. Chave `chamado:<code>:<resposta|solucao>:<risco|vencido>:<limite em epoch>`
  (o prazo estendido que voltar a vencer alerta de novo). Chamado parado não
  alerta. O alerta se resolve com o chamado respondido, solucionado ou
  cancelado; o de risco, também quando o prazo vence; qualquer um quando a
  retomada empurra o prazo.
- **Rotas:** `GET /sla/regras`, `POST /sla/regras`, `PUT|DELETE /sla/regras/{id}`
  (escrita só ADMIN), `GET /sla/painel?situacao=&cliente=&dias=` (situação
  `EM_RISCO`/`VENCIDO` filtra pelo pior dos dois prazos; `PAUSADO`, pelos
  chamados parados; `TODOS` inclui os encerrados dos últimos `dias`, padrão 90).

Teste: `sla_uc/sla_integration_test.go`.

---

## 10.5 Indicadores, CAPA do chamado e recuperação (`/api/pos-venda`) — migration 000438

Pós-venda Fase 3.5.

- **Chamado → CAPA** (`recuperacao_uc.AbrirCAPA`,
  `POST /chamados/{code}/capa {call_item_code?, metodo, responsavel?, prazo?}`):
  abre pela `capa_uc` uma CAPA de origem `RECLAMACAO_CLIENTE`, com o cliente,
  o item (o do item do chamado escolhido, ou o único) e a referência
  "Chamado de assistência N", e grava `technical_assistance_calls.capa_id`.
  Uma CAPA por chamado: a ligação é condicional (`capa_id IS NULL`). Se a
  ligação falhar depois de a CAPA ser aberta, o erro cita a CAPA criada.
- **Recuperação junto ao fornecedor** (`recuperacoes_fornecedor`, domínio
  `posvenda/recuperacao`): `RECLAMADA → ACEITA | RECUSADA | RECUPERADA`;
  `ACEITA → RECUPERADA | RECUSADA`; finais `RECUSADA` (exige resposta) e
  `RECUPERADA` (exige valor > 0 e ≤ reclamado, forma `NOTA_CREDITO`/`DEBITO`/
  `REPOSICAO`/`DESCONTO` e data). Aberta pela OS: herda chamado, item e a CAPA
  do chamado. O fornecedor é da empresa (`suppliers.code` + `enterprise_id`).
  Rotas: `GET|POST /recuperacoes`, `GET /recuperacoes/{id}`,
  `POST /recuperacoes/{id}/situacao`.
- **Indicadores** (`GET /indicadores?de=&ate=`, padrão 90 dias, máximo 3 anos;
  domínio `posvenda/indicadores`, leitura em `repository/indicadorespv`):
  - **Custo da garantia:** soma das linhas **não cobradas**, pelo custo
    (horas × custo/h, peças × custo unitário, despesas × custo), das OS
    `CONCLUIDA`/`FATURADA` concluídas no período. **Cobrado:** linhas
    cobradas, pelo preço.
  - **Recuperado:** reclamações `RECUPERADA` com `recuperado_em` no período.
    **Custo líquido** = garantia − recuperado.
  - Custo por **item**, **motivo do defeito** (do item do chamado) e **lote**
    (da série).
  - **MTTR:** média de `concluida_em − iniciada_em` das OS.
  - **SLA:** `sla.Situacao` sobre os chamados com prazo abertos no período; só
    entram os prazos já decididos (cumprido, estourado, vencido).
  - **Confiabilidade** por item com série: em campo = `NO_CLIENTE` +
    `EM_ASSISTENCIA`. Taxa de falha = séries com chamado no período ÷ em
    campo. MTBF = dias em campo de todas as séries (da instalação ou da
    venda até o último dia do período ou a baixa) ÷ falhas (itens de chamado
    com a série, fora os cancelados).
  - As datas vão como parâmetro do Go, nunca `CURRENT_DATE`.

Teste: `recuperacao_uc/posvenda_qualidade_integration_test.go`.

---

## 11. Atendimento ao Consumidor / SAC (`/api/consumer-service`)

Modulo comercial para centralizar consumidores finais, contatos com clientes e
chamados de SAC. A fase cobre as rotinas equivalentes a cadastro de consumidores,
historico de contatos, cadastro/consulta/relatorio de chamados e etiquetas de
consumidores.

### Cadastros auxiliares

| Método | Rota | Ação |
|---|---|---|
| POST | `/call-types` | Cria tipo de chamado |
| GET | `/call-types` | Lista tipos de chamados |
| POST | `/knowledge-sources` | Cria local/meio de conhecimento |
| GET | `/knowledge-sources` | Lista locais/meios de conhecimento |

`call_types.is_complaint=true` habilita o comportamento de reclamação: o chamado
passa a exigir sintomas e permite registrar loja de venda, estabelecimento,
tecnico e loja encaminhada.

### Consumidores

| Método | Rota | Ação |
|---|---|---|
| POST | `/consumers` | Cadastra consumidor final |
| GET | `/consumers?search=&state=&city=` | Consulta consumidores |
| GET | `/consumers/{code}` | Consulta consumidor com telefones, emails e contatos |
| PUT | `/consumers/{code}` | Atualiza cadastro |
| POST | `/consumers/{code}/phones` | Adiciona telefone |
| POST | `/consumers/{code}/emails` | Adiciona email |
| POST | `/consumers/{code}/contacts` | Adiciona contato |
| GET | `/consumers/labels` | Base de etiquetas de consumidores por filtros |

Regras: pessoa fisica (`F`) nao aceita CNPJ e pessoa juridica (`J`) nao aceita
CPF. O cadastro guarda endereco, segmento, local de conhecimento, contatos,
telefones e emails.

### Contatos com cliente

| Método | Rota | Ação |
|---|---|---|
| POST | `/customer-contacts` | Registra contato/historico imutavel |
| GET | `/customer-contacts?customer_code=&from=&to=` | Consulta historico |
| GET | `/customer-contacts/report` | Layout de relatorio do historico |

Depois de gravado, o contato e tratado como historico: nao ha rota de alteracao
ou exclusao.

### Chamados

| Método | Rota | Ação |
|---|---|---|
| POST | `/calls` | Abre chamado |
| GET | `/calls` | Consulta chamados por filtros |
| GET | `/calls/{code}` | Consulta chamado detalhado |
| PUT | `/calls/{code}` | Atualiza posicao/situacao/solucao |
| POST | `/calls/{code}/returns` | Registra retorno/contato no chamado |
| POST | `/calls/{code}/attachments` | Envia anexo multipart no campo `file` (até 10 MiB) |
| GET | `/calls/{code}/attachments/{attachmentCode}/download` | Baixa o conteúdo após validar empresa e chamado |
| DELETE | `/calls/{code}/attachments/{attachmentCode}` | Exclui conteúdo e metadados após validar empresa e chamado |
| POST | `/calls/{code}/checklist` | Inclui item de checklist |
| PATCH | `/calls/checklist/{itemCode}` | Marca/desmarca checklist |
| GET | `/calls/report` | Indicadores de chamados |

Valores principais:

- `direction`: `RECEIVED`, `MADE`, `WARRANTY`;
- `position`: `PENDING`, `SCHEDULED`, `RESOLVED`;
- `situation`: `OTHER`, `ORDER`, `DISCONTINUED_ORDER`, `TECHNICAL_VISIT`.

Quando a situacao e `TECHNICAL_VISIT`, `visit_requested_date` e obrigatoria e o
filtro `visit_state=PENDING|RETURNED` permite separar vistorias pendentes e
realizadas. O relatorio retorna totais por posicao, vistorias e tempo medio de
resolucao.

Anexos aceitam PDF, PNG, JPEG e texto simples. O backend detecta o tipo real,
normaliza o nome, armazena o conteúdo no banco e obtém a autoria exclusivamente
do JWT; caminhos locais informados pelo cliente não fazem parte do contrato.
Retornos de chamados também obtêm a autoria exclusivamente do JWT; o campo
`created_by` não faz parte do DTO e, quando enviado, é rejeitado como campo
desconhecido.

### Persistência

Migration `000194_consumer_service` cria:

- `consumer_service_call_types`;
- `consumer_service_knowledge_sources`;
- `consumer_service_consumers`;
- `consumer_service_consumer_contacts`;
- `consumer_service_consumer_phones`;
- `consumer_service_consumer_emails`;
- `consumer_service_customer_contacts`;
- `consumer_service_calls`;
- `consumer_service_call_returns`;
- `consumer_service_call_attachments`;
- `consumer_service_call_checklist_items`.

### Testes

- `go test ./internal/application/usecase/consumer_service_uc`
- `scripts/test-comercial-sac.sh`

---

## 12. Vendas Recorrentes (`/api/recurring-sales`)

Modulo comercial para cadastrar e controlar produtos ou servicos vendidos com
cobranca mensal por cliente/estabelecimento. Cobre console de recorrencias,
datas de reajuste, geracao rastreada de pedido de venda, cancelamento,
downgrade/reajuste por movimento, consulta de receita recorrente mensal e
consulta de comissoes futuras.

### Parametros

| Método | Rota | Ação |
|---|---|---|
| PUT | `/parameters` | Configura parametros por empresa |
| GET | `/parameters/{enterpriseCode}` | Consulta parametros por empresa |

Parametros principais: dia limite para cobrar no mes corrente, agrupamento de
quantidade/valor no item do pedido, dia de entrega para vigencia indeterminada,
dia de entrega para vigencia determinada, incidencia de descontos/acrescimos nas
projecoes e representante/plano genericos para contingencia.

### Console e cadastro

| Método | Rota | Ação |
|---|---|---|
| POST | `/create` | Cria recorrencia dos tipos `SALE` ou `UPGRADE` |
| GET | `/list?customer_code=&movement_type=&active=` | Console/consulta de recorrencias |
| GET | `/{code}` | Consulta recorrencia detalhada |
| PUT | `/{code}` | Atualiza dados comerciais da recorrencia |
| POST | `/{code}/representatives` | Adiciona representante/comissao |
| POST | `/{code}/generate-order` | Gera pedido de venda real ou vincula `order_code` informado |
| DELETE | `/{code}/generated-order` | Remove vinculo de pedido gerado |
| POST | `/{code}/cancel` | Gera movimento de cancelamento e inativa origem |

Tipos de movimento: `SALE`, `UPGRADE`, `DOWNGRADE`, `ADJUSTMENT`,
`RECALCULATION`, `CANCELLATION`. Apenas `SALE` e `UPGRADE` entram por cadastro
direto; os demais sao resultado de processo.

Tipos de vigencia: `INDEFINITE` exige `next_adjustment_date`; `FIXED` exige
`months_quantity`, `payments_quantity` e `payment_value`. Quando ha carencia,
`payments_quantity` deve ser maior que `grace_months`.

Cada recorrencia exige pelo menos um representante e exatamente um principal. A
comissao pode ser vitalicia ou por quantidade determinada de parcelas, e a base
pode ser `ORIGINAL` ou `ADJUSTED`.

A criação da recorrência e de seus representantes ocorre em uma única transação.
O representante é validado como existente e ativo. Listagem e detalhe devolvem
`missing_preconditions`, `can_generate_order`, `can_cancel` e `can_adjust`, para
que clientes não ofereçam ações incompatíveis com o estado atual.

Na geracao do pedido, quando `order_code` nao e informado, o ERP cria a capa do
pedido e os itens usando o modulo de Pedido de Venda existente. A capa recebe
cliente, representante principal, plano de venda, comissao, data de venda,
observacao de origem recorrente e status `R` por padrao (`confirm_order=true`
gera status `P`). Para vigencia indeterminada, sao criadas linhas mensais da
primeira cobranca ate o mes anterior ao proximo reajuste; para vigencia
determinada, sao criadas as parcelas pagas apos a carencia. O parametro de
agrupamento gera quantidade `1` com valor total da recorrencia quando ativo.

### Reajustes

| Método | Rota | Ação |
|---|---|---|
| POST | `/adjustment-dates` | Cadastra data de reajuste por cliente/estabelecimento |
| GET | `/adjustment-dates` | Lista datas por filtros |
| POST | `/adjustments/calculate` | Simula ou confirma reajuste |
| POST | `/{code}/recalculate-adjustment` | Recalcula percentual de movimento de reajuste |

O calculo de reajuste considera recorrencias ativas de vigencia indeterminada
com pedido gerado, na data de reajuste informada, agrupadas por empresa, cliente,
estabelecimento, item, mascara e plano de venda. Com `confirm=false`, retorna
impacto sem gravar. Com `confirm=true`, grava movimento `ADJUSTMENT` e vincula as
recorrencias de origem em `recurring_sales_adjustment_links`.

### Consultas gerenciais

| Método | Rota | Ação |
|---|---|---|
| GET | `/monthly-revenue?from=&to=&customer_code=&item_code=&adjustment_percent=` | Projecao mensal de receita recorrente |
| GET | `/future-commissions?from=&to=&representative_code=&adjustment_percent=` | Projecao de comissoes futuras |

As projecoes usam recorrencias ativas com pedido gerado. A receita retorna linhas
mes a mes por cliente/produto/recorrencia; comissoes quebram por representante e
respeitam a base `ORIGINAL` ou `ADJUSTED`.

### Persistência

Migration `000195_recurring_sales` cria:

- `recurring_sales_parameters`;
- `recurring_sales_adjustment_dates`;
- `recurring_sales`;
- `recurring_sales_representatives`;
- `recurring_sales_adjustment_links`.

### Testes

- `go test ./internal/application/usecase/recurring_sales_uc`
- `scripts/test-comercial-vendas-recorrentes.sh`

---

## 12. Expedição / Romaneio (`/api/shipments`)

| Método | Rota | Ação |
|---|---|---|
| POST | `/` | Cria romaneio |
| GET | `/` | Lista |
| GET | `/{code}` | Consulta |
| POST | `/{code}/items` | Adiciona item |
| POST | `/items/confer` | Confere um item |
| POST | `/{code}/confer` | Confere o romaneio |
| POST | `/{code}/ship` | Despacha (exige tudo conferido) |
| POST | `/{code}/cancel` | Cancela |

**Status:** `OPEN` → `SEPARATED` → `CONFERRED` → `SHIPPED` (`CANCELLED`).

**Numeração por empresa (migration 000440):** o número do romaneio e o da
carga vêm de `shipment_sequences` / `shipment_load_sequences` (uma linha por
empresa) e são únicos em `(enterprise_id, code)`. Até a 000440 a unicidade era
global: a segunda empresa não conseguia criar o romaneio 1. A caixa de
expedição aponta a carga da mesma empresa (FK `(enterprise_id, current_load)`).
Teste: `shipment_uc/romaneio_por_empresa_integration_test.go`.

## 13. Motor de aprovação (`/api/aprovacoes`) — migration 000413

Tela **VAPR0100 — Aprovações** (rotina pessoal: aparece para qualquer perfil).

| Rota | Quem | O que faz |
|---|---|---|
| `GET /solicitacoes?status=` | ADMIN/USER | Solicitações da empresa; `posso_aprovar` diz se é a vez do usuário (ou `motivo_bloqueio`). |
| `GET /solicitacoes/{id}` | ADMIN/USER | Solicitação com o histórico. |
| `POST /solicitacoes/{id}/aprovar` | aprovador do nível | Aprova o nível atual; no último, efetiva no documento. |
| `POST /solicitacoes/{id}/reprovar` | aprovador do nível | Reprova (justificativa obrigatória); o documento segue bloqueado. |
| `GET /politicas` · `PUT /politicas/{tipo}` | ADMIN | Alçada por tipo de documento. |

- **Tipos:** `LIBERACAO_CREDITO` (pedido bloqueado pelo limite) e
  `ORCAMENTO_POLITICA_COMERCIAL` (orçamento bloqueado por política comercial com
  "exige aprovação"; aprovado, vira `RELEASED` com o nº da aprovação no
  histórico; a liberação manual `PATCH /api/sales-quotation/{code}/release` é
  recusada enquanto houver pendente).
- **Níveis em escalada:** cada nível tem um teto (`valor_ate`) e um aprovador —
  perfil de acesso da empresa OU usuário OU **gestor de quem pediu**
  (`gestor: true`, migração 532). O valor do documento exige os níveis até o
  primeiro teto que o cobre; só o último nível fica sem teto.
- **Nível do gestor:** o funcionário ligado ao login de quem pediu e a hierarquia
  dele (`manager_employee_id`); gestor inativo, desligado ou sem login sobe para
  o gestor dele (até 10 níveis). Sem ninguém na cadeia, aprova o `perfil_id` do
  nível (substituto, opcional); sem substituto, ninguém aprova e a tela diz por quê.
- **Segregação de funções** (padrão ligado): quem pediu não aprova e a mesma
  pessoa não aprova dois níveis.
- **Concorrência:** a aprovação grava só se a solicitação ainda estiver no nível
  lido (dois aprovadores ao mesmo tempo não pulam nível — 409).
- **Histórico imutável:** `aprovacao_eventos` recusa UPDATE/DELETE por gatilho.
- **Sem política ativa** o módulo segue como antes (liberação manual).
- Efetivar é idempotente; roda antes de concluir a solicitação, então uma falha
  no documento mantém a aprovação pendente.


## 14. Devolução de venda (`/api/devolucoes-venda`) — migration 000441

Fase 5.1. Domínio `internal/domain/devolucaovenda` (CFOP de devolução,
cálculo proporcional reaproveitando `fiscal/devolucao.Montar`, regras de
abertura/efetivação); caso de uso `devolucao_venda_uc`; repositório
`repository/devolucaovenda`. Tela VVND0700.

- **Documento** (`devolucoes_venda`, `devolucoes_venda_itens`): nasce da NF de
  saída `AUTHORIZED` (tipo 1) da empresa; por linha, quantidade ≤ vendido −
  devolvido em devoluções não canceladas (conferido de novo na gravação, com a
  NF travada); série obrigatória (uma por unidade, entre as que saíram na nota
  e estão `NO_CLIENTE`). Grava valores e bases proporcionais.
- **Modos:** `EMISSAO_PROPRIA` — `POST /{id}/nf` cria em `fiscal_exits` a NF-e
  de **entrada** (`tipo_documento = 0`, `finalidade = 4`, `nfe_referenciada` =
  chave da venda, `devolucao_venda_id`, itens com `fiscal_exit_item_origem_id`
  e CFOP `dom.CFOP`); o payload da Focus usa `tipo_documento` da nota.
  `NF_CLIENTE` — chave de 44 dígitos da NF do cliente; efetiva do rascunho.
- **Efetivação** (idempotente, uma transação, `Repo.Efetivar`): entrada no
  estoque (`reference_type = DEVOLUCAO_VENDA`) pelo custo médio da saída
  original (`stock_movements` da NF de venda); séries de volta
  (`serierepository.DevolucaoTx`, evento `DEVOLUCAO_VENDA`); abatimento dos
  `contas_receber` em aberto da NF (desconto; quitado vira `RECEBIDO`); o
  restante vira **adiantamento RECEBER** do cliente sem conta bancária (sem
  fluxo de caixa — `adiantamentos.conta_bancaria_id` passou a aceitar nulo);
  acertos em `fiscal_return_settlements` (`devolucao_venda_id`); estorno
  proporcional da comissão `COMPETENCIA_FATURAMENTO` (`ESTORNO_FATURAMENTO`,
  idempotência `devolucao_venda:<id>:<code>`). Fora da transação, os impostos
  da devolução entram como crédito na apuração (`UpsertTaxAssessmentCredito`).
- **Ganchos fiscais:** `AuthorizeFiscalExitUseCase` e `ConsultarNFeUseCase`
  chamam `DevolucaoVenda.AoAutorizar` para a nota com `devolucao_venda_id` —
  e **não** rodam os efeitos de venda (baixa de estoque/título).
  `CancelFiscalExitUseCase` recusa cancelar a NF-e de devolução já efetivada.
- **Cancelamento** da devolução: só rascunho/emitida sem efetivação (a NF-e
  própria ainda não autorizada é cancelada junto; autorizada exige cancelar na
  SEFAZ antes).
- **Rotas:** `GET /previa?nota=`, `GET|POST /`, `GET /{id}`, `POST /{id}/nf`,
  `POST /{id}/efetivar` (Aprovar), `POST /{id}/cancelamento` (Excluir); módulo
  Comercial.
- **Homologação Focus (2026-10-26):** venda NF 37 e devolução por emissão
  própria NF 38 autorizadas (protocolo 141260000656871); a devolução efetivou
  na autorização (estoque +4 pelo custo da saída, 210,00 abatidos do título).
  O primeiro envio voltou com a rejeição **321** ("devolução não possui
  documento fiscal referenciado [nItem]"). Desde a reforma, a SEFAZ exige a
  referência POR ITEM (`gDFeReferenciado`: chave + nItem da saída). Agora
  `fiscal_uc.referenciarDevolucaoDeVenda` preenche isso pela
  `fiscal_exit_item_origem_id` de cada linha (`SequenciaDoItemDeSaida`), na
  autorização e na prévia, como já fazia a devolução de compra.

Teste: `devolucao_venda_uc/devolucao_venda_integration_test.go`,
`fiscal_uc/tipo_documento_test.go`.

## 15. Contrato de venda (`/api/contratos-venda`) — migration 000442

Fase 5.2. Domínio `internal/domain/contratovenda` (cadastro, transições,
`ConferirChamada`); caso de uso `contrato_venda_uc`; repositório
`repository/contratovenda`. Tela VVND0710.

- **Tabelas:** `contratos_venda` (cliente, vigência, `valor_contratado`
  opcional, alertas), `contratos_venda_itens` (quantidade e preço fixados, um
  por item), `contratos_venda_programacao` (parcelas; `sales_order_code`
  quando atendida) e `contratos_venda_chamadas` (cada linha de pedido que
  consumiu o contrato — o pedido de venda não ganhou coluna).
- **Situações:** `RASCUNHO → ATIVO` (com item) `→ ENCERRADO`; `CANCELADO` só
  sem chamada.
- **Saldo:** consumido = Σ(`requested_qty − cancelled_qty`) dos itens de
  pedido ligados e não `CANCELLED`; valor consumido = Σ × preço. Pedido
  cancelado devolve o saldo.
- **Chamada** (`POST /{id}/chamadas`): o caso de uso monta o pedido de venda
  (rascunho, preço do contrato, condição de pagamento do contrato, entrega na
  vigência); `Repo.Chamar` trava o contrato (`FOR UPDATE`), confere o saldo de
  novo e grava pedido, itens (repositório do pedido sobre `sqlc.New(tx)`),
  vínculos e parcela atendida numa transação.
- **Alertas:** `COMERCIAL_CONTRATO_VENCENDO` (ativo com `vigencia_fim ≤ hoje
  + alerta_dias`) e `COMERCIAL_CONTRATO_SALDO_BAIXO` (item com saldo <
  contratado × `alerta_saldo_pct`), com resolução automática.
- **Rotas:** `GET|POST /`, `GET /{id}`, `POST /{id}/situacao` (Aprovar),
  `POST /{id}/programacao`, `DELETE /{id}/programacao/{parcela}`,
  `POST /{id}/chamadas`; módulo Comercial.
- **Totais:** cada linha do pedido de chamada recalcula o total, e o pedido é
  totalizado na mesma transação. Antes, linha e capa nasciam com total zero.
- **Preço travado:** alterar a linha de chamada no pedido mantém o preço do
  contrato (`UpdateSalesOrderItemUseCase.Contratos` → `PrecoContratado`), sem
  exigir tabela de preço no pedido (Fase 5.3).

Teste: `contrato_venda_uc/contrato_venda_integration_test.go`.

## 16. Políticas comerciais e alçada de desconto no pedido — migration 000443

Fase 5.3. As políticas comerciais (VPDV0108: desconto, acréscimo, frete e
comissão por cliente, segmento, região, condição, tabela, transportadora,
item/máscara/linha/classificação, faixa de quantidade/valor e vigência) só
valiam no orçamento. Agora `sales_order_uc.PoliticaDoPedido` as aplica também
no pedido, depois de incluir ou alterar uma linha.

- **Alçada:** `parametros_comerciais.desconto_max_pct` por empresa (nulo = sem
  limite), em `GET|PUT /api/parametros-comerciais` (PUT só ADMIN). A tela é a
  VAPR0100, no bloco do tipo de aprovação do pedido.
- **Antes de gravar a linha** (`ConferirDesconto`): desconto acima da alçada
  só passa se houver política de aprovação `PEDIDO_POLITICA_COMERCIAL` ativa.
  Sem ela, a linha é recusada (422), porque ninguém aprovaria.
- **Depois de gravar** (`Aplicar`):
  - preenche desconto, acréscimo, frete e comissão da capa quando estão zerados
    (mesma regra do orçamento);
  - desconto acima da alçada, ou política que exige aprovação, bloqueia o pedido
    e abre uma solicitação. Não duplica: se já há uma pendente, nada muda;
  - a aprovação concedida continua valendo enquanto o motivo é o mesmo e o
    total não passa do valor aprovado. Subir o desconto ou o valor pede nova
    aprovação.
- **Efetivador:** `PEDIDO_POLITICA_COMERCIAL` usa `LiberacaoDeCredito`
  (`ConclusaoDoDesbloqueio`): desbloqueia o pedido e, se ele já estava
  confirmado, gera a demanda e a reserva.
- **Um sinal de bloqueio, duas aprovações:** com crédito e alçada pendentes no
  mesmo pedido, aprovar um conclui a aprovação mas mantém o pedido bloqueado;
  quem libera é a última (`LiberacaoDeCredito.Tipo/Aprovacoes`). O desbloqueio
  manual é recusado enquanto qualquer uma das duas estiver pendente.
- **Alteração de linha:** a alçada só é conferida quando o desconto sobe.
- **Conversão do orçamento:** `ConvertUseCase.Alcada` confere a alçada nas
  linhas com saldo antes de converter e, depois, aplica no pedido só a alçada
  (`AplicarAlcada`). As políticas já foram aplicadas e aprovadas no orçamento.
- **Fora:** o pedido de chamada de contrato é criado pelo repositório do
  contrato, com o preço negociado, sem passar pelas políticas.

Testes: `sales_order_uc/politica_pedido_integration_test.go` e o trecho de
preço travado em `contrato_venda_uc/contrato_venda_integration_test.go`.

## Rodada de validação (22/11/2026)

- **Promessa**: `POST /api/delivery-promise/simular` (estoque → entradas abertas → nova produção/compra com fila e componentes; cenário sem gravar).
- **Repetir pedido** (B2B): `POST /api/sales-order/{code}/repetir` — rascunho com as mesmas linhas e o preço de hoje.
