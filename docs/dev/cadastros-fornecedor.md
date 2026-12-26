# Cadastro de Fornecedor (Fornecedores / Transportadoras)

Este documento descreve o módulo de **Fornecedor** do ERP: entidade principal, suas
pastas (telefones, e-mails, vencimentos, contatos), cadastros de apoio, parâmetros,
regras de negócio e as integrações com o módulo fiscal e com o Pedido de Compra/MRP.

O módulo segue a Clean Architecture do projeto:

| Camada | Caminho |
| --- | --- |
| Domínio (entidades + regras) | `internal/domain/supplier/entity/entity.go` |
| Interface de repositório | `internal/domain/supplier/repository/repository.go` |
| Queries SQL (sqlc) | `internal/infrastructure/database/queries/supplier.sql` |
| Repositório (impl) | `internal/infrastructure/repository/supplier/supplier_repository_sqlc.go` |
| DTOs | `internal/application/dto/request/supplier_dto.go` |
| Casos de uso | `internal/application/usecase/supplier_uc/supplier_uc.go` |
| Handler HTTP | `internal/interfaces/http/handler/supplier_handler.go` |
| Migração | `migrations/000135_suppliers.up.sql` |

Os cadastros de **Condição de Pagamento** (`payment_conditions`), **Transportadora**
(`carriers`) e **Região/Cidade** (`regions`) são **reaproveitados** do módulo de
Cliente — o fornecedor apenas referencia esses registros, evitando duplicação.

---

## 1. Entidade Fornecedor — campo a campo

| Campo | Coluna | Observações |
| --- | --- | --- |
| Código | `code` | Gerado automaticamente (`MAX(code)+1`) se não informado. |
| Ativo | `is_active` | Default `true`. |
| Representante | `is_representative` | Checkbox. |
| Cliente | `is_customer` | Marca o fornecedor também como cliente. |
| Descrição / Razão social | `name` | Obrigatório. |
| Fantasia | `trade_name` | |
| Pessoa | `person_type` | `JURIDICA` ou `FISICA`. |
| CNPJ / CPF | `document_number` + `document_type` | `CNPJ`, `CPF`, `ESTRANGEIRO`, `ISENTO`. |
| Inscr. Estadual | `state_registration` | Ver regra de obrigatoriedade abaixo. |
| Insc. Municipal | `municipal_registration` | |
| Tipo de Fornecedor | `supplier_type_id` | FK para `supplier_types`. |
| Tipo Frete | `freight_type` | `CIF`, `DAF`, `FOB`, `SEM_FRETE`, `CONVENIO`, `RETIRA`, `CORTESIA`, `TERCEIROS`. |
| Dt. Cadastro | `register_date` | Default = data atual. |
| Código Pai | `corporate_code` | Agrupa fornecedores (matriz/estabelecimentos). |
| Obr. Vitícola | `viticola_obligation` | `NUNCA`, `AS_VEZES`, `SEMPRE`. |
| Código GLN | `gln_code` | |
| Registro M.A. | `agriculture_ministry_registration` | Formato `AA-99999-9`. |
| Contrib. ICMS | `icms_contributor` | `CONTRIBUINTE`, `NAO_CONTRIBUINTE`, `ISENTO`. |
| Microempreendedor Individual | `is_mei` | Não permitido para Pessoa Física. |
| Plataforma de Rastreio | `tracking_platform` | `SSW`, `FRETEWEB`, `ENGLOBA_SISTEMAS`, `NENHUM`. |
| Homologado | `homologated` | Default conforme parâmetro 7. |
| Última Consulta SEFAZ | `last_sefaz_query` | Snapshot da consulta cadastral. |
| Situação Fat./Rec. | `billing_receipt_status` | `LIBERADO` / `BLOQUEADO`. |
| Endereço | tabela `supplier_addresses` | CEP, logradouro, número, complemento, bairro, cidade, UF, país. |

Os campos **Telefone**, **E-mail** e **Transp.** da tela não são editados diretamente:
recebem os dados das pastas correspondentes.

### Regras de negócio (aplicadas na entidade / caso de uso)

1. **Inscrição Estadual obrigatória** — exceto quando o `supplier_types.kind` for
   `TRANSPORTADORA`, `TRANSP_REDESP` ou `REDESPACHO`.
2. **MEI** não pode ser marcado quando `person_type = FISICA`.
3. **Registro M.A.** quando informado deve obedecer ao formato `AA-99999-9`.
4. **CNPJ/CPF único por empresa** (migração 000561) — comparado sem a máscara
   (`suppliers.document_digits`, coluna gerada: dígitos e letras maiúsculas — o
   CNPJ alfanumérico da IN RFB 2.229/2024 é aceito; ver `cnpj-alfanumerico.md`) entre os fornecedores
   **ativos** da empresa, por índice único. Criar ou alterar para um documento já
   usado devolve **409** com o código existente — também quando dois cadastros
   simultâneos passam pela conferência e o índice segura o segundo. A migração
   inativou duplicados sem movimento, mantendo o cadastro **com** movimento
   (qualquer coluna `supplier_code`/`fornecedor_id`, mais o terceiro de
   `operations`/`route_operations`), e para, listando, se os dois tiverem.
5. **Regime tributário** (`tax_regime`: `SIMPLES` | `MEI` | `NORMAL`, 000562) e
   `is_mei` andam juntos: MEI ⇔ regime MEI. Vazio na gravação mantém o gravado.
6. **Forma de pagamento padrão** (`default_payment_method`): vazio mantém o gravado.
   Vai para o título gerado pela nota de entrada (parcela sem forma) e pelo CT-e
   da transportadora. O título lançado à mão só aceita fornecedor ativo da empresa.
