# MRP Calculation — Guia Completo

## O que é MRP?

MRP significa **Planejamento das Necessidades de Materiais** (em inglês: *Material Requirements Planning*).

Na prática, é o "cérebro" da fábrica. Ele responde a uma pergunta simples, porém complexa de calcular:

> **"O que eu preciso produzir ou comprar, em que quantidade, e até quando, para entregar tudo que me foi pedido?"**

Sem o MRP, o planejador faz isso manualmente — planilhas, estimativas, achismos. Com o MRP, o sistema analisa tudo automaticamente: os pedidos dos clientes, o que já tem em estoque, o que já está sendo produzido, e o que vai precisar comprar ou fabricar. O resultado são **sugestões de ordens de produção e compra** com datas e quantidades calculadas.

## Fontes e filtros do plano

O cálculo-base combina saldos abertos de itens de pedidos de venda, previsões, demandas independentes habilitadas e estoque de segurança. As demandas dependentes surgem da explosão da estrutura.

Quando `order_item_code` é informado, somente o saldo aberto desse item de pedido é usado como demanda raiz; todas as demais fontes independentes são ignoradas. Item inexistente, fechado ou de outra empresa encerra o cálculo com erro.

`classification` identifica a máscara e `class_item_codes` os nós da classificação. O filtro inclui itens associados aos nós e descendentes selecionados sem remover os componentes da estrutura. As associações ficam em `item_classification_assignments`, isoladas por empresa.

Com `group_same_date_orders=true`, demandas de mesmo item, máscara e data são somadas. Desabilitado, cada demanda passa separadamente pelo cálculo, sem reutilizar estoque ou suprimento firme já consumido.

### Demanda independente e consumo pela venda

A demanda independente (VPLA0102) é o que se quer produzir ou comprar sem pedido
de venda. O motivo decide como ela se encerra:

- **Expectativa de venda** (`ESTOQUE`, `REPOSICAO`, `ANTECIPACAO_VENDA`): é venda
  futura. O pedido de venda do mesmo item e máscara — pedido (`P`), em análise
  (`A`) ou faturado (`F`), aberto ou já atendido; nunca rascunho, orçamento,
  cancelado ou bloqueado — a **consome** (SAP, estratégia 40): planeja-se
  o maior dos dois, nunca a soma. Uma venda na data V consome a demanda com data
  entre V − parâmetro 46 (padrão 30) e V + parâmetro 47 (padrão 0), primeiro para
  trás (da mais próxima para a mais antiga) e depois para a frente. A previsão de
  vendas é consumida pela mesma regra, junto com a demanda (a demanda antes da
  previsão no mesmo dia). Quando nenhuma venda pode mais consumi-la (data + 46 <
  hoje), ela **vence** e sai do cálculo.
- **Finalidade própria** (`AMOSTRA`, `FEIRA`, `CONSUMO_INTERNO`, `ASSISTENCIA`,
  `PROJETO`): a venda não consome. A demanda segura o estoque até a saída de
  estoque com referência `DEMANDA_INDEPENDENTE` (ação *Atender*); estornada a
  saída, o saldo volta.

Só entram demandas com situação `ABERTA` (`ENCERRADA` e `CANCELADA` saem). A
regra é `entity.Posicionar`, usada pelo MRP e pela tela, para os dois mostrarem o
mesmo número. A previsão das semanas que já passaram não entra (parâmetro 11).

Só o pedido **confirmado** é demanda: status `P` (pedido) ou `A` (pedido em
análise), ativo e não bloqueado, linha `OPEN`/`PARTIAL` com saldo aberto.
Rascunho (`R`) e orçamento (`OF`/`OA`) ainda não são venda — antes desta correção o
MRP os planejava como pedido firme (e o relatório de ponto de reposição também).
Até a migração 449 a confirmação também criava uma demanda independente por linha
(código = pedido × 100000 + sequência), e o pedido contava duas vezes; essas
demandas foram canceladas (a 450 pega as de linha alterada depois da
confirmação) e a confirmação não as cria mais.

No plano de **cenário**, os ajustes de demanda entram **antes** do consumo: a
demanda alterada é consumida pela quantidade nova, e o pedido alterado consome
pela quantidade e data novas (`ajustarVendasDoCenario`).

*Gerar OF agora* só vale para item **fabricado**: o comprado é atendido pela
compra que o MRP sugere, e o de terceiro ou serviço não gera ordem (a recusa diz
o motivo). Promover cenário com **demanda nova de item sob encomenda** é
recusado: no plano real ela viraria demanda de estoque fora do cálculo. A
promoção segue as regras da VPLA0102: trava a demanda como o *Atender*, a
demanda zerada é cancelada (ou encerrada, se já teve saída) e a quantidade nova
não fica abaixo do atendido (a promoção inteira é recusada).

Se o passo de firmar falha depois de a ordem planejada ter sido criada (roteiro
sem etapas, validação de liberação), a ordem fica `PLANNED` e não firme. Firmar
a mesma sugestão de novo **retoma** dali e conclui — antes a segunda tentativa
respondia sucesso com a ordem ainda planejada e a OF não nascia.

Firmar a sugestão grava, pelo pegging, a ordem planejada de cada demanda que ela
cobre (`independent_demand_orders`); firmar de novo a mesma sugestão refaz a
ligação sem duplicá-la. *Gerar OF agora* grava a OF e o vínculo na mesma
transação. A demanda mostra `coberta` (o que as ordens ligadas não canceladas
cobrem; a OF cancelada e a ordem planejada excluída sem OF viva não cobrem) e
`sem_ordem` (o que o MRP vai planejar menos a coberta).
*Gerar OF agora* só abre OF quando há `sem_ordem`; a quantidade pode passar dele
(lote), mas o vínculo conta só o `sem_ordem`, e se outra ordem foi ligada entre a
leitura e a gravação a OF é recusada (não nasce OF em dobro). *Atender* trava a
demanda e grava a saída de estoque na mesma transação.

### Política de planejamento por item (VPLA0310)

`politicas_planejamento` (migração 451) guarda, por item **ou** por
classificação, seis campos; o vazio herda, campo a campo: item → classificação
mais profunda que alcança o item (a atribuída a ele ou ancestral; empate de nível,
a de menor id) → parâmetros da empresa. `entity.ResolverPoliticas` monta a
efetiva; o cálculo a carrega em `params.Politicas` (falha de leitura = cálculo em
ERROR, nunca política errada em silêncio) e a demanda independente usa a mesma.
Do mesmo jeito, se as vendas que consomem a previsão não puderem ser lidas o
cálculo termina em ERROR (`consumo_pela_venda`): sem elas a previsão e a demanda
de estoque somariam com o pedido.

| Campo | Parâmetro da empresa | Efeito |
|---|---|---|
| Estratégia | — (`CONSUMO`) | `CONSUMO`: venda consome previsão e demanda de estoque (SAP 40). `SOB_ENCOMENDA`: só o pedido gera necessidade; previsão e demanda de expectativa de venda do item saem do cálculo (posição `SOB_ENCOMENDA`), e o cadastro recusa demanda nova desse tipo (SAP 20). Finalidade própria continua |
| Janela de consumo | 46 / 47 | Dias antes/depois da venda (por item) |
| Horizonte firme | 48 (0 = desligado) | Dias corridos a partir de hoje: a sugestão cujo início cairia antes de hoje + N começa em hoje + N e o recebimento anda junto (o prazo fica igual). Vale no MRP/MPS e nos modos mínimo/máximo, ponto de reposição e kanban. Cada sugestão empurrada gera a exceção `FIRM_FENCE` (fonte `MRP_SUGGESTION`; só se trata, não reprograma) |
| Horizonte de reprogramação | 51 (padrão 30; 0 = desligado; só da empresa, migração 484) | Dias corridos a partir de hoje. A ordem firme (pedido de compra, OF, ordem planejada firme) que chega **depois** da necessidade, mas até hoje + N, cobre a necessidade: o planejador recebe `RESCHEDULE_IN` para antecipá-la e a sugestão nova sai só pelo que ela não cobre (`anteciparFirmes`: da que chega mais cedo para a mais tarde, só o necessário; a sobra segue para as necessidades seguintes). Desligado, a firme atrasada não entra no netting e o MRP sugere outra ordem para a mesma falta além de mandar antecipar a existente — é a verificação de reprogramação do SAP (*rescheduling horizon*) |
| Tempo de segurança | 49 | Dias úteis (calendário industrial): recebimento = necessidade − N; início = recebimento − prazo. Só no netting do MRP/MPS |
| Lote por período | 50 (`NENHUM`) | `DIA`, `SEMANA` (segunda a domingo) ou `MES`: as necessidades do item no mesmo período viram uma entrada só, na data da primeira — uma ordem por período (`agruparEntradas`). Vale mesmo sem "agrupa ordens do mesmo dia" no plano. O pegging e o perfil continuam por necessidade |
| Lote máximo | — (só política do item, migração 457) | A necessidade acima dele vira várias ordens (`DividirPorLoteMaximo`), cada uma com no máximo o lote ajustado para baixo ao lote múltiplo do item; a última leva o resto. As ordens de serviço das operações externas saem uma por parte |

