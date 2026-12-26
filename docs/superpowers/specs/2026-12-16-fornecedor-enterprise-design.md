# Fornecedor nível enterprise — cadastro, uso correto, IQF e avaliação do recebimento

Data: 16/12/2026 · Worktree: `panossoerp-ajustes` (backend) + `app-venture-ajustes` (frontend)
Telas: VSUP0500 (Cadastro de Fornecedor), VSUP0130 (Fonte de suprimento item × fornecedor), VAVF0300 (Avaliação de Fornecedores)

## 1. Intenção

Visão de produto do dono: entregar ao usuário o cadastro e a gestão de fornecedor mais completos
e bem-feitos possível — nível SAP/TOTVS/Oracle, e melhor que eles onde der. Sem cliente
pressionando prazo; qualidade acima de velocidade.

Quatro entregas, nesta ordem, cada uma publicável sozinha:

1. **Cadastro completo** (VSUP0500) — o que falta entra, o que é de nicho sai da frente.
2. **Uso correto do fornecedor** — só onde hoje deveria usar e não usa, ou usa errado.
3. **IQF + avaliação de cada recebimento** — índice calculado de fatos, explicável, com efeito.
4. **Layout** da VSUP0500 e da VSUP0130 (feito junto com 1 e 3, não depois).

## 2. Como está hoje (levantado em 16/12/2026)

### Cadastro
- `suppliers` (mig 135) + pastas Dados, Endereço, Telefones, E-mails, Vencimentos, Contatos,
  Empresas; modo "apoio" na mesma tela com tipos, tipos de contato e parâmetros. É a FCLI0103 do Focco.
- `suppliers.code` é único no banco; `enterprise_id` desde a mig 340; condição de pagamento por
  empresa na 523. Bloqueio: `blocked` + `block_reason`. Homologado: só um booleano.
- **CNPJ não é único** (índice simples em `document_number`) — dá para cadastrar o mesmo fornecedor duas vezes.
- Faltam: dados bancários/PIX, regime tributário e retenções na fonte, CNAE, situação na Receita
  com data, documentos com validade, homologação por categoria, comprador responsável,
  prazo de entrega padrão, moeda/incoterm, histórico de alterações.
- De nicho na tela principal: obrigação vitícola, Registro M.A., plataforma de rastreio (é dado de
  transportadora, que tem cadastro próprio desde a mig 367), GLN.

### Uso pelo resto do sistema
- A mig 403 já impede código de fornecedor **de outra empresa** em colunas `supplier_code`. Não
  impede código **inexistente**, e não olha colunas de outro nome (`fornecedor_id`, `supplier_id`).
- Achados concretos:
  - **Pedido de compra recusa fornecedor inativo, mas aceita bloqueado** (`purchase_order_uc/fornecedor.go:38`). Cotação só confere existência. O bloqueio do cadastro hoje só pesa na nota de entrada.
  - `contas_pagar.fornecedor_id` (é o *código*, mig 519) sem FK e com `fornecedor_cnpj` em texto ao lado.
  - Texto solto onde deveria ser referência: `quality_inspection_lots.nota_fornecedor`,
    `receiving_inspection_orders.supplier_note`, `item_preferred_suppliers.supplier_description/supplier_uf` (cópia que envelhece).
  - `operations.supplier_id` / `route_operations.supplier_id` (terceirização no roteiro) — conferir se é id ou código.
- Triagem completa é a primeira tarefa da entrega 2 (método na seção 6).

### IQF hoje (VAVF0300, `procurement_governance_uc.go`)
- Tabelas `supplier_scorecard_snapshots`, `supplier_homologations`; limites 80/60.
- Defeitos:
  1. Entrega usa `purchase_order_items.updated_at` como data de recebimento — qualquer edição da linha conta como entrega.
  2. Denominador da entrega é o nº de **lotes de inspeção**; numerador é nº de **linhas de pedido atrasadas** — bases diferentes, nota sem sentido (pode ficar negativa → 0).
  3. Comercial e atendimento fixos em 100.
  4. Pesos não configuráveis.
  5. `receiving_divergences.affects_supplier_score` existe e não entra no cálculo.
  6. Homologação/classificação não tem efeito em compra nenhuma.

