# Cadastros de Apoio e Plataforma — Documentação técnica

Reúne os cadastros estruturais e de plataforma não cobertos pelos docs de Cliente,
Fornecedor e Item: Empresa, Funcionário, Armazém, PDM, Localização geográfica,
Classificação de itens, Configurador (perguntas/restrições), Calendário industrial e
Prioridade de ordens. Versão de negócio em
[`../apresentacao/cadastros.md`](../apresentacao/cadastros.md).

> Convenções: `Authorization: Bearer <JWT>`, papel `ADMIN`/`USER`.

---

## 1. Empresa (`/api/enterprise`)
`POST /create` — cadastro da empresa (CNPJ, inscrições, regime tributário, dados SEFAZ).
`GET /list` — lista todas · `GET /{code}` — busca por código.
Suporta matriz/filiais; vínculo de fornecedores via `/api/suppliers/enterprises`.
Código duplicado no `POST /create` retorna **409 Conflict** (não mais 500).

**Regime tributário travado no primeiro movimento (mig. 548).** O regime decide
tributos de pedido e nota, créditos da entrada, CRT da NF-e, NFS-e, CIAP e
encargos da folha, e quase todos leem o valor atual — trocá-lo recalcularia o
passado com a regra errada. Regras:
- Livre na implantação. `erp_empresa_tem_movimento_fiscal(empresa)` = saída,
  entrada, NFS-e ou CT-e fora de rascunho, folha, provisão ou apuração do CIAP.
- Com movimento, o gatilho `trg_fiscal_configs_regime_travado` recusa a troca
  (P0001 → 422 com a mensagem) por qualquer caminho: VEMP0100, rota antiga da
  VFIS0100 ou SQL. Regravar o mesmo regime passa (compara normalizado).
- `GET /api/enterprise/identificacao` devolve `regime_travado`; a VEMP0100
  bloqueia o seletor e explica.
- Troca real (ex.: saída do Simples na virada do ano) é do suporte, numa
  transação com `SET LOCAL erp.troca_de_regime = 'autorizada'`. Toda troca fica
  em `fiscal_regime_changes` (de/para, se havia movimento, quem, quando).
- Texto antigo da coluna (`lucro_real`, `simples_nacional`) vale como o código:
  `erp_regime_normalizado` no banco, `entity.CodigoDoRegime` na identificação,
  `engine.RegimeDoCadastro` nos tributos. Sem configuração fiscal: Real em todos.

## 2. Funcionário (`/api/employee`)

