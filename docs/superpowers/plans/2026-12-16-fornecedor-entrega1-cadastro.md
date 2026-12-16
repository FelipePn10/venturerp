# Fornecedor — Entrega 1: Cadastro completo (VSUP0500) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Cadastro de fornecedor com o que é usado ou exigido por lei: CNPJ único, situação na Receita e regime, banco/PIX e forma de pagamento, escopo do bloqueio, documentos com validade, histórico de alterações e pendências do cadastro — e a VSUP0500 refeita em abas.

**Architecture:** Evolui `suppliers` (opção A do desenho) por migração nova; tabelas filhas por fornecedor seguem a convenção do pai (`enterprise_id`). Histórico por gatilho no molde do `item_historico` (mig 439). Regras no domínio/use case; handler fino. Frontend no padrão da VCLI0500 (abas + fieldsets).

**Tech Stack:** Go 1.25, chi v5, pgx/sqlc, PostgreSQL 16, golang-migrate; React + TS (Tauri) no `app-venture-ajustes`.

**Spec:** `docs/superpowers/specs/2026-12-16-fornecedor-enterprise-design.md` (seções 5, 10.1, 11)

**Branches:** backend `/home/felipepanosso/GolandProjects/panossoerp-ajustes` e frontend `/home/felipepanosso/Documentos/front/erp/app-venture-ajustes`, ambos em `feat/fornecedor-enterprise` (de origin/main). Nunca tocar a develop. Sem push/PR/release sem o dono pedir.


## Corte por necessidade (decisão do dono, 16/12/2026)

Critério: entra só o que algum fluxo usa ou a lei exige.
Fora: CNAE/abertura (só exibição) · % de retenção no cadastro (a lei define por tipo de serviço; a nota traz o valor; regime basta para a dispensa do Simples) · comprador, moeda, incoterm, pedido mínimo (nenhum fluxo usa) · prazo no fornecedor (já existe por item na VSUP0130) · e-mail do pedido (envio já usa e-mails/contatos) · categoria do bloqueio e ligação com cliente · homologação por categoria (já existe `supplier_homologations`, usada na Entrega 3) · Visão 360 · tela VSUP0510 (vira painel na VSUP0500).
Fica e onde é usado: CNPJ normalizado/único (casamento da nota de entrada) · banco/PIX + forma padrão (remessa CNAB; título da nota sem forma) · situação na Receita (nota de inapto é inidônea — Lei 9.430 art. 82) · regime (dispensa de retenção do Simples — Lei 10.833 art. 30; usado na Entrega 2) · `block_scope` (trava da Entrega 2) · documentos com validade (CND/CNDT/CRF — Lei 8.212 art. 31, Lei 12.440; certificados ISO/IATF) · histórico (troca de conta bancária) · pendências do cadastro.

## Global Constraints

- Migrações novas a partir de `000552` (conferir `ls migrations | tail` na hora; se a main andou, pegar o próximo). Nunca alterar migração aplicada. Toda migração com FK termina com `SELECT instalar_conferencia_de_empresa();`.
- Tabela nova de fornecedor usa `enterprise_id` (convenção do pai `suppliers`) e é filtrada por `tenant.ID(ctx)`.
- Toda tabela nova tem teste de integração com `testutil.DuasEmpresas`: a empresa B não lê, lista, altera nem apaga nada da A, inclusive filhos pelo id.
- Escrita de filho vai por `INSERT ... SELECT ... WHERE EXISTS (fornecedor da empresa)`; nunca confiar só no id.
- Dinheiro/alíquota: `NUMERIC` + `decimal.Decimal`. Nunca float.
- Não editar `internal/infrastructure/database/sqlc/*.go` à mão; rodar `sqlc generate` (há workaround conhecido de `EmployeeLegacy` duplicado em `models.go` — ver memória do projeto).
- Mensagens ao usuário em pt-BR, sem rota/JSON (telas são manual do usuário).
- `tax_regime` usa o mesmo domínio do cliente: `SIMPLES`, `MEI`, `NORMAL`.
- Campos de nicho (`viticola_obligation`, `agriculture_ministry_registration`, `gln_code`, `tracking_platform`) **não são apagados nem renomeados** — só saem da frente na tela.
- Rodar sempre: `gofmt -l`, `go vet ./...`, `go test ./internal/... -short`, e integração com `TEST_DATABASE_URL` apontando para `panossoerp-postgres-test` (:5433) **migrado até a última migração** (hoje está em 508 — migrar antes da Task 1).