7. **Bloqueio com abrangência** (`block_scope`: `TUDO` | `PEDIDO` | `RECEBIMENTO` |
   `PAGAMENTO`) e motivo. Desbloquear volta a abrangência para `TUDO`. Hoje:
   `TUDO`/`PEDIDO` (e o inativo) também tiram o fornecedor das fontes do MRP
   (`FontesDeCompra`, `PrazoDeCompra`) e do prazo da promessa de entrega;
   `TUDO`/`RECEBIMENTO` impedem aprovar a nota de entrada e receber pelo pedido
   (`Supplier.BloqueadoParaRecebimento()` → `ImpedimentoParaReceber()`, que
   também recusa fornecedor inativo); `TUDO`/`PAGAMENTO`
   deixam o título fora da remessa ao banco ("fornecedor bloqueado para
   pagamento"); `TUDO`/`PEDIDO` impedem comprar — regra única
   `Supplier.BloqueadoParaPedido()` → `SupplierPurchasingDefaults.ImpedimentoParaCompra()`,
   conferida em criar/alterar fornecedor do pedido, aprovar/autorizar pedido
   (`finishApproval`), gerar pedido por cotação, requisição e sugestão (o
   fornecedor fica de fora com o motivo), convidar para cotação e liberar OS de
   terceiro (`RELEASED_WITH_PO`/`RELEASED_WITHOUT_PO`). A OS continua sendo
   criada ao firmar a ordem (planejamento); cancelar continua possível.
   Entrada de nota de optante do Simples/MEI com PIS/COFINS/CSLL/IR retido
   gera pendência de ATENÇÃO (`entrada.RetencaoIndevidaDoSimples`).
8. **Histórico imutável** (`supplier_history`, 000564) por gatilho: criação,
   alteração campo a campo, bloqueio/desbloqueio (com motivo e abrangência) e
   alterações de conta bancária. Autor e motivo vêm de `venture.supplier_actor` /
   `venture.supplier_reason` na transação (a IE propagada a outro cadastro do
   mesmo CNPJ também). Código reaproveitado depois de uma exclusão: a leitura só
   mostra o histórico a partir da última criação daquele código.

---

## 2. Pastas do fornecedor

| Pasta | Tabela | Conteúdo |
| --- | --- | --- |
| Telefones | `supplier_phones` | número + ranking |
| E-mails | `supplier_emails` | e-mail + ranking |
| Vencimentos | `supplier_due_dates` | descrição, ranking, data base, condição de pagamento, tipo de pagamento, mês subsequente, arredondamento dia útil, horários e tempo médio de descarga (Inf. Recebimento) |
| Contatos | `supplier_contacts` (+ `supplier_contact_phones` / `supplier_contact_emails`) | nome, tipo, cargo, departamento, ranking, observação, **Tag do Pedido de Compra** |
| Empresas | `supplier_enterprises` | vínculo por empresa: conta financeira, checkbox IPI, tipo de NF default, tabela de preço de compra |

### Vencimentos — cálculo das condições de pagamento

Os vencimentos da nota saem da **condição de pagamento** (VFIN) — a linha de
`supplier_due_dates` sugere a condição no pedido e guarda a **janela de
recebimento** (`receiving_time_start/end`, `unloading_minutes`). As colunas
`payment_period` / `subsequent_month` e o parâmetro `default_due_base_date`
continuam no banco mas **não têm efeito** e saíram da tela (dez/2026).

**Janela de recebimento (aviso, não trava).** `ProcurementRepo.JanelaDeRecebimento`
lê a primeira linha (por `ranking, id`) com janela do fornecedor da empresa e a
hora agendada no fuso da empresa; `entity.JanelaDeRecebimento.Aviso` devolve o
texto quando a chegada é antes/depois da janela ou a descarga passa do fim.
`CreateReceivingNotice` grava o aviso e devolve `avisos[]`; a VAVR0200 mostra.

---

## 3. Cadastros de apoio

- **Tipos de Fornecedor** (`supplier_types`): código, descrição e `kind`
  (`NORMAL` / `TRANSPORTADORA` / `TRANSP_REDESP` / `REDESPACHO`). O `kind` controla a
  obrigatoriedade da Inscrição Estadual.
- **Tipos de Contato** (`supplier_contact_types`): código + descrição.

---

## 4. Parâmetros de Fornecedores (`supplier_parameters`, 1 por empresa)

| Coluna | Uso |
| --- | --- |
| `document_alert_days` | Antecedência do alerta de documento a vencer. **Em uso.** |
| `default_financial_account` | Conta financeira sugerida quando o vínculo fornecedor × empresa não tem: `purchasing_defaults.go` (pedido) e `FindSupplierByDocument` (nota digitada e XML). **Em uso.** |
| `unique_item_code_per_supplier`, `requires_financial_account`, `purchase_supplier_type_id`, `copy_obs_to_purchase_order`, `copy_obs_to_entry_invoice`, `homologation_default`, `use_stock_uom`, `generic_supplier_code`, `default_due_base_date` | Legado sem efeito em nenhum fluxo; **fora da tela** desde dez/2026 (dados preservados). |

**Conta do vínculo:** `supplier_enterprises.financial_account` é **texto** (código
do plano de contas, ex. `2.1.01`); a tela mandava número e o JSON era recusado
até dez/2026. Em branco, cai na padrão acima.

**Forma de pagamento padrão:** além da nota de entrada, o título manual
(`CreateContaPagar` e o parcelado) herda `suppliers.payment_method` quando vem
sem forma (`FormaPadraoDoFornecedor`, por `tenant.ID`). O parcelado passou a
conferir o fornecedor (empresa e ativo), como o simples.

---

## 5. Endpoints REST

Base: `/api/suppliers` (todas exigem papel `ADMIN` ou `USER`).

### Cadastros de apoio (`/support`)
- `POST /support/supplier-types` · `PUT /support/supplier-types` · `GET /support/supplier-types`
- `POST /support/contact-types` · `GET /support/contact-types`
- `PUT /support/parameters` · `GET /support/parameters/{enterpriseCode}`

### Fornecedor
- `POST /` — criar (gera código; 409 se documento duplicado)
- `GET /` — listar (`?only_active=false` inclui inativos; `?format=xlsx|pdf|csv` baixa como arquivo)
- `GET /{code}` — obter (com pastas hidratadas)
- `PUT /` — atualizar
- `PATCH /{code}/block` · `PATCH /{code}/unblock`
- `GET /{code}/establishments` — estabelecimentos pelo código pai

### Pastas
- `POST /addresses` · `POST /phones` · `POST /emails` · `POST /due-dates`
- `POST /contacts` · `POST /contacts/phones` · `POST /contacts/emails`

### Vínculo com empresa
- `GET /{code}/enterprises` · `POST /enterprises` · `PUT /enterprises`

### Contas bancárias e PIX (`supplier_bank_accounts`, 000562)
- `GET /{code}/bank-accounts` · `POST /bank-accounts` · `PUT /bank-accounts` · `DELETE /bank-accounts/{id}` (inativa)
- Conta completa (banco de 3 dígitos, agência, conta) **ou** chave PIX validada pelo
  tipo (CNPJ/CPF com dígito, e-mail, telefone `+55`, aleatória UUID). Uma principal
  por fornecedor (marcar outra como principal desmarca a anterior). Titular de
  terceiro: nome **e** CPF/CNPJ válido juntos (a remessa paga em nome dele).

### Documentos (`supplier_documents`, 000563)
- `GET /{code}/documents` · `POST /documents` · `PUT /documents` · `DELETE /documents/{id}` (inativa)
- `GET /documents/{id}/arquivo` — o anexo (download só pelo módulo dono do arquivo).
- Situação calculada: `SEM_VALIDADE` | `VIGENTE` | `A_VENCER` | `VENCIDO`, com a
  antecedência de `supplier_parameters.document_alert_days` (padrão 30). O anexo
  conta em `arquivo_em_uso()`.

### Histórico, Receita e pendências
- `GET /{code}/history?limit=` (padrão 200, máx. 1000)
- `POST /{code}/receita` — consulta o CNPJ e grava situação, data e regime; cria o
  endereço só se não houver nenhum; situação diferente de ATIVA volta em `avisos`.
  O regime só muda quando o provedor informa a situação no Simples (sem ela, fica
  o gravado). CPF é recusado; provedor indisponível → 409. A tela chama esta rota
  logo depois de criar um fornecedor cujo CNPJ foi consultado no "Novo".
- `GET /saneamento` (`?todos=true` inclui quem não tem pendência) · `GET /{code}/pendencias`
  — pendências `IMPEDE` (sem conta para PIX/transferência, IE obrigatória, CNPJ
  irregular) e `AVISA` (sem endereço, sem e-mail, Receita não conferida há 6 meses,
  documento vencido ou a vencer).

### Exemplo — criação de fornecedor PJ

```json
POST /api/suppliers
{
  "name": "Aços do Sul Ltda",
  "trade_name": "Aços Sul",
  "person_type": "JURIDICA",
  "document_type": "CNPJ",
  "document_number": "12345678000190",
  "state_registration": "1234567890",
  "supplier_type_code": 1,
  "freight_type": "CIF",
  "icms_contributor": "CONTRIBUINTE",
  "created_by": "00000000-0000-0000-0000-000000000000"
}
```

---

## 6. Integrações

### Auto-fill por CNPJ (Receita Federal)

`GET /api/cnpj/{cnpj}` devolve razão social, nome fantasia, **inscrição
estadual**, endereço, CNAE, porte e Simples/MEI para pré-preencher o cadastro
antes do `POST /api/suppliers`. Diferente da consulta SEFAZ (que valida situação
fiscal), esta serve para **digitar menos** ao criar o fornecedor. Detalhes em
[`integracao-cnpj-e-exportacao.md`](integracao-cnpj-e-exportacao.md).

### Pagamento ao fornecedor (remessa ao banco e títulos)

- A remessa de pagamento (`pagamento_banco_pg.go`) liga o título ao fornecedor por
  **código** e empresa (`s.code = cp.fornecedor_id`) — antes juntava por id e podia
  pagar o fornecedor errado. Conta e PIX vêm **só** da conta **principal** ativa
  (sem principal, o título fica com o aviso de cadastrar a conta); favorecido e
  CPF/CNPJ são os do **titular** da conta quando informado, senão os do fornecedor
  (`document_digits`). Título de fornecedor sem código de barras sai por crédito
  em conta/TED ou PIX e exige CPF/CNPJ — exceto o lançado com forma `BOLETO` de
  fornecedor cuja forma padrão **não** é PIX/TRANSFERENCIA: esse continua exigindo a
  linha digitável (o boleto pode ter sido cedido). A nota importada lança toda
  duplicata como `BOLETO`; por isso a forma padrão do fornecedor decide. Fornecedor
  bloqueado em `TUDO`/`PAGAMENTO` não entra na remessa.
- A aprovação da nota de entrada dá à parcela sem forma de pagamento a forma
  padrão do fornecedor.

### Alerta de documento a vencer

O agendador de alertas gera `COMPRAS_DOCUMENTO_FORNECEDOR_VENCIMENTO` (evento já
existente no catálogo) quando o documento entra em "a vencer" e de novo quando
vence — um aviso por documento, **validade** e situação: renovar a validade no
mesmo registro recomeça o ciclo. O alerta é resolvido quando o documento é
renovado, muda de situação, é inativado ou o fornecedor deixa de estar ativo.

### Consulta Cadastral SEFAZ (via FocusNFE)

> A VSUP0500 não tem mais os botões "Consultar SEFAZ" e "Padrões de compra"
> (removidos em 2026-11: o primeiro falhava sempre e nenhum dos dois cabia no
> cadastro). As rotas continuam para uso interno. O perfil de transporte do
> fornecedor fica na VSUP0140 — ver [`cadastro-transportadora.md`](cadastro-transportadora.md);
> fornecedor com transportadora ativa não pode ser inativado.

`POST /api/suppliers/{code}/sefaz-query` consulta a situação cadastral do fornecedor
junto à SEFAZ/Receita via FocusNFE (usa o token de `fiscal_config`) e grava o snapshot
no cadastro: `last_sefaz_query`, `billing_receipt_status` (`LIBERADO`/`BLOQUEADO`),
`last_sefaz_update` e `sefaz_update_user`.

- A UF é obtida do endereço padrão do fornecedor. Estados **sem** o serviço de consulta
  (AL, AP, DF, MA, PA, PI, RJ, RO, RR, SE, TO) retornam erro informativo.
- A situação é `LIBERADO` quando o retorno indica habilitado/ativo, senão `BLOQUEADO`.

### Provider de defaults (fonte única)

O caso de uso de fornecedor implementa `ports.SupplierPurchasingDefaultsProvider`,
consumido pelo Pedido de Compra e pelo Fiscal:

- `GetPurchasingDefaults(supplierCode, enterpriseCode)` → condição de pagamento
  (do cadastro ou, se ausente, o vencimento de menor ranking com condição), tipo de
  frete, contribuinte de ICMS, inscrição estadual e, por empresa, conta financeira,
  tipo de NF default, tabela de preço de compra e flag IPI.
- `FindSupplierCodeByDocument(documento)` → casa CNPJ/CPF (somente dígitos) a um
  fornecedor cadastrado.
- Endpoint: `GET /api/suppliers/{code}/purchasing-defaults?enterprise=<código>`.

### Pedido de Compra (Fase 2 — entregue)
- `purchase_orders.supplier_code` possui **FK** para `suppliers(code)`.
- `CreatePurchaseOrderUseCase` recebe o provider (opcional, nil-safe): ao criar um
  pedido com `supplier_code` e **sem** `payment_term_code`, a condição de pagamento é
  preenchida automaticamente a partir do fornecedor.

### Fiscal — NF de entrada (Fase 2 — entregue)
- Nova coluna `fiscal_entries.supplier_code` (migration 000136).
- Na importação de NF-e de compra pela tela de NF-e de entrada, o **CNPJ do emitente**
  é casado a um fornecedor cadastrado e o vínculo é gravado na entrada
  (`supplier_matched` no retorno). Habilita conta a pagar por fornecedor e o uso de
  `icms_contributor` / tipo de NF default no cálculo fiscal.
- O campo já existente `ICMSReductionSubstitution.SupplierID` passa a ter destino real
  (validação em nível de aplicação; mantém-se sem FK por convenção do módulo fiscal).

### MRP → Sugestão de compra (Fase 3 — entregue)

Uma **sugestão de compra** é uma `planned_order` do tipo `PURCHASE` ainda não firme
(`is_firm = false`, `status = PLANNED`). O PCP/Compras a aprova ou rejeita:

- **Aprovar** (`ApprovePurchaseSuggestionUseCase`): gera um `purchase_order`
  (`origin = MRP`, `status = APPROVED`, `is_firm = true`) com o fornecedor escolhido e
  um item (código/quantidade corrigida/data de necessidade da sugestão); a condição de
  pagamento vem dos defaults do fornecedor. Em seguida torna a `planned_order` firme
  (`FirmPlannedOrder` → `is_firm = true, status = RELEASED`).
- **Rejeitar** (`RejectPurchaseSuggestionUseCase`): muda o status para `CANCELLED` e
  inativa a sugestão.
- Apenas suprimentos firmes/aprovados entram no netting do MRP
  (`PlannedOrderSupplyPort.ListFirmSupplyForItems`), então sugestões não aprovadas não
  reduzem a necessidade líquida.

Endpoints (sob `/api/purchase-order`):
- `GET  /suggestions` — lista as sugestões de compra abertas.
- `POST /suggestions/{code}/approve` — corpo: `enterprise_code`, `supplier_code`,
  `unit_price`, `notes`, `created_by`. Retorna o pedido de compra gerado.
- `POST /suggestions/{code}/reject` — rejeita a sugestão.

> Fornecedor: `supplier_code` é opcional na aprovação. Sem ele, vale o
> fornecedor que o MRP escolheu (`mrp_planned_suggestions.supplier_code`), que
> `GET /suggestions` devolve em `suggested_supplier_code`. Ver "Fonte de
> suprimento (VSUP0130)" abaixo.

### Fonte de suprimento (VSUP0130, migração 000502)

`item_preferred_suppliers` é a lista de fontes do item (equivale ao source list
+ info record do SAP / ASL do Oracle), por `enterprise_id` do item.

- **Política por fornecedor:** `lead_time_days` (0 = prazo de compra do item),
  `min_order_qty`, `order_multiple`, `quota_percent` (0 < q ≤ 100; a soma do
  item é conferida com `FOR UPDATE` no upsert), `valid_from`/`valid_until`.
- **Bloqueio:** `blocked`, `blocked_reason` (obrigatório), `blocked_at`,
  `blocked_by`; histórico em `item_supplier_block_history`. Rotas
  `POST /api/item-suppliers/{id}/block|unblock` (corpo `{reason}`),
  `GET /{id}/block-history`. A resposta traz `situacao`
  (VIGENTE/BLOQUEADO/VENCIDO/FUTURO).
- **Código/descrição no fornecedor** são aprendidos pela entrada de NF-e: o
  upsert usa `COALESCE(EXCLUDED, atual)` e não os apaga; `POST /{id}/clear-learned`
  limpa.
- **Trava (`trg_fonte_de_suprimento`, P0001 → 422 REGRA_DE_NEGOCIO):** linha de
  pedido (inclusive troca de item/máscara) e troca de fornecedor do pedido
  exigem que o fornecedor do pedido seja fonte vigente;
  OS de terceiro exige fonte ao ser liberada (`RELEASED_*`) e na remessa
  (`REMITTANCE`) — a criação da OS junto com a OF não é travada. Cotação não é
  travada (como no SAP, RFQ dispensa source list; a conversão em pedido passa
  pela trava). **Requisição é livre** (SAP/Oracle): nasce sozinha ao firmar a OF
  (serviço da operação externa) e travá-la deixava a firmação pela metade. O
  detalhe da requisição marca `sem_fornecedor` na linha com saldo sem fonte, e a
  geração de pedidos (`FonteDoItem`, mesma regra da trava, por máscara) deixa a
  linha em `skipped` com o motivo em vez de falhar no meio. A OS liberada pelo
  pedido do serviço assume o fornecedor do pedido. Fonte vigente = ativa, não bloqueada, máscara vazia ou igual,
  dentro da vigência.
- **Desligar por empresa:** `procurement_parameters` domínio `SUPPLIER`, chave
  `EXIGE_FONTE_DE_SUPRIMENTO` = `N` (padrão: exige).
- **MRP:** `FontesDeCompra` lê as fontes vigentes; sem cota usa preferencial →
  ranking; com cota usa o índice de cota do SAP (alocado ÷ cota). Alocado =
  linhas de pedido não canceladas + ordens de compra firmadas para o fornecedor
  que ainda não viraram pedido, numa janela COMUM às cotas do item (desde a
  mudança de cota ou início de vigência mais recente). A ordem planejada aplica mínimo/múltiplo do
  fornecedor e o prazo dele (sem prazo próprio, o prazo de compra do item),
  salvo prazo de cenário/máscara.
- **Fornecedor da sugestão:** ao firmar a sugestão de compra, o fornecedor vai
  para `planned_orders.supplier_code` — o recálculo do plano apaga
  `mrp_planned_suggestions`. A lista e a aprovação leem
  `COALESCE(planned_orders.supplier_code, sugestão.supplier_code)`.
- **NF-e:** a entrada de nota cria/reativa o vínculo (aprende código e
  descrição). Vínculo excluído volta com a próxima nota do fornecedor para o
  item; bloqueio não é desfeito pela nota.
- **Soma das cotas:** geral (máscara vazia) + cada máscara ≤ 100%; o bloqueado
  conta (cota reservada). `quota_since` guarda o dia em que a cota atual foi
  definida: regravar a mesma cota não mexe; mudar o percentual recomeça a janela
  da cota do item.

### Avaliação de recebimentos e IQF (VAVF0300, migração 000567)

Motor puro em `internal/domain/procurement/iqf` (`Avaliar`, `Consolidar`,
`Classificar`, `SerieMensal`); leitura em `repository/procurement/iqf_pg.go`
(pgx direto, sempre por `enterprise_id`); caso de uso
`procurement_uc.IQFUseCase`.

- **Eventos avaliados** (`iqf.Tipo`), sem contar o mesmo material duas vezes:
  - **Recebimento físico pelo pedido** (`RECEBIMENTO`, chave
    `PC:<pedido>:<µs de created_at>`): os `stock_movements` IN com
    `reference_type = 'PURCHASE_ORDER'`, não estornados, gravados juntos (mesma
    transação = mesmo `created_at`); data = `movement_date`. Linha do pedido pelo
    item+máscara. Avalia prazo, quantidade e qualidade; a documentação é da nota.
  - **Nota de entrada** (`NOTA`, chave `NF:<id>`): `fiscal_entries` APPROVED ou
    WRITTEN_OFF, pela `data_entrada`. Documentação sempre; prazo, quantidade e
    qualidade só do que a própria nota entregou — quantidade do item menos
    `qtd_recebida_antes` (o que chegou antes pelo pedido); simples faturamento de
    entrega futura (CFOP 5922/6922, entrada 1922/2922) não entrega nada. Nota
    ligada ao pedido que não entregou nada fica `RecebidoPeloPedido` (prazo,
    quantidade e qualidade "—").
  - **Divergência da doca** (`DIVERGENCIA`, chave `DV:<id>`):
    `receiving_divergences` (VAVR0200) com `affects_supplier_score`, resolução
    diferente de WAIVED e tipo diferente de OTHER. Zera um critério: LATE →
    prazo; SHORTAGE/EXCESS/WRONG_ITEM → quantidade; DAMAGE → qualidade;
    PRICE → preço; DOCUMENT → documentação. Conta à parte no resumo
    (`divergencias`).
- **Prazo:** data prometida = MIN(`promised_date`, `delivery_date` da linha ou do
  pedido) das linhas entregues no evento. 100 − `pontos_por_dia_atraso` × dias
  além da tolerância.
- **Quantidade:** linhas entregues no evento que não passaram do saldo da linha
  naquele momento — (pedido − cancelado) × fator − entregas anteriores (físicas e
  por nota, na ordem de gravação) — mais `tolerance_pct`, na unidade de estoque:
  a regra da conferência (`entrada.Divergencias`). Entrega parcial não conta.
- **Qualidade:** lotes de inspeção (exceto CANCELADO) com decisão `afeta_iqf`:
  (inspecionada − rejeitada − sucata − retrabalho) / inspecionada, limitada pela
  razão de lotes aceitos na amostragem; lote ABERTO deixa a qualidade sem nota.
  Lote da nota: `fiscal_entry_code`. Lote do recebimento físico (sem nota): o do
  mesmo pedido aberto depois do recebimento e antes do seguinte.
- **Preço** (só na nota): base = Σ preço do pedido × quantidade entregue pela
  nota nos itens ligados ao pedido; excedente = Σ (preço da nota − preço do
  pedido) × quantidade nos itens acima do preço + `tolerance_pct` (preço menor
  não conta). Nota = 100 − `pontos_por_pct_preco` × excedente/base × 100. Nota
  sem pedido ou sem preço no pedido: sem avaliação.
- **Documentação** (só na nota): −50 NF-e (modelo 55) sem `xml_content`/`xml_path`;
  −50 item que exige certificado (`items.supplies_requires_certificate`) e entrou
  no estoque pela própria nota sem certificado no lote (`stock_lots` pelo
  lote/máscara do `stock_movements` da linha). O recebimento pelo pedido já exige
  o certificado na doca.
- **Atendimento:** checklist do recebimento (`supplier_receipt_checklists`, chave
  `NF:`/`PC:`; embalagem, identificação, agendamento): conformes/3 × 100. Sem
  resposta: sem avaliação. A nota de atendimento informada no scorecard
  substitui a média dos checklists.
- **Consolidação:** média ponderada pelos pesos; cada recebimento pesa pelo
  valor (`ponderar_por_valor`; NF = `valor_total`, recebimento = Σ `total_price`;
  divergência = valor médio) × (1 − `decaimento_mensal`%)^(meses até o evento mais
  recente). Menos de `minimo_recebimentos` (padrão 3) no período: `em_avaliacao`,
  sem classe. A série mensal ignora o mínimo.
- **Classes:** A ≥ `faixa_a` (85, aprovado), B ≥ `faixa_b` (70, com ressalva),
  C ≥ `faixa_c` (50, restrito), D abaixo (reprovado, ou "bloqueado para novos
  pedidos" com o bloqueio ligado).
- **Efeitos nas compras** (`Criterios.Efeito`, ligados por empresa): B avisa
  (`efeito_aviso_b`); C pede autorização (`efeito_autorizacao_c`); D bloqueia
  (`efeito_bloqueio_d`, padrão desligado) ou, desligado, pede autorização como a
  C. `IQFUseCase.EfeitoIQF` (porta `ports.ClasseIQFProvider`) preenche
  `SupplierPurchasingDefaults.ClasseIQF/AvisoIQF/ExigeAutorizacaoIQF/BloqueadoPeloIQF`;
  `ImpedimentoParaCompra` recusa a D bloqueada em pedido, cotação, requisição e
  sugestão. `ApprovePurchaseOrderUseCase.Execute` manda a C (e a D liberada) para
  a autorização da alçada (`alcada_status = B`, liberada por `Authorize`) e
  devolve o aviso da B na mensagem. A D bloqueada é liberada pela última
  homologação do fornecedor decidida à mão (`iqf_score` nulo), HOMOLOGATED ou
  CONDITIONAL, com justificativa e dentro da validade — e ainda pede autorização.
- **Correção do avaliador:** `supplier_receipt_evaluation_overrides`, pela chave
  do evento (`recebimento`; `fiscal_entry_id` junto quando é nota). Motivo
  obrigatório; o `INSERT … SELECT` confere que o evento é da empresa.
- **Alertas da conferência (000568):** o gatilho de `fiscal_entry_items`
  (`fiscal_entry_divergences` + avisos FISCAL_NFE_ENTRADA_DIVERGENCIA_*) usa a
  mesma regra (saldo a faturar + tolerância; preço acima + tolerância; sem NCM),
  acha a linha pela `purchase_order_item_code`, só confere nota não aprovada e
  resolve a divergência quando o item é corrigido. O IQF não lê essa tabela.
- **RNC:** `quality_capas` origem FORNECEDOR, não CANCELADA, pelo mês de criação
  no fuso da empresa; tira `penalidade_rnc` pontos do IQF.
- **Critérios:** `supplier_evaluation_settings` (um por empresa; sem linha vale
  `iqf.Padrao()`): pesos prazo 30, quantidade 10, qualidade 35, preço 10,
  documentação 5, comercial 5, atendimento 5; faixas 85/70/50; janela 12 meses;
  mínimo 3 recebimentos; ponderação por valor ligada; decaimento 5%/mês.
  Critério sem nota sai da média e os pesos são reponderados.
- **Scorecard e homologação** (`ComputeSupplierScorecard`,
  `CreateSupplierHomologation`) usam o mesmo motor. O snapshot guarda
  `quantity_score`, `documentation_score`, `price_score`, `rnc_count`, `classe` e
  `automatico`. Critério sem
  avaliação no período fica **NULL** na coluna (as sete notas são anuláveis;
  `overall_score` não) e a tela mostra "—" — gravar 100 apresentaria como
  conforme o que não foi avaliado (ISO 9001 8.4). O registro manual antigo
  (`CreateSupplierScorecard`) grava as quatro notas que recebe (padrão 100) e
  deixa quantidade, documentação e preço nulos. Comercial/atendimento nulos não entram. Homologação sem
  recebimento no período, ou com o fornecedor em avaliação, é recusada (informe a
  situação). Pelo IQF: A homologa, B e C condicional, D reprova. Situação
  informada à mão exige justificativa (`notes`). O cálculo antigo de
  atraso (`AggregateSupplierPerformance`, por `updated_at`) deixou de ser usado.
- **Rotas:** `GET /api/procurement/supplier-iqf?codes=` (Suprimentos — VSUP0130,
  VSUP0500); `GET|PUT /supplier-evaluation/criteria` (PUT só ADMIN),
  `GET /supplier-evaluation/suppliers/{code}?de=&ate=`,
  `PUT /supplier-evaluation/corrections`,
  `DELETE /supplier-evaluation/corrections/{recebimento}/{criterio}` (Qualidade;
  número puro vale `NF:<número>`), `PUT /supplier-evaluation/checklists`,
  `GET /supplier-evaluation/ranking?de=&ate=&classe=` (painel: tendência = IQF
  dos últimos 3 meses − IQF do período) e
  `GET /supplier-evaluation/suppliers/{code}/pdf?de=&ate=` (relatório pelo
  `export.EncodePDF`, papel timbrado da configuração fiscal).
- **Foto mensal automática:** `infrastructure/iqffoto.Scheduler` acorda de hora
  em hora e, uma vez por mês (no mês de Brasília), roda
  `UseCase.FotoMensalAutomatica` do mês anterior na sessão de cada empresa:
  um snapshot por fornecedor com evento no mês, `automatico = true`,
  `ON CONFLICT DO NOTHING` (não troca a foto gravada à mão). Empresa que falha é
  tentada de novo no ciclo seguinte. O IQF do dia é calculado na leitura.
- **Fornecedor no aviso e na divergência (VAVR0200):** `CreateReceivingNotice`
  e `CreateReceivingDivergence` (em transação) resolvem o fornecedor por
  `conferirFornecedorDoRecebimento`: herdam o do aviso ou o do pedido (ambos da
  empresa); o digitado tem de ser o deles e existir na empresa. Aviso sem
  fornecedor nem pedido é recusado; divergência que afeta o IQF sem fornecedor
  também — senão ela some do IQF sem aviso.
- **Recebimento por consignação:** `estoque_uc.ReceberConsignacao` confere
  `ImpedimentoParaReceber` (inativo ou bloqueado para recebimento), como o
  recebimento pelo pedido e a aprovação da nota.
- **Edição do pedido:** `UpdatePurchaseOrder` só aplica o bloqueio da classe D
  quando o fornecedor muda (`conferirFornecedor(..., valeIQF)`); o pedido já
  emitido para um fornecedor que caiu para D continua editável — a aprovação é
  que pede a autorização. A mensagem da autorização diz a classe:
  "classe C no IQF (restrito)" ou "classe D no IQF (reprovado)".
- **Calibração:** `quality_calibrations.supplier_code` liga o laboratório externo
  ao fornecedor (só calibração EXTERNA; fornecedor da empresa, ativo e não
  bloqueado para compras; conferência de empresa pelo gatilho).

### Contratos de fornecedor (VCON0200, migração 000570)

- **Cadastro** (`CreateSupplierContract`): fornecedor ativo da empresa, itens da
  empresa (na transação), qtd > 0, preço > 0, `0 ≤ mínimo ≤ contratada`, item +
  máscara sem repetir, nasce `DRAFT`/`ACTIVE`; ativo exige item e vigência
  (`entity.ConferirAtivacao`). Número repetido → mensagem (23505). FKs novas:
  contrato → `suppliers(code)`, item do contrato → `items(code)`,
  `purchase_order_items.contract_code` → `supplier_contracts(id)`.
- **Situações:** `entity.TransicaoDeContratoPermitida` — DRAFT→ACTIVE/CANCELLED;
  ACTIVE→SUSPENDED/CLOSED/CANCELLED; SUSPENDED→ACTIVE/CLOSED/CANCELLED; finais
  CLOSED/CANCELLED. "Hoje" = `contrato_hoje(empresa)` (fuso da empresa).
- **Saldo:** `contracted − consumed − contrato_item_comprometido(id)`.
  `consumed_qty` é só a baixa manual; o comprometido soma as linhas ativas de
  pedidos APPROVED/PARTIAL/RECEIVED/CANCELLED que apontam para o contrato
  (recebido quando a linha/pedido terminou, senão `max(pedido−cancelado,
  recebido)`). A baixa manual também conta o comprometido; excesso = erro de
  validação (não 404).
- **Pedido de compra** (gatilhos, valem para toda gravação):
  `trg_contrato_da_linha` — contrato da empresa, do fornecedor do pedido,
  ACTIVE, vigente, com o item+máscara e a mesma unidade;
  `trg_saldo_do_contrato` — na passagem para APPROVED trava os itens
  (`FOR UPDATE` por id) e recusa passar do saldo; recusa trocar o fornecedor
  com linha de contrato de outro. Mensagens P0001 → 422 com o texto.
- **Preço:** `purchase_order_uc.PrecoDeContrato` (implementado pelo repositório
  de procurement) preenche o preço da linha com contrato e sem preço, na
  inclusão e na criação do pedido.
- Teste: `purchase_order_uc/contrato_pedido_integration_test.go` (duas empresas).

### Contrato programado e índices de reajuste (VCON0200, migração 000572)

- **Tabelas:** `supplier_contract_terms` (1 por contrato, `enterprise_code`):
  tipo (`MATERIAL`/`SERVICO`), prazo, renovação automática, denúncia
  (`renewal_cancelled_at/by`), índice (FK `economic_indices`) ou `FIXO` com
  percentual, meses entre reajustes, próximo reajuste, frequência (1/2/3/6/12),
  regra (`DIA_DO_MES`/`DIA_UTIL`), dia, próxima competência, vencimento do
  título e almoxarifado. `supplier_contract_items.release_qty` = quantidade por
  liberação; `period_qty` = quantidade de um período, somada à contratada a
  cada renovação (gravada na primeira, com a contratada de então). `supplier_contract_releases` (UNIQUE `contract_id, competence`) é a
  idempotência: `GERANDO` → `GERADA` | `FALHOU` (refeita no próximo ciclo,
  `attempts`). `supplier_contract_events` é o histórico (REAJUSTE com janela,
  percentual e preços em JSONB; RENOVACAO; AGUARDANDO_INDICE; NAO_RENOVAR;
  RENOVAR_DE_NOVO; VENCIDO).
- **Índices:** `economic_indices` (catálogo global, série do SGS do Banco
  Central) e `economic_index_values` (`enterprise_id NULL` = oficial do Banco
  Central; com empresa = lançado à mão, vence o oficial só nela).
- **Domínio** (`internal/domain/procurement/contrato`): `DataDaLiberacao` (Nº dia
  útil ou dia fixo → próximo dia útil; 31 vira o último dia), `JanelaDoReajuste`
  (os N meses antes do mês do aniversário), `Acumulado` (composto, 4 casas),
  `NovoPreco` (negativo só com redução permitida), `Renovar` (mantém fim de mês).
  Dia útil = `industrial_calendar` da empresa; sem linha, seg–sex.
- **Processamento** (`procurement_uc.ContratoProgramadoUseCase.Processar`), por
  contrato ACTIVE com programação: 1) renova enquanto `valid_to < hoje` (ou
  grava VENCIDO se não renova/denunciado); 2) reajusta cada aniversário vencido
  (falta de mês do índice → AGUARDANDO_INDICE e para; `AplicarReajuste` trava a
  programação e confere a data, então dois ciclos não reajustam duas vezes);
  3) libera cada competência cujo dia já chegou, dentro da vigência. "Hoje" =
  `contrato_hoje(empresa)`.