**Regras de vínculo (revisão final 15/12/2026):**
- **Responsável novo tem de estar ativo**: comprador do pedido de compra,
  técnico da OS, responsável do serviço da máquina e planejador/comprador do
  item recusam funcionário desligado ("está desligado: escolha um funcionário
  ativo"). O que já estava gravado passa mesmo desligado — sai pela passagem de
  pendências do desligamento (18 tipos, `handover_pg.go`), sem travar a edição.
- **Último administrador (mig. 549)**: o gatilho `trg_employees_ultimo_administrador`
  recusa desligar ou inativar o funcionário ligado ao último login ADMIN ativo
  da empresa (com data de saída futura também). Desligar o próprio cadastro já
  era recusado no caso de uso (`naoDesligaASiMesmo`).
- **Ausência só dentro do vínculo**: nada antes da admissão nem além da saída.
  **Férias de 5 a 30 dias corridos por lançamento** (CLT art. 130 e 134 §1º).
- Já valiam: login bloqueado por empresa no desligamento; apontamento, ponto,
  folha e provisão respeitam admissão e saída; aprovação pula gestor desligado.
`POST /create` · `GET /list` · `GET /by-role/{role}` · `GET /{code}` · `PUT /update` · `DELETE /{code}/deactivate`
· `GET /{code}/history` · `GET /me` · `GET /users` · `GET|POST /job-positions` · `PUT|DELETE /job-positions/{id}`.

- `code` 0 (ou ausente) na inclusão = numeração automática (o código é único no banco inteiro).
- Na alteração, campo ausente mantém o valor gravado (clientes antigos não apagam o que não conhecem).
- `roles` (OPERADOR, PLANEJADOR, COMPRADOR, TECNICO, INSPETOR, MANUTENTOR, MOTORISTA, CONFERENTE, com
  `valid_from`/`valid_until`) substitui a lista; sem `roles`, `technical_assistant`/`role` legados ainda
  ligam TECNICO e o papel equivalente. `by-role` só traz ativos com o papel valendo hoje.
- Gestor (`manager_code`), cargo, setor (`department_code`), centro de custo e login (`user_id`, um
  funcionário por login na empresa) são conferidos pela empresa; gestor inativo ou em ciclo é recusado.
- Data de desligamento vencida inativa o funcionário; motivo exige data.
- O limite de crédito do funcionário foi retirado (migração 530).

Dados pessoais e dependentes: `/api/employee-rh/{code}/personal` (GET/PUT) e `/dependents` (GET/POST,
PUT/DELETE `/{id}`). Exigem o módulo de acesso **Recursos humanos** concedido explicitamente no perfil
(ou ADMIN) — usuário sem perfil não herda. CPF é único por empresa; CPF/PIS/CNH com dígito conferido.

Chão de fábrica (migração 531): `PUT /{code}/badge` (crachá, único por empresa) · `PUT /{code}/pin`
(4–8 dígitos, sem sequência nem repetição; bcrypt; vazio apaga; o próprio funcionário pelo login ou
quem edita funcionários) · `GET|PUT /shop-floor/settings` (`require_pin`, `qualification_policy`
NONE/WARN/BLOCK; gravar só ADMIN) · `GET|POST /qualifications`, `PUT|DELETE /qualifications/{id}`
(catálogo com `operation_ids`/`machine_ids` que a exigem) · `GET|POST /{code}/qualifications`,
`DELETE /{code}/qualifications/{id}` (conceder de novo renova; validade vazia = a do catálogo).

- Cinco PINs errados seguidos travam o crachá por 15 min; gravar um PIN novo destrava.
- Com `require_pin`, o PIN é exigido de cada pessoa da equipe, menos do funcionário do próprio login e
  do ADMIN. PIN informado é sempre conferido.
- A habilitação é exigida pela operação (via `route_operations` da etapa) ou pela máquina. WARN grava
  e devolve `warnings`/`qualification_alerts`; BLOCK recusa (422); NONE não confere.
- Apontamento da OF (`operation_id`, `badge`, `pin`, `hours`, `crew[]`), leitura do posto (`badge`,
  `pin`) e avanço de etapa (`employee_id`/`badge`/`pin`/`crew`; sem ninguém, o funcionário do login)
  gravam `production_labor_entries` com o custo-hora da pessoa congelado.
- Custo real de mão de obra: horas × custo-hora de cada pessoa (sem custo-hora, a taxa do centro);
  sem horas por pessoa, continua a taxa do centro de trabalho.

Desligamento assistido (migração 532): `GET /{code}/pendencies` lista o que está EM ABERTO com o
funcionário (subordinados, comprador do item, pedidos e solicitações de compra, requisições ao
almoxarifado, OS, chamados de SAC, OFs como responsável, ordens planejadas, máquinas/serviços de
manutenção, responsável de garantia, níveis de alçada e aprovações por centro de custo pendentes);
`POST /{code}/handover` `{to_code, kinds}` (vazio = todos) passa em uma transação e grava
`employee_handovers`. Quem recebe precisa estar ativo, ter o papel exigido hoje (COMPRADOR, TECNICO,
PLANEJADOR, MANUTENTOR) e login para alçada/aprovação. Histórico não muda de dono.

- Funcionário desligado (data já ocorrida) ou inativo **bloqueia o login ligado a ele nesta empresa**
  — no login, na escolha de empresa e a cada requisição; as outras empresas do usuário seguem.
- Ninguém desliga/inativa o próprio cadastro (trancaria o próprio login).
- EPI e ferramenta em posse entram nas pendências como **só devolução** (`return_only`): aparecem,
  mas não passam para outra pessoa — EPI é pessoal e a ferramenta volta à ferramentaria.

Segurança do trabalho (migração 533, `SafetyUseCase`):

- **EPI (NR-6)**: `epi_items` marca o item do estoque como EPI, com nº do CA (só dígitos), validade do
  CA e prazo de troca em dias. A entrega (`epi_deliveries`) copia o CA do dia, calcula a troca e
  **baixa o estoque** pela mesma `CreateMovementTx` da requisição (`reference_type = 'EPI'`,
  `reference_code` = id da entrega), na mesma transação. CA vencido na data da entrega é recusado.
  A devolução registra motivo (TROCA, DANIFICADO, DESLIGAMENTO, OUTRO) e, se marcada, volta ao
  almoxarifado pelo custo da saída. Entregar/devolver exige a permissão de movimentar estoque.
- **Ferramenta em posse** (`tool_custody`): um número de série ATIVO por vez com um funcionário
  (índice único parcial); devolução fecha a posse. A empresa vem da ferramenta (gatilho
  `erp_confere_posse_ferramenta`).
- **Treinamentos** (`training_courses`, `training_records`): validade em meses no curso; o curso
  ligado a uma habilitação a concede ou renova na mesma transação — um registro mais antigo lançado
  depois não encurta a validade.
- **Matriz de competências**: `department_qualifications` diz o que o setor exige; a matriz cruza os
  ativos do setor com as habilitações exigidas e as que alguém já tem (VALIDA, VENCENDO em 30 dias,
  VENCIDA, FALTA). Na visão de todos os setores, "exigida" é a do setor de cada pessoa.
- "Hoje" (troca vencida, matriz, data padrão) é o `CURRENT_DATE` do banco — o fuso da produção —, não
  o relógio do processo, que pode estar em UTC.
- Alerta `RH_EPI_TROCA_VENCIDA` (migração 534, Central de Alertas, pendência): EPI em uso por
  funcionário ativo com a troca vencida; resolve na devolução ou quando o funcionário sai.

Foto (migração 534): `employee_photos` (bytea, até 256 KB, JPEG/PNG/WebP conferido pelos bytes). A tela
reduz para 256 px antes de enviar. `GET /{code}/photo` devolve a imagem (204 sem foto); `PUT` recebe
a imagem crua no corpo; `DELETE` apaga. Trocar/apagar exige editar funcionário.

### Tela (VFUN0100): lista → ficha

Abre na lista; clicar numa linha abre a FICHA, com cabeçalho (foto, cargo,
setor, vínculo, gestor, situação, funções, login) e as abas Dados gerais,
Acesso e funções, Habilitações e treinamentos, EPI e ferramentas, Dados
pessoais (RH), Histórico e Desligamento. Os catálogos da empresa (cargos,
habilitações, EPIs, treinamentos, matriz de competências) ficam em
**Cadastros de apoio**. O desligamento só se faz (e se desfaz) pela aba
Desligamento; a Situação fica travada enquanto houver data de desligamento.

### Papéis nas telas (`employee_roles`) → telas

Não é permissão nem cargo: a permissão de login fica no Acesso de Usuários
(VADM0200) e vale para quem tem usuário; o papel diz em que lista de escolha a
pessoa aparece (comprador, planejador, inspetor, técnico, operador...), tenha ou
não login. Os papéis contam no desligamento (pendências) e nos efeitos da
ausência. Na ficha o bloco chama "Papéis nas telas" e tem atalho para a VADM0200.

| Função | Onde a tela escolhe por ela |
|---|---|
| COMPRADOR | `purchase_orders.buyer_employee_code` (padrão: o funcionário do login) e comprador do item |
| PLANEJADOR | `items.planner_employee_code` (FK desde a mig. 535, coberta pela conferência de empresa) |
| INSPETOR | `quality_inspection_lots.inspector_employee_id` (mig. 535); preenchido com quem grava os resultados quando vazio; só troca com o lote ABERTO |
| TECNICO / MANUTENTOR / MOTORISTA | ordem de serviço, manutenção, romaneio |
| OPERADOR / CONFERENTE | identificação (crachá/PIN); nenhuma lista filtra por elas |

O comprador do pedido é conferido contra `tenant.ID` no repositório (422 se de
outra empresa). O solicitante da requisição de material é escolhido entre os
funcionários (`requester_employee_code`), com o nome como texto.

### Folha do mês → contas a pagar (VFUN0200, mig. 535)

O sistema NÃO calcula folha: lança o resumo do contador. `payroll_runs`
(uma LANCADA por competência) e `payroll_lines` (LIQUIDO por pessoa; FGTS,
INSS, IRRF e OUTRO como guias). Cada linha vira um título `tipo_documento =
'FOLHA'` em `contas_pagar`, numa transação só:

- líquido: vencimento padrão no 5º dia útil do mês seguinte (sábado conta,
  domingo não; feriados ignorados), centro de custo da pessoa, PIX/banco do
  cadastro na observação;
- guias: dia 20 do mês seguinte (antecipado no fim de semana), rateadas pelos
  centros de custo na proporção dos líquidos (sobra de centavos no maior);
  conta dos encargos, ou a de salários se não informada; sem conta, sem rateio.

Cancelar cancela todos os títulos e libera a competência; recusado (409) se
algum título já tiver pagamento. Permissões: RH (ler/incluir/excluir) e
criar/cancelar contas a pagar.

**Importação dos arquivos do contador (mig. 536).** A leitura é toda no
desktop (`src/utils/leitorFolha.ts`; o pdfjs só carrega ao importar):

- PDF da relação de líquidos: casa a linha pelo CPF (a sugestão devolve
  `cpf`) ou pelo nome completo; o valor é o último da linha; linhas de total
  são ignoradas; nome sem cadastro e valor repetido vão para a conferência.
- PDF de holerites (recibos): cada rótulo de líquido ("Líquido a receber",
  "Valor líquido") vale para a pessoa mais próxima acima dele; recibo com
  "Empregado: NOME" fora do cadastro vai para "não achei". Página de resumo
  (rubricas e totais, sem pessoa) é ignorada.
- PDF de guia (DARF/DCTFWeb, GFD): linha digitável de arrecadação (48
  dígitos, começa com 8) com dígito de cada bloco conferido (módulo 10 ou 11
  pela referência); valor do próprio código (referência 6/8); vencimento ao
  lado de "Vencimento/Pagar até"; FGTS Digital (PIX, sem código) pelo "total
  a recolher". Tipo pela palavra-chave (FGTS → FGTS; DCTFWeb/previdenciária →
  INSS; IRRF/0561/DARF → IRRF).