## Review Focus

1. CNPJ digitado com máscara × sem máscara (`52.454.668/0001-02` × `52454668000102`) — devem ser o mesmo fornecedor em cadastro, busca, nota de entrada e índice único. (Task 1)
2. Fornecedor de uma empresa acessado pelo id de filho (conta bancária, documento) a partir de outra empresa — deve dar "não encontrado". (Tasks 2, 3)
3. Documento vencido ou sem validade informada — saneamento e alerta tratam "sem validade" como "não vence", nunca como vencido. (Tasks 3, 7)
4. Duas contas bancárias marcadas como padrão — só uma pode ser padrão; marcar outra desmarca a anterior. (Task 2)
5. Título do contas a pagar com `fornecedor_id` = código que coincide com o `id` de outro fornecedor — a remessa tem de pegar o fornecedor pelo código. (Task 6)

---

### Task 0: Banco de teste em dia

- [ ] **Step 1:** Migrar o banco de teste até a última migração da branch.
Run: `cd /home/felipepanosso/GolandProjects/panossoerp-ajustes && migrate -path migrations -database "$TEST_DATABASE_URL" up`
Expected: `version` = última migração do diretório (`docker exec panossoerp-postgres-test psql -U panossoerp_test -d panossoerpdatabase_test -Atc "select version from schema_migrations"`).
- [ ] **Step 2:** Rodar a suíte atual do pacote fornecedor para ter a linha de base.
Run: `go test -tags=integration ./internal/infrastructure/repository/supplier/... ./internal/application/usecase/supplier_uc/...`
Expected: PASS.

### Task 1: Documento normalizado e CNPJ único por empresa

**Files:**
- Create: `migrations/000552_fornecedor_cadastro_enterprise.up.sql` / `.down.sql`
- Modify: `internal/domain/supplier/entity/entity.go` (normalização em `NewSupplier` e no update)
- Modify: `internal/infrastructure/database/queries/supplier.sql` (`GetSupplierByDocument`)
- Modify: `internal/infrastructure/repository/fiscal/fiscal_entry_document_pg.go` (`FindSupplierByDocument`)
- Test: `internal/domain/supplier/entity/documento_test.go`, `internal/infrastructure/repository/supplier/supplier_documento_integration_test.go`

**Interfaces:**
- Produces: `entity.NormalizarDocumento(tipo DocumentType, doc string) string` (CNPJ/CPF → só dígitos; ESTRANGEIRO/ISENTO → `strings.ToUpper(strings.TrimSpace(doc))`).
- Produces: coluna `suppliers.document_digits TEXT GENERATED ALWAYS AS (regexp_replace(document_number, '\D', '', 'g')) STORED`.

Migração (parte 1 de 000552):
- Gerada `document_digits` + índice único parcial `ux_suppliers_documento_ativo ON suppliers(enterprise_id, document_digits) WHERE is_active AND document_type IN ('CNPJ','CPF')`.
- Antes do índice: inativar duplicata ativa **sem nenhum uso** (não referenciada em `purchase_orders`, `fiscal_entries`, `item_preferred_suppliers`, `contas_pagar.fornecedor_id`, `purchase_quotation_suppliers`), mantendo o menor código; `block_reason`/obs: `'inativado na unificação do CNPJ: duplicata do código <menor>'`. Se restar duplicata com uso, `RAISE EXCEPTION` listando empresa/códigos (falha a migração de propósito — produção hoje só tem Tecnofer 16/22, sem uso).