- **Documentos:** material → `purchase_order_uc.PedidoDoContrato` (cria, inclui
  as linhas com `ContractCode` e aprova pelos casos de uso normais: alçada,
  bloqueio, saldo; falha cancela o rascunho; acima do teto absoluto da alçada
  cancela e falha; acima do limite da alçada — ou fornecedor classe C no IQF
  com `efeito_autorizacao_c` — fica `REQUESTED` e a liberação conta como
  gerada). A lista de liberações traz `purchase_order_status` (junção com
  `purchase_orders` pela empresa) para a tela mostrar a situação de hoje do
  pedido. Aceite ponta a ponta contra o demo:
  `scripts/test-fornecedor-contrato-programado.sh`. Falha: o agendador tenta de novo 1×/dia
  (`updated_at < now() − 1 dia`); `Processar(ctx, id)` pela tela força na hora.
  `GERANDO` parado há mais de 30 min se recupera: procura o pedido pela marca
  nas observações ("Gerado pelo contrato N, competência MM/AAAA.") ou o título
  por `numero_documento` N-AAAAMM; achou, liga; senão gera de novo. Serviço →
  `financial_uc.TituloDoContrato` (`tipo_documento` CONTRATO, plano de contas do
  vínculo do fornecedor ou o padrão dos parâmetros). A sessão é a do
  responsável (`created_by` do contrato) via
  `contratoprogramado.SessaoDoResponsavel`.