Rotas: `GET/POST /api/planning-policy/`, `GET/PUT/DELETE /api/planning-policy/{id}`,
`GET /api/planning-policy/efetiva?item=` (valor final e origem de cada campo).
Permissão: a de parâmetros do planejamento.

### Avisos de demanda (exceções)

O consumo devolve, além do que entra no cálculo, as demandas que pedem ação:
`DEMANDA_VENCIDA` (expectativa de venda que passou da janela sem venda: o saldo
saiu do cálculo) e `DEMANDA_ATRASADA` (finalidade própria com a data vencida e
saldo a atender). Viram exceções com fonte `DEMANDA_INDEPENDENTE` e o código da
demanda; a aba Exceções da VMRP0100 encerra o saldo na própria linha (encerra a
demanda e marca a mensagem como tratada).

### Rastreio do consumo

`ConsumirComPolitica` devolve, além do consumido, as alocações venda →
consumível e a sobra de cada venda. A demanda traz `consumo[]` (pedido, linha,
cliente, data, quantidade) e `GET /api/independent-demand/consumo?item=` dá a
visão do item (SAP MD73): previsão por semana com o consumido e quem consumiu,
demandas de expectativa de venda, vendas com `consumiu`/`acima` (venda além da
expectativa) e os totais.

### Assistência técnica

Um item de pedido gera sugestão `TECHNICAL_ASSISTANCE` somente quando a divisão
do próprio pedido está marcada como assistência técnica, o item possui
`warehouse_code` e os parâmetros 17 (tratar assistência técnica) e 45 (controle
de estoque de terceiros) estão habilitados. Previsões, demandas independentes,
estoque de segurança e componentes explodidos não são convertidos em OAT.

Demandas OAT do mesmo item e data permanecem separadas quando os almoxarifados
divergem. O almoxarifado do item do pedido é preservado na sugestão, na ordem
planejada e na OF para ser utilizado posteriormente pela entrega de produção.

---

## O Problema que o MRP Resolve

Imagine que um cliente pediu 100 bicicletas para daqui a 30 dias.

Uma bicicleta tem:
- 1 quadro (fabricado internamente — leva 5 dias)
- 2 rodas (compradas de fornecedor — prazo de 10 dias)
- 1 guidão (fabricado internamente — leva 3 dias)
- Parafusos, pedais, corrente, etc.

Sem o MRP, o planejador precisa calcular manualmente: "Preciso de 200 rodas. Já tenho 50 em estoque. Logo preciso comprar 150. O prazo do fornecedor é 10 dias, então o pedido precisa sair até dia X." Isso para cada componente, de cada produto, de cada pedido. Com 500 produtos e 300 pedidos simultâneos, é impossível sem errar.

O MRP faz esse trabalho em segundos, para todos os itens ao mesmo tempo.

---

## Como o Cálculo Funciona — Passo a Passo

### Isolamento por empresa

Toda requisição autenticada carrega a empresa ativa no claim `enterprise_id` do
JWT. O login aceita `enterprise_code`; a seleção somente é válida quando existe
uma associação em `user_enterprises`. Se o código for omitido, o login só é
aceito quando o usuário estiver associado a exatamente uma empresa.

Planos, demandas, ordens, perfis, logs, snapshots, sugestões, exceções e fontes
auxiliares do MRP são gravados e consultados com `enterprise_id`. Registros
legados cuja empresa não possa ser inferida de forma unívoca permanecem sem
atribuição e, por isso, não são retornados por nenhum tenant.

Exemplo de login:

```json
{
  "email": "pcp@empresa.com.br",
  "password": "senha",
  "enterprise_code": 10
}
```

### Execução exclusiva

Somente um cálculo de planejamento pode permanecer com status `RUNNING` em todo
o sistema, mesmo quando há mais de uma instância da API. A garantia é feita no
PostgreSQL pelo índice único parcial `uq_mrp_single_running_calculation`. Uma
segunda chamada a `POST /api/mrp-calculation/run` recebe HTTP `409 Conflict`.
O `plan_code` deve ser maior que zero; caso contrário, a API responde HTTP 400.

Um log `RUNNING` não é expirado automaticamente. Se uma execução for interrompida
sem finalizar o log, a equipe deve investigar e corrigir seu status antes de uma
nova rodada, preservando a regra de não concorrência.

### Execução automática (janela noturna)

O pipeline MRP → CRP → APS pode rodar sozinho uma vez por dia por empresa
(`planning_auto_run_settings`). O agendador verifica a cada minuto as empresas
cuja hora (`run_hour:run_minute`, no fuso da empresa —
`enterprise_notification_settings.timezone`, padrão America/Sao_Paulo) já
passou e que ainda não rodaram naquele dia local.

A rodada usa a **sessão da empresa em nome de quem salvou a configuração**
(`updated_by`): é o que dá ao MRP a empresa e o autor das ordens. Configuração
sem responsável não roda. O mesmo cadeado por empresa (advisory lock) impede
duas execuções simultâneas; cada rodada fica em `planning_run_history` com o
corte (`snapshot_at`), itens alterados desde o corte anterior, ordens geradas e
o parecer de viabilidade. O corte só avança quando a rodada termina bem.

| Método | Rota | Descrição |
|---|---|---|
| `GET` | `/api/planning/auto-run` | Configuração e situação da última rodada |
| `PUT` | `/api/planning/auto-run` | Liga/desliga, horário, plano, nº inicial, LLC (`planning:run`) |
| `POST` | `/api/planning/auto-run/run-now` | Roda agora com a configuração salva (`planning:run`) |
| `GET` | `/api/planning/runs?limit=50` | Histórico de execuções |

### Passo 1 — Coleta das Demandas

O MRP começa lendo tudo que precisa ser produzido ou entregue. Existem dois tipos de demanda:

**Demanda Independente** — o que o cliente pediu diretamente. Exemplo: "200 cadeiras modelo Executive para 15/06". Esse dado vem de pedidos de venda ou de uma previsão de vendas cadastrada manualmente.

**Demanda Dependente** — o que precisa ser fabricado *por causa* da demanda independente. Se preciso de 200 cadeiras, então preciso de 200 assentos, 800 parafusos, 200 encostos, etc. O MRP calcula isso automaticamente explodindo a Estrutura do Produto.

### Passo 2 — Lê a Estrutura do Produto (BOM)

Cada produto tem uma **estrutura** que descreve seus componentes e as quantidades necessárias. Essa estrutura pode ter vários níveis:

```
Cadeira Executive (nível 1 — produto final)
├── Assento (nível 2 — conjunto)
│   ├── Espuma 5cm (nível 3 — matéria-prima)
│   └── Tecido Couro 0,5m² (nível 3 — matéria-prima)
├── Encosto (nível 2 — conjunto)
│   └── Estrutura Metálica (nível 3 — matéria-prima)
└── Parafusos M6 x 4 unid. (nível 2 — componente)
```

O MRP percorre essa estrutura de cima para baixo, calculando a necessidade de cada nível.

### Passo 3 — Verifica o Estoque Atual (Snapshot)