- Remessa CNAB 240 (`.rem/.ret`, Latin-1 aceito pelo armazenamento):
  segmento A (nome, data, valor) + segmento B (CPF); o nome tem 30 posições,
  então casa pelo começo do nome do cadastro.

Pacote de exemplo para teste: `node scripts/gerar-folha-exemplo.mjs <pasta>`
no desktop (holerites, DARF DCTFWeb, GFD e remessa coerentes entre si).

Nada é lançado sem conferir. No lançamento os arquivos sobem e ficam em
`payroll_run_files` (LIQUIDOS/GUIA/CNAB/OUTRO, FK (empresa, arquivo),
protegidos da varredura por `arquivo_em_uso`); a linha da guia guarda
`barcode` (44–48 dígitos), repetido na observação do título. PDF escaneado
não tem texto: fica anexado e os valores são digitados.

### Revisão do cadastro (mig. 536)

- **Custo-hora** não se digita: `HourlyCostOf` = salário ÷ (jornada semanal ×
  5) para mensalista; o próprio salário para horista; zero sem salário ou
  jornada (a OF então usa a taxa do centro de trabalho). Recalculado ao gravar
  os dados pessoais e ao alterar a jornada. Não inclui encargos. Sai da
  resposta geral e do histórico (é derivado do salário, dado do RH).