- **Agendador** (`internal/infrastructure/contratoprogramado`): de hora em hora;
  uma vez por dia busca 24 meses de cada índice no SGS (`BancoCentral`, 3
  tentativas em erro de rede/vazio; resposta ilegível não repete) e roda
  `Processar` em cada empresa com sessão ADMIN.
- **Salvar programação:** sem `valid_to`, o fim vira `valid_from + prazo − 1 dia`;
  próximo reajuste em branco = aniversário; primeira competência em branco = o
  mês de hoje (ou do início, se futuro).
- **Endpoints** (`/api/procurement`): `GET|PUT /supplier-contracts/{id}/terms`,
  `POST /supplier-contracts/{id}/not-renew`, `POST /supplier-contracts/{id}/process`,
  `GET /economic-indices`, `POST /economic-indices/refresh`,
  `PUT /economic-indices/{code}/values`, `DELETE /economic-indices/{code}/values/{AAAA-MM}`.
- Teste: `procurement_uc/contrato_programado_integration_test.go` (duas empresas,
  calendário fechado, idempotência, título, índice faltando, denúncia,
  renovação + reajuste com valor manual vencendo o oficial);
  `contratoprogramado/contratoprogramado_test.go` (SGS e agendador).

### Conferência na doca (VAVR0200, migração 000571)