- [ ] **Step 1: Teste de unidade que falha**
```go
func TestNormalizarDocumento(t *testing.T) {
    casos := []struct{ tipo DocumentType; in, want string }{
        {DocumentCNPJ, "52.454.668/0001-02", "52454668000102"},
        {DocumentCPF, "123.456.789-09", "12345678909"},
        {DocumentEstrangeiro, " ext-99 ", "EXT-99"},
    }
    // para cada caso: NormalizarDocumento(c.tipo, c.in) == c.want
}
```
(Usar os nomes reais das constantes de `DocumentType` em `entity.go`.)
- [ ] **Step 2:** `go test ./internal/domain/supplier/entity/ -run TestNormalizarDocumento` → FAIL (indefinido).
- [ ] **Step 3:** Implementar e chamar em `NewSupplier` e no caminho de update: `DocumentNumber` passa a ser gravado normalizado.
- [ ] **Step 4:** `GetSupplierByDocument` compara `document_digits = regexp_replace($1,'\D','','g')` (quando o tipo é CNPJ/CPF) e `FindSupplierByDocument` da nota idem.
- [ ] **Step 5: Teste de integração** `TestIntegration_Supplier_DocumentoComMascaraEhOMesmo`: cria fornecedor com `52.454.668/0001-02` (CNPJ válido de teste gerado por `testutil` ou dígitos válidos), cria outro com `52454668000102` → use case devolve erro de validação "já existe um fornecedor (código N)…"; `GetSupplierByDocument(ctx, "52454668000102")` acha o primeiro; e com `DuasEmpresas` a empresa B consegue cadastrar o mesmo CNPJ.
- [ ] **Step 6: Teste da migração** `TestIntegration_Migracao552_IndiceUnico`: inserir direto duas linhas ativas com mesmo CNPJ na mesma empresa → `23505`.
- [ ] **Step 7:** gofmt/vet/testes → PASS. Commit `feat(fornecedor): CNPJ normalizado e único por empresa`.

### Task 2: Regime, Receita, forma de pagamento, escopo do bloqueio + contas bancárias/PIX

**Files:**
- Modify: `migrations/000552_...up.sql` (colunas), `entity.go`, `request/supplier_dto.go`, `response/supplier_response.go`, `supplier_uc.go`, `response_mapper.go`, `queries/supplier.sql`, repo sqlc, `supplier_handler.go`, `api/api.go`
- Modify: `internal/application/usecase/fiscal_uc/approve_fiscal_entry_uc.go:~579` (forma de pagamento padrão no título)
- Create: `internal/domain/supplier/entity/conta_bancaria.go` + teste
- Test: `entity/conta_bancaria_test.go`, `repository/supplier/supplier_banco_tenant_integration_test.go`

Colunas novas em `suppliers` (só estas):
`tax_regime VARCHAR(10) CHECK IN ('SIMPLES','MEI','NORMAL')`, `registration_status VARCHAR(40)`, `registration_checked_at TIMESTAMPTZ`, `default_payment_method VARCHAR(20) CHECK IN ('BOLETO','PIX','TRANSFERENCIA','DINHEIRO','CARTAO','DEBITO_AUTOMATICO')`, `block_scope VARCHAR(12) NOT NULL DEFAULT 'TUDO' CHECK IN ('PEDIDO','RECEBIMENTO','PAGAMENTO','TUDO')`.

Tabela `supplier_bank_accounts`: `id, enterprise_id NOT NULL, supplier_id NOT NULL FK suppliers ON DELETE CASCADE, bank_code CHAR(3), agency VARCHAR(10), agency_digit VARCHAR(2), account VARCHAR(20), account_digit VARCHAR(2), account_type VARCHAR(10) CHECK IN ('CORRENTE','POUPANCA','PAGAMENTO'), holder_name VARCHAR(200), holder_document VARCHAR(20), pix_key_type VARCHAR(10) CHECK IN ('CNPJ','CPF','EMAIL','TELEFONE','ALEATORIA'), pix_key VARCHAR(140), is_default BOOLEAN NOT NULL DEFAULT FALSE, is_active, created_at, created_by`; CHECK: tem (banco+agência+conta) **ou** PIX; índice único parcial `(supplier_id) WHERE is_default AND is_active`.

