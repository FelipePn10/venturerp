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
   (`suppliers.document_digits`, coluna gerada: dígitos e letras maiúsculas, já
   pronta para o CNPJ alfanumérico da IN RFB 2.229/2024 — a validação do CNPJ com
   letras, compartilhada pelo sistema, ainda não o aceita) entre os fornecedores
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
   `TUDO`/`RECEBIMENTO` impedem aprovar a nota de entrada; `TUDO`/`PAGAMENTO`
   deixam o título fora da remessa ao banco ("fornecedor bloqueado para
   pagamento"). `PEDIDO` (pedido, cotação, OS de terceiros) é a Entrega 2 — até
   lá a tela não oferece essa abrangência.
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

A data base segue o parâmetro **10 – Data base padrão para vencimentos**
(`EMISSAO` / `ENTRADA` / `DIGITACAO`). A condição de pagamento define o número de
parcelas e a diferença de dias. O tipo de pagamento (`SEMANAL` / `MENSAL`) e o
arredondamento (`POSTERGA`, `ANTECIPA`, `UTIL`, `FIXO`) ajustam as datas para dias
úteis. `subsequent_month = true` adiciona um mês às parcelas.

---

## 3. Cadastros de apoio

- **Tipos de Fornecedor** (`supplier_types`): código, descrição e `kind`
  (`NORMAL` / `TRANSPORTADORA` / `TRANSP_REDESP` / `REDESPACHO`). O `kind` controla a
  obrigatoriedade da Inscrição Estadual.
- **Tipos de Contato** (`supplier_contact_types`): código + descrição.

---

## 4. Parâmetros de Fornecedores (`supplier_parameters`, 1 por empresa)

| # | Coluna | Descrição |
| --- | --- | --- |
| 1 | `default_financial_account` | Conta financeira default. |
| 2 | `unique_item_code_per_supplier` | Código do item único por fornecedor. |
| 3 | `requires_financial_account` | Obriga conta financeira no cadastro. |
| 4 | `purchase_supplier_type_id` | Tipo de fornecedor para comprar. |
| 5 | `copy_obs_to_purchase_order` | Leva observação para o pedido de compra. |
| 6 | `copy_obs_to_entry_invoice` | Leva observação para a NF de entrada. |
| 7 | `homologation_default` | Indicador de homologação default. |
| 8 | `use_stock_uom` | Usa a UM de estoque no cadastro. |
| 9 | `generic_supplier_code` | Fornecedor genérico usado na NFe. |
| 10 | `default_due_base_date` | Data base padrão para vencimentos. |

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