- `purchase_receipt_lines` guarda a linha do pedido de cada entrada pelo pedido
  (o IQF deixa de presumir a linha; recebimento antigo sai com
  `linha_presumida`).
- `POST /api/purchase-order/{code}/conference`
  (`purchase_order_uc.ConferirRecebimentoUseCase`): `entity.ConferirRecebimento`
  separa o que entra (bom até o saldo) das divergências (SHORTAGE, EXCESS,
  DAMAGE, WRONG_ITEM); a entrada e `GravarConferencia` (divergências com
  `affects_supplier_score`, aviso RELEASED e `received_qty`) vão na MESMA
  transação do recebimento. Aviso de outra empresa, cancelado ou de outro
  pedido/fornecedor é recusado e desfaz tudo.
- Teste: `purchase_order_uc/conferencia_recebimento_integration_test.go`.

### Conferência depois da nota, fotos, reclamação e laudos (migração 000573)

- **Linha do pedido:** `purchase_order_items.conferred_qty` (o que a doca
  conferiu). Saldo = `requested − received − cancelled`; *pela nota* =
  `received − conferred` (a NF de entrada lançou e ninguém conferiu). O
  recebimento físico pelo pedido soma `received` e `conferred`.
- **Conferência:** `entity.ConferirRecebimento(linhas, map[linha]SituacaoDaLinha)`
  devolve `Entrar` (saldo), `Confirmar` (o bom que a nota já lançou) e
  `Retirar` (o que a nota lançou e não chegou bom). O caso de uso grava em
  `conferencias_da_doca` (chave UUID única por empresa: repetir a chave é
  conflito, nada em dobro), atualiza a linha com guarda
  `received − conferred >= confirmar + retirar`, tira do estoque o `Retirar`
  (saída `DIVERGENCIA_DOCA`, almoxarifado/custo/fator da última NF da linha) e
  grava divergências (`conferencia_id`) e `conferencia_arquivos`
  (FOTO/LAUDO/DOCUMENTO). LAUDO cria `item_supplier_quality_reports` origem
  RECEBIMENTO. Tudo numa transação.
- **NF × doca:** parâmetro `procurement_parameters` domínio `NF_ENTRY`, chave
  `EXIGE_CONFERENCIA_ANTES_DA_NOTA` (padrão desligado): ligado, a aprovação da NF
  com estoque recusa a quantidade não conferida. Cancelar NF cujo material a doca
  já conferiu é recusado (checado antes do estorno de estoque).
  `ListParameters` passou a usar sempre a empresa do token (antes lia
  `enterprise_code` da consulta e caía na empresa 1).
- **Endpoints:** `GET /api/purchase-order/para-conferir`,
  `GET /api/purchase-order/{code}/para-conferir` (saldo e pela nota por linha).
- **Sinal de chegada (fila da doca):** `para-conferir` devolve `arrival`
  (PORTARIA > NOTA_LANCADA > NFE_EMITIDA > ATRASADO > PREVISTO, a lista vem
  ordenada nessa prioridade), `arrived_at` (maior `COALESCE(arrived_at,
  updated_at)` dos avisos ARRIVED/IN_CONFERENCE do pedido), `supplier_nfe_number`
  e `late`. NFE_EMITIDA: `fiscal_received_documents` da empresa com
  `cnpj_emitente = suppliers.document_digits`, sem `fiscal_entry_id`, não
  cancelada/denegada nem desconhecida, emitida a partir da emissão do pedido e
  sem `fiscal_entries` ativa com a mesma chave (não há vínculo DF-e → pedido;
  casa pelo CNPJ). `late` e a ordem da fila usam a data efetiva de entrega:
  `MIN(COALESCE(promised_date, delivery_date))` das linhas abertas, senão a
  entrega do pedido, contra o dia no fuso da empresa. A portaria marca ARRIVED pelo
  botão *Chegou na portaria* (PATCH de status do aviso).
- **Almoxarifado sugerido:** `{code}/para-conferir` devolve por linha
  `suggested_warehouse_id/_source/_name`: o da linha do pedido (PEDIDO), senão
  `items.supplies_warehouse_code` (ITEM_RECEBIMENTO), senão
  `items.warehouse_code` (ITEM_ESTOQUE) — cada um só se o almoxarifado for da
  empresa (`warehouse.enterprise_id`). A tela usa como padrão e deixa trocar.
- **Esperado pelo aviso:** a lista de avisos não traz as linhas; a conferência
  lê o detalhe de cada aviso aberto do pedido. Aviso sem linhas mantém o saldo
  como esperado.
- **Reclamações (VATC0320):** `recuperacoes_fornecedor` ganhou `origem`
  (GARANTIA/DOCA/INSPECAO), `purchase_order_code`, `exigencia`,
  `prazo_resposta` (dias úteis pelo `industrial_calendar`, seg–sex sem
  calendário) e `enviada_em`; `recuperacao_divergencias` (divergência única por
  reclamação, mesmo fornecedor e empresa por gatilho) e `recuperacao_arquivos`.
  RECUPERADA aceita valor 0 com forma REPOSICAO. Rotas em `/api/pos-venda/recuperacoes`:
  `POST /doca`, `GET /divergencias-livres`, `POST|DELETE /{id}/provas`,
  `GET /{id}/provas/{arquivo}/download`, `POST /{id}/enviada`, `GET /{id}/pdf`
  (`documentos.ReclamacaoFornecedor`, fotos JPEG/PNG até 12).
- **Laudos:** `item_supplier_quality_reports` guarda `item_code`,
  `supplier_code`, `mask`, `origem` (CADASTRO/RECEBIMENTO/INSPECAO), `arquivo_id`,
  pedido, lote e conferência; `item_supplier_id` ficou opcional. A VSUP0130
  só lista (pelo item + fornecedor do vínculo). O lote de inspeção liga laudo
  por item/fornecedor do laudo e aceita laudo novo (`POST /api/quality/lotes/{id}/laudos`
  com `arquivo_id`, origem INSPECAO).
- **Demo:** `docker-compose.demo.yml` define `ARQUIVOS_DIR` e o volume
  `arquivos_demo` (sem ele o envio de fotos responde 422).
- Testes: `purchase_order_uc/conferencia_depois_da_nota_integration_test.go`,
  `recuperacao_uc/reclamacao_doca_integration_test.go`,
  `lote_uc/laudo_do_fornecedor_integration_test.go`,
  `procurement_uc/parametros_tenant_integration_test.go` (todos com duas empresas).

### Pontas ligadas: aviso pela NF-e, avaria faturada, ressarcimento e inspeção (migrações 000574–000578)

- **Item e linha pela NF-e (577):** na conciliação automática, item sem
  vínculo de código/EAN mas com `xPed` + `nItemPed` casa com a linha do pedido
  do fornecedor (`PurchaseOrderLines`, sequência sem zeros à esquerda, linha não
  cancelada) e grava `resolution_strategy = 'PEDIDO'`.
- **Aviso aberto pela nota (577):** `receiving_notices` ganhou `origem`
  (MANUAL/NFE), `chave_nfe` (única por empresa entre os não cancelados) e
  `fiscal_entry_id`. `FiscalRepositoryPG.AbrirAvisoDaNota` roda depois do
  upload/importação do XML (`UploadNFEEntryUseCase`) e depois de salvar a
  conciliação (`SaveFiscalEntryConciliationUseCase`): as linhas da NF que
  movimentam estoque e citam linha do pedido viram um aviso SCHEDULED origem
  NFE (quantidade na unidade do pedido). Reaproveita o aviso da mesma
  entrada/chave; com um pedido só, completa o aviso manual agendado sem nota.
  Só acrescenta linhas que faltam (idempotente). Falha vira aviso na resposta,
  não derruba a importação. Cancelar a NF cancela o aviso NFE ainda agendado;
  os demais só perdem o vínculo.
  Aviso de NF-e com mais de um pedido fica sem pedido no cabeçalho: o sinal
  *Na portaria* e a conferência o acham pelas linhas (`receiving_notice_items`
  → linha do pedido). A 578 instala a conferência de empresa nos vínculos novos
  (lote de inspeção e nota de entrada).
- **Avaria faturada (574):** a doca recusa a avaria, mas a nota a fatura. Na
  aprovação da NF a parte avariada ainda sem nota (`avariadoSemNota` = DAMAGE
  da linha − `qtd_rejeitada` já lançada) entra no almoxarifado de rejeição
  (localização REJEICAO, `AlmoxarifadoDeRejeicao`), não no estoque bom e não em
  `received_qty`; grava `fiscal_entry_items.qtd_rejeitada/rejeicao_warehouse_id/
  rejeicao_movement_id`. Com a nota antes da doca, a conferência tira a avaria
  do estoque e a põe na rejeição (`RegistrarRejeicaoDaNota`). Sem almoxarifado
  de rejeição a operação é recusada com mensagem para cadastrá-lo. O estorno
  da NF desfaz o movimento. A devolução de compra (`EfetivarDevolucao`) tira
  primeiro da rejeição (até `qtd_rejeitada` − já devolvido líquido), o resto do
  almoxarifado da entrada. Falta e item errado não entram aqui.
- **Ressarcimento no financeiro (575):** RECUPERADA com forma NOTA_CREDITO ou
  DEBITO e valor > 0 (`Mudanca.AbateNoFinanceiro`) abate os títulos a pagar em
  aberto do pedido (vencimento mais distante primeiro, `desconto`, PAGO ao
  zerar, retenções fora). O que sobra vira `contas_receber` `RECL-<número>` do
  fornecedor (+30 dias). Cada passo fica em `recuperacao_abatimentos` (empresa
  conferida por gatilho) e volta em `GET /recuperacoes/{id}` como
  `abatimentos`. DESCONTO (compra futura) e REPOSICAO não mexem no financeiro.
  NF com título abatido por reclamação não pode ser cancelada (acerta-se por
  devolução).
- **Inspeção vira divergência (576):** decisão de lote de recebimento com
  rejeitado + sucata > 0, fornecedor e pedido grava divergência `QUALITY`
  (`quality_lot_id` único, na unidade do pedido, `affects_supplier_score =
  FALSE` porque o IQF já conta o lote). Aparece em *Divergências a reclamar*;
  a reclamação sai com origem INSPECAO e o PDF descreve "Reprovado na inspeção
  de recebimento".