Antes de calcular o que falta, o MRP tira uma "foto" do estoque no momento do cálculo. Isso se chama **snapshot de estoque**. Por que uma foto e não o estoque em tempo real? Para que o resultado seja reproduzível — se você rodar o MRP duas vezes no mesmo dia, o segundo cálculo parte do mesmo ponto, sem ser contaminado por movimentações que aconteceram entre os dois.

### Passo 4 — Calcula a Necessidade Líquida

```
Necessidade Líquida = Demanda Total − Estoque Disponível − Ordens Já Abertas
```

A ordem planejada firme entra em "Ordens Já Abertas" só pelo que falta chegar: quantidade
menos o produzido nas OFs dela. Com todas as OFs concluídas ou canceladas ela sai do
suprimento — o que foi entregue já está no estoque. Na ordem de compra, o que abate é
o recebido e o cancelado das linhas do pedido de compra ligadas a ela. No beneficiamento o produto não
entra em estoque próprio, e a peça pronta sem nota soma ao snapshot do Passo 3
(ver `beneficiamento.md`).

Se preciso de 200 assentos, tenho 30 em estoque e já tenho uma ordem de fabricação aberta por 50, então minha necessidade líquida é **120 assentos** (200 − 30 − 50 = 120).

Se a necessidade líquida for negativa (tenho mais do que preciso), o MRP não sugere nenhuma ordem.

O estoque disponível é o saldo menos as reservas (o estoque de segurança **não** sai
daqui: ele já entra como demanda `SAFETY_STOCK`, e descontar dos dois lados contava
a segurança duas vezes) — e a
**reserva feita para o próprio pedido de venda não sai**: o pedido já entra como
demanda, e descontar os dois contava o pedido duas vezes
(`StockSnapshot.DisponivelParaNecessidade`). Vale só para a reserva do pedido que
o MRP lê (`P`/`A`, ativo, não bloqueado): a do pedido bloqueado continua tirando
o estoque, porque ele não entra como demanda. Os modos mínimo/máximo, ponto de
reposição e kanban, que não contam o pedido como demanda, descontam a reserva
inteira.

Item **comprado** gera sugestão de compra e **não explode a estrutura**: ele chega
pronto do fornecedor, e a estrutura dele (cadastro antigo ou engano) não vira
necessidade de componente.

### Passo 5 — Aplica as Regras do Item (Configured Item Rules)

Cada item pode ter regras que modificam como o MRP calcula. Por exemplo:

- **Lote mínimo**: "Esse parafuso só pode ser comprado em caixas de 500." Se a necessidade for 120, o MRP arredonda para 500.
- **Lead time**: "Esse tecido leva 15 dias para chegar." O MRP recua a data de início do pedido em 15 dias.

**De onde vem o prazo** (`prazoDoItem`, o mesmo no MRP/MPS e nos modos mínimo/máximo,
ponto de reposição e kanban), em dias úteis:

1. o prazo do cenário de simulação;
2. a regra configurada `lead_time` que casa com a máscara (a última da sequência vence);
3. item **comprado**: o `lead_time_days` do fornecedor do item (`item_preferred_suppliers`
   ativo e vigente: o marcado como preferencial, depois o de melhor ranking);
4. item **fabricado**: o caminho crítico do roteiro (8 h = 1 dia útil);
5. zero.

Até a migração 452 o netting só lia a regra (e a regra quase nunca casava, ver
abaixo): item sem regra era planejado com prazo zero, enquanto o mínimo/máximo
usava o roteiro.
- **Estoque de segurança**: "Sempre manter pelo menos 100 unidades em estoque." O MRP adiciona isso à demanda.

### Passo 6 — Gera as Sugestões de Ordens

Com a necessidade líquida calculada e as regras aplicadas, o MRP gera **sugestões de ordens**:

- Para itens **fabricados internamente** → sugere uma Ordem de Produção
- Para itens **comprados de fornecedores** → sugere uma Ordem de Compra
- Para itens **de terceiros** → não gera ordem (o item não pertence à empresa)

Cada sugestão tem: o item, a quantidade, a data de necessidade, e a data de início (calculada subtraindo o lead time da data de necessidade).

### Passo 7 — Registra o Perfil do Item

Para cada item calculado, o MRP salva um **Perfil MRP**, que é um registro histórico mostrando: demanda, estoque projetado, ordens planejadas, ordens firmes. Esse perfil serve para análise posterior — você pode ver como o estoque de um item evolui semana a semana ao longo do horizonte de planejamento.

---

## O Conceito de LLC (Low-Level Code — Código de Nível Mais Baixo)

Esse é um dos conceitos mais importantes do MRP e funciona assim:

Um item pode aparecer em vários produtos e em vários níveis da estrutura. Por exemplo, o "Parafuso M6" pode estar no nível 2 de um produto e no nível 4 de outro.

O LLC é o **nível mais fundo** em que esse item aparece em qualquer estrutura. No exemplo acima, o LLC do Parafuso M6 seria 4.

Por que isso importa? Porque o MRP processa os itens em ordem crescente de LLC. Isso garante que quando o MRP for calcular o Parafuso M6, já calculou todas as ordens de todos os produtos que precisam dele — e pode somar toda a demanda de uma vez, evitando calcular o mesmo item múltiplas vezes.

Sem o LLC, o MRP poderia sugerir duas ordens de 50 parafusos separadas quando o correto seria uma única ordem de 100.

---

## Todas as Entidades Envolvidas

### O que o MRP **lê** (entradas):

---

#### Item
O cadastro central de tudo que a empresa produz, compra ou vende. Cada item tem configurações que o MRP usa diretamente:

| Campo | O que significa para o MRP |
|---|---|
| **Tipo** (FABRICADO / COMPRADO / DE_TERCEIRO) | Define que tipo de ordem o MRP vai sugerir |
| **Tipo MRP** (NORMAL_MRP / PROJETO) | NORMAL_MRP entra no cálculo automático; PROJETO é planejado separadamente |
| **LLC** | Em que nível da estrutura esse item está (calculado automaticamente) |
| **Estoque de segurança** (Planejamento, `planning_safety_stock`) | Vira demanda `SAFETY_STOCK` do item, mesmo sem saldo e mesmo num plano sem outra demanda; o fabricado entra como raiz da árvore |
| **Estoque mínimo** (aba Estoque, `warehouse_minimum_stock`) | Mínimo do modo mínimo-máximo (sem ele, vale o estoque de segurança) |
| **Aceita quantidade fracionada** | Desmarcado: toda sugestão (MRP, MPS, mínimo-máximo, ponto de pedido) é arredondada para cima ao inteiro, e o lote máximo parte em inteiros |
| **Tipo de estrutura** (INDUSTRIAL / COMERCIAL) | Apenas INDUSTRIAL entra no cálculo de produção |

---

#### Demanda Independente
O que foi pedido diretamente — seja por um pedido de venda ou por uma previsão cadastrada pelo planejador. Cada registro tem:

- **Item** e **quantidade**
- **Data da demanda** — quando precisa estar pronto
- **Máscara** — identifica uma variação específica do item (ex: cor, tamanho)
- **Centro de custo** — onde será alocado o custo

Essa é a **entrada principal** do MRP. Tudo começa aqui.

---

#### Estrutura do Produto (BOM — Bill of Materials)
A "receita" de cada produto: quais componentes são necessários e em que quantidade para fazer uma unidade do produto pai.

| Campo | O que significa |
|---|---|
| **Item pai** | O produto que está sendo montado |
| **Item filho** | O componente necessário |
| **Quantidade** | Quantas unidades do filho são necessárias por unidade do pai |
| **Percentual de perda** | Se há perda no processo (ex: corte de tecido gera sobra), o MRP já aumenta a quantidade necessária |
| **Máscara pai** | Se preenchida, esse componente só é usado na variação específica do produto |

> **Fonte única da BOM.** As **linhas** da estrutura vivem em `item_structures`
> (esta tabela). O **cabeçalho** — versão, status (DRAFT/APPROVED/OBSOLETE) e tipo
> (EBOM/MBOM) por item+máscara — vive em `bom_headers` (migration `000180`),
> exposto em `POST/GET /api/bom-headers` (versão auto-incrementada; `PUT /{id}/status`
> aprova/obsoleta). O modelo fino paralelo `boms`/`bom_items` (rotas `/api/bom`) foi
> **aposentado e migrado** — `item_structures` + `bom_headers` são a fonte única.