- **Participa do orçamento** saiu da tela: não tinha efeito em nenhuma rotina
  (coluna mantida por compatibilidade).
- **Estrangeiro**: `nationality_country`, `birth_country` (FK `countries`),
  `passport`, `rnm`, `arrival_date`; UF natal só para nascido no Brasil (CHECK).
- **EPI**: a entrega não pede almoxarifado. `EpiWarehouse` escolhe o depósito
  de estoque do item, depois o de suprimento, depois o de maior saldo livre
  (fora de inspeção/rejeição); sem saldo, 422. A saída vai ao kardex
  (`reference_type` EPI) e a entrega mostra de onde saiu.
- **Certificado do treinamento**: `training_records.certificate_file_id`;
  PUT/GET `/api/employee/{code}/trainings/{id}/certificate`.
- **Setor**: gatilho `trg_employee_department_users` põe/tira o login do
  funcionário em `enterprise_department_users` quando muda setor, login ou
  situação (avisos ao setor chegam a quem trabalha nele). Setores também na
  VFUN0100 › Cadastros de apoio.
- **Exigências do setor** (antiga matriz de competências): resumo do que falta,
  venceu ou vence em 30 dias; o alerta `RH_HABILITACAO_EXIGIDA_IRREGULAR` abre
  por pessoa × habilitação e se resolve sozinho.