- Testes (duas empresas): `fiscal/aviso_pela_nota_integration_test.go`,
  `purchase_order_uc/avaria_faturada_integration_test.go`,
  `recuperacao_uc/ressarcimento_financeiro_integration_test.go`,
  `lote_uc/inspecao_reclamacao_integration_test.go`,
  `fiscal_uc/entrada_item_pelo_pedido_test.go` (unitário). Ponta a ponta contra
  uma API rodando: `scripts/test-fornecedor-ponta-a-ponta.py`.

### Travas de negócio do fornecedor (migrações 000579–000580)

**Devolução quita a reclamação (000579).** `recuperacao_abatimentos` ganha `tipo`
(`TITULO`, `CREDITO`, `DEVOLUCAO`, `DESCONTADO_NA_DEVOLUCAO`), `fiscal_exit_id`,
`purchase_order_item_code`, `quantidade`, `situacao_anterior` e `estornado_em`;
`recuperacoes_fornecedor.forma` aceita `DEVOLUCAO`. Em `EfetivarDevolucao`, na
mesma transação, `cobrirReclamacoes` casa a quantidade devolvida (unidade de
estoque ÷ fator da linha) com as divergências `DAMAGE`/`QUALITY` das reclamações
de origem `DOCA`/`INSPECAO` da mesma linha do pedido, das mais antigas para as
mais novas:

- reclamação aberta: grava `DEVOLUCAO` (quantidade × preço do pedido); coberto o
  reclamado inteiro, ela fica `RECUPERADA`, forma `DEVOLUCAO`;
- reclamação já ressarcida em dinheiro (`NOTA_CREDITO`, `DEBITO`, `DESCONTO`):
  grava `DESCONTADO_NA_DEVOLUCAO` e esse valor sai do que a devolução abate no
  título (`restante`), para o fornecedor não ressarcir duas vezes.

`Mudar` da reclamação limita o ressarcimento ao reclamado menos o coberto pela
devolução e soma os dois no `valor_recuperado`. `EstornarDevolucao` marca a
trilha como estornada e devolve a reclamação quitada à `situacao_anterior`; é
recusado quando a cobertura entrou num ressarcimento em dinheiro posterior.

**Reclamação de garantia.** Exige OS (`os_id`), da empresa, `CONCLUIDA` ou
`FATURADA`; uma reclamação não recusada por OS (conferido sob o advisory lock
da numeração).

**Contrato (000580).** `EncerrarContrato` (CLOSED/CANCELLED) trava o contrato e as
linhas dele e recusa, com a lista, se até hoje + 30 dias (`JanelaDoEncerramento`,
fixo) houver linha `APPROVED/PARTIAL` com saldo e entrega
(`promised_date`, `delivery_date` ou a da capa; sem data conta como já), pedido
`REQUESTED` com linha do contrato, liberação `GERANDO`/`FALHOU`, próxima
liberação programada do contrato ativo (dia da competência, o mais cedo
possível) ou título do contrato (`supplier_contract_releases.payable_id`) em
aberto vencendo. Sem pendência, cancela o saldo das linhas do contrato
(`RECEIVED` se já recebeu algo, `CANCELLED` se não), refaz a capa, grava a
situação e o evento `ENCERRADO`/`CANCELADO` com os pedidos afetados. O gerador
de liberações só lê contratos `ACTIVE`.

**Inativar fornecedor.** `PendenciasParaInativar` (repositório do fornecedor)
bloqueia contrato `ACTIVE`/`SUSPENDED`, pedido `REQUESTED` ou `APPROVED/PARTIAL`
com saldo; título a pagar (`PENDENTE`, `APROVADO`, `VENCIDO`) e reclamação
`RECLAMADA`/`ACEITA` só voltam em `avisos`.

**Aviso de recebimento.** `TransicaoDoAvisoPermitida`: agendado → chegou,
bloqueado, cancelado; chegou → agendado, em conferência, bloqueado, cancelado;
em conferência → chegou, bloqueado; bloqueado → agendado, chegou, em
conferência, cancelado. `RELEASED` só pela conferência; liberado e cancelado
são finais; a marca `blocked` acompanha a situação `BLOCKED`.

**Termos de tela.** Mensagens e telas dizem "recebimento" e "chegada" (fila do
recebimento, *Registrar chegada*, situação *Chegou*, *Local de descarga*). Os
códigos internos (`DOCA`, `PORTARIA`, `conferencias_da_doca`) não mudaram.

### Compra → recebimento → inspeção → produção (migração 000581)

**Alertas.** `recebimentoStatements` (`repository/notification/recebimento_alertas.go`)
entra no `ScheduleOperationalAlerts`. Cada alerta é uma pendência: a chave de
deduplicação carrega o motivo, e o `UPDATE` resolve o alerta quando o motivo some.

| Evento | Nasce quando | Chave | Resolve quando |
|---|---|---|---|
| `COMPRAS_PEDIDO_ATRASADO` | linha `OPEN/PARTIAL` de pedido `APPROVED/PARTIAL` com saldo e previsão (`promised_date`, `delivery_date` ou a da capa) < `CURRENT_DATE` | `pedido:<linha>:<previsão>` | recebe, cancela ou muda a previsão |
| `COMPRAS_RECEBIMENTO_DIVERGENCIA` | `receiving_divergences.resolution = 'PENDING'` | `divergencia:<id>` | é decidida |
| `QUALIDADE_INSPECAO_RECEBIMENTO_PENDENTE` | lote `RECEBIMENTO` `ABERTO` há mais de `thresholds.horas` (padrão 24) | `inspecao:<lote>` | decidido ou cancelado |
| `QUALIDADE_LOTE_BLOQUEADO_REPROVADO` | decisão com `qtd_rejeitada + qtd_sucata > 0` e divergência do lote (`quality_lot_id`) `PENDING`; sem divergência, por 7 dias | `lote:<lote>:reprovado` | divergência decidida / 7 dias |

- O payload traz `ordens_esperando`: até 5 OFs abertas com falta do item, com a mesma máscara.
- A migração 581 marca esses quatro eventos como `ATIVO` e ajusta os destinatários sugeridos.
- A migração também marca `COMPRAS_DOCUMENTO_FORNECEDOR_VENCIMENTO`, que já era produzido.
- `TestCatalogProducerStatusMatchesConnectedProducers` lista todos os produtores ativos.

**Material a caminho da OF.** `MaterialAvailability` devolve três campos por linha:
- `incoming_purchase`: saldo dos pedidos `APPROVED/PARTIAL` do item, na mesma máscara, convertido para a unidade de estoque pela razão `internal_qty/requested_qty`. Vale para o mesmo almoxarifado ou sem almoxarifado.
- `next_arrival`: a primeira previsão desses pedidos.
- `in_inspection`: quantidade em lotes `RECEBIMENTO` `ABERTO`.

Nenhum desses três campos entra no disponível nem na falta: são informação para a produção.

**Divergências por aviso.** `ListReceivingDivergences(ctx, supplierCode, noticeID, resolution)`
aceita `notice_id` na query. Antes o filtro era ignorado, e o detalhe do aviso
mostrava as divergências da empresa inteira. A lista continua limitada a 200 linhas.

#### Acompanhamento do pedido e divergência em reclamação

- **Acompanhamento do pedido** (VPDC0200, aba Notas e recebimentos):
  `ConsultasPG.AcompanhamentoDoPedido` junta avisos e divergências (empresa por
  `enterprise_code`), lotes de inspeção e reclamações (empresa por `enterprise_id`)
  do pedido; o caso de uso confere o pedido pelo `GetByCode` da empresa antes.
- **Divergência em reclamação**: divergência pendente ligada (por
  `recuperacao_divergencias`) a uma reclamação não recusada já está tratada — não
  gera nem mantém `COMPRAS_RECEBIMENTO_DIVERGENCIA`, não mantém o
  `QUALIDADE_LOTE_BLOQUEADO_REPROVADO` e a VAVR0200 mostra "Em reclamação nº X".
  Recusada a reclamação **sem desfecho**, volta a ser pendência; tratada a recusa
  (desfecho gravado), sai dos alertas. Só contam os vínculos com `ativa`.
- **Pedido da próxima chegada**: a disponibilidade da OF traz
  `next_arrival_order` (número do pedido de compra da primeira previsão).

#### Tratamento da recusa (migração 582)

- `recuperacoes_fornecedor` ganha `desfecho` (`FORNECEDOR_COM_RAZAO`,
  `PERDA_ASSUMIDA`, `TRANSPORTADORA`; só com `situacao='RECUSADA'`), `contestacoes`
  (0..2), `origem_recuperacao_id` e `shipping_carrier_id`. A origem `TRANSPORTE`
  exige os dois.
- `recuperacao_divergencias.ativa`: o `UNIQUE(divergence_id)` virou o índice
  parcial `uq_recuperacao_divergencia_ativa ... WHERE ativa`. A divergência passa
  para a reclamação da transportadora sem perder o histórico na original. Quem lê
  os vínculos filtra `ativa`: acompanhamento do pedido, encerramento do pedido,
  alertas do recebimento e `selDivergencia` da VAVR0200. O gatilho
  `erp_confere_divergencia_da_reclamacao` aceita, em `TRANSPORTE`, o fornecedor da
  reclamação original.
- `recuperacao_tratativas` guarda cada decisão: tipo, causa, texto, resposta
  anterior, prazo, valor e reclamação gerada.
- `POST /api/pos-venda/recuperacoes/{id}/tratamento` (`TratamentoDTO{tipo, causa,
  texto, prazo, shipping_carrier_id}`). As regras ficam em
  `domain/posvenda/recuperacao/tratamento.go` (`Conferir`). A gravação é uma
  transação com `FOR UPDATE` (`tratamento_pg.go`).
  - **CONTESTACAO**: volta para `RECLAMADA`, limpa a resposta e `enviada_em` e
    soma 1 em `contestacoes`. O PDF ganha *Contestação da sua resposta*.
  - **FORNECEDOR_COM_RAZAO**: grava `affects_supplier_score=false` e
    `resolution='WAIVED'` nas divergências dos vínculos ativos.
  - **PERDA_ASSUMIDA**: `PENDING` vira `ACCEPTED`. O IQF continua contando.
  - **TRANSPORTADORA**: só para a origem `DOCA`. A transportadora vem de
    `shipping_carriers`, ativa e da empresa, pelo `supplier_code`. Abre uma nova
    reclamação com origem `TRANSPORTE`, exigência `RESSARCIMENTO` e sem pedido, de
    modo que o ressarcimento vira contas a receber. O prazo padrão é de 5 dias
    úteis. Os vínculos se movem e as divergências saem do IQF.
- Indicadores do pós-venda: `valor_reclamado` exclui a origem `TRANSPORTE`, para
  não contar duas vezes o mesmo prejuízo.