---

#### Snapshot de Estoque
Uma fotografia do estoque no momento em que o MRP é executado. Contém:

- **Item** e **armazém**
- **Quantidade disponível**
- **Quantidade reservada** (já comprometida com outras ordens)
- **Estoque de segurança** e **estoque mínimo** — lidos do **cadastro do item**
  (`items.planning_safety_stock` e `items.warehouse_minimum_stock`). O campo
  `stock_balances.safety_stock` nenhuma tela grava; só vale quando o cadastro não
  informa.

`ListAllStockSnapshots` parte do saldo e **inclui o item sem nenhuma linha de saldo**
quando ele tem segurança, mínimo ou ponto de pedido no cadastro (quantidade 0):
matéria-prima que nunca teve entrada também é reposta. Item desligado no MRP,
protótipo, sucata e item de processo não entram.

O estoque líquido disponível = Quantidade disponível − Quantidade reservada (a
segurança entra como demanda).

Falha ao ler saldo, estrutura ou regras configuradas encerra o cálculo com
**ERRO** (`load_stock`, `load_bom`, `load_rules`): seguir com o mapa vazio
compraria tudo de novo e terminaria "Concluído".

Mínimo-máximo e ponto de pedido aplicam lote mínimo, lote múltiplo e quantidade
inteira do item, sugerem **FABRICACAO** para item fabricado (era sempre COMPRA) e
leem o suprimento firme de todos os itens repostos (antes só dos itens com
demanda, e o pedido de compra em aberto era ignorado).

---

#### Demanda de Pedido de Venda (SalesOrderDemand)
Similar à demanda independente, mas vinculada especificamente a um pedido de venda já existente no sistema. Tem controle de quantidade já entregue e status (PENDENTE / ENTREGUE / CANCELADO).

---

#### Calendário Industrial
Define quais dias são dias úteis na fábrica. O MRP usa isso para calcular datas corretamente — se a data calculada cai num domingo ou feriado, o MRP avança para o próximo dia útil. Sem isso, uma ordem poderia ter data de início em 25 de dezembro.

---

#### Calendário por Item (Item Calendar Promise)
Uma exceção por item. Por exemplo, um determinado produto pode ter uma linha de produção que só funciona de segunda a quarta. O MRP respeita esse calendário específico ao calcular as datas desse item.

---

#### Máquina e Tempo de Produção por Item
Cada item pode ser produzido em uma ou mais máquinas. Para cada combinação item+máquina, existe um cadastro com:

- **Tempo de produção** (em minutos, horas ou dias)
- **Quantidade base** (para quantos itens esse tempo se aplica — ex: "5 minutos para produzir 10 peças")
- **Tempo de setup** (tempo fixo de preparação da máquina, independente da quantidade)
- **Prioridade** (qual máquina usar primeiro se houver opção)

O MRP usa isso para calcular não apenas *o que* produzir, mas *quanto tempo* vai ocupar cada máquina — e identificar gargalos (quando a demanda exige mais do que a máquina consegue produzir no tempo disponível).

---

#### Regras Configuradas por Item (Configured Item Rules)
Regras flexíveis que personalizam o comportamento do MRP para itens específicos. Uma regra tem:

- **Tipo de tabela** (PLANNING_DATA ou PLANNER_DATA): qual conjunto de dados da configuração do item essa regra se aplica
- **Campo** (field_name): qual atributo está sendo sobrescrito (ex: "lead_time", "lote_minimo")
- **Valor da regra**: o valor (dias úteis do prazo, quantidade do lote mínimo)
- **Condição de máscara** (`condicao_mascara`, migração 452): vazia, a regra vale
  para todas as máscaras do item; preenchida, o **tipo de regra** (EQUAL,
  DIFFERENT, RANGE "a-b") compara a máscara com ela
- **Sequência**: ordem de aplicação quando há várias regras (a última que casa vence)

Exemplo: "Item 1042, `lead_time` = 15" vale para o item inteiro; "Item 1042,
`lead_time` = 20, máscara EQUAL `AZUL`" vale só para a máscara AZUL.

Até a migração 452 a regra tinha um valor só, e o MRP comparava a máscara com
ele: a regra "lead_time EQUAL 15" que a tela cadastrava só valia para a máscara
"15" — na prática, nunca. As regras existentes ficaram sem condição (valem para
o item inteiro). `lead_time` aceita inteiro de 0 a 3650; `lote_minimo`, número ≥ 0.

---

### O que o MRP **gera** (saídas):

---

#### Sugestão de Ordem Planejada (PlannedOrderSuggestion)
O resultado central do MRP. Para cada necessidade líquida calculada, o MRP gera uma sugestão contendo:

- **Item** e **quantidade**
- **Data de necessidade** (quando precisa estar pronto)
- **Data de início** (quando precisa começar, calculada subtraindo o lead time)
- **Tipo de ordem** (FABRICAÇÃO ou COMPRA)
- **Tipo de demanda** (INDEPENDENTE ou DEPENDENTE)
- **Item pai** que gerou essa necessidade (se for demanda dependente)
- **LLC do item** (para ordenação do processamento)

> **Co-produtos e quantidade fixa na explosão (BOM).** Componentes marcados como
> `is_coproduct` são **saídas** (co-produto/subproduto/sucata) — a explosão **não** gera
> demanda dependente para eles. Componentes `is_fixed_qty` são consumidos **uma vez por
> OF** (a fórmula de perda roda sobre base 1, sem multiplicar pela quantidade da ordem).
> Componentes com `substitute_group > 0` formam um grupo de alternativos/substitutos:
> o MRP considera somente o primário do grupo (`substitute_priority` menor; empate por
> sequência/código), evitando demanda duplicada para materiais alternativos. Os demais
> ficam disponíveis para substituição operacional quando o primário faltar.

Essas sugestões ficam em análise. O planejador pode aceitar, rejeitar, ou modificar. Quando aceita, a sugestão se transforma em uma **Ordem Planejada** real no sistema.

> **Conversão sugestão → OF.**
> As sugestões usam tipos internos em PT (`FABRICACAO`/`COMPRA`/`SERVICO`/`TECHNICAL_ASSISTANCE`)
> e são mapeadas para o enum do banco em EN (`PRODUCTION`/`PURCHASE`/`OUTSOURCING`/`TECHNICAL_ASSISTANCE`)
> por `mapMRPOrderType` ao aceitar (`FirmarSugestaoMRPUseCase`). Aceitar uma sugestão agora
> **firma a ordem em um passo** — cria a Ordem Planejada e, via `FirmPlannedOrderUseCase`,
> gera a **Ordem de Fabricação (OF)** para ordens de produção e a **requisição de serviço**
> para operações externas. (Antes, a sugestão criava só a Ordem Planejada já firme e a OF
> nunca era gerada — corrigido.) Rastro (pegging): a cadeia demanda → plano → sugestão →
> ordem planejada → OF é preservada via `plan_code`, `parent_item` e `planned_order_id`.

---

#### Perfil MRP do Item (MRPItemProfile)
O "extrato" histórico de cada item calculado. Para cada item e cada data do horizonte de planejamento, registra:

- **Demanda**: quanto foi pedido nessa data
- **Ordens planejadas**: quanto está previsto para ser produzido/comprado
- **Ordens firmes**: quanto já está confirmado
- **Estoque projetado**: quanto estará em estoque após tudo ser executado

Esse perfil é o que aparece na tela de análise de planejamento — a famosa "tabela MRP" com linhas por semana/mês.

---

#### Log de Execução (MRPCalculationLog)
Um registro de cada vez que o MRP foi executado. Contém:

- **Quando começou** e **quando terminou**
- **Status**: RUNNING (calculando), COMPLETED (concluído com sucesso), ERROR (falhou)
- **Erros encontrados**: quais itens tiveram problema e por quê
- **Total de itens processados** e **total de ordens geradas**

Isso permite auditoria: "Quem rodou o MRP ontem às 14h? Quantas ordens foram geradas? Houve algum erro?"

---

#### Agenda de Máquina (MachineSchedule)
Quando o MRP sugere uma ordem de produção que precisa de uma máquina, ele (no futuro) também vai sugerir o agendamento nessa máquina. A agenda de máquina mostra:

- **Qual máquina** e **qual data**
- **Horário de início e fim**
- **Quantidade planejada** a ser produzida
- **Sequência** na fila da máquina naquele dia
- **Status**: AGENDADO → EM_ANDAMENTO → CONCLUÍDO ou CANCELADO

Isso permite enxergar a carga de trabalho de cada máquina dia a dia.


**Ordem que não cabe na agenda.** Cada sugestão de fabricação é programada por
inteiro (todas as etapas) antes de gravar. Se uma etapa não acha janela em um
ano — ou falta a produtividade do item no centro — a ordem fica **sem agenda**,
nada dela é gravado pela metade e as demais seguem programadas. O cálculo
termina `COMPLETED_WITH_ERRORS` e o log lista as ordens sem agenda (as cinco
primeiras e a contagem do resto). Antes, uma única ordem sem janela desfazia a
programação de máquina do plano inteiro. Quando **nenhuma** ordem cabe (o
calendário foi fechado, por exemplo), a transação é desfeita e a programação
anterior é mantida. Falha de infraestrutura continua interrompendo tudo.

---

## Fluxo Completo — Do Pedido à Ordem

```
CLIENTE FAZ PEDIDO
        │
        ▼
Demanda Independente é registrada
(item, quantidade, data de entrega)
        │
        ▼
PLANEJADOR ACIONA O MRP
        │
        ├─ 1. Tira snapshot do estoque atual
        │
        ├─ 2. Calcula LLC de todos os itens
        │       (garante a ordem correta de processamento)
        │
        ├─ 3. Para cada item, do nível 1 ao nível mais baixo:
        │       │
        │       ├─ Lê a demanda (independente + dependente acumulada)
        │       ├─ Subtrai o estoque disponível
        │       ├─ Subtrai ordens já abertas
        │       ├─ Aplica regras do item (lote mínimo, lead time, etc.)
        │       ├─ Calcula necessidade líquida
        │       ├─ Gera sugestão de ordem (produção ou compra)
        │       ├─ Explode a estrutura → gera demanda dependente para os filhos
        │       └─ Salva o perfil MRP do item
        │
        ├─ 4. Registra log de execução (status COMPLETED)
        │
        ▼
PLANEJADOR ANALISA AS SUGESTÕES
        │
        ├─ Aceita → Ordem Planejada é criada e agendada na máquina
        └─ Rejeita ou ajusta manualmente
```

---

## Regras de Negócio Importantes

### Quando o MRP gera ordem de fabricação?
Quando o item é do tipo **FABRICADO** e tem necessidade líquida positiva.

### Quando o MRP gera ordem de compra?
Quando o item é do tipo **COMPRADO** e tem necessidade líquida positiva.

### Quando o MRP não gera nada?
- Item do tipo **DE_TERCEIRO** (não é da empresa)
- Item com tipo MRP = **PROJETO** (planejado manualmente)
- Item com necessidade líquida ≤ 0 (estoque suficiente)
- Item com tipo de estrutura **COMERCIAL** (não entra na produção industrial)

### O que acontece quando rodo o MRP duas vezes?
Os perfis do plano são apagados e recalculados do zero. O log de execução mantém histórico das execuções anteriores. Ordens já firmadas (aprovadas pelo planejador) não são afetadas pelo novo cálculo.

### O que é "firmar" uma ordem?
Uma sugestão do MRP é apenas uma proposta. Quando o planejador "firma" (aprova), ela se torna uma Ordem Planejada real, com número, e entra na agenda de produção. A partir daí, o MRP passa a considerá-la como "ordem aberta" nos cálculos seguintes.

---

## Status das Demandas de Pedido de Venda

| Status | Significado |
|---|---|
| PENDING | Aguardando produção/compra |
| DELIVERED | Entregue ao cliente |
| CANCELLED | Cancelado, não entra mais no cálculo |

---

## Tipos de Regra Configurada

| Tipo | Significado |
|---|---|
| EQUAL | A máscara do item é igual à condição de máscara |
| DIFFERENT | A máscara é diferente da condição |
| RANGE | A máscara (numérica) está na faixa "mínimo-máximo" da condição |

Sem condição de máscara o tipo não importa: a regra vale para o item inteiro.

---

## Saldo que o MRP conta

A reserva do pedido de venda, a do produzido para a demanda independente e a
do componente para a OF pai (`OF_COMPONENTE`, migração 503) não saem do
disponível do netting (`DisponivelParaNecessidade`): o pedido, a demanda e o
empenho da OF pai já são necessidade. A reserva do produzido nasce na entrega da OF ligada a
demanda de finalidade própria (mesma transação), é consumida pela saída com
referência `DEMANDA_INDEPENDENTE` e liberada ao encerrar/cancelar a demanda.

O MRP soma o saldo dos almoxarifados com disposição. Desde a migração 418, o
saldo em `REJEICAO` e em almoxarifado sem disposição (sucata, avaria) não conta.
O saldo em `INSPECAO` conta, como no SAP: a decisão de uso libera o aceito e
manda o recusado para a rejeição, que aí sai da conta.

## Arredondamentos exatos

Desde 2026-10-26 as **quantidades** do motor são `decimal.Decimal`. Isso vale
para estoque, demanda (independente, pedido, previsão, MPS), necessidade
líquida, suprimento firme, sugestões, perfil, pegging, kanban, mín./máx.,
ponto de pedido e cenários.
- A política de lote (`aplicaPoliticaDeLote`), a perda da estrutura
  (`quantidadeComPerda`, as fórmulas 1/2/3 de `structentity`) e a repartição do
  pegging calculam em decimal. Divisões são arredondadas a 6 casas, a escala
  `NUMERIC(18,6)` das colunas.
- O que ainda chega em float (quantidade por unidade da estrutura, previsão de
  vendas, faixas de prioridade) entra por `dq()`: o decimal do menor texto
  que representa o float, em 6 casas.
- Os **tempos** de máquina (minutos, eficiência, consumíveis) seguem em float,
  com os arredondamentos para cima em decimal (`divisoesParaCima`). A
  quantidade da ordem vira float só nessa fronteira.
- A ordem planejada firmada (`planned_order`) ainda guarda a quantidade em float:
  a sugestão é convertida ao firmar.

Em float, a necessidade `0,1 + 0,2` com múltiplo 0,1 virava **0,4**, um lote a
mais. Em decimal a conta é exata.

A sugestão, a ordem planejada, o pedido de compra e a NF de entrada gravam
**4 casas** (`NUMERIC(15,4)`). Por isso:

- a necessidade de cada componente (explosão do MRP **e** material da OF) sai de
  `structentity.QuantidadeDoComponente`: base × quantidade por unidade, com a
  perda, arredondada **para cima** na 4ª casa. A conta é a mesma nos dois lados —
  o que o MRP mandou comprar cobre o que a OF vai requisitar. Antes a OF guardava
  6 casas e duas OFs pararam por "saldo insuficiente" de 0,00002 kg depois de a
  compra (4 casas) ter recebido tudo;
- a quantidade da sugestão também é arredondada para cima na 4ª casa (para baixo
  ela cobriria menos que a necessidade), e a falta menor que 0,0001 não vira
  ordem: é o resto do arredondamento do suprimento já firmado. Antes, depois de
  comprar 52.593,3173 para uma necessidade de 52.593,317345, o recálculo sugeria
  uma compra de 0,0000.

O consumo pelo apontamento e pelo encerramento continua proporcional ao produzido
e nunca passa do material da OF.
O ponto de pedido usa `valueobject.PontoDePedido` (decimal), o mesmo do estoque.

## Módulos que o MRP Depende