- **Dependentes** são cadastrais (para o contador/eSocial): nenhum cálculo usa.
- **Desligados com pendências**: `GET /api/employee/leavers/pending` (saída nos
  últimos 365 dias ou agendada) alimenta a lista do RH na VFUN0100. A passagem
  ganhou planejador do item, inspetor de lote e motorista de romaneio/carga.
- **Responsável da OF** (`production_orders.employee_id`): escolhido na
  criação da OF (VPRO0900); vazio = planejador do item. Aparece no cabeçalho.
- **Conferente / separador** (mig. 538): `shipments.separator_employee_id` e
  `checker_employee_id`, gravados na separação e na conferência quando
  informados (`{"employee_id": N}`, opcional); funcionário ativo da empresa,
  senão 422 e a etapa inteira volta atrás.

### Ausências, ASO, equipe do posto e encargos (mig. 539)

- **Ausências** (`employee_absences`): férias, atestado, licenças, afastamento
  INSS, acidente, falta, folga, outro (exige observação). Período inclusivo, até
  366 dias, sem sobreposição na mesma pessoa (409). Arquivo opcional (atestado).
  Só o módulo Recursos humanos lê/grava (dado de saúde). Aba "Ausências e ASO"
  da VFUN0100.
- **ASO** (`occupational_exams`, NR-7): tipo, data, próximo exame, resultado
  (apto com restrição exige a restrição), médico/CRM e arquivo. O demissional
  não tem validade. Situação do último exame: em dia, vence em 30 dias,
  vencido. Alerta `RH_ASO_VENCENDO` (resolve com ASO novo ou saída).

### Período aquisitivo de férias e delegação de aprovação (mig. 551)

- **Período aquisitivo**: calculado da admissão por `erp_periodos_aquisitivos(empresa,
  funcionário, até)` — 12 meses cada, prazo para gozo de mais 12, direito pela
  tabela do art. 130 (faltas `FALTA` no período: ≤5→30, ≤14→24, ≤23→18, ≤32→12,
  senão 0) e as partes já lançadas (`employee_absences.acquisition_start`). Sem
  admissão não há período e férias são recusadas.
- **Férias** saem do período informado ou do mais antigo completo com saldo
  (`entity.PeriodForVacation`) e passam por `entity.CheckVacationPart`: só
  depois de completo o período, dentro do saldo, até 3 partes, cada uma de 5+
  dias, uma de 14+ (com direito < 14, de uma vez), sem deixar sobra < 5. A
  conferência roda sob a trava do funcionário (duas gravações não estouram o
  saldo). Parte além do prazo é aceita com aviso de dobra (art. 137).
  Shortcut: art. 133 (perda por afastamento > 6 meses) não é aplicado.
- Situação do período: `EM_AQUISICAO`, `A_GOZAR`, `VENCENDO` (prazo em ≤ 60
  dias), `VENCIDO`, `QUITADO`. Alerta `RH_FERIAS_A_VENCER` (60 dias antes ou
  vencido com saldo; resolve quando o saldo é lançado ou a pessoa sai).
- **Delegação de aprovação** (`aprovacao_delegacoes`): no período, o substituto
  aprova o que o titular aprovaria (`aprovacao.ConferirDelegado`); o evento grava
  `em_nome_de` e `delegacao_id`. Segregação vale para os dois (nem o titular
  "por procuração" nem o substituto aprovam o que pediram ou dois níveis). Não é
  transitiva. O gatilho `erp_confere_delegacao` exige titular e substituto
  (ativo) da empresa e um substituto por vez por titular (trava consultiva).
  USER delega só as próprias aprovações; ADMIN delega por qualquer um; cancela
  o titular, quem criou ou o ADMIN. A ausência pode criar a delegação junto
  (`approval_substitute_code`, `absence_id` com `ON DELETE CASCADE`).