- Teste: `recuperacao_uc/tratamento_recusa_integration_test.go`, com duas empresas,
  os quatro caminhos e o limite de contestações.
- Travas a mais (`Conferir` e `ConferirTransportadora`):
  - o prazo da contestação vai até `MaxPrazoContestacao` (60) dias;
  - a transportadora só responde por `DoFrete` (`DAMAGE`, `SHORTAGE`). Item errado,
    excesso, preço, documento e qualidade são do fornecedor. O repositório lê os
    tipos dos vínculos ativos antes de conferir;
  - a transportadora não pode ser o próprio fornecedor (frota própria). Nesse caso
    contesta-se a recusa.
  - Na VATC0320 a opção só aparece quando todas as divergências são do frete, e a
    data vem limitada a hoje + 60.

#### Permissões por cargo (rodada 10)

- O catálogo de ações (`acesso.Catalogo`) passou a oferecer **aprovar** em
  Qualidade, Engenharia e Assistência. Antes, as rotas especiais de APROVAR desses
  módulos (decisão do lote, encerrar CAPA, liberar amostragem, aprovar documento,
  status de governança do item, faturar OS) só eram possíveis para o
  administrador. `TestToAcaoEspecialExisteNoModuloDaRota` cobre toda
  `acoesEspeciais`.
- Nenhuma migração concede essa ação a perfis existentes: o administrador a dá
  explicitamente.
- `POST /recuperacoes/{id}/tratamento` exige APROVAR (Assistência). Mudar a
  situação, juntar provas e abrir da doca seguem INCLUIR_ALTERAR.
- Divergências do recebimento (`/api/procurement/receiving-divergences`) saíram de
  Qualidade e foram para **Suprimentos**:
  - a leitura é de referência;
  - registrar é INCLUIR_ALTERAR;
  - `PATCH .../resolution` é APROVAR, do comprador. Antes, o comprador recebia 403
    e o inspetor podia dispensar.
  - A VAVR0200 esconde os botões de decisão de quem não tem APROVAR e mostra
    *Aguardando a decisão do comprador*.
- `ResolveReceivingDivergence` recusa a divergência que está num vínculo ativo de
  reclamação. A reclamação aberta decide, e a recusa se trata na VATC0320.
- `DivergenciasLivres` e `DivergenciasParaReclamar` ignoram e recusam a
  divergência encerrada na VAVR0200 sem cobrança (`ACCEPTED` aceitar como veio,
  `WAIVED` dispensar). Debitar e devolver (total ou parcial) continuam
  reclamáveis: a cobrança se formaliza na VATC0320.
- Testes:
  - `middleware/catalogo_acoes_test.go`;
  - `procurement/divergencia_em_reclamacao_integration_test.go`;
  - `recuperacao_uc/reclamacao_doca_integration_test.go`.

#### Segregação de funções (rodada 11)

Quem inclui não libera. Vale para o que muda para onde vai o dinheiro ou o que
destrava compra.

- **Conta bancária/PIX do fornecedor: dupla confirmação** (migração 584).
  - `supplier_bank_accounts` ganhou `alterada_por/alterada_em` e
    `confirmada_por/confirmada_em`.
  - O gatilho `trg_supplier_bank_accounts_confirmacao` limpa a confirmação na
    inclusão e em toda troca de banco, agência, conta, tipo, titular, documento ou
    chave PIX. Regravar os mesmos dados não limpa.
  - Ele recusa (23514) a confirmação feita por quem alterou, também por SQL direto.
  - As contas que já existiam foram marcadas confirmadas (backfill, com o gatilho
    do histórico desligado).
  - `POST /api/suppliers/bank-accounts/{id}/confirm` é do módulo **Financeiro** com
    APROVAR (`rotasDeOutroModulo`, que troca o módulo por método e caminho antes
    das ações especiais).
  - Na remessa de pagamento, a conta aguardando confirmação vira problema do título
    (`MsgContaAguardandoConfirmacao`) e o título não entra. O boleto não depende da
    conta e segue.
  - Testes:
    - `supplier/supplier_conta_confirmacao_integration_test.go`;
    - `financial/pagamento_banco_fornecedor_integration_test.go` (caso 6);
    - `pagamento/titulo_test.go`.
- **Contrato: liberação.**
  - Criar já `ACTIVE` exige Suprimentos APROVAR (`procurement_uc.UseCase.Areas`).
    Sem a permissão, grava-se em rascunho.
  - `PATCH .../supplier-contracts/{id}/status` é APROVAR, porque o contrato ativo
    gera pedido aprovado sozinho dentro da alçada.
  - Teste: `procurement_uc/contrato_liberacao_integration_test.go`.
- **Bloqueio e qualidade do fornecedor.**
  - Desbloquear o fornecedor (`PATCH /suppliers/{code}/unblock`) e o
    item×fornecedor (`POST /item-suppliers/{id}/unblock`) é Suprimentos APROVAR.
    Bloquear segue INCLUIR_ALTERAR.
  - Homologar (`POST /procurement/supplier-homologations`) e corrigir à mão a nota
    do IQF (`PUT .../supplier-evaluation/corrections`) são Qualidade APROVAR.
    Remover a correção é EXCLUIR.
- **Alçada do pedido de compra.**
  - Suprimentos oferece a ação **autorizar**. `POST /purchase-order/{code}/authorize`
    deixou de ser só do papel ADMIN.
  - O caso de uso confere `PodeExplicitamente`: pode o administrador ou quem tem
    a ação num perfil. O usuário sem perfil não pode, porque abrir a rota sem essa
    regra autorizaria qualquer pedido acima do limite.
  - Teste: `purchase_order_uc/autorizar_alcada_test.go`.
- Telas:
  - VSUP0500 Financeiro: coluna *Confirmação* e botão *Confirmar*.
  - VSUP0500 *Liberar* e VSUP0130 *Desbloquear* ficam desabilitados para quem não
    tem a permissão.
  - VCON0200: só rascunho e, no lugar de *Mudar situação*, um aviso.
  - VAVF0300: correção e homologação.
  - VPDC0200: *Autorizar alçada*.
  - Ganchos: `usePode` e `usePodeExplicitamente` (`store/acessoStore.ts`).
- Perfis existentes não recebem as ações novas por migração: o administrador
  concede Financeiro APROVAR (confirmar contas), Suprimentos APROVAR (contrato,
  desbloqueio) e Suprimentos AUTORIZAR (alçada).

#### Rodada 12: atalhos e controles de valor

- **Rotas antigas da decisão do lote.**
  - `POST /procurement/receiving-inspection-orders/{id}/analysis` e
    `POST /procurement/receiving-inspections/{id}/disposition` chamam
    `Lotes.Decidir`, a mesma decisão da VINS0300. Passaram a exigir Qualidade
    APROVAR; antes, o inspetor decidia o próprio lote por elas.
  - `PATCH /procurement/records/{id}/status` recusa o registro
    `RECEIVING_INSPECTION`: a situação dele vem da decisão do lote.
- **Tolerância de compra (VPCT0100).**
  - Gravar e apagar são Suprimentos APROVAR; simular (`/evaluate`) segue livre.
  - A mensagem de `EvaluatePurchaseTolerance` está em português, com vírgula
    decimal.
  - A conferência que vale é a da aprovação da nota (`EntradaServico.Conferir`):
    preço acima do pedido e quantidade acima do saldo a faturar, na unidade de
    estoque, viram IMPEDE com a regra BLOCK. `validatePurchaseEntryTolerances`
    só roda no caminho sem `Docs`, que a produção não usa.
- **Contrato em vigor.**
  - `SalvarTermos` em contrato ACTIVE ou SUSPENDED exige Suprimentos APROVAR
    (`ContratoProgramadoUseCase.Areas`). Avisar que não vai renovar segue livre.
  - O valor de índice econômico lançado à mão (`PUT/DELETE
    .../economic-indices/{code}/values`) é APROVAR; buscar o oficial segue
    INCLUIR_ALTERAR.
- **Reajuste por percentual fixo** (migração 585).
  - A chave para `economic_indices` recusava `adjustment_index = 'FIXO'`, e a
    programação com "Percentual fixo combinado" nunca gravava.
  - Agora a chave vale sobre a coluna gerada `adjustment_index_ref`
    (`NULLIF(adjustment_index,'FIXO')`), com o mesmo nome de restrição.
  - Testes: `procurement_uc/reajuste_fixo_integration_test.go` e um caso no
    roteiro de contratos.
- **Código de barras do título aprovado.**
  - `SalvarCodigoBarras` devolve o título aprovado para a aprovação
    (`status_aprovacao` e `status` PENDENTE, sem aprovador) quando o código muda.
    Regravar o mesmo código não devolve.
  - Teste: `financial/codigo_barras_aprovado_integration_test.go`.
- Testes de rota: `middleware/catalogo_acoes_test.go`.
- Testes de unidade:
  - `procurement_uc/situacao_do_registro_test.go`;
  - `termos_do_contrato_ativo_test.go`;
  - `purchase_tolerance_uc/mensagem_test.go`.

#### Rodada 13: duplo clique e saldo da requisição

- **Geração de pedido pela requisição (VSUP0300).** O saldo era conferido fora
  de trava e o atendimento somado sem teto: quatro cliques simultâneos geraram
  quatro pedidos de uma requisição de 5. Agora `ReservarAtendimento` (repositório
  da requisição) leva o saldo num `UPDATE ... WHERE attended_qty + cancelled_qty
  + qtd <= quantity`, por linha, depois de conferir o fornecedor e antes de
  gravar o pedido; `DevolverAtendimento` desfaz a reserva se o pedido não for
  gravado. O caso de uso usa a reserva quando o repositório a oferece
  (`reservaDeSaldo`).
- **Cotação (VSUP0400).** `TomarParaGerar` encerra a cotação aberta/cotada numa
  instrução só (só uma geração passa) e `DevolverSituacao` a reabre se nenhum
  pedido sair. As linhas vindas de requisição usam a mesma reserva: a linha já
  comprada direto ou por outra cotação fica de fora. Linha de requisição sem
  saldo não entra em cotação nova.
- **Sugestão do MRP (VPDC0200).** `CriarDaSugestao` grava o pedido sob
  `pg_advisory_xact_lock` da ordem planejada e refaz, sob a trava, a conferência
  "já virou pedido". Não foi usado índice único: o pedido manual pode dividir
  uma ordem planejada entre fornecedores.
- **Cancelamento devolve o saldo.** Cancelar o pedido (`CancelPurchaseOrderUseCase`)
  e tirar a linha do pedido em digitação (`CancelPurchaseOrderItemUseCase`)
  devolvem à requisição o que a linha reservou (rodada 14: pela coluna
  `requisition_reserved_qty`, na transação do cancelamento).
  Eliminar o saldo de linha aprovada não devolve (o comprador encerrou a compra),
  como no SAP com "remessa final".