## 3. Referências (pesquisa)

| ERP | O que faz bem | Onde é fraco |
|---|---|---|
| SAP S/4HANA (Supplier Evaluation) | Critérios principais Preço, Qualidade, Entrega, Serviço, Verificação de fatura, Sustentabilidade; subcritérios automáticos: nível/histórico de preço, lote de inspeção de entrada, nota Q2 (reclamação), auditoria, pontualidade, confiabilidade de quantidade, cumprimento de instrução de embarque; pesos por chave; escala 1–100 comum | Configuração pesada (customizing), sem explicação para o usuário de "por que caiu"; avaliação roda em lote |
| Senior X (Qualificação de fornecedores) | Avaliação automática por NF-e recebida, dimensões com pesos somando 100, IQF 0–100, Aprovado/Restrito/Bloqueado, tendência e painel | IQF é média simples (sem peso por valor/recência); classificação **não bloqueia nada**; fórmula das respostas não documentada |
| TOTVS Protheus | Índices IQF configuráveis; fator do sistema de garantia da qualidade do fornecedor (IQS) multiplica o IQF | Telas antigas, cálculo por rotina batch |
| Oracle Fusion (Supplier Qualification) | Iniciativas de qualificação com questionário e validade; homologação por categoria/área | Avaliação de desempenho separada da qualificação, sem ligação ao recebimento |
| Omie | Banco/PIX do cadastro preenchem o contas a pagar sozinhos | Sem avaliação de fornecedor |
| Focco | Base do nosso cadastro atual | Documentação não pública |

Fontes: learning.sap.com (Purchasing in SAP S/4HANA — Evaluating Suppliers), documentacao.senior.com.br
(qualificacao-fornecedores: visão geral, parâmetros, painel), tdn-homolog.totvs.com (IQS factors),
oracle.com (Supplier Qualification Management datasheet), ajuda.omie.com.br/articles/8309196.

### Onde vamos ser melhores
1. **Cada recebimento avaliado e explicado**: o usuário vê "perdeu 12 pontos: 3 dias de atraso na NF 4512, 2 % a menos" com link para a nota/pedido. Nenhum dos acima explica.
2. **Classificação com efeito real e graduado** (Senior não bloqueia; SAP exige configuração).
3. **IQF ponderado por valor e recência**, não média simples; mínimo de recebimentos para valer.
4. **Homologação por categoria com documentos que vencem** e aviso antes do vencimento — cadastro, qualidade e compras na mesma tela.
5. **Sem customizing**: pesos e limites com padrão pronto, editáveis por empresa numa aba.

## 4. Abordagem escolhida

Consideradas: (A) evoluir o cadastro atual; (B) parceiro de negócio único estilo SAP BP;
(C) reescrever o módulo. **Escolhida A pelo dono** (16/12/2026). B mexe em vendas, fiscal,
financeiro e portal com migração de dados em produção, ganho pequeno; C refaria o que já funciona.
O vínculo cliente↔fornecedor de mesmo CNPJ é feito por ligação, não por fusão.

## 5. Entrega 1 — Cadastro completo (VSUP0500)

> **Corte do dono (16/12/2026):** entra só o que algum fluxo usa ou a lei exige. O corte item a item está no plano `docs/superpowers/plans/2026-12-16-fornecedor-entrega1-cadastro.md` e prevalece sobre a lista abaixo (saíram CNAE/abertura, % de retenção, comprador, prazo, moeda/incoterm, pedido mínimo, e-mail do pedido, categoria do bloqueio, ligação com cliente, homologação por categoria, Visão 360 e a tela VSUP0510).