```
┌─────────────────────────────────────────────────────┐
│                    MRP CALCULATION                  │
│                                                     │
│  Lê de:                                             │
│  ┌──────────┐  ┌──────────┐  ┌───────────────────┐ │
│  │  Itens   │  │ Demandas │  │ Estrutura (BOM)   │ │
│  └──────────┘  └──────────┘  └───────────────────┘ │
│  ┌──────────┐  ┌──────────┐  ┌───────────────────┐ │
│  │ Estoque  │  │Calendário│  │ Máquinas / Tempos │ │
│  └──────────┘  └──────────┘  └───────────────────┘ │
│                                                     │
│  Gera:                                              │
│  ┌──────────────────┐  ┌────────────────────────┐  │
│  │ Ordens Planejadas│  │ Perfil MRP por Item    │  │
│  └──────────────────┘  └────────────────────────┘  │
│  ┌──────────────────┐  ┌────────────────────────┐  │
│  │ Agenda Máquinas  │  │ Log de Execução        │  │
│  └──────────────────┘  └────────────────────────┘  │
└─────────────────────────────────────────────────────┘
```

---

## Endpoints da API

Todos os endpoints exigem `Authorization: Bearer <JWT>` (ADMIN ou USER).

### Manutenção dos planos

`POST /api/production-plan/create` e `PUT /api/production-plan/update` aceitam
somente os tipos `MRP`, `MIN_MAX`, `REORDER_POINT`, `MPS` e `KANBAN`. Valores são
normalizados para maiúsculas e duplicidades são removidas.

Quando `independent_demands` for `FROM_DATE`, `parameters.from_date` é obrigatório
no formato `YYYY-MM-DD`. `class_item_codes` aceita códigos de classificação,
inclusive hierárquicos, separados por vírgula e exige `classification`. O filtro `order_item_code` é
exclusivo e não pode ser combinado com classificação. O autor é obtido do JWT;
`created_by` não faz parte do corpo de criação.

Código duplicado retorna HTTP 409 e configurações inválidas retornam HTTP 400.
O código permanece globalmente único porque integrações legadas o referenciam
diretamente; o acesso ao plano e aos resultados continua isolado por empresa.

### Empresas inter-fábrica

Cada plano mantém uma lista das empresas de origem cujas ordens inter-fábrica
serão consideradas. A mesma associação informa `auto_release`, indicando se as
ordens originadas daquela empresa poderão seguir para liberação automática.

- `GET /api/production-plan/{code}/inter-factories`: consulta a configuração;
- `PUT /api/production-plan/{code}/inter-factories`: substitui toda a lista;
- lista vazia remove todas as associações;
- empresa inexistente, repetida ou igual à empresa do plano é rejeitada;
- a substituição é atômica e isolada pelo tenant do JWT.

Pedidos com origem `INTER_FACTORY` pertencentes às empresas relacionadas são
carregados como demandas DIF. Pedidos normais de outras empresas continuam
invisíveis. A sugestão e a ordem planejada preservam a empresa de origem e a
flag `auto_release`. Ao final do cálculo, somente sugestões OIF/OCI elegíveis são
convertidas e liberadas automaticamente; `mrp_suggestion_code` impede conversão
duplicada em uma reexecução.

O acesso cruzado é estritamente limitado às empresas configuradas no plano; a
remoção da associação faz com que seus pedidos deixem de participar do cálculo.

### Execução do MRP

| Método | Rota | Descrição |
|--------|------|-----------|
| `POST` | `/api/mrp-calculation/run` | Executa o cálculo MRP — `{ "plan_code": 1, "initial_order_number": 10000, "generate_llc": true }` |

> ⚠️ **Pré-requisito — o plano precisa existir.** `plan_code` referencia
> `production_plans.code` (FK `mrp_calculation_logs_plan_code_fkey`). Crie o plano
> **antes** de rodar o MRP via `POST /api/production-plan/create` (não existe
> `planning/plans` nem `mrp/plans`). Rodar com um `plan_code` inexistente viola a FK.

`initial_order_number` é obrigatório, positivo e define o primeiro número da
sequência de sugestões. A numeração é preservada ao converter a sugestão em
ordem planejada e em OF. Número já usado — por ordem planejada ativa ou por
sugestão de outro plano do mesmo tenant — é pulado: a sugestão recebe o próximo
número livre (antes ela se perdia e o cálculo terminava `COMPLETED_WITH_ERRORS`
sem nenhuma ordem). A lista de sugestões traz `planned_order_code` quando a
sugestão já foi firmada. Quando `generate_llc=true`, o nível mais baixo encontrado para cada
item da estrutura é persistido em `items.planning_llc`; com `false`, o LLC é
calculado somente em memória para ordenar a execução.
| `GET` | `/api/mrp-calculation/profile/{item_code}/{plan_code}` | Perfil do item: demanda, estoque projetado, ordens |
| `GET` | `/api/mrp-calculation/profile/{item_code}/{plan_code}/operational` | Perfil filtrável por posição/período, com totais |
| `POST` | `/api/mrp-calculation/configured-rules` | Cria regra configurada por item |
| `GET` | `/api/mrp-calculation/configured-rules/{item_code}` | Lista regras configuradas de um item |
| `GET` | `/api/mrp-calculation/exceptions/{plan_code}` | Lista exceções e alertas do cálculo |
| `POST` | `/api/mrp-calculation/exceptions/{code}/handle` | Trata a exceção: `REPROGRAMAR`, `CANCELAR` ou `TRATAR` (ver "Mensagens de exceção") |

### Sugestões e Ponte para Ordens Planejadas

| Método | Rota | Descrição |
|--------|------|-----------|
| `GET` | `/api/mrp-calculation/suggestions/{plan_code}` | Lista todas as sugestões geradas pelo plano |
| `POST` | `/api/mrp-calculation/suggestions/{code}/firm` | **Firma uma sugestão** — converte em Ordem Planejada real |

#### `GET /api/mrp-calculation/suggestions/{plan_code}`

Lista as sugestões de ordens geradas pelo último cálculo do plano. Cada sugestão é
uma proposta pendente de análise — ainda não é uma Ordem Planejada.

**Resposta esperada (`200 OK`):**
```json
[
  {
    "code": 42,
    "order_number": 10000,
    "warehouse_code": 12,
    "inter_factory": true,
    "source_enterprise_code": 20,
    "auto_release": true,
    "plan_code": 1,
    "item_code": 2001,
    "quantity": 150.0,
    "need_date": "2026-07-15T00:00:00Z",
    "start_date": "2026-07-05T00:00:00Z",
    "order_type": "PURCHASE",
    "demand_type": "INDEPENDENT",
    "parent_item_code": null,
    "llc": 1,
    "notes": null
  }
]
```

---

#### `POST /api/mrp-calculation/suggestions/{code}/firm`

**Ponte MRP → Ordem Planejada** (a etapa de "firmar sugestão").

Converte a sugestão `{code}` em uma Ordem Planejada real (`planned_orders`),
com `is_firm = true`. Atribui um número de ordem único. Para sugestões do tipo
`PRODUCTION`, a firmação automática do `FirmPlannedOrderUseCase` também cria a
Ordem de Fabricação (`production_orders`) correspondente.

**Request:** body vazio `{}`

**Resposta esperada (`201 Created`):**
```json
{
  "suggestion_code": 42,
  "planned_code": 199,
  "order_number": 7001,
  "item_code": 2001,
  "quantity": 150.0,
  "order_type": "PURCHASE",
  "need_date": "2026-07-15T00:00:00Z",
  "status": "PLANNED",
  "is_firm": true,
  "plan_code": 1
}
```

| Campo | Significado |
|---|---|
| `suggestion_code` | Código da sugestão que deu origem à ordem |
| `planned_code` | ID da Ordem Planejada criada (chave primária) |
| `order_number` | Número sequencial único da ordem (visível no chão de fábrica) |
| `is_firm` | `true` após a firmação explícita |
| `status` | `RELEASED` após a firmação |

---

### Ordens Planejadas

| Método | Rota | Descrição |
|--------|------|-----------|
| `POST` | `/api/planned-order/create` | Cria Ordem Planejada manualmente (sem passar pelo MRP) |
| `GET` | `/api/planned-order/list` | Lista todas as Ordens Planejadas |
| `GET` | `/api/planned-order/{code}/firm` | Firma uma Ordem Planejada já existente |
| `POST` | `/api/planned-order/transition` | Libera, firma ou replaneja uma ou várias ordens |

#### Transições de ordens planejadas