- **Equipe do posto** (`work_center_crews` + `work_center_operators`, por tipo
  de máquina): operadores por máquina e quem opera. Na capacidade POR DIA
  (`machine_capacity.HoursForPlan` com dia — CRP), só contam
  `floor(presentes ÷ por máquina)` máquinas, as de mais horas primeiro;
  presente = ativo, já admitido e sem ausência no dia (`erp_operadores_no_dia`).
  Posto sem equipe ou que não exige operador fica como antes. A capacidade
  constante (dia nulo, APS) não considera ausências. Tela: VMAQ0200 › Centros de
  trabalho › Abrir. Quem não é do RH vê só "Ausente", sem o motivo.
- **Encargos** (`enterprise_labor_charges`, `erp_encargos_folha`): ajuste do RH
  > apurado das folhas LANCADA dos últimos 12 meses fechados
  ((líquidos + guias) ÷ salários − 1; com menos de 12 meses soma a provisão de
  férias/13º, 19,44% sobre o salário carregado) > padrão do regime (Simples
  ≈ 29%, Presumido/Real ≈ 63,39%). O snapshot do custo-hora do apontamento
  (`ShopFloor.Crew`) já sai carregado. Painel na VFUN0200; "Com encargos" na
  aba Dados pessoais.
- **Regime da folha = regime do Cadastro de Empresa** (mig. 546):
  `erp_regime_da_empresa(empresa)` lê `fiscal_configs.regime_tributario`
  ('1'/simples → SIMPLES, '2'/presumido → PRESUMIDO, demais → REAL; sem
  configuração, REAL — o mesmo padrão do motor de tributos, mig. 548). A coluna `regime` de `enterprise_labor_charges` saiu;
  o painel mostra o regime só para leitura, com atalho para a VEMP0100.
- **Ausência bloqueia o apontamento**: `ShopFloor.Crew` traz a ausência do dia;
  `CheckCrew` recusa (422) quem está de férias, licença-maternidade/paternidade,
  afastamento INSS ou acidente, e só avisa em atestado, falta, folga e outro.
- **Efeitos da ausência** (`GET /api/employee-rh/{code}/absences/impact`, RH,
  até 400 dias): por posto, os dias úteis (calendário da máquina ou seg–sex) em
  que `erp_maquina_sem_operador` fica verdadeiro, e as operações abertas do APS
  (`production_sequences`) nessas máquinas e dias, no fuso da empresa. A aba
  Ausências mostra isso ao lançar (e no "Ver") junto com as pendências em nome da
  pessoa, que podem ser passadas a quem cobre (mesma rotina do desligamento).

### Holerite, assinatura do EPI e layout do contador (mig. 545)

- **Holerite por pessoa**: ao importar a folha, `lerPaginas` (front) anota as
  páginas de cada recibo; página com mais de um recibo não é separada (LGPD).
  `payroll_payslips` guarda só as páginas; o PDF da pessoa é cortado na hora
  do download (`export/pdfcorte`, pdfcpu). No lançamento a página é conferida
  contra o número de páginas do PDF (422 se não existir). A leitura entra na trilha LGPD; a
  anonimização apaga o vínculo.
- **Assinatura do EPI**: o funcionário confirma o recebimento com o PIN do
  crachá (`ShopFloor.VerifyPIN`, mesma trava por erro). `signature_code` =
  sha256 da entrega + momento; a ficha NR-6 imprime o código.
- **Layout do contador**: `enterprise_accountant_layouts` (separador, horas
  decimal/hh:mm, cabeçalho, verbas de HE, desconto e falta) e a matrícula em
  `employee_personal_data.payroll_registration`. O arquivo só traz o que venceu
  no banco (HE a pagar, horas a descontar) e as faltas. O layout exato de cada
  sistema (Domínio, Questor…) é confirmado com o escritório.

### LGPD do funcionário (mig. 544)