### Dados novos (migrações novas, nunca alterar as aplicadas)
- **Identificação**: CNPJ/CPF **único por empresa** entre ativos (índice parcial; antes, relatório de duplicados e saneamento — ver riscos). CNAE principal, regime tributário (Simples, Presumido, Real, MEI), data de abertura, situação na Receita + data da consulta (reaproveitar consulta CNPJ que já existe para cliente).
- **Financeiro** (nova aba): contas bancárias (banco, agência, conta, tipo, titular, CPF/CNPJ do titular, padrão) e chave PIX (tipo + chave); forma de pagamento padrão. O contas a pagar gerado pela nota passa a sugerir a conta/PIX padrão.
- **Retenções**: flags e alíquotas padrão de IRRF, INSS, ISS, PIS/COFINS/CSLL (serviço), optante do Simples (dispensa retenção) — lidas pela entrada de nota de serviço, que já trata retenção.
- **Compras**: comprador responsável (usuário), prazo de entrega padrão (dias), moeda, incoterm, pedido mínimo, e-mail para envio do pedido.
- **Qualidade/Homologação**: categorias homologadas (grupo de item/família) com status e validade; documentos (tipo, número, emissão, validade, anexo — reaproveitar documentos e anexos v1.19.23), aviso N dias antes de vencer.
- **Ligação com cliente** de mesmo CNPJ (somente referência).
- **Histórico de alterações**: quem mudou o quê e quando (campo antigo → novo), padrão de auditoria já usado no projeto se existir; senão tabela própria.
- **Bloqueio com motivo tipificado**: qualidade, financeiro, fiscal, cadastral, outros; e escopo (bloqueia pedido, recebimento, pagamento).

### O que sai da frente
Vitícola, Registro M.A., GLN e plataforma de rastreio vão para uma seção recolhida "Específicos",
visível só se preenchida ou se o usuário abrir. Nenhum dado é apagado.
Os cadastros de apoio (tipos, tipos de contato, parâmetros) continuam acessíveis, mas por botão
"Configurações" na barra, não como modo concorrente da tela.

### Layout (padrão da VCLI0500, que já foi modernizada)
```
┌ VSUP0500 Cadastro de Fornecedor ─────────────── [Novo][Salvar][Bloquear][⚙ Configurações][Exportar] ┐
│ Lista (busca CNPJ/nome/código, filtro situação/classe IQF) │ Cabeçalho: 1042 · AÇOS SUL LTDA         │
│ 1042 Aços Sul         A ● Ativo                            │ CNPJ 12.345.678/0001-90 · Ativo · IQF 87 A │
│ 1043 Tintas Lima      C ● Bloqueado (qualidade)            │ ⚠ 1 documento vence em 12 dias            │
│ ...                                                         ├─────────────────────────────────────────┤
│                                                             │ Dados│Fiscal│Compras│Financeiro│Endereços│
│                                                             │ Contatos│Qualidade│Visão 360            │
│                                                             │ (formulário em fieldsets da aba)        │
└─────────────────────────────────────────────────────────────┴─────────────────────────────────────────┘
```
- **Visão 360**: pedidos abertos, compras 12 meses, títulos em aberto, último recebimento, IQF e tendência, itens que fornece (atalho VSUP0130).
- Telefones/e-mails soltos viram parte de Contatos (telefone/e-mail geral = contato "Geral").
- Vencimentos/janela de recebimento vão para a aba Compras.

## 6. Entrega 2 — Uso correto do fornecedor

**Método** (primeira tarefa): para cada coluna que guarda fornecedor (lista na seção 2, ~30),
classificar em: OK · falta existência · falta bloqueio · texto que deveria ser referência ·
não precisa. Só as quatro primeiras categorias geram trabalho. Resultado registrado no próprio doc.

Já sabido que entra:
1. **Bloqueio vale em todo o fluxo de compra**: pedido, cotação, liberação de OS de terceiro e aprovação de nota conferem `blocked` conforme o escopo do bloqueio; mensagem diz o motivo e onde desbloquear. Regra no use case, não no handler; reforço por gatilho onde o projeto já usa gatilho (fonte de suprimento).
2. **Existência**: colunas de fornecedor sem FK que recebem digitação ganham FK `NOT VALID` + validação após saneamento, mantendo a conferência de empresa da 403.
3. **Contas a pagar**: `fornecedor_id` referenciando o cadastro; CNPJ passa a vir do cadastro (coluna mantida por compatibilidade e preenchida pelo gatilho/insert).
4. **Textos soltos** (`nota_fornecedor`, `supplier_note`, cópias de descrição/UF) — referência à nota de entrada/fornecedor; descrição lida por junção.

## 7. Entrega 3 — Avaliação do recebimento e IQF