**Interfaces:**
- Produces: `entity.NewSupplierBankAccount(in SupplierBankAccountInput) (*SupplierBankAccount, error)` — chave PIX conforme tipo (CNPJ/CPF dígitos com DV, e-mail com `@`, telefone `+55` + 10–11 dígitos, aleatória UUID); conta exige banco 3 dígitos + agência + conta.
- Produces (repo): `AddBankAccount`, `UpdateBankAccount`, `ListBankAccounts(ctx, supplierID)`, `DeactivateBankAccount(ctx, id)`, `GetDefaultBankAccount(ctx, supplierCode int64)`. Marcar padrão desmarca as outras na mesma transação.
- Produces (HTTP): `POST/PUT /api/suppliers/bank-accounts`, `GET /api/suppliers/{code}/bank-accounts`, `DELETE /api/suppliers/bank-accounts/{id}` (inativa).
- Produces: bloqueio passa a receber `scope` (`PATCH /{code}/block` com `{reason, scope}`; padrão `TUDO`). O efeito no fluxo é da Entrega 2.
- Título da nota: parcela sem `FormaPagamento` herda `default_payment_method` do fornecedor da nota.

- [ ] **Step 1:** Testes de unidade `TestNewSupplierBankAccount`: PIX CNPJ com DV errado → erro; e-mail sem `@` → erro; conta sem agência → erro; só PIX válido → ok; `block_scope` inválido → erro.
- [ ] **Step 2:** Rodar → FAIL.
- [ ] **Step 3:** Implementar entidade, migração, queries, repo, use case (mesma checagem de permissão dos demais métodos do `SupplierUseCase`), handler, rotas e a herança da forma de pagamento.
- [ ] **Step 4:** Integração `TestIntegration_SupplierBank_TwoEnterprises`: A cria conta; B não lista, não atualiza nem inativa pelo id; marcar a 2ª como padrão desmarca a 1ª (Review Focus 4).
- [ ] **Step 5:** Teste do título: nota aprovada com parcela sem forma e fornecedor com `PIX` padrão → título com `forma_pagamento = 'PIX'`; parcela com forma informada mantém a dela.
- [ ] **Step 6:** gofmt/vet/testes → PASS. Commit `feat(fornecedor): regime, forma de pagamento, escopo do bloqueio e contas bancárias/PIX`.

### Task 3: Documentos do fornecedor com validade

**Files:**
- Create: `migrations/000553_fornecedor_documentos.up.sql`/`.down.sql`, `internal/domain/supplier/entity/documento.go` + teste
- Modify: repo/uc/handler/rotas do fornecedor

Tabela `supplier_documents`: `id, enterprise_id, supplier_id FK, doc_type VARCHAR(20) CHECK IN ('CND_FEDERAL','CNDT','CRF_FGTS','ISO9001','IATF16949','ISO14001','LICENCA_AMBIENTAL','ALVARA','OUTRO')`, `description`, `number`, `issued_at DATE`, `valid_until DATE NULL`, `arquivo_id BIGINT NULL` com FK `(enterprise_id, arquivo_id) REFERENCES arquivos(enterprise_id, id)`, `is_active`, `created_*`. Parâmetro novo em `supplier_parameters`: `document_alert_days INT NOT NULL DEFAULT 30`.
Homologação: **não** criar tabela; a homologação existente (`supplier_homologations`) continua sendo a fonte.

**Interfaces:**
- Produces: `entity.SituacaoDocumento(validUntil *time.Time, hoje time.Time, diasAviso int) string` → `"SEM_VALIDADE" | "VIGENTE" | "A_VENCER" | "VENCIDO"`.
- Produces (HTTP): `POST/PUT /api/suppliers/documents`, `GET /api/suppliers/{code}/documents`, `DELETE /api/suppliers/documents/{id}` (inativa). Envio do arquivo usa o serviço de arquivos existente (`arquivo_uc`), a tela só manda o `arquivo_id`.