- **Leitura registrada**: o middleware `Audit` grava, além das alterações, todo
  GET em `/api/employee-rh/*`, com `audit_log.subject_employee_code` (o `{code}`
  da rota). Listagens com todos (folha, provisão, banco de horas) ficam sem
  titular e entram no relatório de cada pessoa a partir da admissão.
- **Relatório do titular** (art. 18): toda tabela com FK para `employees.id`
  (descoberta pelo catálogo do Postgres). Tabelas da pessoa saem inteiras, sem
  colunas `*_hash`/senha/token; nas operacionais sai só a contagem (trazem dado
  de terceiros). Foto fica de fora.
- **Anonimização** (art. 16): só ex-funcionário depois da guarda — 5 anos do
  desligamento, 20 com exame ocupacional (NR-7). Apaga dados pessoais,
  dependentes, contatos, foto, ausências, ASO e o anexo dos treinamentos (a
  varredura de órfãos tira os arquivos do disco); o nome vira
  `EX-FUNCIONÁRIO <código>`; folha, ponto e produção ficam pelo código.
- **Tela no servidor**: `telasPorRota` (middleware) liga as rotas do RH a
  VFUN0100/0200/0300. Perfil restrito com alguma dessas telas escolhida só usa
  as rotas delas. No front, `PERMISSAO_DA_TELA`/`TELA_LIMITA` alinham o menu.
- **Ausência em mês de ponto fechado** com a pessoa é recusada (inclusão e
  exclusão) até reabrir o fechamento.

### Documentos impressos do RH