### Avaliação por recebimento (fato, automática)
Uma avaliação por **recebimento** (recebimento físico de linha de pedido e/ou nota de entrada
aprovada — o construtor define a chave exata para não contar duas vezes), gravada com os
números que originaram cada nota:

| Critério | Fonte | Cálculo padrão |
|---|---|---|
| Pontualidade | data real do recebimento (movimento de estoque/aprovação) × data prometida da linha | 100 na janela (−N/+M dias, configurável); perde pontos por dia fora, com piso |
| Quantidade | recebido × pedido, tolerância do item/fornecedor (já existe `purchase_order_tolerances`) | 100 dentro da tolerância; proporcional à divergência fora |
| Qualidade | decisão do lote de inspeção (`quality_lot_decisions`, `afeta_iqf`) | % aceito; recusa por amostragem = 0; sem inspeção = não avaliado (não 100) |
| Preço | preço da nota × preço do pedido | 100 se igual/menor; perde por % acima |
| Documentação | divergências de recebimento (`receiving_divergences` que afetam a nota), XML × pedido, laudo/certificado exigido e ausente | 100 menos penalidade por divergência |
| Atendimento (manual opcional) | checklist rápido no recebimento: embalagem, identificação, agendamento | só entra se respondido |

- Critério sem dado não entra na média daquele recebimento (redistribui o peso) — corrige o "100 por falta de dado".
- Não conformidade/CAPA posterior (`quality_capas.supplier_code`) aplica penalidade ao período.
- Toda nota é reprodutível: a avaliação guarda as entradas do cálculo.

### IQF
- Janela móvel (padrão 12 meses), **ponderado pelo valor** do recebimento e com **mais peso para os recentes** (padrão: meses mais novos pesam mais, decaimento configurável).
- Pesos por critério por empresa (padrão: Qualidade 40, Pontualidade 30, Quantidade 10, Preço 10, Documentação 10; Atendimento quando usado tira proporcionalmente). Pesos somam 100.
- Mínimo de recebimentos (padrão 3) para o IQF valer; abaixo, "Em avaliação".
- Classes: **A ≥ 85 Aprovado · B ≥ 70 Aprovado com ressalva · C ≥ 50 Restrito · D < 50 Bloqueado para novos pedidos** (limites editáveis).
- Efeitos: B → aviso ao comprador no pedido; C → pedido exige aprovação (usa a alçada existente) e entra em plano de ação; D → bloqueio de novos pedidos (escopo "pedido"), desbloqueio só com justificativa registrada. Efeitos ligáveis por empresa.
- *Decisão do construtor (Claude):* padrão de publicação = aviso (B) e aprovação (C) **ligados**; bloqueio automático da classe D **desligado** até a empresa ter 3 meses de avaliações reais — o histórico atual tem datas de recebimento erradas (defeito 1) e bloquearia fornecedor por dado ruim.
- *Decisão do construtor (Claude):* "um recebimento" = cada entrada física de linha de pedido; a nota de entrada só complementa preço e documentação daquele recebimento (evita contar duas vezes). Recebimento sem pedido (nota avulsa) avalia só qualidade, preço da nota e documentação.
- Recalcula a cada recebimento avaliado e diariamente (para a janela andar); grava foto mensal (`supplier_scorecard_snapshots` reaproveitada ou substituída) para tendência.
- Ajuste manual: permitido com motivo e autor, auditado, e **não some** no recálculo (diferente do SAP).

### VAVF0300 e visão no cadastro
- Painel: ranking, classe, tendência, filtros; detalhe com evolução mensal, nota por critério e a
  lista de recebimentos com "por que perdeu pontos" e link para nota/pedido/lote.
- Relatório/PDF do desempenho para enviar ao fornecedor (motor pdfkit já existente).