`POST /api/planned-order/transition` recebe `order_codes`, `target`
(`PLANNED`, `RELEASED` ou `FIRM`) e, opcionalmente, novas `start_date` e
`end_date`. `RELEASED` mantém `is_firm=false`; `FIRM` grava
`status=RELEASED,is_firm=true` e não aceita alteração de datas. Uma ordem
liberada só retorna a planejada quando não possui apontamentos nem consumos.
Itens com cartão Kanban ativo só podem ser liberados ou firmados quando o
parâmetro de planejamento 25 estiver habilitado. O lote inteiro é validado antes
da primeira alteração.

> **Corpo do `POST /api/planned-order/create`.** Campos: `item_code` (obrigatório),
> `quantity` (> 0), `order_type` (`PRODUCTION`/`PURCHASE`/`OUTSOURCING`), `need_date`,
> `demand_type` e opcionais (`mask`, `cost_center_code`, `machine_code`, ...).
> `demand_type` ∈ `SALES_ORDER` · `FORECAST` · `INDEPENDENT` · `SAFETY_STOCK` ·
> `REPLENISHMENT`; **omitido assume `INDEPENDENT`** (a coluna é NOT NULL e não tinha
> default). Valor inválido → 422. O caminho recomendado continua sendo **firmar uma
> sugestão do MRP**, não a criação manual.

---

## Fluxo Completo — Do Pedido à Ordem Firmada

```
CLIENTE FAZ PEDIDO
        │
        ▼
Pedido de Venda confirmado (P/A, não bloqueado)
→ O MRP lê o saldo aberto da linha (rascunho e orçamento não entram)
        │
        ▼
PLANEJADOR ACIONA O MRP
POST /api/mrp-calculation/run { "plan_code": 1, "initial_order_number": 10000, "generate_llc": true }
        │
        ├─ 1. Snapshot de estoque
        ├─ 2. Calcula LLC
        ├─ 3. Para cada item (do LLC mais alto ao mais baixo):
        │       ├─ Lê demanda (independente + dependente acumulada)
        │       ├─ Subtrai estoque disponível e ordens firmes abertas
        │       ├─ Aplica regras do item (lote mínimo, lead time, segurança)
        │       ├─ Calcula necessidade líquida
        │       ├─ Gera sugestão (mrp_planned_suggestions)
        │       ├─ Explode a BOM → demanda dependente para os filhos
        │       └─ Salva o perfil MRP do item
        ├─ 4. Registra log (status COMPLETED)
        │
        ▼
PLANEJADOR ANALISA AS SUGESTÕES
GET /api/mrp-calculation/suggestions/{plan_code}
        │
        ├─ ACEITA → firma a sugestão
        │   POST /api/mrp-calculation/suggestions/{code}/firm
        │   → cria planned_orders (is_firm = true)
        │   → se OrderType = PRODUCTION: cria production_orders automaticamente
        │
        └─ REJEITA → descarta (sugestão permanece em mrp_planned_suggestions
                              sem virar ordem, e é apagada na próxima execução)
```

---

## Status de Suporte — Módulos Implementados

| Funcionalidade | Status |
|---|---|
| Motor de cálculo (BFS + LLC + time-phased netting) | ✅ Completo |
| Explosão de BOM multi-nível | ✅ Completo |
| Integração com Pedido de Venda → Demanda | ✅ Completo (o MRP lê o pedido confirmado, P/A) |
| Sugestões `mrp_planned_suggestions` | ✅ Completo |
| Perfil MRP por item | ✅ Completo |
| Log de execução | ✅ Completo |
| Exceções automáticas | ✅ Completo |
| Ponte sugestão → Ordem Planejada (firmar) | ✅ Completo |
| Ordens Planejadas (`planned_orders`) | ✅ Completo |
| Firmação automática de OF para tipo PRODUCTION | ✅ Completo |
| Agendamento automático de máquinas por APS | 🚧 Parcial (agenda criada manualmente via `POST /api/machine/schedule/create`; o APS sequencia, mas não cria agendas automaticamente ainda) |
#### Consulta operacional do perfil

O endpoint operacional aceita `position=CALCULATION|CURRENT`, `from=YYYY-MM-DD`
e `to=YYYY-MM-DD`. `CALCULATION` conserva a fotografia do último MRP;
`CURRENT` acrescenta o saldo atual dos almoxarifados do item. A resposta contém
as linhas filtradas e totais de demanda, ordens planejadas, ordens firmes,
estoque projetado e, quando aplicável, estoque atual.

### Mensagens de exceção

As mensagens comparam cada **ordem planejada firme** com a necessidade que ela
de fato cobre (pegging), não com a primeira necessidade do item:

1. O estoque disponível antes do cálculo (saldo − reservado) cobre
   as primeiras necessidades brutas, em ordem de data.
2. As ordens firmes, em ordem de chegada, cobrem as necessidades seguintes. A
   data da necessidade que a ordem cobre é a data **sugerida**.
3. Chegada até 5 dias depois da sugerida → `EXPEDITE`; mais que isso →
   `RESCHEDULE_IN`; mais de 30 dias antes → `RESCHEDULE_OUT`; ordem que não
   cobre necessidade nenhuma → `CANCEL`; sobra parcial acima de 1 % da
   necessidade em aberto → `EXCESS_PROJECTED` (uma por item).

Além dessas, três mensagens não nascem de ordem firme:

- `FIRM_FENCE` — a sugestão foi empurrada pelo horizonte firme (parâmetro 48);
- `INICIO_NO_PASSADO` — a sugestão precisaria ter começado antes de hoje para
  chegar na data pedida. A mensagem traz há quantos dias o início passou e a
  data em que ela chega se começar hoje (`suggested_date`). Fonte
  `MRP_SUGGESTION`. A sugestão que o horizonte firme já recolocou no futuro não
  entra (tem a mensagem dela), nem a ordem de serviço, que acompanha a de
  fabricação;
- `ITEM_NAO_PLANEJADO` — o item tem necessidade líquida mas o cadastro o tira
  da geração de ordens (item **de terceiro** ou tipo de MRP **Projeto**). Uma
  mensagem por item, com a falta somada, a primeira data e o motivo. Antes a
  falta passava em silêncio e o perfil mostrava como "planejado" o que não
  tinha sugestão; agora o perfil mostra zero.

A análise usa uma cópia do estoque e do suprimento firme tirada antes do
netting (`service/exceptions.go`). Antes ela olhava o suprimento já consumido e
a necessidade líquida, e quase nenhuma mensagem saía.

Tratamento (`POST .../exceptions/{code}/handle`, permissão `planning:run`):

- `REPROGRAMAR` (acelerar/antecipar/postergar): leva a necessidade da ordem
  planejada para `new_date` ou para a data sugerida (sugerida no passado vira
  hoje), deslocando início e fim pelo mesmo intervalo;
- `CANCELAR` (cancelar ordem): cancela a ordem planejada;
- `TRATAR`: só registra, com `note` obrigatória.

Ordem planejada que já gerou OF não é alterada (ajusta-se a OF). A mensagem
guarda `handled_at`, `handled_by`, `handling_action` e `handling_note`; tratar
duas vezes responde `409`. As mensagens são refeitas a cada cálculo.

### Rastreamento (pegging)

Cada cálculo grava em `mrp_pegging` (pegging fixo, como o SAP MD04) que parte de
cada necessidade foi coberta por qual suprimento, na mesma ordem do netting:
estoque disponível → ordens planejadas firmes que chegam até a data → sugestões
do cálculo com necessidade até a data; o que nada cobre fica como `FALTA`. A
necessidade de um componente aponta a **sugestão do pai** (`demand_kind =
SUGESTAO`), e é por essa ponte que se anda entre os níveis. Item fantasma não
gravado passa a origem do pai direto aos filhos. Sugestão de SERVIÇO
(operação externa) não é suprimento do item.