- [ ] **Step 1:** `TestSituacaoDocumento`: nil → `SEM_VALIDADE`; ontem → `VENCIDO`; hoje+10 com aviso 30 → `A_VENCER`; hoje+31 → `VIGENTE`; hoje → `A_VENCER`. Datas com `time.Date` explícito.
- [ ] **Step 2–3:** FAIL → implementar entidade, migração, repo, uc, handler.
- [ ] **Step 4:** Integração `TestIntegration_SupplierDocs_TwoEnterprises` (B não vê/altera/inativa documento de A pelo id; `arquivo_id` de arquivo da empresa B em documento de A → `23503`).
- [ ] **Step 5:** gofmt/vet/testes → PASS. Commit `feat(fornecedor): documentos com validade`.

### Task 4: Histórico de alterações

**Files:**
- Create: `migrations/000554_fornecedor_historico.up.sql`/`.down.sql`
- Modify: `internal/infrastructure/repository/supplier/supplier_repository_sqlc.go` (setar ator/motivo na transação), uc, handler, rotas
- Test: `repository/supplier/supplier_historico_integration_test.go`

Molde: `item_historico` (mig 439). Tabela `supplier_history(id, enterprise_id, supplier_code, evento CHECK IN ('CRIACAO','ALTERACAO','BLOQUEIO','DESBLOQUEIO'), campo, antes JSONB, depois JSONB, motivo, por UUID, ocorrido_em)`, imutável por gatilho; ator em `current_setting('venture.supplier_actor', true)`, motivo em `venture.supplier_reason`. Ignorar `id, updated_at, document_digits, last_sefaz_query, registration_checked_at`. Bloqueio/desbloqueio geram evento próprio com o motivo.
Também registrar alterações de `supplier_bank_accounts` (campo `conta_bancaria:<id>`) — conta de pagamento trocada é o vetor clássico de fraude.

**Interfaces:**
- Produces: `GET /api/suppliers/{code}/history?limit=200` → lista mais recente primeiro.

- [ ] **Step 1:** Integração `TestIntegration_SupplierHistory`: cria (1 `CRIACAO`), altera nome e regime (2 `ALTERACAO` com antes/depois), bloqueia com motivo (`BLOQUEIO`), troca PIX da conta (`ALTERACAO`, campo `conta_bancaria:<id>`); `UPDATE supplier_history` → erro; empresa B lista histórico do código de A → vazio.
- [ ] **Step 2–4:** FAIL → implementar → PASS. Commit `feat(fornecedor): histórico de alterações do cadastro`.

### Task 5: Consulta na Receita grava situação e regime

**Files:**
- Create: `internal/application/usecase/supplier_uc/receita_uc.go` + `receita_uc_test.go` (provider falso)
- Modify: `api/api.go` (injetar o `cnpjProvider` já criado na linha ~467), handler, rota

**Interfaces:**
- Consumes: o mesmo port que `customer_uc` usa do `cnpjProvider` (`WithLifecycle(..., cnpjProvider, ...)`); não criar port novo se o existente servir.
- Produces: `func (uc *SupplierUseCase) AtualizarDaReceita(ctx context.Context, code int64) (*response.SupplierResponse, error)` e `POST /api/suppliers/{code}/receita`.
- Regra: grava `registration_status`, `registration_checked_at`, `tax_regime` (SIMPLES/MEI quando a consulta indicar; senão NORMAL); cria endereço comercial padrão **só se o fornecedor não tiver nenhum**; não sobrescreve razão social nem endereço existente; situação ≠ ATIVA → `avisos` no response ("a nota de fornecedor inapto é inidônea"), sem bloquear.

- [ ] **Step 1:** Testes: ATIVA + Simples grava regime SIMPLES; fornecedor sem endereço ganha endereço; com endereço não muda; BAIXADA/INAPTA → `avisos` contém a situação; CPF → erro de validação "a consulta da Receita é só para CNPJ".
- [ ] **Step 2–4:** FAIL → implementar → PASS. Commit `feat(fornecedor): consulta da Receita grava situação, regime e endereço`.

### Task 6: Remessa de pagamento usa o fornecedor certo e o banco/PIX dele