- Recebimento, baixa de título e aprovação da nota já eram seguros sob cliques
  simultâneos (conferido na demo).
- Mensagem do recebimento acima do saldo: linha pela sequência, item pelo código
  e número com vírgula.
- Permissão: as listas de ordem planejada e OF viraram leitura de referência
  (campos de origem da VPDC0200). O pedido de venda não: traz cliente e preço.
  A nota de entrada saiu na rodada 14 (ver abaixo).
- Testes: `purchase_requisition_uc/geracao_simultanea_integration_test.go`,
  `purchase_quotation_uc/geracao_simultanea_integration_test.go`,
  `purchase_quotation_uc/linha_atendida_test.go`,
  `purchase_order_uc/sugestao_simultanea_integration_test.go`,
  `receive_purchase_order_uc_test.go` (mensagem) e
  `middleware/catalogo_acoes_test.go` (listas). Roteiro ponta a ponta com 3
  verificações de duplo clique.

#### Rodada 14: revisão independente e base real

Revisão de outro agente sobre o diff das rodadas 1–13 e roteiro ponta a ponta
numa cópia da base da Tecnofer (dados até 24/11, migrações 561–587 aplicadas e
desfeitas sem erro).

- **Reserva gravada na linha (migração 586).** `purchase_order_items.requisition_reserved_qty`
  guarda quanto do saldo da requisição a linha levou. A geração (VSUP0300,
  VSUP0400) grava a quantidade reservada; o pedido digitado à mão com a linha
  ligada à requisição reserva na mesma transação da gravação (`reservarNaGravacao`)
  e é recusado se a requisição não tiver saldo; alterar a quantidade da linha
  reserva a diferença ou devolve (`ajustarReservaPelaQuantidade`, na transação do
  `UpdateItem`). O cancelamento devolve no máximo o reservado e zera a reserva
  (`devolverReservas`), por isso devolver duas vezes não faz nada. As linhas
  existentes ganham a reserva = quantidade − cancelado.
- **Cancelamento duplo.** O `Cancel` só cancela pedido ativo e não cancelado; o
  segundo clique recebe conflito "o pedido N já foi cancelado". A devolução do
  saldo vai na mesma transação.
- **Cotação que parou no meio (VSUP0400).** Erro depois de algum pedido gravado
  reabre a cotação; a geração refeita pula os fornecedores que já têm pedido dela
  (`PedidosGeradosPorFornecedor`) e encerra a cotação no fim.
- **Nota de entrada no título (VFIN0200).** `/api/fiscal/entries/list` voltou a ser
  do Fiscal (traz CNPJ, impostos e parcelas). O campo da VFIN0200 usa
  `/api/fiscal/entries/lookup` (número, série, emitente, data, valor, situação),
  do Financeiro em Ler.
- **Dupla confirmação da conta bancária (migração 587).** `alterada_por_todos`
  acumula quem mexeu nos dados de pagamento desde a última confirmação; nenhum
  deles confirma. Antes, A incluía, B corrigia o titular e A confirmava.
- **Falta de permissão com motivo.** `errorsuc.NewForbiddenError` é
  `ErrUnauthorized` (403 `ACESSO_NEGADO`) com a mensagem que diz qual permissão
  falta: autorizar acima da alçada, mudar termos de contrato em vigor, criar
  contrato já ativo.
- **Mensagens do recebimento.** Citam "linha N (item CÓDIGO)" com o código de
  negócio do item (`RegraDoItem.Codigo`). Na Tecnofer 417 de 418 itens têm código
  de negócio diferente do interno: a recusa dizia "item 7" (o número interno da
  linha) para o item TP-0120.
- Reserva que não volta: log de erro e prazo de 5 s (`devolverComPrazo`).
- Testes: `purchase_requisition_uc/saldo_da_linha_integration_test.go` (pedido
  manual, alteração de quantidade, cancelamento simultâneo, duas empresas),
  `TestIntegration_CotacaoQueFalhaNoMeioGeraSoOQueFalta`,
  `TestIntegration_CotacaoDeOutraEmpresaNaoSeToma`, sugestão do MRP com duas
  empresas, `TestIntegration_QuemDigitouAContaNaoConfirmaDepoisDeOutroCorrigir`,
  `TestFaltaDePermissaoComMotivoE403`, `TestRecusaDoRecebimentoCitaLinhaECodigoDoItem`.
- **Ensaio final (rodada 15).** Vínculo manual com a requisição confere item e
  unidade (`conferirVinculoComARequisicao`, antes da reserva); a cotação refeita
  avisa o pedido já gerado que ficou em `DRAFT`; a recusa da nota por falta de
  almoxarifado de rejeição cita o código de negócio do item. Migrações 561–587
  ensaiadas em cópias das 6 bases de produção (15–19 s cada, sem erro).
- **Terceira revisão (588).** O gatilho da conferência da nota contra o pedido
  (568) sai cedo no UPDATE que não muda item, quantidade, valor, NCM nem linha
  do pedido: a aprovação grava custo/movimento depois de somar a própria nota
  no faturado e criava divergência de QUANTIDADE falsa. O gatilho do contrato
  da linha (570) virou dois: INSERT e UPDATE com `WHEN ... IS DISTINCT FROM`
  (o gatilho por coluna dispara com a coluna no SET mesmo sem mudar), para
  eliminar saldo de linha de contrato suspenso ou vencido. Título gerado pela
  liberação do contrato (`supplier_contract_releases.payable_id`) não conta
  como lançado à mão na regra do aprovador.
- **Segunda revisão (mesma rodada).**
  - O preenchimento da 586 reparte o `attended_qty` de cada linha da requisição
    pelas linhas ativas, na ordem do pedido: a linha manual antiga, ligada sem
    tirar saldo, fica sem reserva e o cancelamento dela não devolve o que o
    pedido gerado ainda compra (`TestIntegration_Migracao586NaoReservaAlemDoAtendido`).
  - Tirar a linha do pedido em digitação devolve a reserva dentro da transação
    do `UpdateItem` (`!IsActive`); a devolução avulsa saiu
    (`TestIntegration_TirarALinhaDevolveNaMesmaTransacao`).
  - `UpdateItem` e `CreateItem` travam a capa (`travarCapaAtiva`, `FOR SHARE`)
    e recusam pedido cancelado: a tela aberta antes do cancelamento
    ressuscitava a linha (`TestIntegration_AlteracaoDepoisDoCancelamentoNaoRessuscita`).
  - `ConfirmBankAccount` confere `alterada_por_todos` antes do gatilho e sai
    com o motivo (o 23514 do gatilho virava "campo obrigatório").
  - Avisos da geração (VSUP0300/VSUP0400): "solicitação N, linha S (item
    CÓDIGO)" pelo código de negócio (`CodigoDoItem` no repositório da requisição).
- **Quem lança o título não aprova (opcional, VFIN0200).** Parâmetro da empresa
  `procurement_parameters` `PAYABLE/APROVADOR_DIFERENTE_DO_LANCADOR` (desligado
  quando não existe; ligado/desligado pelo administrador na carteira). Ligado,
  `ApproveContaPagarUseCase` recusa com 403 e motivo quando o aprovador é
  `criado_por` de título digitado (sem nota, pedido ou frete). Rejeitar continua
  livre. Teste: `TestIntegration_QuemLancaOTituloManualNaoAprova` (duas empresas).
- Antes de liberar: `scripts/conferencia-fornecedor-pre-release.sql` (só leitura)
  lista compra além da requisição, requisição atendida sem pedido, cotação ou
  sugestão comprada duas vezes, usuários sem perfil, pedido além do atendido
  (prévia do preenchimento da 586) e contas pendentes (pulado antes da 584).

#### Fila e contexto da inspeção (VINS0300)

- `GET /api/quality/lotes/fila`, `GET /api/quality/lotes/{id}/contexto` e
  `GET /api/quality/lotes/{id}/fotos/{arquivo}/download`
  (`lote_uc/fila_uc.go`, `repository/lote/fila_pg.go`).
- A prioridade vem de `PrioridadeDoLote`. A necessidade das OFs abertas, menos o
  estoque livre (almoxarifados de disposição fora de
  INSPECAO/REJEICAO/TRANSITO/TERCEIRO), dá `PRODUCAO_PARADA` quando a primeira OF
  já devia ter começado e `PRODUCAO_PRECISA` quando ela é futura.
- O contexto traz: o procedimento e o estado da amostragem (procedimento, item,
  chave); os 10 últimos lotes decididos do item com o fornecedor e o resumo de 12
  meses; as OFs; as fotos da conferência (`conferencia_arquivos` pelo aviso do
  lote); a divergência `QUALITY` com o vínculo ativo de reclamação; as NCs e as
  CAPAs pelas NCs.
- Na tela, **Reclamar do fornecedor** usa `AbrirDaDoca`; a origem vira `INSPECAO`
  sozinha. **Abrir CAPA** usa `capa_uc.Abrir` com a origem `FORNECEDOR` e as NCs do
  lote.
- Teste: `lote_uc/fila_integration_test.go`, com duas empresas.

#### Alertas de falta de material e laudo ausente (migração 583)

- `PRODUCAO_FALTA_MATERIAL_OF_LIBERADA`: linha de material de OF
  `RELEASED/IN_PROGRESS`, dentro do horizonte `thresholds->>'dias'` (padrão 7).
  Falta = pendente − reservas `OF_COMPONENTE` da própria OF − estoque livre. O
  payload traz falta, pendente, quantidade em inspeção e o pedido a caminho. A
  chave de deduplicação é `falta:<id da linha>`.
- `COMPRAS_LAUDO_AUSENTE_RECEBIMENTO`: lote `RECEBIMENTO` aberto, de item com
  `supplies_requires_certificate`, sem laudo `PENDENTE/APROVADO` ligado ao lote ou
  à linha e lote do pedido. A chave de deduplicação é `laudo:<id do lote>`.
- Os dois ficam `ATIVO` na migração 583 e têm teste em
  `notification/falta_material_laudo_integration_test.go`.
- Texto do alerta:
  - quantidade com vírgula decimal (`trim_scale`);
  - nome do item com reserva na descrição técnica do PDM, e em seguida no código.

#### Aprendizado do código do fornecedor pela linha do pedido (VSUP0130)

- Na conciliação da nota, o item reconhecido pela linha do pedido (ramo `PEDIDO`)
  com `SupplierItemCode` marca `LembrarVinculo` e `VinculoAprendido`.
- No aprendizado automático, o `ValidationError` do `upsertVinculo` (código que já
  pertence a outro item) apenas desliga o aprendizado: a nota não é recusada.
- Testes: `TestConciliacao_ItemPeloPedidoAprendeOCodigoDoFornecedor` e
  `TestIntegration_VinculoAprendidoPeloPedidoNaoRecusaANota`.