| Método | Rota | Descrição |
|---|---|---|
| `GET` | `/api/mrp-calculation/pegging/{plan_code}/roots` | Necessidades de origem (pedido, demanda, previsão…) com estoque/firmes/sugestões, falta direta, falta em qualquer nível da cadeia e data do último suprimento |
| `GET` | `/api/mrp-calculation/pegging/{plan_code}/down?demand_kind=&demand_code=&item_code=&need_date=` | Cadeia de uma origem até as compras; componentes repartidos na proporção do que a sugestão do pai dedicou a esta origem |
| `GET` | `/api/mrp-calculation/pegging/{plan_code}/up?supply_kind=SUGESTAO\|ORDEM_FIRME&supply_code=` | De uma ordem até os pedidos/demandas que dependem dela |
| `GET` | `/api/mrp-calculation/pegging/sales-order/{order_code}` | Atendimento do pedido de venda (`sales_orders.code`): um item por plano ativo (não cenário) cujo último cálculo vinculou linhas do pedido, com `roots` (só as linhas do pedido) e `trees[i]` = cadeia de `roots[i]` |

O vínculo é o do último cálculo: firmar ou reprogramar só aparece no próximo.

**Elo atrasado.** Um nó com suprimento `SUGESTAO` sai com `late = true` e
`late_reason` quando a sugestão termina na programação da máquina
(`mrp_machine_allocations.scheduled_end`) mais de 1 dia depois da necessidade
(falta de capacidade), ou quando o início dela já passou (data da empresa). A
raiz traz `chain_late` e o `late_reason` do primeiro elo atrasado da cadeia;
falta pesa mais que atraso na apresentação. A comparação de cenário conta essas
raízes em `roots_late`. A data do suprimento de uma sugestão é o dia do fim
programado na máquina quando ele passa da data do pegging, e `latest_supply`
(o "pronto em") é a maior dessas datas na cadeia.

**Texto das exceções.** A mensagem cita o código de negócio do item
(`items.business_code`, lido no fim do cálculo) e a quantidade sem zeros à direita
e com vírgula; item sem código de negócio aparece como "Item {código interno}".

**Exceções afetadas.** `GET /api/mrp-calculation/exceptions` preenche
`affected_demands` (rótulos das origens, ex. "Pedido 1234") nas exceções cuja
origem é uma ordem planejada, subindo o pegging do último cálculo.

### Cenários de simulação (what-if)

O cenário (`planning_scenarios`) calcula num **plano oculto**
(`production_plans.is_scenario`) clonado do plano base a cada cálculo, com os
ajustes de `planning_scenario_changes`:

- `DEMANDA` — altera quantidade/data de uma demanda independente ou item de
  pedido (quantidade 0 retira) ou cria uma demanda nova;
- `ESTOQUE` — entrada (+) ou baixa (−) simulada do item;
- `LEAD_TIME` — prazo do item em dias (vence regra configurada e roteiro);
- `CAPACIDADE` — horas/dia da máquina (um turno contínuo a partir do início do
  primeiro turno do dia, nos dias em que já trabalha) e/ou parada de/até.

Demanda, estoque e prazo entram no motor em memória; a capacidade entra nas
consultas de janela do MRP e de capacidade do CRP. Calcular roda **MRP + CRP**
(o APS não roda: ele sequencia as OFs reais) sob o mesmo cadeado da execução
automática.

Proteções do plano real: plano oculto não aparece em `/api/production-plan/list`
nem é alterado pelo cadastro; `POST /api/mrp-calculation/run` recusa plano de
cenário; sugestão de cenário não recebe número de ordem, não pode ser firmada e
não dispara a liberação automática inter-fábrica; exceção de cenário não é
tratada; o LLC dos itens não é regravado; reserva de máquina de cenário não
ocupa a máquina no MRP nem no APS do plano real, e o cenário ignora as reservas
não firmadas do próprio plano base.

| Método | Rota | Descrição |
|---|---|---|
| `GET`/`POST` | `/api/planning/scenarios` | Lista / cria (nome, plano base) |
| `GET`/`PUT`/`DELETE` | `/api/planning/scenarios/{id}` | Detalhe com ajustes / renomeia / descarta (apaga tudo o que calculou) |
| `GET` | `/api/planning/scenarios/{id}/base-demands` | Demandas que o último cálculo do plano base considerou |
| `POST`/`DELETE` | `/api/planning/scenarios/{id}/changes[/{changeID}]` | Inclui / remove ajuste (volta o cenário para RASCUNHO) |
| `POST` | `/api/planning/scenarios/{id}/calculate` | MRP + CRP do cenário |
| `GET` | `/api/planning/scenarios/{id}/compare` | Plano real × cenário: ordens, cobertura, exceções, carga dos centros, origens com falta; itens e centros que mudam |
| `POST` | `/api/planning/scenarios/{id}/promote` | Aplica ao plano real **só a demanda** (nova → demanda independente; ajuste de demanda independente → altera/desativa); pedido de venda não é alterado; uma vez só |

Escrita exige `planning:run` (ADMIN e USER).

### Cobertura de materiais

`GET /api/mrp-reports/coverage?plan_code=&planner=&item_type=&warehouse_id=&only_with_message=true`
lê o perfil do último cálculo, o estoque atual (com a entrada/baixa simulada,
quando o plano é de um cenário) e as sugestões ainda não firmadas, e devolve por item: dias de cobertura do estoque
(`days_of_supply`), dias com ordens firmes (`receipt_days_of_supply`), falta
sem planejada e o farol:

- `CRITICO` — falta firme hoje ou antes, planejada que já devia ter começado,
  ou necessidade que nem as planejadas cobrem;
- `ATENCAO` — falta coberta só por planejada não firmada, ou projetado abaixo
  do estoque de segurança;
- `OK` — estoque e ordens firmes cobrem o horizonte.

A lista vem do mais urgente para o mais tranquilo.

### Relatórios operacionais

Os relatórios abaixo retornam JSON tenant-aware e aceitam filtros por item,
plano, período e, quando aplicável, almoxarifado:

- `GET /api/mrp-reports/profile`
- `GET /api/mrp-reports/availability`
- `GET /api/mrp-reports/grouped-needs`
- `GET /api/mrp-reports/explosion/{itemCode}?quantity=1&at=YYYY-MM-DD`
- `GET /api/mrp-reports/reorder-point`
- `GET /api/mrp-reports/coverage?plan_code=` — cobertura de materiais (abaixo)

A explosão é multinível, aplica perdas e validade da estrutura e interrompe
ciclos. Disponibilidade consolida estoque, ordens planejadas/firmes e demanda;
ponto de reposição usa saldo disponível, segurança, máximo e consumo médio.

Filtros comuns adicionais: `classification_mask_code` com
`classification_code` (aceita `%` hierárquico), `order_by_1`, `order_by_2`,
`break_by`, `item_type` e `only_available`. Valores inválidos retornam `400`.

- Perfil: `layout=ANALITICO|SINTETICO`, `position=CALCULATION|CURRENT`,
  `include_sales_orders`, `only_with_message` e `only_stock_without_reason`.
  O analítico acrescenta linhas `row_type=DETALHE` com origem e quantidade.
- Disponibilidade: informe `sales_orders=1001,1002` ou `item_code` com
  `quantity`; `layout=AMBOS|NECESSIDADES|ITENS_PEDIDO` seleciona as linhas.
- Necessidades agrupadas: `periods` recebe exatamente seis intervalos
  `início|fim`, separados por vírgula, refletidos em `period_values`.
- Explosão: aceita `explosion_option=SIMPLES|CUSTO|SALDO|SALDO_DEM`,
  `list_mode=TODOS|FILHOS_IMEDIATOS`, `description_type=TECNICA|RESUMIDA`,
  `consider_item_warehouses`, `production_orders` e `loads`.
- Ponto de reposição: aceita `planning_type=REORDER_POINT|KANBAN`, período e
  `only_available` e `order_position=LIBERADOS|LIBERADOS_E_BLOQUEADOS`;
  considera demandas de OF, compras pendentes e percorre as estruturas dos
  pedidos selecionados.

O layout analítico usa `mrp_profile_details`, preenchida antes do agrupamento do
cálculo, preservando tipo, referência, item pai, data e quantidade de cada
origem. Desenhos são lidos somente quando `drawings.enterprise_id` corresponde à
empresa autenticada; revisões fora da vigência ou de outro tenant não aparecem.

O aceite automatizado do módulo é executado por
`TEST_DATABASE_URL=... scripts/test-mrp-manufacturing.sh`.
Os comandos, cenários e números da última execução ficam registrados em
[`mrp-aceite-enterprise.md`](mrp-aceite-enterprise.md).