**Files:**
- Modify: `internal/infrastructure/repository/financial/pagamento_banco_pg.go:34-52` (`sqlTitulos`)
- Test: `internal/infrastructure/repository/financial/pagamento_banco_fornecedor_integration_test.go`

Corrigir `LEFT JOIN suppliers s ON s.id = cp.fornecedor_id` → `s.code = cp.fornecedor_id` (é o **código**, mig 519). Favorecido do título de fornecedor = conta padrão ativa de `supplier_bank_accounts` (banco/agência/conta/PIX), via `LEFT JOIN LATERAL (... ORDER BY is_default DESC, id LIMIT 1)`; folha continua com os dados do funcionário (`COALESCE(pd.x, sb.x, '')`).

- [ ] **Step 1:** Integração (Review Focus 5): dois fornecedores onde o `code` de um = `id` do outro; título com `fornecedor_id` = código do primeiro → título lido traz nome/CNPJ/PIX do primeiro.
- [ ] **Step 2–4:** FAIL → corrigir → PASS. Commit `fix(financeiro): remessa ao banco pega o fornecedor pelo código e a conta dele`.

### Task 7: Pendências do cadastro (backend) + alertas de documento

**Files:**
- Create: `internal/domain/supplier/entity/saneamento.go` (molde `customer/entity/saneamento.go`) + teste
- Modify: repo (`ListSaneamento`), uc (`Saneamento`), handler, rota `GET /api/suppliers/saneamento` (registrada antes de `/{code}`)
- Modify: `internal/infrastructure/repository/notification/repository.go` + migração `000555_fornecedor_alertas.up.sql` (eventos no `notification_event_catalog`)

**Interfaces:**
- Produces: `entity.PendenciasDoFornecedor(f SaneamentoFornecedor, hoje time.Time, diasAviso int) []PendenciaCadastro`, só com pendências que travam ou atrapalham algum fluxo:
  `SEM_ENDERECO` (impressão do pedido), `SEM_EMAIL` (envio do pedido: nem e-mail nem contato com e-mail), `SEM_CONTA_PAGAMENTO` (forma padrão PIX/TRANSFERENCIA sem conta/PIX ativo), `IE_OBRIGATORIA` (contribuinte sem IE), `RECEITA_IRREGULAR` (status ≠ ATIVA), `RECEITA_NAO_CONSULTADA` (nunca ou há mais de 6 meses), `DOCUMENTO_VENCIDO`, `DOCUMENTO_A_VENCER`. Cada uma com `Nivel` (`IMPEDE`/`AVISA`), `Mensagem` e `ComoResolver` em pt-BR de usuário.
- Eventos: `CADASTRO_FORNECEDOR_DOCUMENTO_A_VENCER`, `CADASTRO_FORNECEDOR_DOCUMENTO_VENCIDO` (agregado `FORNECEDOR`, dedup `fornecedor:<code>:<doc_id>:<evento>`).

- [ ] **Step 1:** `TestPendenciasDoFornecedor` em tabela, incluindo documento sem validade → nenhuma pendência de documento (Review Focus 3).
- [ ] **Step 2–3:** FAIL → implementar.
- [ ] **Step 4:** Integração: saneamento da empresa B não lista fornecedor de A; agendador gera 1 outbox para documento a vencer e não duplica na 2ª execução.
- [ ] **Step 5:** PASS. Commit `feat(fornecedor): pendências do cadastro e alerta de documento a vencer`.



### Task 8: Frontend — serviço e VSUP0500 em abas

**Files (frontend):**
- Modify: `src/services/supplierService.ts` (tipos e chamadas das Tasks 2–7)
- Rewrite: `src/components/screens/suprimento/Vsup0500Page.tsx` → casca com lista + cabeçalho + abas; abas em `src/components/screens/suprimento/fornecedor/`: `AbaDados.tsx`, `AbaFiscal.tsx`, `AbaCompras.tsx`, `AbaFinanceiro.tsx`, `AbaEnderecos.tsx`, `AbaContatos.tsx`, `AbaDocumentos.tsx`, `AbaHistorico.tsx`, `PendenciasDoCadastro.tsx` (painel), `ConfiguracoesFornecedor.tsx` (tipos, tipos de contato, parâmetros — modal do botão "Configurações"), `formato.ts` (puro)
- Create: `scripts/test-fornecedor-formato.mjs` + `"test:fornecedor-formato"` no `package.json`