`documentos.RH` (pacote `export/documentos`, timbre da empresa pelo módulo de
impressão): espelho de ponto do mês com campo de assinatura
(`GET /api/employee-rh/ponto/month/{code}/pdf?month=AAAA-MM`, botão "Imprimir
espelho (PDF)" na VFUN0300) e relatório do titular da LGPD em PDF
(`GET /api/employee-rh/{code}/lgpd/report/pdf`, aba LGPD). Ids, empresa e trilha
técnica não saem no PDF; o JSON continua para portabilidade.

### Ponto e banco de horas (mig. 543)

VFUN0300. Regras puras em `internal/domain/employee/ponto` (leitura do AFD,
apuração diária, banco com validade); gravação em
`repository/employee/ponto_pg.go`; caso de uso `employee/ponto_uc.go`.

- **AFD**: Portaria 671 (tipos 3 e 7, CPF, com fuso) e 1510 (tipo 3, PIS, hora
  local). Pessoa pelo CPF/PIS do cadastro da empresa; o cabeçalho com CNPJ de
  outra raiz é recusado. O AFD é acumulado: a batida do relógio é única por
  pessoa e horário (`uq_time_punches_afd`) e o mesmo arquivo (sha-256) não entra
  duas vezes. Batida em mês fechado não entra.
- **Marcação do relógio nunca se apaga**: tratar = desconsiderar ou incluir
  (MANUAL), sempre com motivo; o espelho mostra as duas.
- **Jornada** = ciclo de minutos por dia a partir de uma âncora (semana, 12x36,
  sábado meio período). Sem jornada: horas semanais ÷ 5 (seg–sex).
- **Apuração**: a jornada é agrupada pela batida (fecha com saída par + 6 h sem
  batida, e nunca passa de 16 h da primeira): o turno que vira a meia-noite fica
  no dia em que começou. Tolerância até 10 min/dia (art. 58 §1º). Feriado do
  calendário industrial (o "Fim de semana" é da jornada) e ausências da ficha
  abonam o dia; FOLGA desconta do banco; FALTA vai para a folha. Dia de trabalho
  sem marcação ou com marcação ímpar fica **pendente** (saldo 0 até tratar).
  Avisos: intervalo < 1 h (art. 71), interjornada < 11 h (art. 66), > 2 h extras
  (art. 59).
- **Banco**: compensação FIFO; o lote que passa da validade (6 ou 12 meses) vence
  — crédito vira hora extra a pagar, débito vira desconto. Começa em
  `start_date` ou no mês da primeira marcação.
- **Fechamento**: só mês terminado e sem pendência; grava o resumo por pessoa e
  trava tratamento e importação no mês; reabre só o último. CSV para o contador.

### Provisão de férias e 13º (mig. 541)

Mensal, na VFUN0200 (módulo RH). Entra quem tem vínculo CLT, aprendiz ou
temporário, salário no cadastro (horista = salário-hora × jornada semanal × 5)
e 15 dias ou mais de vínculo no mês. Por pessoa: férias = salário ÷ 12 × 4/3 e
13º = salário ÷ 12, os dois acrescidos dos encargos patronais do regime
(regime do Cadastro de Empresa, guardado na provisão: Simples 8% de FGTS; demais 36,8%). Lança
D despesa (com o centro de custo da pessoa) / C provisão no último dia do mês,
origem `PROVISAO_FOLHA`; uma provisão ativa por mês (índice parcial), estorno
com `PROVISAO_FOLHA_EST`.

A folha lançada informa quanto pagou de férias e 13º (`payroll_runs.vacation_paid`
/ `thirteenth_paid`, do resumo do contador): baixa D provisão / C despesa
rateada pelos líquidos de cada centro (`BAIXA_PROV_FOLHA`); cancelar a folha
estorna a baixa. As quatro contas ficam em `accounting_posting_params` e são
exigidas (422) para provisionar ou para lançar folha com férias/13º pagos.

## 3. PDM (`/api/pdm`)
Grupos/famílias e modificadores de descrição — base da descrição técnica padronizada
e da máscara do item.

| Recurso | Rotas |
|---|---|
| Grupos | `POST /create-group` · `GET /groups` · `GET /groups/{code}` · `PUT /groups/{code}` |
| Modificadores | `POST /create-modifier` · `GET /modifiers` · `GET /modifiers/{id}` · `PUT /modifiers/{id}` |

Corpo do `PUT /groups/{code}`: `{ "description": "...", "enterprise_id": 1 }`.
Corpo do `PUT /modifiers/{id}`: `{ "description": "..." }`.

## 4. Armazém (`/api/warehouse`)
`POST /create`. Tipos em enum `WarehouseType` (linha de produção/normal). Localização
física de estoque e seus tipos: enum `LocationType` (interno/externo/inspeção/rejeição/
reserva/trânsito/especial).

## 5. Localização geográfica (`/api/location`)
Base para endereços e regras fiscais (UF origem/destino → ICMS).

| Recurso | Rotas |
|---|---|
| Países | `POST /countries` · `PUT /countries` · `GET /countries` · `GET /countries/{sigla}` · `GET /countries/{sigla}/ufs` |
| UFs | `POST /ufs` · `PUT /ufs` · `GET /ufs` · `GET /ufs/{sigla}` |

## 6. Classificação de itens (`/api/items/classifications`)
Árvore de categorias por máscara de classificação.

| Recurso | Rotas |
|---|---|
| Máscaras | `POST/PUT/GET /masks`, `GET /masks/{code}`, `GET /masks/{maskID}/items` |
| Classificações | `POST /`, `PUT /`, `GET /{maskCode}/{code}`, `GET /{parentID}/children` |

## 7. Configurador

### Perguntas e opções (`/api/questions`)
`POST /create`, `GET /` (busca por nome); opções: `POST /options/create`,
`GET /options/{questionID}`; associação a itens: `POST /associate`, `GET /associate`,
`GET /associate/item/{itemCode}`.

### Restrições (`/api/restriction`) e motivos (`/api/restriction-reason`)
Regras que bloqueiam combinações inválidas, com avaliação ativa.

| Recurso | Rotas |
|---|---|
| Restrição | `POST /create`, `GET /list`, `GET /{code}`, `GET /item/{itemCode}`, `GET /customer/{customerCode}`, `POST /evaluate`, `PUT /{code}`, `PATCH /{code}/deactivate` |
| Motivo | `POST /create`, `GET /list`, `GET /{code}`, `PUT /{code}`, `DELETE /{code}` |

## 8. Calendário industrial (`/api/industrial-calendar`)
Dias úteis/não úteis da fábrica, consumidos pelo planejamento.

`POST /create` (dia) · `GET /month/{year}/{month}` · `GET /workdays/{year}/{month}`.

## 9. Prioridade de ordens (`/api/order-priority`)
Níveis de prioridade usados pelo APS no sequenciamento.

`POST /create` · `GET /list` · `GET /find/{value}`.