## 8. VSUP0130 — layout
Hoje: escolhe item → lista de vínculos → formulário. Proposta:
```
┌ VSUP0130 Fonte de Suprimento ──── [Item ▾ 10045 CHAPA 3MM] ou [Fornecedor ▾] ── [Novo vínculo] ┐
│ Fornecedor        Rank Cota Situação  IQF  Prazo  Últ. preço  Vigência         │ Detalhe do vínculo │
│ 1042 Aços Sul      1   70%  Vigente   87A  10d    12,40       01/01–31/12      │ (form + laudos +   │
│ 1050 Metal Norte   2   30%  Vigente   72B  15d    12,95       —                │  histórico bloqueio)│
│ 1043 Tintas Lima   3    —   Bloqueado 41D  —      —           —                │                    │
└─────────────────────────────────────────────────────────────────────────────────┴────────────────────┘
```
- Pesquisa nos dois sentidos (por item ou por fornecedor).
- IQF/classe e prazo vindos do cadastro na grade; cota somando 100 % com aviso.
- Remove a duplicidade do código do fornecedor (pendência P4 de `.ai/tasks/suprimentos.md`).

## 9. Metas, não-metas e anti-metas
- **Metas**: as 4 entregas; isolamento por empresa com teste de duas empresas (`testutil.DuasEmpresas`) em toda tabela nova; documentação de tela (HELP/venture-help) atualizada no que mudar.
- **Não-metas**: parceiro de negócio único; portal do fornecedor; questionário/auditoria de qualificação inicial (estilo Oracle) — fica como evolução futura; EDI.
- **Anti-metas** (seria fracasso mesmo funcionando): bloquear compras de clientes em produção na publicação por causa de dado antigo; IQF que o comprador não consegue explicar; apagar campo que algum cliente usa.

## 10. Restrições
- Migrações novas (última no worktree: 000551; conferir na hora). FK nova chama `instalar_conferencia_de_empresa()`.
- Nada de float em dinheiro/quantidade (nota/IQF são percentuais — float aceito como no código atual, decimal preferível nas tabelas).
- sqlc: não editar gerado.
- Publicação gradual: travas novas (bloqueio no pedido, CNPJ único, classe D) entram com parâmetro por empresa e relatório de impacto antes de ligar, como foi feito na fonte de suprimento (v1.19.7).

## 10.1 Impacto medido em produção (16/12/2026, sessão somente leitura, v1.19.36)

| Base | Fornecedores | CNPJ duplicado (ativos) | Bloqueado c/ pedido aberto | Código órfão | Recebimentos de pedido | Contas a pagar sem fornecedor |
|---|---|---|---|---|---|---|
| Tecnofer | 27 | 1 (códigos 16 e 22: a própria Tecnofer, sem uso) | 0 | 0 | 0 | 0 |
| Usimac | 152 | 0 | 0 | 0 | 0 | 0 |
| Líder Aço | 341 | 0 | 0 | 0 | 0 | 341 (migrados do sistema anterior em 08/12) |
| Truckparts | 0 | — | — | — | — | — |

Conclusões:
- Campos de nicho (vitícola, M.A., GLN, rastreio): **0 uso** em todas as bases — podem ir para "Específicos" sem risco.
- CNPJ único: só 1 duplicata, sem movimento → inativar o código 22 da Tecnofer (com aviso ao dono) antes do índice.
- Travar bloqueado no pedido: impacto zero hoje.
- **Nenhuma base tem recebimento de pedido ainda**: o IQF nasce do zero, sem histórico ruim a herdar; o defeito da data de recebimento não contamina nada.
- Cadastro pobre: Usimac 152/152 sem endereço, contato e e-mail; Líder Aço 341/341 sem contato → a tela precisa de um "saneamento do cadastro" (como a VCLI0510 do cliente) e a consulta CNPJ preenchendo endereço.
- Líder Aço: 341 títulos migrados sem fornecedor (44 com nome no texto) — fora do escopo do código; oferecer ao dono uma ação "vincular fornecedor" no contas a pagar.

## 11. Riscos
- CNPJ duplicado já existente em produção → índice único falha. Mitigar: relatório de duplicados + saneamento (mesclar/inativar) antes; índice só entre ativos.
- Bloqueio passar a valer no pedido pode travar compra de fornecedor bloqueado "esquecido" — relatório antes e parâmetro.
- Pontualidade depende de data prometida preenchida; linhas sem data ficam "não avaliado".

## 12. Deixado para o construtor
Nomes de tabelas/colunas, chave exata de "um recebimento", formato das penalidades (desde que
configuráveis com padrão), divisão de PRs dentro de cada entrega, onde guardar a auditoria.