Regras de tela:
- Abas: Dados · Fiscal · Compras · Financeiro · Endereços · Contatos · Documentos · Histórico (as que precisam de código ficam desabilitadas no "Novo", como `precisaCodigo` da VCLI0500).
- Compras: condição de pagamento, frete, tipo, vencimentos/janela de recebimento e vínculo por empresa (pasta Empresas atual).
- Telefones/e-mails soltos aparecem em Contatos como contato "Geral" (rotas antigas continuam).
- "Específicos" (vitícola, M.A., GLN, rastreio): fieldset recolhido na aba Fiscal, aberto sozinho se algum estiver preenchido.
- Cabeçalho: situação, bloqueio (escopo + motivo), situação na Receita e aviso de documento vencendo.
- Botão "Consultar Receita" na aba Fiscal; "Bloquear" pede escopo e motivo.
- Botão "Pendências do cadastro" na barra abre o painel com a lista da empresa agrupada por pendência; clique abre o fornecedor na aba certa.

- [ ] **Step 1:** `test-fornecedor-formato.mjs` falhando: `mascararDocumento('52454668000102','CNPJ') === '52.454.668/0001-02'`; `validarPix('EMAIL','a@b.com') === null`; `validarPix('CNPJ','52454668000103')` devolve mensagem; `rotuloSituacaoDocumento('A_VENCER') === 'Vence em breve'`; `abaDaPendencia('SEM_CONTA_PAGAMENTO') === 'financeiro'`.
- [ ] **Step 2:** `npm run test:fornecedor-formato` → FAIL.
- [ ] **Step 3:** Implementar `formato.ts`, serviço, abas, painel e casca.
- [ ] **Step 4:** `npm run test:fornecedor-formato && npm run lint && npm run build` → PASS.
- [ ] **Step 5:** Verificação visual: API local da branch + banco de teste + Vite; criar fornecedor com CNPJ mascarado, consultar Receita, cadastrar PIX, documento vencendo em 10 dias, bloquear com escopo, abrir pendências. Screenshots com `playwright-cli`. Ver memória `telas-unificadas-ambiente-teste`.
- [ ] **Step 6:** Commit `feat(vsup0500): cadastro de fornecedor em abas, financeiro, documentos, histórico e pendências`.



### Task 9: Documentação e revisão final

- [ ] **Step 1:** Atualizar `HELP_TELAS_ERP.md` (VSUP0500) e a página das telas no venture-help se existir — linguagem de usuário, sem rota/JSON. Atualizar `docs/dev/` do módulo de suprimentos só no que mudou de comportamento (CNPJ único, remessa).
- [ ] **Step 2:** Regressão: `gofmt -l .` vazio; `go vet ./...`; `go test ./... -short`; `TZ=UTC go test -tags=integration -short ./internal/... ./api/...` e `TZ=Asia/Tokyo ...` → PASS. Frontend: `npm run lint && npm run build` e os `test:*` de suprimentos/compras.
- [ ] **Step 3:** Revisão do diff inteiro pelo agente `venture-code-reviewer`; corrigir o que for real.
- [ ] **Step 4:** Commit final; **não** dar push nem abrir PR — apresentar ao dono.

---

## Self-review (feito)
- Cobertura do desenho §5 após o corte: identificação ✔(T1,T5) · financeiro ✔(T2,T6) · bloqueio com escopo ✔(T2; efeito = Entrega 2) · documentos ✔(T3,T7) · histórico ✔(T4) · o que sai da frente ✔(T8) · layout ✔(T8) · pendências (§10.1) ✔(T7,T8).
- Próximas entregas (planos próprios): trava do bloqueio por escopo em pedido/cotação/OS/nota + aviso de retenção indevida a optante do Simples (Entrega 2); IQF/avaliação do recebimento e VSUP0130 (Entrega 3).
