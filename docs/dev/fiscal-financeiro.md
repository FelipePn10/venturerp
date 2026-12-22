# Módulo Fiscal & Financeiro — VentureERP

> **Este é o documento único e completo do módulo Fiscal & Financeiro do ERP.**
> Nenhuma outra documentação detalha fiscal/financeiro — a visão geral da API
> (`visao-geral.md`) apenas aponta para cá.

> **Autenticação:** todos os endpoints exigem `Authorization: Bearer <JWT>`.
> Obtenha o token em `POST /users/login`.
> Todas as requests usam `Content-Type: application/json`.

---

## Índice

1. [Visão geral da arquitetura](#1-visão-geral-da-arquitetura)
2. [Pré-requisito: Configuração Fiscal](#2-pré-requisito-configuração-fiscal)
3. [Motor Tributário](#3-motor-tributário)
   - 3.1 [Gestão de Tabelas Tributárias](#31-gestão-de-tabelas-tributárias)
4. [Módulo Fiscal — NF-e de Saída](#4-módulo-fiscal--nf-e-de-saída) *(inclui DANFE, CC-e, cancelamento, consulta de status)*
5. [Módulo Fiscal — NF-e de Entrada](#5-módulo-fiscal--nf-e-de-entrada) *(inclui importação por chave de acesso via Focus)*
6. [CT-e (Conhecimento de Transporte)](#6-ct-e-conhecimento-de-transporte)
7. [Módulo Financeiro — Cadastros Base](#7-módulo-financeiro--cadastros-base)
8. [Contas a Pagar](#8-contas-a-pagar)
9. [Contas a Receber](#9-contas-a-receber)
10. [Fluxo de Caixa & Saldos](#10-fluxo-de-caixa--saldos)
11. [Apuração de Impostos](#11-apuração-de-impostos)
12. [Relatórios](#12-relatórios)
13. [Conciliação Bancária (OFX)](#13-conciliação-bancária-ofx)
14. [Validação de CNPJ/CPF](#14-validação-de-cnpjcpf)
15. [Limitações conhecidas](#15-limitações-conhecidas)
16. [Parâmetros Fiscais — Cadastros de Apoio](#16-parâmetros-fiscais--cadastros-de-apoio)
17. [Localização — Países e UFs](#17-localização--países-e-ufs)
18. [Classificação de Itens](#18-classificação-de-itens)
19. [Preços da Tabela de Vendas](#19-preços-da-tabela-de-vendas)
20. [Tipos de Movimento de Estoque](#20-tipos-de-movimento-de-estoque)
21. [Tipo de NF Saída — Campos Estendidos](#21-tipo-de-nota-fiscal-saída--campos-estendidos)
22. [Motivos de Transferência DAPI](#22-motivos-de-transferência-dapi)
23. [Códigos de Ajuste ICMS — Tabela 5.1.1](#23-códigos-de-ajuste-icms--tabela-511)
24. [Códigos de Ajuste ICMS — Tabelas 5.2/5.3/5.6/5.7](#24-códigos-de-ajuste-icms--tabelas-52--53--56--57)
25. [Linhas de Apuração de ICMS](#25-linhas-de-apuração-de-icms)
26. [Lançamentos Resumo de ICMS](#26-lançamentos-resumo-de-icms)
27. [Apuração do Simples Nacional](#27-apuração-do-simples-nacional)
28. [Redução / Substituição / Diferimento de ICMS/IPI](#28-cadastro-de-redução--substituição--diferimento-de-icmsipi)
29. [Aba Adicionais do Resumo de ICMS](#29-aba-adicionais-do-resumo-de-icms-c197--processos-judiciais)
30. [Restituição / Ressarcimento / Complementação de ICMS ST](#30-restituição--ressarcimento--complementação-de-icms-st)
31. [Notas Especiais de Ajuste](#31-notas-especiais-de-ajuste)
32. [SPED Contábil — ECD](#32-sped-contábil--ecd-escrituração-contábil-digital)
33. [Cadastro de Fornecedores (integração fiscal)](#33-cadastro-de-fornecedores-integração-fiscal)
34. [Cadastro de Classificações Fiscais](#34-cadastro-de-classificações-fiscais)
35. [Tipos de Operação de Entrada](#35-tipos-de-operação-de-entrada)
42. [SPED Fiscal — EFD ICMS/IPI automática](#42-sped-fiscal--efd-icmsipi-automática)
43. [Reforma Tributária — IBS/CBS parametrizado](#43-reforma-tributária--ibscbs-parametrizado-migration-000411)

---

## 1. Visão geral da arquitetura

```
interfaces/http/handler/
  fiscal_handler.go      ← HTTP + JSON para toda a parte fiscal
  financial_handler.go   ← HTTP + JSON para toda a parte financeira

application/usecase/
  fiscal_uc/             ← regras de negócio fiscal (NF-e, CC-e, CT-e)
  financial_uc/          ← contas a pagar/receber, relatórios, OFX

domain/fiscal/
  engine/tax_engine.go   ← cálculo tributário (ICMS, IPI, PIS, COFINS)
  entity/                ← entidades de domínio
  repository/            ← interface do repositório

infrastructure/
  focusnfe/              ← cliente HTTP para a API Focus NF-e
  repository/fiscal/     ← implementação PostgreSQL
  repository/financial/  ← implementação PostgreSQL
```

**Stack tecnológica:**
- Go 1.25, Clean Architecture
- PostgreSQL (pgx/v5, sem ORM)
- `shopspring/decimal` para todos os valores monetários. Desde a 1.10.0 a
  entrada da API do financeiro (títulos, baixas, conta bancária, adiantamentos,
  filtros de valor) e a NF-e de entrada inteira (entidade `FiscalEntry`/itens e
  DTOs) são `decimal`: o JSON aceita número ou texto e a resposta continua
  número. A NF-e de saída e o motor de tributos ainda trabalham em `float`; a
  devolução de compra converte na borda.
- [Focus NF-e](https://focusnfe.com.br) para autorização, cancelamento e CC-e
- Regime tributário: **Lucro Real** (PIS/COFINS não-cumulativo)

---

## 2. Pré-requisito: Configuração Fiscal

Antes de emitir qualquer NF-e, configure a empresa. Sem isso, a autorização retorna `"token Focus NF-e não configurado"`.

**Identificação × parâmetros (desde 2026-10-27).** A identificação da empresa
(CNPJ, razão social, nome fantasia, IE, regime, endereço, IBGE, CEP, telefone,
e-mail) é mantida num lugar só: `GET`/`PUT /api/enterprise/identificacao`
(VEMP0100, alteração só ADMIN, grava `enterprise.name` e `fiscal_configs` na
mesma transação, regras em `enterprise/entity/dados_fiscais.go`, inclusive o
prefixo IBGE da UF). A VFIS0100 grava só os parâmetros fiscais: o `PUT
/api/fiscal/config` **sem** `cnpj_empresa` e `razao_social` mantém a
identificação gravada (o corpo antigo, com tudo, continua aceito). Nome fantasia
e e-mail não se apagam mais nessa gravação.

**Token Focus de produção — só pela Venture ERP.** `entity.ConferirTrocaDoFocus`
recusa pela API: passar para produção, sair dela e trocar o token em produção
(422, mensagem "só é gravado ou trocado pela Venture ERP"). Em produção, os
demais parâmetros continuam editáveis (`focus_producao_travado: true` na
resposta). O gesto é feito no servidor, dentro do contêiner da API:

```bash
docker exec -i <api> /app/venture-admin focus-status -empresa 1
docker exec -i <api> /app/venture-admin focus-producao -empresa 1 -por "Nome (Venture)" -motivo "início da produção" < token.txt
docker exec -i <api> /app/venture-admin focus-homologacao -empresa 1 -por "Nome (Venture)" -motivo "troca de certificado"
```

O token vem pela entrada padrão (nunca por argumento). Cada gesto fica em
`focus_token_eventos` (migração 446), que não aceita alteração nem exclusão.

### `GET /api/fiscal/config`

Retorna a configuração atual da empresa.

**Resposta esperada:**
```json
{
  "cnpj_empresa": "00000000000000",
  "razao_social": "",
  "regime_tributario": "3",
  "uf_empresa": "PR",
  "icms_interno_aliquota": 0.12,
  "icms_diferimento_percentual": 38.46,
  "focus_nfe_ambiente": "homologacao",
  "juros_mes": 0.01,
  "multa_atraso": 0.02,
  "vencimento_icms_dia": 10,
  "vencimento_ipi_dia": 15,
  "vencimento_pis_cofins_dia": 25
}
```

---

### `PUT /api/fiscal/config`

Atualiza a configuração fiscal da empresa.

**Request (dados reais da Tecnofer para homologação):**
```json
{
  "cnpj_empresa": "52454668000102",
  "razao_social": "TECNOFER FABRICACAO E MONTAGEM DE ESTRUTURAS METALICAS LTDA",
  "ie_empresa": "9103144679",
  "regime_tributario": "3",
  "uf_empresa": "PR",
  "logradouro": "Preencher conforme endereço cadastrado no SEFAZ",
  "numero": "S/N",
  "complemento": "",
  "bairro": "Zona Rural",
  "municipio": "Preencher conforme cadastro",
  "codigo_municipio": "Preencher conforme IBGE",
  "cep": "86975000",
  "telefone": "",
  "icms_interno_aliquota": 0.12,
  "icms_diferimento_percentual": 0.3846,
  "focus_nfe_token": "<TOKEN_FOCUS_NFE>",
  "focus_nfe_ambiente": "homologacao",
  "juros_mes": 0.01,
  "multa_atraso": 0.02,
  "vencimento_icms_dia": 10,
  "vencimento_ipi_dia": 15,
  "vencimento_pis_cofins_dia": 25
}
```

> **Empresa cadastrada no FocusNFE:** CNPJ `52.454.668/0001-02`, IE `9103144679`,
> nome fantasia **Tecnofer**, CEP `86975-000` (PR). Token de homologação
> Use um token de homologação fornecido por variável segura — ambiente **sempre** `"homologacao"` para testes.

| Campo | Obrigatório | Descrição |
|---|---|---|
| `focus_nfe_token` | Sim | Token da Focus NF-e (homologação ou produção) |
| `focus_nfe_ambiente` | Sim | `"homologacao"` ou `"producao"` |
| `logradouro` | Sim | Logradouro do emitente (enviado na NF-e) |
| `numero` | Sim | Número do endereço |
| `complemento` | Não | Complemento |
| `bairro` | Sim | Bairro |
| `municipio` | Sim | Nome do município |
| `codigo_municipio` | Sim | Código IBGE do município (7 dígitos) |
| `cep` | Sim | CEP sem formatação (8 dígitos) |
| `telefone` | Não | Telefone do emitente (DDD + número) |
| `icms_interno_aliquota` | Sim | Alíquota interna (decimal, ex: `0.12` = 12%) |
| `icms_diferimento_percentual` | Sim | Percentual de diferimento CST 51 como ratio (ex: `0.3846` = 38,46%). Esse valor é lido dinamicamente ao autorizar a NF-e — alterar aqui reflete imediatamente no payload Focus NF-e. |
| `exigir_regra_icms_ipi` | Não | Liga a regra obrigatória: linha de nota de venda sem regra de ICMS/IPI (VFIS0320) não é transmitida. Ausente no PUT mantém o valor gravado. |
| `nfse_padrao` | Não | `NACIONAL` (padrão: NFS-e pelo emissor nacional, com IBS/CBS) ou `MUNICIPAL` (ABRASF da prefeitura). Vazio mantém o gravado. |
| `aliquota_credito_simples` | Não | pCredSN (%) do optante do Simples, crédito de ICMS do comprador (CSOSN 101/201). Ausente no PUT mantém o valor gravado. |
| `regime_tributario` | Sim | `"1"` Simples, `"2"` Lucro Presumido, `"3"` Lucro Real |

> **Importante:** os campos de endereço são obrigatórios para a autorização da NF-e na SEFAZ. Sem eles o Focus NF-e rejeita o payload.

**Resposta esperada:** `200 OK` com a configuração atualizada.

---

## 3. Motor Tributário

O cálculo é um só para a NF-e de saída, o simulador, o orçamento e o pedido:
`fiscal_uc.Tributador` resolve o contexto da operação e chama o motor
(`internal/domain/fiscal/engine/tax_engine.go`). Nada mais calcula imposto de
venda por conta própria.

### Contexto da operação (migrações 000425 e 000426)

| Dado | De onde vem |
|---|---|
| **Regime do emitente** | `fiscal_configs.regime_tributario`: `1` Simples, `2` Lucro Presumido, `3` Lucro Real (textos antigos como `lucro_real` também valem; desconhecido = Real). |
| **Destinatário** | IE preenchida = contribuinte; vazia = não contribuinte; `ISENTO` = contribuinte isento (indIEDest 2, tratado como não contribuinte no ICMS). |
| **Finalidade da compra** | `REVENDA`, `INDUSTRIALIZACAO` ou `USO_CONSUMO`: a informada na nota → a do pedido (`sales_orders.finalidade_compra`, ou a tributação do pedido com `is_consumer`) → a do cliente (`customers.finalidade_compra`, ou a tributação do cliente com `is_consumer`) → deduzida pela IE. Fica gravada em `fiscal_exits.finalidade_compra`. |
| **Consumidor final** | Não contribuinte, ou contribuinte com finalidade `USO_CONSUMO`. Vai no XML como `indFinal = 1`. |
| **Regra de ICMS/IPI** | `icms_ipi_tax_params` (VFIS0320), por linha — ver a hierarquia abaixo. A linha grava `regra_icms_ipi_id` (NULL = regra geral da empresa). |
| **Tipo de nota** | `fiscal_exits.invoice_type_id`, só quando informado na nota ou no faturamento do pedido. Sem tipo de nota, nada muda. |

**Hierarquia da regra** (`ParametroICMSIPIPG`): item > NCM de prefixo mais longo
> tipo de nota da saída > cliente > segmento do cliente > tributação do cliente
> finalidade > optante do Simples (empresa do Simples) > preferencial > mais
antiga. Regra restrita a um dado (tipo de nota, finalidade, tributação, segmento)
só vale quando a nota tem esse mesmo dado.

**Regra obrigatória**: `fiscal_configs.exigir_regra_icms_ipi`. Ligada, linha de
nota de venda (finalidade 1, sem tributação própria) sem regra é **IMPEDE** na
prévia e a autorização recusa. Desligada, a linha usa a regra geral e a prévia dá
**ATENÇÃO**. Devolução de compra e beneficiamento ficam fora.

### ICMS

| Situação | Regra |
|---|---|
| Base | Valor + frete − desconto; com **IPI** quando consumidor final (CF, art. 155, §2º, XI). |
| Interna | Precedência: a regra da VFIS0320 para o tipo de destinatário; senão a tabela `icms_internal` da **UF do emitente** (VFIS0110); só sem a UF na tabela, `fiscal_configs.icms_interno_aliquota` (VFIS0100). `engine.AliquotaInternaDaEmpresa` devolve a alíquota e a origem, que vai às notas do cálculo. |
| Diferimento (CST 51) | Só interna, contribuinte e **não** consumidor final (SEFA/PR, Consulta 11/2011: uso, consumo e ativo encerram o diferimento). Percentual da regra ou da configuração; o tipo de nota pode desligar. `pDif` gravado por linha. O cBenef vem da linha, da regra ou de `fiscal_configs.cbenef_diferimento` (migração 000428; no PR, **PR830001** — art. 28, I, do Anexo VIII do RICMS/2017). |
| Interestadual | Tabela `icms_interstate`; par ausente = Resolução SF 22/1989 (Sul/Sudeste exceto ES → N/NE/CO/ES = 7%; demais 12%). Importada (origens 1, 2, 3, 8) = 4%. |
| Redução de base | Da regra (`BASE` reduz a base, CST 20 e `pRedBC`; `PERCENTUAL` reduz a alíquota). |
| CST da regra | Vence o calculado; 40/41/50/60 zeram ICMS, diferido e DIFAL. Tipo de nota ISENTO → 40, OUTROS → 41. |

### DIFAL (EC 87/2015)

Venda interestadual a **não contribuinte** (regime normal): grupo `ICMSUFDest`
gravado por linha (`icms_uf_dest_*`, `fcp_uf_dest_*`) e enviado à SEFAZ —
antes ele era calculado e descartado, e a SEFAZ recusava a nota (rejeição 694).
```
Base UF destino = base da operação (com IPI) × (1 − redução DIFAL da regra)
DIFAL           = base × (alíq. interna destino − alíq. interestadual)
FCP             = base × FCP do destino
```
- Contribuinte comprando para uso e consumo: o DIFAL é do comprador e não vai na nota.
- Simples Nacional: sem DIFAL (STF, ADI 5464).
- Regra com `icms_difal_type` NAO_CONSIDERA ou ISENTO_OUTRAS: sem DIFAL.
- A alíquota interna vem da tabela `icms_internal`: as 27 UFs com a alíquota
  modal de 2026 (migração 000427; fonte NCM Brasil e, para AL, Lei 9.776/2025).
  A migração só atualiza linha ainda com o valor do seed original — correção
  feita pela tela é preservada. A prévia mostra a alíquota e o FCP usados.
- **FCP**: na tabela só o FCP generalizado (RJ 2%, SE 1%). Nas demais UFs o FCP
  incide sobre listas de produtos e vai na **regra** de ICMS/IPI do produto: o
  acréscimo Não-Contrib. com natureza Fundo de Combate à Pobreza vence o da tabela.

### ICMS-ST

A MVA vem da linha (`mva_pct`, fração, aplicada como recebida) ou da regra
(`mva_pct`, em %) — esta só para contribuinte que revende ou industrializa e
quando o tipo de nota calcula ST. Na venda interestadual a MVA da regra é
ajustada (Convênio ICMS 142/18, cl. 13ª) se `mva_ajustar_interestadual`:
```
MVA ajustada = [(1 + MVA) × (1 − ALQ inter) / (1 − ALQ intra)] − 1
BaseST  = (BaseICMS próprio + IPI) × (1 + MVA) × (1 − redução da ST)
ICMS-ST = BaseST × alíq. interna do destino − ICMS próprio   (mínimo 0)
```
Alíquota da ST: a da linha, a da regra (`icms_pct_for_st_*`) ou a da tabela.
CST: `00/51 → 10`, `20 → 70`, `40/41 → 30`.
ST e diferimento não convivem: com ST na venda interna, a linha sai CST 10 sem
nada diferido, e a nota explicativa diz que a ST prevaleceu.
O mesmo vale para todo passo que desfaz o diferimento depois de calculado —
CST imposto pela regra ou pelo tipo de nota, Simples Nacional: a nota
explicativa da linha deixa de dizer "ICMS diferido" e diz por que não há
diferimento.
Com redução da base da ST, o percentual vai no XML como `pRedBCST`
(`fiscal_exit_items.icms_st_reducao_base_pct`, migração 000431).

### Simples Nacional

ICMS, IPI e PIS/COFINS não são destacados. O ICMS vai como **CSOSN** (o da regra,
ou deduzido: 101/102, 201/202 com ST, 400 sem tributação, 500 ST anterior). Com
`fiscal_configs.aliquota_credito_simples` e destinatário contribuinte que não é
consumidor final, CSOSN 101/201 leva `pCredSN`/`vCredICMSSN`. IPI CST 99,
PIS/COFINS CST 49. Na ST, o ICMS próprio deduzido é o da alíquota normal (LC 123,
art. 13, §6º). A prévia impede CST de 2 dígitos no Simples (e CSOSN no regime
normal) e CSOSN 101/201 sem pCredSN.

### PIS/COFINS por regime

| Regime | Alíquota básica | Tabela de NCM |
|---|---|---|
| Lucro Real | 1,65% / 7,6% (CST 01) | vale inteira |
| Lucro Presumido | 0,65% / 3% (CST 01) | só exceções (CST ≠ 01: monofásico, alíquota zero…) |
| Simples | sem destaque (CST 49) | não se aplica |

Tipo de nota que não calcula PIS/COFINS: CST 49 com valor zero.

**Base do PIS/COFINS sem o ICMS destacado (STF, RE 574.706 — Tema 69).** Nos dois
regimes (Real e Presumido): `base = produtos + frete − desconto − ICMS destacado`.
O destacado é o `vICMS` da nota — no CST 51, o da operação menos o diferido. ICMS-ST,
DIFAL e FCP não saem da base; sem ICMS destacado (CST 40/41/50…, Simples) a base é a
cheia. Ex.: 6.950,00 com ICMS 7% (486,50) → base 6.463,50, PIS 106,65, COFINS 491,23.
O motor calcula (`aplicarPISCOFINS`) e o payload da Focus envia a mesma base
(`basePISCOFINS`); rascunho gravado antes da regra mantém a base que reproduz o seu
valor, para o XML não sair incoerente — recrie o rascunho para recalcular.

### IPI

Alíquota e CST da tabela de NCM; a regra pode trocar o CST (51–55 zeram) e
reduzir a base ou a alíquota por tipo de destinatário.

### Simulador e orçamento/pedido

- `POST /api/fiscal/tributacao/simular` (módulo Fiscal, tela VFIS0325) e
  `POST /api/sales-order/tributacao/simular` (módulo Comercial): o mesmo cálculo,
  sem gravar. Sem a UF da empresa na configuração, a simulação aponta IMPEDE (toda
  operação pareceria interestadual). Corpo: `customer_code` ou `uf_destino`/`ie_destinatario`,
  `finalidade_compra`, `invoice_type_id`, `itens[]` (`item_code` comercial ou
  `ncm`, `quantidade`, `valor_unitario`). Resposta: cenário, linhas com a regra e
  as notas explicativas, totais e pendências (IMPEDE/ATENÇÃO).
- Linha de **pedido** com IPI, ICMS, PIS, COFINS e ST todos zerados e
  **orçamento** com IPI e ST zerados são tributados pela regra ao incluir/alterar,
  salvo `tributos_manuais = true`. Percentual digitado nunca é sobrescrito; a
  prévia da nota avisa quando o IPI ou o ICMS da nota difere do negociado no pedido.

### Homologação (23/10/2026)

Emitidas e **autorizadas** pela SEFAZ-PR em homologação (Focus), com o XML
autorizado conferido: revenda PR (CST 51, pDif 38,46%, cBenef PR830001), uso e
consumo PR (indFinal 1, IPI na base), consumidor em GO (7% + grupo ICMSUFDest,
DIFAL 126,00) e ST pela regra (CST 10, MVA 40%). Destinatário fictício no PR é
recusado com 234 (IE não vinculada ao CNPJ): o teste precisa de CNPJ/IE reais.

### Pedido de venda: totais da capa

Incluir, alterar ou cancelar linha refaz os totais da capa
(`RecalculateSalesOrderTotals`): bruto = líquido = produtos; sem ST = produtos +
IPI; com IPI e ST = produtos + IPI + ST. Antes a capa ficava zerada, e crédito,
comissão e o rateio do frete no faturamento parcial liam zero.

### Destinatário, CFOP e informações complementares

- Pessoa física **com IE** (produtor rural) é contribuinte; sem IE, não contribuinte.
- A prévia **impede** CFOP incompatível com o destino (5xxx para outra UF, 6xxx
  dentro da UF, 7xxx sem destinatário no exterior) e avisa ST calculada com CFOP
  que não é de ST. Venda interestadual a não contribuinte sugere 6107 (a sugestão
  é de venda de produção; quem revende troca para 5102/6102/6108 no faturamento).
- `fiscal_exits.informacoes_complementares` (migração 000430) é o texto do
  usuário; a nota acrescenta, sem repetir, os dispositivos legais das regras
  aplicadas e os textos obrigatórios do Simples (CGSN 140, art. 59 — com o
  pCredSN quando há crédito; LC 123, art. 23). Vai no `infCpl`.
- A capa grava o ICMS **destacado** (operação − diferido); a migração 000429
  corrige as notas antigas.

### Apuração e SPED de ST, DIFAL e FCP

- A apuração do período, além do ICMS próprio, gera um lançamento e um título a
  pagar **por UF de destino** para ST (`ST-UF`), DIFAL (`DIFAL-UF`) e FCP
  (`FCP-UF`). Falha ao criar o título agora interrompe a apuração (antes era
  ignorada).
- EFD ICMS/IPI: C101 (DIFAL/FCP por nota), E200/E210/E250 (ST por UF) e
  E300/E310/E316 (DIFAL/FCP por UF). Códigos de receita padrão da GNRE: 100099
  (ST), 100102 (DIFAL) e 100129 (FCP) — confira no PVA a obrigação (COD_OR) de
  cada UF antes da primeira transmissão.

### Conversão de orçamento em pedido

A linha do pedido nasce com IPI, ST, ICMS, PIS e COFINS: o que o orçamento já
tinha é mantido; o que faltava (ICMS, PIS, COFINS) é sugerido pela regra.

### NF-e de entrada

O regime restringe os créditos da operação de entrada: Simples não aproveita
ICMS, IPI, PIS e COFINS; Presumido não aproveita PIS e COFINS. Compra de outra UF
para uso, consumo ou ativo (CFOP 2556, 2407, 2551, 2406) mostra na conferência o
DIFAL a recolher pela base dupla (LC 190/2022):
`base = (valor − ICMS origem) / (1 − interna)`, `DIFAL = base × interna − ICMS origem`.

**Lançamento manual.** `GET /api/fiscal/entries/sugestao-item` resolve o item pelo
código do fornecedor (`item_preferred_suppliers`) e sugere preço (linha de pedido em
aberto, depois última compra), ICMS (interno ou interestadual, 4% para importado),
IPI por NCM e CFOP. É ponto de partida: o valor fiscal é o da nota do fornecedor, e o
digitado prevalece. `lembrar_vinculo` grava o vínculo na transação da nota, sem
unidade do XML.

**Parcelas.** A última parcela só leva a diferença quando as parcelas cobrem o total
da nota; senão, cada uma fecha no próprio valor.

**Cancelamento.** O estorno de estoque sai pelo preço da entrada
(`StockMovement.SaidaPeloPreco`, `ApplyEntryReversalCosting`), e não pelo custo médio.
Com o saldo insuficiente para esse valor (parte consumida a médio mais alto), o saldo
fica no médio atual. O estorno manual de movimento segue a mesma regra. A devolução ao
fornecedor continua saindo pelo custo médio.

---

## 3.1 Gestão de Tabelas Tributárias

As tabelas de alíquotas são consultadas pelo motor tributário em tempo de cálculo. Gerencie-as via API para refletir mudanças na legislação.

São **globais** (sem coluna de empresa): representam a lei, a mesma para todas as
empresas da instalação. Por isso só o **administrador** grava (POST/DELETE →
`podeEditarTabelaLegal`, 403 para os demais); a leitura segue `CanManageFiscalConfig`.
Exceções de uma empresa vão para `icms_ipi_tax_params` (VFIS0320), que tem precedência.

### Tabela NCM — `POST /api/fiscal/tabelas/ncm`

Cria ou atualiza (upsert) as alíquotas de IPI, PIS e COFINS para um NCM específico.

**Request:**
```json
{
  "ncm": "84714900",
  "aliq_ipi": 0.05,
  "aliq_pis": 0.0165,
  "aliq_cofins": 0.076,
  "cst_pis": "01",
  "cst_cofins": "01",
  "cst_ipi": "50",
  "description": "Computadores portáteis"
}
```

> Para NCMs monofásicos (alíquota zero), envie `"aliq_pis": 0, "aliq_cofins": 0, "cst_pis": "04", "cst_cofins": "04"`.

**Resposta esperada (`200 OK`):** objeto `NcmTaxTable` com os dados salvos.

---

### Tabela NCM — `GET /api/fiscal/tabelas/ncm`

Lista todos os NCMs ativos cadastrados.

**Resposta esperada:**
```json
[
  {
    "ncm": "84714900",
    "aliq_ipi": 0.05,
    "aliq_pis": 0.0165,
    "aliq_cofins": 0.076,
    "cst_pis": "01",
    "cst_cofins": "01",
    "cst_ipi": "50",
    "description": "Computadores portáteis",
    "is_active": true
  }
]
```

---

### Tabela NCM — `DELETE /api/fiscal/tabelas/ncm/{ncm}`

Desativa (soft delete) um NCM da tabela. Não remove fisicamente o registro.

**Exemplo:** `DELETE /api/fiscal/tabelas/ncm/84714900`

**Resposta esperada:** `204 No Content`

---

### ICMS Interestadual — `POST /api/fiscal/tabelas/icms-interestadual`

Cria ou atualiza a alíquota de ICMS para uma combinação origem/destino.

**Request:**
```json
{
  "origin_uf": "PR",
  "destination_uf": "SP",
  "aliq_icms": 0.12
}
```

**Resposta esperada:** `200 OK`

---

### ICMS Interestadual — `GET /api/fiscal/tabelas/icms-interestadual`

Retorna todas as alíquotas interestaduais cadastradas no formato `"ORIGEM_DESTINO": aliquota`.

**Resposta esperada:**
```json
{
  "PR_SP": 0.12,
  "PR_RJ": 0.12,
  "PR_AM": 0.07
}
```

---

### ICMS Interno — `POST /api/fiscal/tabelas/icms-interno`

Cria ou atualiza a alíquota interna de ICMS e FCP de um estado.

**Request:**
```json
{
  "uf": "SP",
  "aliq_icms": 0.18,
  "aliq_fcp": 0.02
}
```

**Resposta esperada:** `200 OK`

---

### ICMS Interno — `GET /api/fiscal/tabelas/icms-interno`

Retorna as alíquotas internas de ICMS e FCP por estado.

**Resposta esperada:**
```json
{
  "SP": { "ICMS": 0.18, "FCP": 0.02 },
  "RJ": { "ICMS": 0.20, "FCP": 0.02 },
  "PR": { "ICMS": 0.12, "FCP": 0.00 }
}
```

> **Uso pelo motor tributário:** ao calcular DIFAL para vendas interestaduais a não-contribuintes, o motor busca automaticamente a alíquota interna do estado destino nesta tabela. Se não encontrar, usa o valor configurado em `icms_interno_aliquota` da configuração fiscal.

---

## 4. Módulo Fiscal — NF-e de Saída

### Fluxo completo

```
1. POST /api/fiscal/exits/create      → cria NF-e (status: rascunho, calcula impostos)
2. POST /api/fiscal/exits/{code}/authorize → envia para Focus NF-e → status: autorizada
3. (opcional) POST /exits/{code}/carta-correcao → CC-e para correção de dados
4. (opcional) POST /exits/{code}/cancel → cancela NF-e autorizada
```

---

### `GET /api/fiscal/exits/destinatario/{code}` e `GET /api/fiscal/exits/sugestao-cfop`

Alimentam a nota avulsa da VFIS0200. O primeiro devolve documento, IE, contato, os
endereços do cliente (o `sugerido` segue a regra de `enderecoDaNota`: comercial,
cobrança, outro e só então entrega) e o CFOP de cada um. O segundo atende destinatário sem
cadastro (`uf`, `ie`, `tipo_pessoa`). A regra do CFOP é `cfopDaVenda`, a mesma do
faturamento do pedido.

### `POST /api/fiscal/exits/create`

Recusa linha com quantidade zero (422) e número digitado já usado na série (409).
`quantidade` continua aceito como apelido de `quantity`: o desktop até a 1.9 enviava
esse nome, a API o ignorava e a linha nascia com quantidade 0 e ICMS 0.

Cria a NF-e em rascunho e **calcula os impostos automaticamente** (ICMS, IPI, PIS, COFINS, DIFAL).

**Request:**
```json
{
  "numero_nf": 1001,
  "serie": "001",
  "data_emissao": "2024-05-15",
  "data_saida": "2024-05-15",
  "cnpj_destinatario": "98765432000188",
  "razao_social_destinatario": "Cliente Exemplo SA",
  "ie_destinatario": "1234567890",
  "uf_destinatario": "SP",
  "tipo_pessoa": "J",
  "cfop": "6101",
  "natureza_operacao": "Venda de mercadoria",
  "valor_produtos": 10000.00,
  "valor_frete": 150.00,
  "valor_seguro": 0.00,
  "valor_desconto": 0.00,
  "sales_order_code": 42,
  "itens": [
    {
      "sequence": 1,
      "item_code": 10,
      "ncm": "84714900",
      "cfop": "6101",
      "quantidade": 10,
      "unit_price": 1000.00,
      "total_price": 10000.00,
      "origem_mercadoria": "0",
      "description": "Computador Portátil"
    }
  ]
}
```

| Campo | Obrigatório | Descrição |
|---|---|---|
| `numero_nf` | Não | Não informe: a Focus numera na autorização. Sem chave de acesso, a resposta traz `0` |
| `serie` | Não | Idem: a série vale depois da autorização |
| `cfop` | Sim | CFOP principal (ex: `"6101"` = venda estadual, `"5101"` = venda interestadual) |
| `ie_destinatario` | Não | Ausente ou `"ISENTO"` → destinatário não-contribuinte → DIFAL |
| `tipo_pessoa` | Não | `"F"` = Pessoa Física → tratada como não-contribuinte para DIFAL |
| `origem_mercadoria` | Sim (por item) | `"0"` nacional, `"3"/"4"/"5"/"8"` importada → 4% interestadual |
| `mva_pct` | Não (por item) | MVA como ratio (ex: `0.40` = 40%). Quando `> 0`, dispara o cálculo de ICMS-ST do item |
| `aliq_interna_destino_st` | Não (por item) | Sobrepõe a alíquota interna do destino usada na ST (ratio) |
| `red_base_st_pct` | Não (por item) | Redução da base de ST (ratio, ex: `0.20` = 20%) |

**Resposta esperada (`201 Created`):**
```json
{
  "id": 1,
  "numero_nf": 1001,
  "status": "rascunho",
  "valor_produtos": 10000.00,
  "valor_ipi": 500.00,
  "valor_icms": 1200.00,
  "valor_pis": 165.00,
  "valor_cofins": 760.00,
  "valor_total": 10650.00,
  "itens": [
    {
      "sequence": 1,
      "base_icms": 10000.00,
      "aliq_icms": 0.12,
      "valor_icms": 1200.00,
      "valor_icms_diferido": 0.00,
      "base_ipi": 10000.00,
      "aliq_ipi": 0.05,
      "valor_ipi": 500.00,
      "aliq_pis": 0.0165,
      "valor_pis": 165.00,
      "aliq_cofins": 0.076,
      "valor_cofins": 760.00,
      "cst_icms": "00",
      "cst_ipi": "50",
      "cst_pis": "01",
      "cst_cofins": "01"
    }
  ]
}
```

> **Nota:** `valor_total = valor_produtos + valor_ipi + valor_frete + valor_seguro - valor_desconto` (ICMS não soma no total da NF-e).
>
> **`aliq_pis` / `aliq_cofins`** são lidos da tabela `ncm_taxes` para o NCM do item. Se o NCM não estiver cadastrado, usa o default de Lucro Real (1,65% e 7,6%). Itens com CST monofásico (04) devem ter alíquota `0` na tabela para que o payload Focus NF-e seja enviado corretamente com valor zerado. Esses campos são persistidos na tabela `fiscal_exit_items` (colunas adicionadas pela migration `000101`).

---

### `POST /api/fiscal/exits/from-load` — emissão por carga

Cria uma NF-e de saída em rascunho a partir de uma **carga de expedição**
(`shipment_loads`). O endpoint consome os romaneios vinculados à carga, monta
os itens da nota, busca preço no pedido de venda quando o romaneio estiver
ligado a pedido e vincula a nota gerada de volta à carga/romaneios.

Descrição, NCM, unidade, código do produto e origem vêm do cadastro do item
(`item_overrides` vence). Item sem NCM recusa o faturamento antes de criar a nota,
e o CFOP da linha segue `cfopDaLinha` (5101→5102 para item comprado), como no
faturamento por pedido. `customer_code` é opcional e liga a nota ao cliente quando
a carga tem mais de um pedido.

**Request:**
```json
{
  "load_code": 9001,
  "serie": "001",
  "data_emissao": "2026-07-06",
  "data_saida": "2026-07-06",
  "cnpj_destinatario": "98765432000188",
  "razao_social_destinatario": "Cliente Exemplo SA",
  "ie_destinatario": "1234567890",
  "uf_destinatario": "SP",
  "tipo_pessoa": "J",
  "cfop": "5102",
  "natureza_operacao": "Venda de mercadoria adquirida de terceiros",
  "valor_frete": 180.00,
  "valor_seguro": 0.00,
  "valor_desconto": 0.00,
  "origem_mercadoria": "0",
  "item_overrides": [
    {
      "shipment_code": 1042,
      "item_code": 1001,
      "unit_price": 125.50,
      "ncm": "73089010",
      "description": "Perfil dobrado galvanizado"
    }
  ]
}
```

| Campo | Obrigatório | Descrição |
|---|---|---|
| `load_code` | Sim | Código da carga criada em `/api/shipments/loads` |
| `serie`, `data_emissao`, `cfop`, `natureza_operacao` | Sim | Dados fiscais principais da NF-e |
| `item_overrides[].unit_price` | Condicional | Obrigatório quando o romaneio não tem pedido de venda com preço de item |
| `item_overrides[].shipment_code` | Não | Restringe o override a um romaneio específico; sem ele, vale para o item em qualquer romaneio da carga |

**Validações principais:**
- Cargas `CANCELLED` ou `SHIPPED` não podem ser faturadas.
- A carga precisa ter ao menos um romaneio e não pode já ter nota fiscal vinculada.
- Romaneios cancelados ou despachados não entram no faturamento.
- Se o item estiver conferido, a NF usa `conferred_qty`; caso contrário usa a quantidade planejada.
- Se não houver preço no pedido nem override, o faturamento é bloqueado para evitar NF-e zerada.

**Efeitos gravados:**
- `fiscal_exits.source_type = "LOAD"`.
- `fiscal_exits.shipment_load_code = load_code`.
- `shipment_load_fiscal_notes` recebe o vínculo `load_code × fiscal_exit_id`.
- Cada romaneio da carga recebe `fiscal_exit_id` e `nfe_number`.

Depois de criada, a autorização continua pelo fluxo normal:
`POST /api/fiscal/exits/{code}/authorize`.

---

### NF-e de saída a partir do pedido de venda

O pedido não vira nota ao ser registrado. Quando chega a hora de faturar:

#### `GET /api/fiscal/exits/sales-order/{code}/previa`

Mostra o que a nota vai herdar do pedido: cliente e endereço (entrega →
cobrança → padrão), representante e rateio de comissão, condição de pagamento,
frete/seguro/desconto, CFOP sugerido (5101/6101 pela UF) e, por linha:
`quantidade_pedida`, `quantidade_faturada` (atendido), `quantidade_em_nota`
(rascunho/aguardando SEFAZ), `quantidade_pendente`, preço líquido (com o
desconto do item) e NCM da classificação fiscal do item. `impedimentos` lista o
que bloqueia (pedido não confirmado, bloqueado, sem liberação de crédito, sem
cliente, endereço incompleto, item sem preço ou sem NCM).

#### `POST /api/fiscal/exits/from-sales-order`

```json
{
  "sales_order_code": 13,
  "data_emissao": "2026-10-05",
  "serie": "1",
  "cfop": "6101",
  "natureza_operacao": "Venda de produção do estabelecimento",
  "itens": [ { "sales_order_item_code": 41, "quantidade": 4 } ]
}
```

Sem `itens`, fatura tudo o que está pendente. Frete, seguro e desconto do
pedido entram na proporção do que está sendo faturado, salvo valor informado.
A nota nasce em `DRAFT` com `sales_order_code` (de onde vem a comissão, no
regime configurado) e cada linha com `sales_order_item_code`. Faturar mais que o
pendente é recusado. O faturamento do mesmo pedido é serializado por empresa
(advisory lock que não espera): um segundo faturamento simultâneo recebe
conflito na hora, em vez de ler o mesmo saldo e faturar em dobro.

Na **autorização**, o atendido das linhas é somado e o pedido só vira `F`
(faturado) quando todas as linhas foram atendidas; no **cancelamento**, a
quantidade volta a ficar pendente e o pedido faturado volta para `P`. Notas sem
linhas ligadas ao pedido mantêm o comportamento anterior.

### DANFE a partir de cupom fiscal, NFC-e ou CF-e

O cadastro manual de NF-e (`/api/fiscal/exits/create`) agora aceita metadados de
origem para cobrir emissão a partir de cupom fiscal/NFC-e/CF-e, mantendo a
rastreabilidade do documento de venda original:

```json
{
  "numero_nf": 1200,
  "serie": "001",
  "data_emissao": "2026-07-06",
  "cfop": "5929",
  "natureza_operacao": "Operacao tambem registrada em cupom fiscal",
  "valor_produtos": 250.00,
  "source_type": "COUPON",
  "fiscal_coupon_number": "CF-123456",
  "fiscal_coupon_date": "2026-07-06",
  "fiscal_coupon_ecf_serial": "ECF000123456",
  "itens": []
}
```

Para NFC-e/CF-e de consumidor, use `source_type` como `NFCE` ou `CFE`. O
cálculo/autorização segue o fluxo fiscal já existente; os campos de origem
servem para consulta, auditoria, SPED/livros e impressão/observações.

---

### Integração com a Focus (API v2) — conferida em homologação

- O payload vai no **formato plano** da Focus (`cnpj_emitente`,
  `nome_destinatario`, `formas_pagamento`…), gerado por `NFEPayload.MarshalJSON`;
  o emitente vai só pelo CNPJ (nome, endereço, IE e CRT vêm do cadastro da empresa
  na Focus). O formato aninhado anterior era recusado ("CNPJ do emitente não
  autorizado").
- Cada item leva o grupo **IBS/CBS** (obrigatório desde 2026 no regime normal),
  calculado sobre o valor da operação sem ICMS/PIS/COFINS (LC 214/2025, art. 12,
  § 2º) — ver §43. Simples Nacional não leva o grupo.
- Frete, seguro e desconto da nota são rateados nos itens; `presenca_comprador`
  é 9 (0 em nota complementar/ajuste/devolução); `data_emissao` no fuso de
  Brasília com a hora da transmissão.
- A resposta é lida como a Focus devolve: `autorizado`, `numero`, `serie`,
  `chave_nfe` (sem o prefixo "NFe"), `caminho_xml_nota_fiscal`, `caminho_danfe`.
  O número e a série gravados são os autorizados (a Focus numera a nota): o envio
  não leva `numero` nem `serie`, e o `MAX+1` gravado no rascunho é só controle
  interno (`numeroDefinitivo`). O próximo número fica no painel da Focus.
- `conferirDocumentoDaNota` (prévia e transmissão), `conferirXMLDaEntrada` e
  `conferirNotaManual` são as travas de documento. Toda nota passa por elas, não só a
  que nasce na tela. `nDup` sai como `001`, `002`...
- Tipo de nota (VCLI0530): `EfeitosDoTipoNota` decide título, estoque, baixa do pedido
  e receita. Sem título a NF-e leva `tPag` 90. Sem movimentar estoque, depósito, saldo e
  conversão de unidade não são exigidos.
- Nota com `focus_ref` só se cancela na SEFAZ: sem token, o cancelamento é recusado (antes ficava cancelada só no sistema). O prazo dela é a SEFAZ quem conta; o limite local vale só para nota sem envio registrado. Mensagens à tela passam por `fiscal_uc.ErroDaEmissora`, que deixa HTTP, código e corpo no log.
- Cancelamento só vale com `cancelado` (`erro_cancelamento` é erro); CC-e envia
  `correcao`. A tela manda `justificativa` (15 a 255 caracteres).
- Nota **rejeitada** pode ser corrigida e retransmitida (nova referência na Focus).
- Devolução: cada item leva o DFeReferenciado (chave da nota de compra + número do
  item) e o grupo de referência da nota não vai (rejeição 1010); o CST do ICMS é o
  da empresa (CSOSN do fornecedor do Simples vira 90); o destinatário tem de ser o
  emitente da chave referenciada, conferido antes da SEFAZ.

### `POST /api/fiscal/exits/{code}/authorize`

Envia a NF-e para a SEFAZ via API Focus NF-e. Só funciona se o status for `"rascunho"`.

**Request:** body vazio `{}`

**O que acontece internamente:**
1. Busca os dados da NF-e e seus itens
2. Lê o token Focus NF-e da configuração fiscal
3. Monta o payload conforme layout Focus NF-e v2
4. Chama `POST https://homologacao.focusnfe.com.br/v2/nfe/{ref}?substituicao=true`
5. Salva a chave de acesso, protocolo e ref retornados pelo Focus
6. Abre a **pendência de efeitos** da nota (`fiscal_exit_pendencias`, etapa
   `AUTORIZACAO`) e aplica, **numa transação só**:
   - os títulos de **Contas a Receber** (parcelas da condição de pagamento);
   - a **baixa de estoque** (`OUT`) por item, no depósito da linha do pedido ou, sem
     ele, no depósito padrão do item;
   - o **consumo das reservas** ativas do pedido (`SALES_ORDER`);
   - o **faturamento do pedido** (atendido por linha; `status = "F"` quando tudo foi
     atendido) e a resolução da pendência.
7. Registra o log da requisição/resposta no banco

> A nota autorizada na SEFAZ não volta. Por isso os efeitos são uma pendência
> registrada ANTES de rodar: ou entram todos, ou nenhum, e a falha fica guardada na
> pendência com o motivo (a resposta traz o aviso em `warnings`). O agendador
> `internal/infrastructure/fiscalefeitos` reprocessa as vencidas a cada minuto
> (espera 1, 2, 4… até 60 min entre tentativas), na sessão da empresa dona; a tela
> tem "Reprocessar agora". O depósito é conferido antes de transmitir: item sem
> depósito na linha do pedido nem no cadastro recusa a autorização.
> A **expedição/romaneio** (logística) é tratada à parte (ver `manufatura-e-compras.md` §19).

**Resposta esperada (`200 OK`):**
```json
{
  "id": 1,
  "status": "autorizada",
  "chave_nfe": "35240512345678000195550010000010011000000001",
  "protocolo": "135240000000001",
  "focus_ref": "10012345678"
}
```

**Erros comuns:**
- `"NF-e deve estar em rascunho para autorizar"` → status já é `autorizada` ou `cancelada`
- `"token Focus NF-e não configurado"` → execute `PUT /api/fiscal/config` primeiro
- `"Focus NF-e: ..."` → rejeição da SEFAZ, o erro da SEFAZ é encaminhado

---

### Rejeição, demora da SEFAZ e código de benefício fiscal

- A referência da Focus é gravada **antes** do envio. Se a SEFAZ não responder dentro
  da espera (~60 s) a nota fica `AGUARDANDO_AUTORIZACAO`, a resposta traz um aviso e
  `GET /api/fiscal/exits/{id}/status` conclui (grava número, chave, protocolo, XML,
  DANFE e aplica os efeitos). Enquanto aguarda, novo envio responde `409`.
- Rejeição (SEFAZ ou validação da Focus) responde `422` com o motivo — ex.:
  `930 — CST com benefício fiscal e não informado o código de benefício fiscal` — e
  grava `fiscal_exits.motivo_rejeicao`, que a consulta de status devolve em `motivo`.
  Se a Focus não tiver a referência (o envio não chegou), a consulta marca a nota
  rejeitada e libera o reenvio.
- **cBenef:** `fiscal_exit_items.codigo_beneficio_fiscal` vem do item da nota ou dos
  parâmetros de ICMS/IPI (VFIS0320): item antes de NCM, cliente antes de geral, UF de
  destino, operação SAIDA/AMBAS. Só vai para CST com benefício (20, 30, 40, 41, 50,
  51, 53, 70, 90). Em PR, RS, RJ, SC, GO e DF a prévia barra a emissão sem ele.
- Diferimento: `icms_diferimento_percentual` é **fração** (0,3846 = 38,46%). Sem
  diferimento, venda interna a contribuinte é CST 00; com diferimento, CST 51 com
  `icms_valor_operacao` (cheio) e `icms_valor` (operação − diferido).
  Configuração criada pela identificação da empresa (VEMP0100) nasce com **0**: o
  diferimento é escolha da empresa, não padrão do banco (sem cBenef a SEFAZ/PR
  rejeita a nota, código 930). Regravar a identificação não mexe no percentual.

### Pendências de efeitos da NF-e

`GET /api/fiscal/exits/{id}/pendencias` lista as pendências da nota (abertas e
resolvidas) da empresa autenticada:

```json
[{ "fiscal_exit_id": 12, "etapa": "AUTORIZACAO", "situacao": "PENDENTE", "tentativas": 2,
   "ultimo_erro": "baixando o estoque do item 1001: …", "proxima_tentativa": "2026-10-14T10:04:00-03:00",
   "criado_em": "2026-10-14T10:00:00-03:00", "resolvido_em": null }]
```

`POST /api/fiscal/exits/{id}/reprocessar-efeitos` tenta de novo as pendências abertas
e devolve a lista atualizada; se continuarem falhando, responde `422` com o motivo.
Etapas: `AUTORIZACAO` (títulos, baixa, reservas, pedido) e `CANCELAMENTO` (cancela os
títulos, devolve ao pedido o que a nota atendeu e volta o pedido para "pedido").
Reprocessar nunca aplica duas vezes: a transação dos efeitos começa travando a
pendência aberta (`SELECT … FOR UPDATE`) e a resolve no fim. Execuções
simultâneas — a autorização, o agendador (a cada minuto) e consultas de status —
esperam uma pela outra, e a que chega depois encontra a pendência resolvida e
não faz nada. Antes desse trava o agendador podia ler a pendência ainda aberta e
baixar o estoque e gerar os títulos de novo.

---

### `POST /api/fiscal/exits/{code}/cancel`

Cancela uma NF-e autorizada. Só pode ser cancelada dentro do prazo legal (24h em homologação, até 30 dias em produção dependendo do estado).

**Request:**
```json
{
  "justificativa": "Erro na emissão da nota fiscal, produto não expedido."
}
```

> A justificativa deve ter no mínimo 15 caracteres.

**Resposta esperada (`200 OK`):**
```json
{
  "id": 1,
  "status": "cancelada",
  "mensagem": "Cancelamento autorizado"
}
```

---

### `POST /api/fiscal/exits/{code}/carta-correcao`

Emite uma CC-e (Carta de Correção Eletrônica). Só pode ser emitida para NF-e com status `"autorizada"`.

**Quando usar:** corrigir dados do destinatário, natureza da operação, CFOP, descrição dos itens. **Não corrige:** valor dos impostos, quantidade, data de emissão.

**Request:**
```json
{
  "texto_correcao": "Corrigir razão social do destinatário para: Cliente Exemplo Comercial SA"
}
```

> O texto deve ter no mínimo 15 caracteres.

**Resposta esperada (`200 OK`):**
```json
{
  "fiscal_exit_id": 1,
  "texto_correcao": "Corrigir razão social do destinatário para: Cliente Exemplo Comercial SA",
  "status": "autorizado",
  "numero_seq": 1
}
```

---

### `GET /api/fiscal/exits/list`

Lista todas as NF-e de saída.

**Resposta esperada:**
```json
[
  {
    "id": 1,
    "numero_nf": 1001,
    "serie": "001",
    "status": "autorizada",
    "cnpj_destinatario": "98765432000188",
    "razao_social_destinatario": "Cliente Exemplo SA",
    "valor_total": 10650.00,
    "data_emissao": "2024-05-15T00:00:00Z"
  }
]
```

---

### `GET /api/fiscal/exits/{code}`

Retorna os dados completos de uma NF-e de saída incluindo todos os itens.

---

### `GET /api/fiscal/exits/{id}/status`

Consulta o status atualizado da NF-e diretamente na API Focus NF-e e sincroniza o status local.

**Quando usar:** após enviar para autorização, para verificar se já foi processada (`"autorizado"`, `"rejeitado"`, `"cancelado"`, `"processando"`).

**Resposta esperada (`200 OK`):**
```json
{
  "exit_id": 1,
  "focus_ref": "10012345678",
  "status": "autorizado",
  "chave_nfe": "35240512345678000195550010000010011000000001",
  "protocolo": "135240000000001"
}
```

| Campo | Descrição |
|---|---|
| `status` | Status retornado pelo Focus: `autorizado`, `cancelado`, `rejeitado`, `erro_autorizacao`, `processando` |
| `chave_nfe` | Chave de acesso da NF-e (44 dígitos) — presente quando autorizada |
| `protocolo` | Protocolo de autorização da SEFAZ |
| `motivo` | Motivo de rejeição, quando disponível |

> O status local é atualizado automaticamente se o Focus retornar um estado terminal.

**Erros comuns:**
- `"NF-e X não possui referência Focus"` → NF-e ainda não foi enviada para autorização

---

### `GET /api/fiscal/exits/{id}/cartas-correcao`

Lista todas as CC-e emitidas para uma NF-e.

**Resposta esperada (`200 OK`):**
```json
[
  {
    "id": 1,
    "fiscal_exit_id": 1,
    "texto_correcao": "Corrigir razão social do destinatário para: Cliente Exemplo Comercial SA",
    "status": "autorizado",
    "numero_seq": 1,
    "created_at": "2024-05-16T10:30:00Z"
  }
]
```

---

### `GET /api/fiscal/exits/{id}/danfe`

Retorna as URLs do **DANFE** (PDF) e do **XML** da NF-e autorizada. O sistema
persiste os paths retornados pelo Focus na autorização; se não estiverem
armazenados (NF-es autorizadas antes dessa implementação), o endpoint consulta
a API Focus automaticamente e os persiste.

**Quando usar:** para exibir ou baixar o DANFE no front-end sem expor o token
Focus NF-e ao cliente — o back-end entrega a URL absoluta, e o download é feito
diretamente do CDN do Focus.

**Resposta esperada (`200 OK`):**
```json
{
  "exit_id": 1,
  "danfe_url": "https://homologacao.focusnfe.com.br/notas_fiscais/NFe35240512345678000195550010000010011000000001-nfe.pdf",
  "xml_url": "https://homologacao.focusnfe.com.br/notas_fiscais/NFe35240512345678000195550010000010011000000001-nfe.xml",
  "status": "autorizada"
}
```

| Campo | Descrição |
|---|---|
| `danfe_url` | URL absoluta do PDF do DANFE no servidor Focus NF-e |
| `xml_url` | URL absoluta do XML da NF-e no servidor Focus NF-e |
| `status` | Status atual da NF-e no banco local |

**Erros comuns:**
- `"NF-e deve estar autorizada para consultar DANFE"` → NF-e em rascunho ou cancelada
- `"token Focus NF-e não configurado"` → execute `PUT /api/fiscal/config` primeiro


---

### `GET /api/fiscal/exits/{id}/previa/xml`

XML da **prévia** da NF-e, antes de transmitir: `{"arquivo": "previa-nfe-<id>.xml", "xml": "..."}`.
Montado (`focusnfe.XMLDaPrevia`) a partir do MESMO payload que a prévia e a
transmissão enviam à Focus, no layout 4.00. A Focus não oferece XML antes da
autorização (a prévia dela devolve só PDF), e o XML oficial só nasce na
transmissão, assinado pela emissora. Por isso o da prévia sai marcado: tpAmb 2,
sem `Id`/chave, assinatura nem protocolo, sem série e com `nNF` 0 até a autorização (a Focus define os dois), totais somados em decimal, e o aviso em
`infCpl` e num comentário no topo. Não traz o que a Focus acrescenta (cNF/cDV,
autXML, infRespTec) nem o que ela completa pelo próprio cadastro (telefone e nome
fantasia do emitente, código do município do destinatário quando a nota não tem).

Conferido contra a NF-e 75 da Tecnofer autorizada em homologação: 116 campos
idênticos (itens, ICMS/IPI/PIS/COFINS/IBS/CBS, bases, alíquotas e totais); as 3
diferenças são as do parágrafo acima.

### `GET /api/fiscal/exits/{id}/xml` e `GET /api/fiscal/nfse/{code}/xml`

Devolvem o **conteúdo** do XML autorizado (não a URL) com o que identifica a
nota, para o usuário conferir os impostos e repassar o arquivo (janela "XML"
nas telas VFIS0200 e VNFS0100). Valem para nota autorizada ou cancelada.

A cópia fica em `fiscal_exits.xml_content` / `nfse.xml_content` (migração
000511): o manual da Focus não diz por quanto tempo guarda os arquivos, e o
emitente tem de guardá-los por 5 anos. O XML é baixado na autorização (falha
ali só gera aviso no log) ou, para notas antigas, na primeira consulta; depois
sai do banco sem falar com a Focus. O download confere que o arquivo é XML e
contém a chave da nota antes de gravar. O token vai só para a Focus — caminho
absoluto em outro host (S3) é baixado sem ele.

**Resposta NF-e (`200 OK`):**
```json
{ "exit_id": 1, "numero_nf": 987, "serie": "1", "chave_acesso": "4125…9876",
  "protocolo": "141250000012345", "status": "AUTHORIZED", "xml": "<?xml …" }
```
**Resposta NFS-e:** `id`, `numero_nfse`, `codigo_verificacao`, `url`, `status`, `xml`.

**Erros comuns:** nota em rascunho/rejeitada (422); nota que não foi
transmitida por este sistema, sem `focus_ref` (422); Focus ainda sem o arquivo
(422, tente de novo); Focus fora do ar (502).

**Cancelamento:** a NF-e cancelada também guarda o XML do evento de
cancelamento (`fiscal_exits.xml_cancelamento`, migração 000512), baixado no
cancelamento ou na consulta de status; a resposta traz `xml_cancelamento`. Sem
ele na Focus, a consulta ainda devolve o XML autorizado.

**Notas antigas:** a rotina `xmlnotas` (a cada 10 min, até 30 notas por ciclo,
1 s entre elas) guarda o XML das notas transmitidas que ainda não têm cópia, de
todas as empresas com token, na sessão da empresa da nota. Cada nota é tentada
no máximo uma vez por dia (`xml_tentativa_em`): a que a Focus não tem mais não
trava a fila.

**Portal do cliente:** o download do XML sai da cópia do banco quando ela existe;
sem cópia, continua vindo da Focus como a DANFE.

**Focus (conferido na homologação em 25/11/2026):** o arquivo em `/arquivos/...`
é público (não pede o token) e chega depois de dois redirecionamentos
(`/arquivos/...` → `/notas_fiscais/NFe<chave>.xml` → arquivo); chave
inexistente devolve 404.

---

### Devolução de compra (migração 000381)

NF-e de saída com `finalidade` 4, a nota de entrada em `nfe_referenciada` /
`fiscal_entry_id`, o CFOP de devolução da compra (1101→5201, 1102→5202, 2102→6202,
1556→5556...; sem correspondência, x949) e o fornecedor como
destinatário. Total ou parcial, por linha da nota de entrada.

- `GET /api/fiscal/entries/{id}/devolucao` — prévia: por item, quantidade
  comprada, já devolvida (devoluções não canceladas/rejeitadas), disponível,
  valor unitário e CFOP de devolução. Só nota **aprovada**.
- `POST /api/fiscal/devolucoes` — `{"fiscal_entry_id": 10, "data_emissao":
  "2026-10-06", "itens": [{"fiscal_entry_item_id": 55, "quantidade": 2}]}`
  (opcionais `serie`, `natureza_operacao`, endereço `dest_*`). Cria a NF-e em
  rascunho com os impostos destacados proporcionais à nota original.
- Autorização: a normal (`POST /api/fiscal/exits/{code}/authorize`). Autorizada,
  numa transação: a mercadoria sai do estoque pelo custo médio; o valor abate os
  títulos em aberto da nota (do último vencimento para o primeiro; o zerado fica
  pago); o que sobrar vira título **a receber do fornecedor**
  (`contas_receber.fornecedor_id`); a contabilização (`NFE_DEVOLUCAO`) inverte a
  da entrada. Uma vez só por nota.
- `POST /api/fiscal/devolucoes/{id}/efetivar` — refaz essa efetivação quando a
  SEFAZ autorizou mas o pós-autorização falhou.
- Cancelamento: o normal da NF-e de saída. Antes de chamar a SEFAZ confere que
  dá para desfazer (crédito do fornecedor ainda não recebido); depois devolve o
  estoque, restaura os títulos e estorna (`NFE_DEVOL_ESTORNO`).

## 5. Módulo Fiscal — NF-e de Entrada

NF-e de entrada representa compras/recebimento de mercadorias. Os impostos são
**lidos da nota do emitente** (não calculados pelo sistema).

### Fluxo (migração 000376)

O desenho segue o dos ERPs de mercado (Importador XML do Protheus — tabelas
SDS/SDT + amarração Produto × Fornecedor SA5; IntegraNF-e do Focco; Fiscal
Document Capture da Oracle; múltiplas naturezas SEV/SEZ do Protheus para o
financeiro):

1. **Importação do arquivo XML** (um ou vários de uma vez). O XML é lido por
   inteiro: chave, protocolo, natureza da operação, emitente, destinatário, cada
   item com ICMS (qualquer grupo `ICMS00…ICMS90`, `ICMSSN101…900`), IPI
   (`IPITrib`/`IPINT`), PIS/COFINS, frete/seguro/desconto/outras por item,
   pedido de compra do item (`xPed`), totais, modalidade do frete, **duplicatas**
   (`<cobr><dup>`) e forma de pagamento (`<pag>`). O XML original fica guardado
   em `fiscal_entries.xml_content`.
2. **Fornecedor** casado pelo CNPJ do emitente (com ou sem máscara no cadastro).
3. **Conciliação automática** pelo vínculo produto × fornecedor
   (`item_preferred_suppliers`): código do fornecedor (`cProd`) → código de barras
   (`cEAN`). O `cProd` **nunca** é tomado como código do nosso item. Descrição
   parecida só vira **sugestão** — item conciliado errado entra no custo errado.
   O fator de conversão do vínculo calcula a quantidade na unidade do cadastro.
4. **Plano de contas por item** sugerido pelo último uso do item, ou pela conta
   financeira do fornecedor na empresa (`supplier_enterprises.financial_account`).
5. **Valor contábil do item** = produto + frete + seguro + outras − desconto +
   IPI + ICMS-ST. A soma dos itens fecha com o total da nota (diferença de
   arredondamento vai para o maior item).
6. **Parcelas** = duplicatas do XML; sem duplicata, uma parcela à vista; nota
   com `tPag=90` (bonificação/remessa) não gera parcela (`sem_pagamento`).
   Cada parcela é **distribuída por plano de contas**, por padrão na proporção
   dos itens; o usuário pode mudar por parcela (ex.: 1ª toda EPI, 2ª toda MP).
   **Nota duplicada:** a entrada manual e o XML recusam (409) número, série e
   emitente já lançados na empresa, com `001` igual a `1`; entrada cancelada não
   conta. A checagem é de aplicação, sem índice único no banco.
7. **Aprovação** só com todos os itens conciliados e classificados, parcelas
   somando o **valor a pagar** e cada plano recebendo exatamente a sua parte,
   todo item que movimenta estoque com almoxarifado e nenhuma divergência que
   bloqueie (seção "Conferência"). Gera, **numa transação**: um título do contas
   a pagar **por parcela** (o boleto que o banco paga inteiro) com o rateio em
   `contas_pagar_rateios`; um título `RETENCAO` por imposto retido; a entrada no
   estoque; a baixa do pedido de compra; e, se configurada, a contabilização.
   Aprovar duas vezes é recusado.

Situações: `PENDING` (com pendências) → `CONFERRED` (pronta para aprovar) →
`APPROVED` → (`CANCELLED`, com estorno). `stock_status`: `PENDENTE` →
`CONCLUIDO` / `NAO_APLICA` → `ESTORNADO`.

### Operação de entrada (TES) — migração 000377

O tipo de operação de entrada (VFIS0360, `entry_operation_types`) é o
equivalente à TES: além da natureza (CFOP de entrada), diz se a nota
`movimenta_estoque`, `gera_financeiro` e se `credita_icms`, `credita_ipi` e
`credita_pis_cofins` (o imposto sem crédito vai para o custo). A operação vem do
item, senão da nota (`entry_operation_code` no cabeçalho), senão da linha do
pedido. Sem operação, tudo vale verdadeiro e o crédito acompanha o imposto
destacado. Bonificação/remessa/comodato: operação sem financeiro.

**CFOP de entrada** (`cfop_entrada`): a natureza da operação, ajustada à UF
(1 = mesmo estado, 2 = outro, 3 = exterior); sem operação, o CFOP do fornecedor
convertido (5→1, 6→2, 7→3; venda com ST x401/x403/x405 → x403; combustível
x655/x656 → x652). A UF do emitente e a da empresa decidem o primeiro dígito —
6xxx entre empresas do mesmo estado vira 1xxx. Pode ser corrigido à mão na
conciliação.

**Custo de aquisição** (`custo_aquisicao`): valor contábil menos os créditos
efetivamente aproveitados (ICMS, IPI, PIS, COFINS, IBS/CBS conforme a operação).

### Pedido de compra (3-way match)

O item é ligado à linha do pedido de compra (`purchase_order_item_code`) pelo
`xPed`/`nItemPed` do XML, pelo pedido informado na nota ou à mão
(`GET .../itens/{itemId}/pedidos`). Na aprovação, a linha é travada e:

- a parte da nota já **recebida fisicamente** (FINS0212) e ainda não faturada
  **não entra de novo** no estoque (`qtd_recebida_antes`);
- `invoiced_qty` soma a quantidade da nota; `received_qty` soma só o que entrou
  agora; o status da linha e do pedido é recalculado;
- preço e quantidade acima do pedido passam pela **tolerância de compras** do
  fornecedor: `BLOCK` impede a aprovação, `WARN` só avisa.

O almoxarifado vem do item da nota, da linha do pedido ou do cadastro do item
(`supplies_warehouse_code`, `warehouse_code`). Material com roteiro de inspeção
ativo entra no depósito de inspeção e abre a ordem de inspeção, como no
recebimento físico.

### Retenções e reforma tributária

Lidos do XML: `retTrib` (PIS/COFINS/CSLL retidos, IRRF, INSS) e
`ISSQNtot/vISSRet`; IBS/CBS/IS por item (`IBSCBS`, `IS`) e nos totais
(`IBSCBSTot`, `ISTot` — sem eles, a soma dos itens). `valor_a_pagar` = total da
nota − retenções: as parcelas fecham no líquido e cada plano encolhe na
proporção (o resto vai para os títulos de retenção). Vencimento das retenções:
PIS/COFINS/CSLL, IRRF e INSS no dia 20 do mês seguinte; ISS no dia 10 (ambos
antecipados se cair em fim de semana — confira a regra do seu município).

### Conferência (divergências)

`divergencias[]` (`nivel`, `item`, `tipo`, `mensagem`, `esperado`, `informado`):
cálculo do item e do ICMS/IPI, alíquota de IPI pela tabela NCM, alíquota
interestadual de ICMS (4% para importados — origem 1/2/3/8), NCM da nota × do
cadastro, item sem a linha do pedido citado (`PEDIDO`/`PEDIDO_ITEM`, bloqueiam),
preço e quantidade × pedido e totais da nota. Só as de nível `IMPEDE` bloqueiam.
Aviso (não bloqueia) quando a soma do valor contábil dos itens difere do `vNF`
em mais de R$ 0,05.

**Valor contábil do item (XML).** `vProd − vDesc − vICMSDeson (se indDeduzDeson=1)
+ vST + vFCPST + vFrete + vSeg + vOutro + vII + vIPI + vIPIDevol` — a mesma
composição do `vNF` da NF-e. O parser lê também `pRedBC`, `vFCP`, `vFCPST`,
`vICMSDeson`/`indDeduzDeson`, `II.vII` e `impostoDevol.IPI.vIPIDevol`.

**CFOP de entrada informado na conferência.** Aceita 1xxx–3xxx (entrada) e
5xxx–7xxx (saída, como está impresso na nota). O CFOP de saída é convertido
(`entrada.CFOPEntrada`: 5→1, 6→2, 7→3); digitar o próprio CFOP do item na nota
volta ao cálculo automático (que considera a finalidade: 1556/2556 uso e
consumo, 1551 ativo); campo vazio também. Outros dígitos iniciais são recusados.
O CFOP informado fica marcado (`fiscal_entry_items.cfop_entrada_manual`,
migração 000520) e a preparação da nota não o recalcula — antes, a gravação
seguinte da conferência ou a resolução de unidade devolvia o CFOP automático.

**Lançamento manual — base do ICMS.** Cada item envia `base_icms` (padrão: valor
total do item). Com base reduzida, o ICMS é `base × alíquota`: 18% sobre
10.094,22 = 1.816,96, não 18% sobre 14.664,00. A base pode passar do valor do
item (frete, despesas e IPI na compra para uso/consumo); base negativa ou ICMS
maior que a base são recusados. As duplicatas podem ir com
vencimento e valor livres (`parcelas[]`), copiadas da nota.

**Lançamento manual — IBS/CBS.** Cada item aceita `valor_ibs` e `valor_cbs` como
destacados na nota. Nota emitida de 01/03/2027 em diante: vão por fora do
`valor_total`, entram no total a pagar (parcela padrão e conferência das
duplicatas) e geram crédito na aprovação, pela mesma regra da entrada por XML.
Até 28/02/2027 são informativos: não somam nem creditam. A tela só mostra os
campos para emissão de 01/03/2027 em diante.
Na conferência, a distribuição das parcelas por plano de contas usa o mesmo
valor a pagar de cada item (contábil + IBS/CBS/IS por fora).

**Apuração e reapuração.** A entrada aprovada no mês grava o crédito numa linha
"a apurar" da competência; a apuração assume essa linha (débito, crédito, saldo e
título). Apurar de novo refaz a competência enquanto o título do imposto não foi
aprovado nem pago: o mesmo título muda de valor, é cancelado se o saldo virar
credor, e um título novo nasce se voltar a haver saldo a recolher. Título aprovado
ou pago trava a competência (o segundo clique devolve o que está gravado).

**Total da NF-e de entrada.** A lista e a conferência mostram o total com o
IBS/CBS/IS por fora (vNFTot) nas notas de 01/03/2027 em diante; a lista da API
traz `valor_ibs`, `valor_cbs` e `valor_is`.

**Total da NF-e de saída.** De 01/03/2027 em diante a resposta traz
`valor_total_com_tributos` (vNFTot = total + IBS/CBS por fora), que a lista de notas
mostra no lugar do `valor_total`.

### Contabilização automática

Com `contabilizar_entrada` nos parâmetros (`/api/fiscal/contabilizacao/parametros`)
a aprovação lança em `accounting_journal_entries` (`source_type` `NFE_ENTRADA`,
`entry_number` `NFE{id}-{n}`):

| Débito | Crédito | Valor |
|---|---|---|
| conta do plano de contas do item (`plano_contas.accounting_account_id`) ou a despesa padrão | Fornecedores | custo de aquisição |
| ICMS/IPI/PIS/COFINS/IBS/CBS a recuperar | Fornecedores | crédito aproveitado (sem conta configurada, o crédito vai ao custo) |
| Fornecedores | imposto retido a recolher | cada retenção |

O saldo de Fornecedores fecha no valor a pagar. Toda conta precisa ser
**analítica do plano configurado**; faltando conta, a aprovação é recusada com a
lista do que configurar. O cancelamento lança o estorno (`NFE_ENTRADA_ESTORNO`).

### Fornecedor e itens sem cadastro

- Emitente sem fornecedor no cadastro **impede** a aprovação (pendência
  `supplier_code`): sem ele o título nasce sem dono e pedido, devolução e
  vínculos de itens não funcionam. Fornecedor bloqueado ou inativo também impede.
- Fornecedor cadastrado depois da importação (VSUP0500) liga-se sozinho: ao abrir,
  conciliar ou aprovar, a nota procura o CNPJ do emitente e grava o fornecedor
  (só em nota pendente/conferida).
- `POST /api/fiscal/entries/{id}/fornecedor` — cadastra o emitente com o que o XML
  declara (razão social, fantasia, CNPJ/CPF, IE → condição de ICMS, endereço) e
  liga as notas pendentes do mesmo CNPJ. Opcionais: `supplier_type_code`,
  `payment_condition_id`, `icms_contributor`, `state_registration`.
- `POST /api/fiscal/entries/{id}/itens/{itemId}/cadastrar-item` —
  `{"warehouse_id": 3, "unidade": "KG", "tipo_uso": "CONSUMO", "nome": "..."}`
  (tudo opcional menos o almoxarifado quando a linha não tem): cria o item com a
  descrição, unidade (traduzida para a do cadastro), origem e CEST da nota,
  tipo de uso pelo CFOP de entrada, e devolve `item_code` para a conciliação.
  Grupo PDM, classificação fiscal e engenharia se completam em VENT0200.

### `POST /api/fiscal/entries/upload-xml` — importação pelo arquivo

`multipart/form-data`, campo `files` (repetível; até 50 por requisição) ou
`file`. Opcionais: `data_entrada` (AAAA-MM-DD), `purchase_order_code`.

Cada arquivo é independente: um XML inválido não impede os outros.

```json
{
  "importadas": 1,
  "com_erro": 1,
  "resultados": [
    { "arquivo": "nfe-12345.xml", "entrada": { "id": 10, "status": "PENDING", "itens": [...], "parcelas": [...], "pendencias": [...] } },
    { "arquivo": "danfe.pdf", "erro": "o arquivo não é .xml — envie o XML da nota (o DANFE em PDF não serve para importar)" }
  ]
}
```

A mesma chave já importada (e não cancelada) é recusada com conflito. Duas
importações **simultâneas** da mesma chave também: a criação tenta um advisory
lock por empresa + chave (`pg_try_advisory_xact_lock`, sem esperar — não prende
conexão do pool) e quem chega em segundo recebe `409` "a nota está sendo
importada por outro usuário".
`POST /api/fiscal/entries/upload-nfe` (`{"xml_content": "..."}`) continua
aceito e segue o mesmo fluxo.

### `POST /api/fiscal/entries/import-key` — importação pela chave

`{"chave_acesso": "41261012345678000190550010000123451000123459"}`. Baixa o XML
da nota recebida na Focus NF-e (`GET /nfes_recebidas/{chave}.xml`, exige
manifestação do destinatário) e segue exatamente o fluxo do arquivo. A nota fica
pendente para conferência.

> O endpoint antigo `POST /api/fiscal/entries/import-nfe` (aprova e movimenta o
> estoque na hora, tomando `cProd` como código do item) foi mantido por
> compatibilidade, mas a tela usa `import-key`.

### `GET /api/fiscal/entries/{id}`

Nota completa: cabeçalho (com `entry_operation_code`, IBS/CBS/IS, retenções,
`total_retencoes`, `valor_a_pagar`, `stock_status`, `cancelled_at`,
`cancel_reason`, `retencoes[]`, `divergencias[]`), `itens` (com `item_name`,
`plano_contas_*`, `centro_custo_nome`, `valor_contabil`, `fator_conversao`,
`quantidade_estoque`, `resolution_strategy`, `cfop_entrada`,
`entry_operation_*`, `movimenta_estoque`, `gera_financeiro`, `warehouse_*`,
`purchase_order_code`, `purchase_order_item_code`, `qtd_recebida_antes`,
`stock_movement_id`, `custo_aquisicao`, `item_ncm`, créditos e IBS/CBS),
`parcelas[].distribuicao`, `totais_por_conta`, `pendencias`
(`IMPEDE`/`ATENCAO`), `pode_aprovar`, `itens_conciliados`, `itens_classificados`.

### `GET /api/fiscal/entries/{id}/itens/{itemId}/pedidos?item_code=`

Linhas de pedido de compra em aberto do fornecedor para o item (do cadastro
informado ou o já conciliado): pedido, linha, quantidades pedida/recebida/
faturada, `saldo_a_faturar`, preço, `fator_estoque` e almoxarifado.

### `GET /api/fiscal/entries/{id}/itens/{itemId}/sugestoes?q=`

Itens do cadastro sugeridos para a linha: vínculo do fornecedor (código e
código de barras), descrição parecida (sem acento, sem palavras vazias) + mesmo
NCM + mesma unidade. `q` busca por nome ou código. Cada sugestão traz `score` e
`motivo`.

### `PUT /api/fiscal/entries/{id}/conciliacao`

```json
{
  "itens": [
    { "id": 31, "item_code": 77101, "plano_contas_id": 11, "lembrar_vinculo": true, "fator_conversao": 1 },
    { "id": 32, "item_code": 77102, "plano_contas_id": 12, "centro_custo_id": 3 }
  ],
  "parcelas": [
    { "numero": 1, "documento": "001", "data_vencimento": "2026-10-31", "valor": 33333.33,
      "distribuicao": [ { "plano_contas_id": 12, "centro_custo_id": 3, "valor": 33333.33 } ] },
    { "numero": 2, "documento": "002", "data_vencimento": "2026-11-30", "valor": 33333.33,
      "distribuicao": [ { "plano_contas_id": 11, "valor": 33333.33 } ] },
    { "numero": 3, "documento": "003", "data_vencimento": "2026-12-30", "valor": 33333.34,
      "distribuicao": [ { "plano_contas_id": 11, "valor": 16666.67 }, { "plano_contas_id": 12, "centro_custo_id": 3, "valor": 16666.67 } ] }
  ],
  "recalcular_distribuicao": false
}
```

- Cabeçalho: `entry_operation_code` (operação padrão dos itens) e
  `purchase_order_code`. Por item: `entry_operation_code`, `warehouse_id`,
  `purchase_order_item_code` (0 desfaz o vínculo) e `cfop_entrada` (correção
  manual; prevalece sobre o calculado).
- `lembrar_vinculo` memoriza o código do fornecedor → item (e o EAN e o fator);
  se o código apontava para outro item, o vínculo antigo perde o código.
- Sem `parcelas`, as parcelas são mantidas; a distribuição é refeita
  proporcionalmente quando a classificação mudou ou com `recalcular_distribuicao`.
- Item, plano e centro de custo são conferidos na empresa da sessão.

### `POST /api/fiscal/entries/{id}/approve`

Recusa com `VALIDACAO_DE_DOMINIO` listando as pendências e divergências que
impedem. Aprovada, a nota tem `parcelas[].conta_pagar_id`, `stock_status`
`CONCLUIDO` (ou `NAO_APLICA`) e, por item, `stock_movement_id`. Nota antiga sem
parcela recebe uma parcela única para 30 dias da emissão pelo valor a pagar. Os
créditos de ICMS/IPI/PIS/COFINS/IBS/CBS da competência são lançados; falha nesse
lançamento volta como aviso.

### `POST /api/fiscal/entries/{id}/cancelar`

`{"motivo": "mercadoria devolvida integralmente"}` (mínimo 10 caracteres). Nota
pendente só deixa de valer. Nota aprovada é **estornada numa transação**:
títulos cancelados (recusado se algum tiver pagamento ou abatimento de
adiantamento), estoque devolvido (recusado se o material já foi consumido) —
a quantidade estornada é a da entrada somada aos ajustes de estoque ligados à
nota (`ADJUSTMENT` com referência `NF_ENTRADA`/id da nota), que corrigem uma
entrada lançada errado —, pedido de compra reaberto, créditos fiscais e contabilidade estornados,
`stock_status` `ESTORNADO`. A chave volta a poder ser importada.

### `GET /api/fiscal/entries/{id}/xml`

Devolve o XML original (`application/xml`, anexo `nfe-entrada-{numero}.xml`).

### `POST /api/fiscal/entries/create` — lançamento manual

Mesmo corpo de antes, mais: `supplier_code` (opcional — sem ele o fornecedor é
procurado pelo CNPJ), `itens[].plano_contas_id`, `itens[].centro_custo_id` e
`parcelas` (`[{numero, data_vencimento, valor, documento?}]`; vazio = uma
parcela para 30 dias). A nota nasce com a mesma conferência da importação.

`itens[].aliq_icms` e `itens[].aliq_ipi` são gravados em fração, como os do
XML, e aceitam as duas formas: a fração que a tela do desktop manda (`0.18`) e o
percentual da nota (`18`). Com base e valor do imposto, vale a leitura que bate
com valor ÷ base; sem eles, acima de 1 é percentual. Alíquota zero com base e
valor informados sai da própria nota (valor ÷ base). Antes a alíquota ia gravada como veio e a conferência
(base × alíquota) acusava divergência falsa de ICMS e IPI.

### `GET /api/fiscal/entries/list`

Lista todas as NF-e de entrada.

### Notas recebidas na SEFAZ (distribuição DF-e)

Caixa de entrada com as NF-e emitidas contra o CNPJ da empresa
(`fiscal_received_documents`), via Focus NF-e (`/v2/nfes_recebidas`). Exige o
token da Focus e o CNPJ na configuração fiscal.

- `POST /api/fiscal/recebidas/sincronizar` — busca as notas novas desde a
  última versão (`fiscal_configs.dfe_ultima_versao`; até 50 páginas de 100);
  devolve `{recebidas, novas, versao}`.
- `GET /api/fiscal/recebidas?pendentes=1&q=` — lista (pendentes = ainda não
  lançadas); `q` busca emitente, CNPJ, número ou chave.
- `POST /api/fiscal/recebidas/{chave}/manifestar` —
  `{"tipo": "ciencia|confirmacao|desconhecimento|nao_realizada", "justificativa": "..."}`
  (justificativa ≥ 15 caracteres para desconhecimento e não realizada).
- `POST /api/fiscal/recebidas/{chave}/importar` — registra a ciência quando
  ainda não há manifestação (a SEFAZ só libera o XML completo depois dela) e
  importa como nota de entrada; nota cancelada pelo emitente é recusada.

- `GET /api/fiscal/recebidas/status` — `{automatico, sincronizado_em,
  ultima_tentativa, ultimo_erro, prazo_proximo, prazo_vencido,
  intervalo_minutos, alerta_prazo_dias, ambiente, aviso}`. `ambiente` vem de
  `fiscal_configs.focus_nfe_ambiente`; `aviso` só aparece em `homologacao`: a
  SEFAZ de homologação não distribui notas reais (a Focus responde `200 []`) e o
  token de homologação é recusado em produção (`401`). Lista vazia em
  homologação é configuração, não falha da sincronização.
- `PUT /api/fiscal/recebidas/automatico` (ADMIN) — `{"ativo": true}` liga a
  sincronização automática da empresa (`fiscal_configs.dfe_sync_automatico`).

**Sincronização automática.** Um agendador no processo da API
(`internal/infrastructure/dfe`) roda a cada hora (`IntervaloSincronizacaoDFe`)
para cada empresa com o automático ligado, com o contexto da própria empresa.
Cada tentativa grava `dfe_ultima_tentativa` e, em falha, `dfe_ultimo_erro`; um
erro de uma empresa não interrompe as outras.

**Prazo de manifestação.** A conclusiva (confirmação, desconhecimento ou não
realizada) tem de sair em até 180 dias da emissão (`PrazoManifestacaoDias`).
A listagem traz `prazo_manifestacao`, `dias_para_prazo` e `alerta_prazo`; `?prazo=1` filtra as
notas sem manifestação conclusiva que vencem em até 30 dias (`AlertaPrazoDias`)
ou já venceram. Ciência não conta como conclusiva.

`POST /api/fiscal/manifestacao` (VFIS0620) aceita a grafia antiga (`CIENCIA`,
`OPERACAO_NAO_REALIZADA`) e envia a que a Focus espera.

### Parâmetros da contabilização

- `GET/PUT /api/fiscal/contabilizacao/parametros` — `plan_id`,
  `fornecedores_account_id` (obrigatória), `*_recuperar_account_id` (ICMS, IPI,
  PIS, COFINS, IBS, CBS), `irrf_recolher_account_id`, `pcc_recolher_account_id`,
  `inss_recolher_account_id`, `iss_recolher_account_id`,
  `despesa_padrao_account_id`, `contabilizar_entrada`. Contas conferidas como
  analíticas do plano. Gravar exige ADMIN.
- Restante do ciclo (migração 000379): `contabilizar_pagamentos`,
  `contabilizar_recebimentos`, `contabilizar_saidas` e as contas
  `banco_padrao_account_id`, `juros_pagos_account_id`,
  `descontos_obtidos_account_id`, `clientes_account_id`,
  `juros_recebidos_account_id`, `descontos_concedidos_account_id`,
  `receita_vendas_account_id`, `icms_vendas_account_id`,
  `icms_recolher_account_id`, `icms_st_recolher_account_id`,
  `ipi_recolher_account_id`, `pis_vendas_account_id`, `pis_recolher_account_id`,
  `cofins_vendas_account_id`, `cofins_recolher_account_id`, `cmv_account_id`,
  `estoque_account_id`. Ligar um interruptor exige as contas que ele usa; a
  gravação é recusada listando as que faltam.
- `PUT /api/financial/plano-contas/{id}/conta-contabil` —
  `{"accounting_account_id": 51}` (ou `null` para desligar).
- `PUT /api/financial/contas-bancarias/{id}/conta-contabil` — o "Banco" de cada
  conta bancária na contabilização da baixa; sem vínculo, vale
  `banco_padrao_account_id`.

### Contabilização do ciclo (pagamento, recebimento, saída)

Gravada na **mesma transação** da operação (`journal.Gravar`); o cancelamento
grava o estorno (`journal.Estornar`, partidas invertidas).

| Operação (`source_type`) | Débito | Crédito |
|---|---|---|
| Pagamento de título (`PAGAMENTO_CP`) | Fornecedores — ou o imposto retido a recolher, quando o título é a guia da retenção (`contas_pagar.retencao_tipo`); título sem nota usa a conta do plano de contas do rateio | Banco (valor pago) e Descontos obtidos |
| Juros/multa do pagamento | Juros e multas pagos | Banco |
| Recebimento (`RECEBIMENTO_CR`) | Banco e Descontos concedidos | Clientes — ou Fornecedores, quando é o crédito de uma devolução de compra |
| Juros do recebimento | Banco | Juros recebidos |
| NF-e de saída autorizada (`NFE_SAIDA`) | Clientes | Receita de vendas |
| Impostos da venda | ICMS/PIS/COFINS sobre vendas | ICMS, ICMS-ST, IPI, PIS, COFINS a recolher |
| Custo da venda | CMV | Estoque (custo médio da baixa) |
| Cancelamento da saída (`NFE_SAIDA_ESTORNO`) | estorno de tudo acima | |

Juros e multa do atraso incidem sobre **o que está sendo quitado agora**
(valor pago + desconto), não sobre o saldo inteiro — na baixa parcial a multa
não é cobrada duas vezes.

---

## 6. CT-e (Conhecimento de Transporte)

O CT-e é registrado localmente para fins de custeio do frete e vinculação com NF-e de entrada. **A autorização na SEFAZ via Focus está disponível** (ver `POST /api/fiscal/cte/{code}/authorize` abaixo) — o registro local continua sendo o ponto de partida.

### `POST /api/fiscal/cte/create`

**Request:**
```json
{
  "numero_cte": 800,
  "serie": "001",
  "data_emissao": "2024-05-10",
  "data_entrada": "2024-05-12",
  "cnpj_emitente": "33000167000101",
  "razao_social_emitente": "Transportadora Nacional SA",
  "uf_emitente": "SP",
  "cfop": "1352",
  "valor_frete": 450.00,
  "valor_seguro": 50.00,
  "valor_outros": 0.00,
  "valor_total": 500.00,
  "valor_icms": 60.00,
  "base_icms": 500.00,
  "aliq_icms": 0.12,
  "cst_icms": "00",
  "tipo_rateio": "VALOR",
  "fiscal_entry_id": 1
}
```

| Campo | Descrição |
|---|---|
| `tipo_rateio` | `"VALOR"` (padrão) ou `"PESO"` — como o frete é rateado entre NF-es |
| `fiscal_entry_id` | Vincula o CT-e à NF-e de entrada correspondente |

**Resposta esperada (`201 Created`):** objeto do CT-e com ID gerado.

---

### `GET /api/fiscal/cte/list`

Lista todos os CT-es.

### `GET /api/fiscal/cte/{id}`

Retorna um CT-e por ID.

---

### `POST /api/fiscal/cte/{code}/authorize`

Transmite o CT-e para a SEFAZ via Focus (escopo `fiscal:authorize`). Exige que o
CT-e tenha sido criado com o campo **`emission_data`** — um JSON com o detalhe de
emissão exigido pelo documento. O **emitente** é preenchido automaticamente a partir
da configuração fiscal; valores e ICMS, quando ausentes no `emission_data`, são
herdados do CT-e registrado.

**`emission_data` (exemplo):**
```json
{
  "natureza_operacao": "Prestação de serviço de transporte",
  "tipo_cte": 0,
  "tipo_servico": 0,
  "modal": "01",
  "uf_inicio": "PR", "municipio_inicio": "Curitiba",
  "uf_fim": "SP", "municipio_fim": "São Paulo",
  "tomador_servico": 3,
  "remetente":   { "cnpj": "52454668000102", "nome": "TECNOFER FABRICACAO E MONTAGEM DE ESTRUTURAS METALICAS LTDA", "uf": "PR", "codigo_municipio": "4106902" },
  "destinatario":{ "cnpj": "98765432000188", "nome": "Destinatário SA", "uf": "SP", "codigo_municipio": "3550308" },
  "produto_predominante": "Peças metálicas",
  "valor_carga": 50000.00,
  "valor_total_prestacao": 500.00,
  "icms": { "situacao_tributaria": "00", "base_calculo": 500.00, "aliquota": 12.0, "valor": 60.00 }
}
```

**O que acontece:** monta o payload Focus CT-e, chama `POST /v2/cte?ref=...`, faz
*poll* até estado terminal e, autorizado, grava `chave_acesso`, `protocolo` e
`focus_ref`, mudando o status para `AUTORIZADO`.

**Resposta esperada (`200 OK`):** o CT-e atualizado com `status: "AUTORIZADO"`,
`chave_acesso`, `protocolo` e `focus_ref`.

**Erros comuns:**
- `"CT-e X não possui emission_data..."` → crie o CT-e com o campo `emission_data`
- `"token Focus NF-e não configurado"` → configure em `PUT /api/fiscal/config`
- `"Focus CT-e: ..."` → rejeição da SEFAZ (mensagem encaminhada)

---


### Frete sobre compras (migração 000380)

O CT-e da transportadora que trouxe a mercadoria (`fiscal_freight_documents`),
ligado a uma ou mais NF-e de entrada **aprovadas**. A migração também deu
empresa ao `fiscal_cte` (antes cada empresa via os CT-e das outras).

- `POST /api/fiscal/fretes/upload-xml` — multipart `file` (XML do CT-e) e
  opcionais `data_vencimento`, `tipo_rateio`; as NF-e citadas em `infDoc`
  que existem aprovadas na empresa já vêm ligadas.
- `POST /api/fiscal/fretes` / `PUT /api/fiscal/fretes/{id}` — manual:
  `numero`, `serie`, `data_emissao`, `cnpj_transportadora`,
  `nome_transportadora`, `valor_frete`, `base_icms`, `aliq_icms`, `valor_icms`,
  `credita_icms`, `tipo_rateio` (`VALOR`, `QUANTIDADE`, `PESO`),
  `data_vencimento`, `notas_ids`. Só frete pendente se edita.
- `GET /api/fiscal/fretes?status=` · `GET /api/fiscal/fretes/{id}`.
- `POST /api/fiscal/fretes/{id}/lancar` — numa transação: rateia o custo
  (frete − ICMS creditado) entre os itens das notas; a parte do que **ainda está
  no estoque** vira movimento `AJUSTE_CUSTO` (só valor, recalcula o custo
  médio) e a do que já foi consumido vai para despesa; gera o título da
  transportadora; contabiliza (`FRETE_COMPRA`).
- `POST /api/fiscal/fretes/{id}/cancelar` — `{"motivo": "..."}` (≥ 10
  caracteres). Desfaz custo, título e contabilização (`FRETE_COMPRA_ESTORNO`);
  recusado se o título já foi pago.

## 7. Módulo Financeiro — Cadastros Base

### 7.1 Contas Bancárias

#### `POST /api/financial/contas-bancarias/create`

```json
{
  "banco": "341",
  "agencia": "1234",
  "conta": "56789",
  "digito": "0",
  "descricao": "Conta Principal Itaú",
  "titular": "Empresa Teste LTDA",
  "saldo_inicial": 10000.00,
  "chave_pix": "empresa@email.com",
  "tipo_chave_pix": "email"
}
```

**Resposta:** `201 Created` com o objeto da conta incluindo `id`.

#### `GET /api/financial/contas-bancarias/list`

Retorna lista de todas as contas bancárias com saldo atual.

---

### 7.2 Condições de Pagamento

#### `POST /api/financial/condicoes-pagamento/create`

```json
{
  "nome": "30/60/90",
  "parcelas": "30,60,90"
}
```

O campo `parcelas` é uma string de dias separados por vírgula. `"0"` = à vista.

---

### 7.3 Plano de Contas

#### `POST /api/financial/plano-contas/create`

```json
{
  "codigo": "3.1.01",
  "descricao": "Receita com Vendas de Produtos",
  "tipo": "RECEITA",
  "natureza": "CREDITO",
  "parent_code": "3.1",
  "nivel": 3
}
```

| `tipo` | Valores | Descrição |
|---|---|---|
| `tipo` | `RECEITA`, `DESPESA`, `ATIVO`, `PASSIVO`, `PATRIMONIO` | Classificação contábil |
| `natureza` | `DEBITO`, `CREDITO` | Natureza do lançamento |

`tipo`, `natureza` e conta-pai são conferidos no cadastro: conta-pai que não
existe, está inativa, é de **outro tipo** ou **já recebe lançamento** (conta pai é
só agrupadora) responde **422**; código repetido, **409**.
`nivel` ausente é calculado pelos segmentos do código (`3.1.01` → 3). Sem
`parent_code`, o pai é tirado do código (`4.1.01` → `4.1`) quando essa conta existe e
aceita a filha; se não aceita, a conta fica sem pai (v1.19.36 — as contas soltas da
Usimac nasceram assim).

---

### 7.3.1 Manutenção do plano de contas e do centro de custo

Plano de contas e centro de custo financeiros podem ser alterados, desativados e
excluídos — **só quando isso não muda o que já foi lançado**:

| Rota | O que faz |
|---|---|
| `GET /plano-contas/cadastro` · `GET /centros-custo/cadastro` | lista ativos **e** inativos (a tela de cadastro); `/list` continua só com ativos (as telas que escolhem). O plano de contas sai em **ordem natural** (`ordem_natural(codigo)`, migração 000423): `2.1.10` depois de `2.1.9`, não logo abaixo de `2.1.1`; vale também para o plano contábil |
| `GET /plano-contas/{id}/uso` · `GET /centros-custo/{id}/uso` | `{"em_uso": bool, "usos": [{"onde", "quantidade"}]}` |
| `PUT /plano-contas/{id}` · `PUT /centros-custo/{id}` | altera (ADMIN e USER) |
| `DELETE /plano-contas/{id}` · `DELETE /centros-custo/{id}` | exclui — **só ADMIN**; responde 204 |

Regras (nos casos de uso, `financial_uc/manutencao_cadastro_uc.go`):

- **Uso** = títulos a pagar e a receber, rateios de título, itens e rateios de
  parcela de nota de entrada, rateio de frete, regras de rateio de custo indireto
  e, para o centro, referências do plano contábil (ECD). Para a conta, também as
  **contas filhas**. Metade dessas colunas não tem FK — a conferência é feita no
  código, não confiada ao banco.
- **Com uso**, só `descricao`, a situação (`is_active`) e a **conta-pai** mudam.
  Trocar código, tipo ou natureza responde **409** listando o uso: reclassificaria
  títulos e notas já lançados (o DRE de um mês fechado mudaria de linha). A saída
  é cadastrar uma conta nova e desativar a antiga. A conta-pai muda porque nenhum
  lançamento guarda o pai — é só a árvore (v1.19.36, pedido da Usimac).
- **Conta agrupadora** (o único uso são as filhas) troca tipo e natureza quando
  **todas** as filhas já são do tipo novo — é o conserto de um grupo cadastrado
  errado; filha de outro tipo responde 409 dizendo qual. O código segue travado.
- **Conta-pai nova** (no cadastro ou na troca): existe, ativa, do **mesmo tipo**, sem
  lançamento próprio e sem ciclo (não é a própria conta nem descendente dela);
  `nivel` recalculado. A conta que já é pai e continua pai não é reconferida no uso.
- Ainda não travado: lançar título ou nota numa conta que já é pai (os caminhos de
  lançamento conferem só "existe e está ativa").
- **Desativar** com conta filha ativa → 409; **reativar** com a conta-pai inativa
  → 409. Inativo some das escolhas, e o histórico continua apontando para ele.
- **Excluir** com uso → 409 (a mensagem sugere desativar).

O corpo do `PUT` é o do cadastro mais `is_active` (nulo mantém a situação).

---

### 7.4 Centros de Custo

**Cadastro único (migração 447).** As rotas `/api/financial/centros-custo/*`
são um adaptador do cadastro único `cost_centers` + `cost_center_gestao` (o
código da empresa): a tabela `centros_custo` virou `centros_custo_legado`. A
tela é a VCTB0102 (VFIN0130 abre nela). A conferência de uso antes de excluir é
a mesma dos dois lados (`cost_center.UsosDoCentro`). Veja `docs/dev/custos.md`
§2.

**Regras no lançamento** (`create_conta_pagar_uc.go`): o centro tem de estar
ativo e dentro da vigência; a conta com `exige_centro_custo` (plano de contas,
VFIN0120) não aceita parte de rateio — nem título sem rateio — sem centro. Na
nota de entrada, o item com centro e sem conta (nem da linha do pedido) recebe a
conta padrão do centro.

#### `POST /api/financial/centros-custo/create`

```json
{
  "codigo": "CC-001",
  "descricao": "Produção",
  "tipo": "PRODUTIVO"
}
```

---

## 8. Contas a Pagar

### `POST /api/financial/contas-pagar/create`

```json
{
  "numero_documento": "NF-5500",
  "tipo_documento": "NF-e",
  "fornecedor_id": 3,
  "fiscal_entry_id": 1,
  "data_emissao": "2024-05-10",
  "data_vencimento": "2024-06-10",
  "valor_bruto": 5450.00,
  "desconto": 0.00,
  "parcela_numero": 1,
  "parcela_total": 1,
  "forma_pagamento": "transferencia",
  "plano_contas_id": 5,
  "centro_custo_id": 2,
  "observacao": "Compra de insumos"
}
```

**Resposta:** `201 Created` com `"status": "pendente"`.

---

### `POST /api/financial/contas-pagar/{id}/approve`

Aprova ou rejeita a conta a pagar (workflow de aprovação).

```json
{
  "motivo_rejeicao": null
}
```

Para rejeitar: `{ "motivo_rejeicao": "Nota fiscal com divergência de valores" }`.

---

### `POST /api/financial/contas-pagar/{id}/baixar`

Registra o pagamento (baixa). Operação **atômica**: atualiza a conta, lança no fluxo de caixa e atualiza o saldo da conta bancária.

```json
{
  "conta_bancaria_id": 1,
  "valor_pago": 5450.00,
  "data_pagamento": "2024-06-10",
  "observacao": "Pago via TED"
}
```

**Pagamento parcial:** informe `valor_pago` menor que o saldo. O sistema mantém o registro com o restante a pagar.

**Desconto obtido:** `"desconto": 50.00` (decimal) abate a dívida sem sair do
caixa. `valor_pago + desconto` não pode passar do saldo (bruto − pago − desconto
já dado − adiantamento abatido). Com `contabilizar_pagamentos`, o desconto é
creditado em Descontos obtidos.

**Resposta esperada (`200 OK`):** objeto atualizado com `"status": "pago"` (ou `"parcial"` se pagamento parcial).

---

### `POST /api/financial/contas-pagar/{id}/cancel`

Cancela uma conta a pagar que ainda não foi paga.

**Request:** `{}`

---

### `GET /api/financial/contas-pagar/list`

Lista contas a pagar com filtros opcionais via query string:
- `?status=pendente` — `pendente`, `aprovado`, `pago`, `cancelado`
- `?start_date=2024-01-01&end_date=2024-12-31`
- `?fornecedor_id=3`

---

### `GET /api/financial/contas-pagar/{id}`

Retorna uma conta a pagar por ID.

---

### `GET /api/financial/contas-pagar/aging`

Relatório de aging (vencimento) para contas a pagar. Agrupa por faixa de atraso.

**Resposta esperada:**
```json
{
  "a_vencer": 15000.00,
  "vencido_ate_30": 3000.00,
  "vencido_31_60": 1500.00,
  "vencido_61_90": 500.00,
  "vencido_acima_90": 200.00,
  "total": 20200.00
}
```

---

### Rateio do título por plano de contas (múltiplas naturezas)

Um título do contas a pagar pode ser distribuído entre vários planos de contas /
centros de custo (`contas_pagar_rateios`). O título continua sendo um só — o
boleto que o banco paga inteiro —, e o rateio diz para onde vai cada parte.

- `POST /api/financial/contas-pagar/create` aceita
  `"rateios": [{"plano_contas_id": 11, "centro_custo_id": 3, "valor": 600}, ...]`;
  a soma tem de fechar com `valor_bruto`. Com um plano só, ele vai também para a
  capa (`plano_contas_id`).
- `GET /api/financial/contas-pagar/list` devolve `rateios` em cada título; o
  filtro `plano_contas_id`/`centro_custo_id` casa pela capa **ou** pelo rateio.
- `GET /api/financial/contas-pagar/por-plano-contas?start_date&end_date&date_field&status&fornecedor_id`
  agrupa por plano/centro de custo: `qtd_titulos`, `valor_total`, `valor_pago`
  (proporcional ao pagamento do título), `valor_aberto`, `valor_vencido`.

### Financiamentos e empréstimos (migração 000519, tela VFIN0220)

Contrato (`financiamentos`) com cronograma (`financiamento_parcelas`); cada
parcela gera um título em `contas_pagar` (`tipo_documento = 'FINANCIAMENTO'`,
documento `<contrato> k/N`, `parcela_pai_id` = 1º título) na mesma transação.

- `POST /api/financial/financiamentos/simular` — calcula sem gravar.
- `POST /api/financial/financiamentos` — grava contrato, parcelas e títulos.
- `GET /api/financial/financiamentos?status=&busca=` e `GET .../{id}` — com a
  situação de cada título (pago, em aberto, cancelado), saldo devedor e próximo
  vencimento.
- `POST /api/financial/financiamentos/{id}/cancelar` — cancela os títulos em
  aberto sem baixa e sem adiantamento abatido; o contrato fica `QUITADO` se alguma parcela foi paga, senão
  `CANCELADO`.

Sistemas: `PRICE` (PMT = P·i·(1+i)^n / ((1+i)^n − 1)), `SAC`, `PARCELA_FIXA`
(taxa implícita por bisseção quando há valor financiado; o float serve só à busca
da taxa, arredondada a 8 casas — valores em `decimal`) e `SEM_JUROS`. Price e
parcela fixa: o saldo segue a conta exata e o principal de cada mês é a
diferença dos saldos arredondados, então toda parcela tem o mesmo valor e o
principal soma o financiado. SAC e sem juros: amortização truncada no centavo,
a última leva a diferença. Recusa taxa acima de 100% a.m., valor acima de
NUMERIC(15,2) e parcela de R$ 0,00. Vencimento mensal no mesmo dia, limitado ao último dia do
mês. Até 600 parcelas. Principal e juros vão para planos distintos no rateio do
título quando `plano_contas_juros_id` é informado. Número do contrato único por
empresa entre os não cancelados. Isolamento: FK composta (empresa, id) e
`instalar_conferencia_de_empresa()`; fornecedor, conta bancária e planos são
conferidos na empresa do contexto.

---

## 9. Contas a Receber

Criada automaticamente ao autorizar uma NF-e de saída, ou manualmente.

### `POST /api/financial/contas-receber/create`

```json
{
  "numero_documento": "NF-1001",
  "cliente_id": 7,
  "fiscal_exit_id": 1,
  "data_emissao": "2024-05-15",
  "data_vencimento": "2024-06-15",
  "valor_bruto": 10650.00,
  "desconto": 0.00,
  "parcela_numero": 1,
  "parcela_total": 1,
  "forma_pagamento": "boleto",
  "observacao": "Venda de equipamentos"
}
```

---

### `POST /api/financial/contas-receber/{id}/baixar`

Baixa uma conta a receber. Operação **atômica**: atualiza o saldo da conta bancária, lança no fluxo de caixa e baixa o registro.

```json
{
  "conta_bancaria_id": 1,
  "valor_recebido": 10650.00,
  "data_recebimento": "2024-06-15",
  "observacao": "Recebido via PIX"
}
```

**Recebimento parcial:** informe `valor_recebido` menor que o saldo. Um novo registro com o restante é criado automaticamente.

**Desconto concedido:** `"desconto": 50.00` (decimal), na mesma regra do pagamento.
O título a receber pode ser de **fornecedor** (`fornecedor_id`, crédito de uma
devolução de compra) em vez de cliente.

---

### `POST /api/financial/contas-receber/{id}/cancel`

Cancela uma conta a receber não baixada.

---

### `GET /api/financial/contas-receber/aging`

Aging de contas a receber por faixa de vencimento.

---

## 10. Fluxo de Caixa & Saldos

### `GET /api/financial/fluxo-caixa?start_date=2024-01-01&end_date=2024-12-31`

Extrato real do fluxo de caixa (entradas e saídas efetivadas) por período.

**Resposta esperada:**
```json
[
  {
    "data": "2024-05-15",
    "tipo": "ENTRADA",
    "valor": 10650.00,
    "descricao": "Recebimento NF-1001",
    "conta_bancaria_id": 1,
    "conciliado": false
  }
]
```

---

### `GET /api/financial/fluxo-projetado?start_date=2024-05-01`

Projeção de caixa futura baseada em contas a pagar e a receber ainda em aberto.

**Resposta esperada:**
```json
[
  {
    "data_vencimento": "2024-06-10",
    "tipo": "SAIDA",
    "valor": 5450.00,
    "descricao": "CP: NF-5500"
  },
  {
    "data_vencimento": "2024-06-15",
    "tipo": "ENTRADA",
    "valor": 10650.00,
    "descricao": "CR: NF-1001"
  }
]
```

---

### `GET /api/financial/saldo-contas`

Saldo atual de todas as contas bancárias.

**Resposta esperada:**
```json
[
  {
    "id": 1,
    "banco": "341",
    "descricao": "Conta Principal Itaú",
    "saldo_atual": 15200.00
  }
]
```

---

## 11. Apuração de Impostos

### `POST /api/financial/apuracao-impostos`

Apura os impostos de um período (competência). Consolida ICMS, IPI, PIS e COFINS das NF-es autorizadas do período. A partir de 01/2027 também apura IBS e CBS (débito do retrato da NF-e de saída, crédito dos itens de entrada com `gera_credito_ibscbs`); veja §43.

**Request:**
```json
{
  "competencia": "2024-05"
}
```

O formato da competência é `YYYY-MM`.

**Resposta esperada (`201 Created`):**
```json
{
  "competencia": "2024-05",
  "valor_icms_saidas": 12000.00,
  "valor_icms_entradas": 6000.00,
  "saldo_icms": 6000.00,
  "valor_ipi_saidas": 500.00,
  "valor_ipi_entradas": 250.00,
  "saldo_ipi": 250.00,
  "valor_pis_saidas": 1650.00,
  "valor_pis_entradas": 825.00,
  "saldo_pis": 825.00,
  "valor_cofins_saidas": 7600.00,
  "valor_cofins_entradas": 3800.00,
  "saldo_cofins": 3800.00,
  "status": "apurado"
}
```

---

### `GET /api/financial/apuracao-impostos/{competencia}`

Retorna uma apuração já realizada. Ex: `GET /api/financial/apuracao-impostos/2024-05`.

---

## 12. Relatórios

Todos os relatórios exigem query params `?start=YYYY-MM-DD&end=YYYY-MM-DD` (exceto aging e ficha técnica).

Todos são **da empresa da sessão** (livros, apuração de créditos/débitos,
produtos vendidos/produzidos, histórico de custos, curvas ABC, compras do
período, DRE). Custo médio de um item = custo total ÷ quantidade somados nos
almoxarifados da empresa — antes, o JOIN com um saldo por almoxarifado
multiplicava a quantidade vendida e misturava o custo de outras empresas.

### R01 — Livro de Entradas
`GET /api/financial/relatorios/livro-entradas?start=2024-01-01&end=2024-12-31`

Lista todas as NF-e de entrada do período com seus itens e impostos.

**Resposta esperada:**
```json
[
  {
    "id": 1,
    "data_entrada": "2024-05-12",
    "numero_nf": 5500,
    "cnpj_emitente": "11222333000181",
    "razao_social_emitente": "Fornecedor XYZ LTDA",
    "valor_total": 5450.00,
    "valor_icms": 600.00,
    "valor_ipi": 250.00,
    "valor_pis": 82.50,
    "valor_cofins": 380.00
  }
]
```

---

### R02 — Livro de Saídas
`GET /api/financial/relatorios/livro-saidas?start=2024-01-01&end=2024-12-31`

Lista todas as NF-e de saída autorizadas do período.

---

### R03 — Impostos das Saídas
`GET /api/financial/relatorios/impostos-saidas?start=2024-01-01&end=2024-12-31`

Breakdown de impostos por CFOP nas saídas: ICMS, IPI, PIS, COFINS, DIFAL, diferido.

---

### R04 — Impostos das Entradas
`GET /api/financial/relatorios/impostos-entradas?start=2024-01-01&end=2024-12-31`

Créditos de impostos aproveitados nas entradas.

---

### R05 — DRE (Demonstração do Resultado)
`GET /api/financial/relatorios/dre?start=2024-01-01&end=2024-12-31`

DRE com **CMV real** calculado usando `stock_balances.avg_cost` (custo médio ponderado).

**Resposta esperada:**
```json
{
  "receita_bruta": 120000.00,
  "deducoes": 15000.00,
  "receita_liquida": 105000.00,
  "cmv": 62000.00,
  "lucro_bruto": 43000.00,
  "despesas_operacionais": 12000.00,
  "resultado_operacional": 31000.00
}
```

---

### R09 — Aging Receber Detalhado
`GET /api/financial/relatorios/aging-receber`

Detalhe de cada título em aberto com número de dias de atraso e cliente.

---

### R10 — Aging Pagar Detalhado
`GET /api/financial/relatorios/aging-pagar`

Detalhe de cada conta a pagar em aberto com dias de atraso e fornecedor.

---

### R11 — Extrato por Fornecedor
`GET /api/financial/relatorios/extrato-fornecedor/{id}?start=2024-01-01&end=2024-12-31`

Todas as contas a pagar (pagas e pendentes) de um fornecedor específico.

---

### R12 — Extrato por Cliente
`GET /api/financial/relatorios/extrato-cliente/{id}?start=2024-01-01&end=2024-12-31`

Todas as contas a receber de um cliente específico.

---

### R13 — Produtos Vendidos
`GET /api/financial/relatorios/produtos-vendidos?start=2024-01-01&end=2024-12-31`

Produtos vendidos no período com quantidade, receita, CMV (custo médio ponderado) e margem bruta.

**Resposta esperada:**
```json
[
  {
    "item_code": 10,
    "description": "Computador Portátil",
    "quantidade_vendida": 10,
    "receita_total": 10000.00,
    "cmv_total": 6000.00,
    "margem_bruta": 4000.00,
    "margem_percentual": 0.40
  }
]
```

---

### R14 — Produtos Produzidos
`GET /api/financial/relatorios/produtos-produzidos?start=2024-01-01&end=2024-12-31`

Produção do período com custo real da ordem de produção.

---

### R15 — Histórico de Custos
`GET /api/financial/relatorios/historico-custos?start=2024-01-01&end=2024-12-31`

Evolução do custo médio ponderado de cada item ao longo do tempo.

---

### R16 — Ficha Técnica com Custo
`GET /api/financial/relatorios/ficha-tecnica/{item_code}`

Estrutura do item (`item_structures`, linhas ativas e vigentes hoje) com o custo
unitário de cada componente (custo médio ponderado dos almoxarifados da empresa)
e o custo total. Antes consultava tabelas que não existem (`boms`/`bom_items`) e
sempre falhava.

**Resposta esperada:**
```json
[
  {
    "componente_code": 20,
    "componente_descricao": "Processador",
    "quantidade": 1,
    "unidade": "UN",
    "custo_unitario": 800.00,
    "custo_total_componente": 800.00
  }
]
```

---

### R17 — Curva ABC de Clientes
`GET /api/financial/relatorios/curva-abc-clientes?start=2024-01-01&end=2024-12-31`

Ranking de clientes por receita com classificação A/B/C usando acumulado percentual (janela SQL `SUM OVER`).

**Resposta esperada:**
```json
[
  {
    "cliente_id": 7,
    "razao_social": "Cliente Exemplo SA",
    "total_compras": 85000.00,
    "percentual_acumulado": 0.42,
    "classificacao": "A"
  }
]
```

> Classificação: A = até 80% acumulado, B = 80–95%, C = acima de 95%.

---

### R18 — Curva ABC de Produtos
`GET /api/financial/relatorios/curva-abc-produtos?start=2024-01-01&end=2024-12-31`

Ranking de produtos por receita com classificação A/B/C.

---

### R19 — Compras no Período
`GET /api/financial/relatorios/compras-periodo?start=2024-01-01&end=2024-12-31`

Resumo de compras por fornecedor e por produto, com valores de impostos recuperáveis.

---

## 13. Conciliação Bancária (OFX)

### `POST /api/financial/conciliacao/{conta_id}/importar-ofx`

Importa um arquivo de extrato bancário OFX e tenta conciliar automaticamente com o fluxo de caixa.

Suporta dois formatos:
- **OFX 1.x (SGML):** formato legado, usado pela maioria dos bancos brasileiros
- **OFX 2.x (XML):** detectado automaticamente pelo prefixo `<?xml`

**Request:**
```json
{
  "ofx_content": "OFXHEADER:100\nDATA:OFXSGML\n...<OFX>...</OFX>"
}
```

**O que acontece internamente:**
1. Parse do arquivo OFX (suporta datas `YYYYMMDD`, `YYYYMMDDHHMMSS`, `YYYYMMDDHHMMSS.000[-TZ]`). Arquivo que não é OFX é recusado com `422`.
2. Deduplicação por hash SHA-256 de `(conta_id | data | valor | FitID)`. Quando a MESMA chave se repete
   no mesmo arquivo (a Caixa manda FITID `000000` em vários lançamentos), a 2ª, 3ª… ocorrência ganha
   `|#n` na chave: são lançamentos distintos, e reimportar o arquivo gera os mesmos hashes. A 1ª
   ocorrência mantém o hash de sempre — o que já está gravado nos extratos importados.
3. Cada transação é salva em `extrato_bancario` com `ON CONFLICT DO NOTHING`.
4. **Auto-match:** casa cada linha pendente com o movimento de `fluxo_caixa` da mesma conta, mesmo
   sentido e mesmo valor, o mais próximo da data em até ±3 dias.
5. O saldo do arquivo (`<LEDGERBAL><BALAMT>`) volta na resposta para conferência com o do sistema.

**Resposta (`200 OK`):**
```json
{
  "importados": 7, "duplicados": 0, "conciliados": 1, "ignorados": 0, "pendentes": 6,
  "banco_do_arquivo": "104", "conta_do_arquivo": "579582733",
  "periodo_inicio": "04/11/2026", "periodo_fim": "10/11/2026",
  "saldo_do_arquivo": "8991.50", "data_saldo_do_arquivo": "10/11/2026"
}
```

| Campo | Significado |
|---|---|
| `importados` | Transações novas gravadas |
| `duplicados` | Transações que já existiam (hash idêntico) — ignoradas |
| `conciliados` | Linhas casadas automaticamente com o fluxo de caixa |
| `pendentes` | Linhas da conta (desta e de importações anteriores) que esperam conciliação manual |
| `saldo_do_arquivo` | Saldo informado pelo banco, quando o arquivo traz `LEDGERBAL` |

### Extrato e conciliação manual (VFIN0620, aba *Extrato e conciliação*)

| Rota | Faz |
|---|---|
| `GET /api/financial/conciliacao/{conta_id}/extrato?situacao=pendente\|conciliado&data_inicio=&data_fim=` | Linhas do extrato com o movimento casado, `resumo` (pendentes, conciliados, créditos/débitos pendentes) e `saldo_sistema` |
| `POST /api/financial/conciliacao/{conta_id}/auto` | Roda o auto-match de novo (depois de baixar títulos) → `{conciliados, pendentes}` |
| `GET /api/financial/conciliacao/extrato/{id}/candidatos` | Movimentos não conciliados da mesma conta, sentido e valor, do mais próximo ao mais distante da data |
| `POST /api/financial/conciliacao/extrato/{id}/conciliar` `{"fluxo_caixa_id": N}` | Casa a linha com o movimento |
| `POST /api/financial/conciliacao/extrato/{id}/lancar` `{"descricao": "..."}` | Cria o movimento no caixa (tarifa, IOF, aplicação…), atualiza o saldo da conta e concilia → `201` |
| `POST /api/financial/conciliacao/extrato/{id}/desfazer` | Solta a linha; se o movimento nasceu do extrato, apaga o movimento e devolve o saldo |

**Regras** (`entity.ExtratoBancario`): só casa movimento da MESMA conta, mesmo sentido (crédito ↔
`ENTRADA`, débito ↔ `SAIDA`) e mesmo valor; nenhum dos dois pode estar conciliado com outra coisa.
A data não é regra — boleto e TED compensam dias depois. Recusa é `422`; linha ou movimento de outra
empresa é `404`. As escritas travam as duas linhas (`FOR UPDATE`).

**Movimento lançado pelo extrato:** grava `fluxo_caixa.extrato_hash` = hash da linha e não tem título
(`contas_pagar_id`/`contas_receber_id` nulos). É essa marca que faz o *desfazer* apagá-lo. Não gera
lançamento contábil: tarifa e IOF lançados aqui não chegam à contabilidade.

**Saldo da conta:** `contas_bancarias.saldo_inicial` é o saldo CORRENTE — a baixa, o adiantamento e o
lançamento pelo extrato o atualizam no mesmo gesto em que gravam o movimento. `GetSaldoConta` e
`GetSaldoConsolidado` devolvem esse valor; até a v1.18.0 somavam por cima os movimentos conciliados,
o que dobraria o saldo no primeiro extrato conciliado.

---

## 14. Validação de CNPJ/CPF

O pacote `internal/pkg/validation` expõe funções de validação usadas internamente.

```go
validation.ValidateCNPJ("12.345.678/0001-95")  // true
validation.ValidateCPF("123.456.789-09")         // true
validation.ValidateCNPJOrCPF("98765432000188")   // detecta automaticamente
```

**Regras implementadas:**
- Remove pontuação antes de validar
- Rejeita strings com todos os dígitos iguais (ex: `"11111111111"`)
- Calcula dois dígitos verificadores conforme algoritmo oficial (módulo 11)
- Para CNPJ: pesos `5,4,3,2,9,8,7,6,5,4,3,2` (1° dígito) e `6,5,4,3,2,9,8,7,6,5,4,3,2` (2° dígito)
- Para CPF: pesos `10..2` e `11..2`

---

## 15. Limitações conhecidas

| Item | Situação |
|---|---|
| **Endereço do emitente na NF-e** | Implementado. Configure via `PUT /api/fiscal/config` com os campos `logradouro`, `numero`, `bairro`, `municipio`, `codigo_municipio`, `cep` e `telefone`. Esses valores são enviados diretamente ao Focus NF-e. |
| **CT-e — autorização SEFAZ** | **Implementado.** Além do registro local, o CT-e pode ser autorizado na SEFAZ via Focus em `POST /api/fiscal/cte/{code}/authorize`. Os dados de remetente/destinatário/tomador/modal/municípios são enviados no campo `emission_data` (JSON) na criação; o emitente vem da config fiscal. Ver seção 6. |
| **Adiantamentos (advance payment)** | **Implementado.** Módulo de adiantamentos (`/api/financial/adiantamentos`): registra o adiantamento com movimento de caixa e aplica o saldo sobre contas a pagar/receber. Ver seção 40. |
| **Nota Fiscal de Serviços (NFS-e)** | **Implementado.** Módulo NFS-e (modelo ABRASF) via Focus em `/api/fiscal/nfse`: criação, autorização, cancelamento, consulta e listagem, com cálculo de ISS. Ver seção 41. |
| **Substituição Tributária (ST)** | **Implementado.** O motor calcula a ST quando o item informa `mva_pct` (MVA, podendo já ser a MVA ajustada). Fórmula: `BaseST = (BaseICMS + IPI) × (1 + MVA) × (1 − red_base_st_pct)` e `ICMS-ST = BaseST × alíq. interna do destino − ICMS próprio`. A alíquota interna do destino é resolvida da tabela de ICMS interno (interestadual) ou da config (interno), podendo ser sobreposta por `aliq_interna_destino_st`. O CST é promovido a `10`/`70` e os valores (`base_icms_st`, `aliq_icms_st`, `valor_icms_st`, `mva`) são persistidos por item e somados na nota; também são enviados no payload Focus NF-e. |
| **DANFE e XML** | **Implementado.** Ao autorizar a NF-e, os paths do DANFE e do XML são persistidos em `fiscal_exits.danfe_path` e `xml_path`. Consulte `GET /api/fiscal/exits/{id}/danfe` para obter as URLs absolutas (ver seção 4). |
| **Múltiplos ambientes simultâneos** | A config de ambiente (homologação/produção) é global. Não há separação por empresa. |

---

## 16. Parâmetros Fiscais — Cadastros de Apoio

### Dispositivos Legais

Cadastro de dispositivos legais referenciados nos parâmetros de ICMS/IPI.

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/support/dispositivos-legais/` | Criar dispositivo legal |
| `PUT /api/fiscal/support/dispositivos-legais/` | Atualizar dispositivo legal |
| `GET /api/fiscal/support/dispositivos-legais/` | Listar dispositivos (`?only_active=false` para inativos) |
| `GET /api/fiscal/support/dispositivos-legais/{code}` | Buscar por código |
| `GET /api/fiscal/support/dispositivos-legais/tipo/{type}` | Filtrar por tipo (`ICMS`, `IPI`, `LAUDO`, `PIS`, `COFINS`) |

**Payload `POST`:**
```json
{
  "type": "ICMS",
  "description": "Art. 12 do Dec. 45.490/2000 — Isenção ICMS"
}
```

---

### Naturezas de Operação (CFOP)

Cadastro dos códigos CFOP e suas classificações.

**Tabela oficial (migração 445).** A migração carrega a "Tabela de CFOP" do
Portal Nacional da NF-e — Informe Técnico 2023.002 v2.10, publicada em
04/09/2026, 619 códigos (Convênio s/nº de 15/12/1970, Anexo II) — com título,
nota explicativa, vigência e os indicadores da SEFAZ (`ind_nfe`, `ind_devol`,
`ind_retor`, `ind_remes`, `ind_anula`, `ind_comunica`, `ind_transp`,
`ind_comb`, `ind_exc_ibscbs`, `oficial`). Antes nenhuma migração carregava a
tabela e cada base tinha só o que alguém digitou (a Usimac não tinha nenhum:
a VFIS0300 aparecia vazia). Código já cadastrado mantém a descrição e os campos
da empresa (utilização, DIFAL, doação…). O `PUT` sem `description_full`,
`origem_clas_ipi` ou `codigo_anexo_sn` mantém o valor gravado.

**Conferência na prévia e na autorização** (`fiscal_uc/cfop_da_nota.go`):
impede CFOP fora da tabela, inativo, fora da vigência na data de emissão, não
permitido em NF-e, e CFOP de devolução (`ind_devol`) sem a nota referenciada
(na nota ou por item).

**Sugestão no faturamento do pedido** (`cfopDaLinha`): item comprado ou de
terceiro (`engineering_type` 1 ou 2) vendido com o CFOP de produção (x101,
x107, x401) sai com o de revenda (x102, x108, x403); o contrário não é forçado.

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/support/cfops/` | Criar CFOP |
| `PUT /api/fiscal/support/cfops/` | Atualizar CFOP |
| `GET /api/fiscal/support/cfops/` | Listar CFOPs (`?only_active=false`) |
| `GET /api/fiscal/support/cfops/{code}` | Buscar por código (ex: `5102`) |
| `GET /api/fiscal/support/cfops/direcao/{direction}` | Filtrar por direção (`ENTRADA`/`SAIDA`) |

**Payload `POST`:**
```json
{
  "code": 5102,
  "description": "Venda de mercadoria adquirida ou recebida de terceiros",
  "utilization": "INDUSTRIALIZACAO_COMERCIO",
  "ind_operacao": "NORMAL",
  "tipo_utilizacao": "NORMAL",
  "difal": false,
  "doacao": false
}
```

**Enums:**
- `utilization`: `INDUSTRIALIZACAO_COMERCIO` | `IMOBILIZADO` | `USO_CONSUMO`
- `ind_operacao`: `NORMAL` | `ENERGIA_ELETRICA` | `TELECOMUNICACAO`
- `tipo_utilizacao`: `NORMAL` | `VENDA_COMERCIAL_EXPORTADORA` | `COMPRA_FIM_ESPECIFICO_EXPORTACAO` | `EXPORTACAO`

---

### Parâmetros Básicos de ICMS/IPI por NCM/Item

Tabela simplificada de alíquotas e CSTs por NCM/Item + UF + Tipo de Operação. Para parametrização completa com FCI, DIFAL, substituição tributária, diferimento, benefícios fiscais e hierarquia de busca, utilize o módulo **Seção 28 — Cadastro de Redução/Substituição/Diferimento**.

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/support/parametros-icms-ipi/` | Criar parâmetro |
| `PUT /api/fiscal/support/parametros-icms-ipi/` | Atualizar parâmetro |
| `GET /api/fiscal/support/parametros-icms-ipi/` | Listar todos (`?only_active=false`) |
| `GET /api/fiscal/support/parametros-icms-ipi/{id}` | Buscar por ID |
| `GET /api/fiscal/support/parametros-icms-ipi/uf/{uf}` | Filtrar por UF (ex: `SP`) |
| `GET /api/fiscal/support/parametros-icms-ipi/item/{itemCode}` | Filtrar por código de item |
| `GET /api/fiscal/support/parametros-icms-ipi/ncm/{ncmCode}` | Filtrar por NCM |

**Payload `POST` (campos obrigatórios):**
```json
{
  "uf": "SP",
  "ncm_code": "84149000",
  "operation_type": "SAIDA",
  "icms_pct_contrib": 12.0,
  "icms_pct_non_contrib": 12.0,
  "cst_icms_contrib": "00",
  "cst_icms_non_contrib": "00"
}
```

> Forneça `ncm_code` **ou** `item_code` (nunca ambos). O campo `uf` é obrigatório.

**Enums `operation_type`:** `AMBAS` | `ENTRADA` | `SAIDA` | `CUSTOS`

---

## 17. Localização — Países e UFs

### Países

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/location/countries/` | Criar país |
| `PUT /api/location/countries/` | Atualizar país |
| `GET /api/location/countries/` | Listar países (`?only_active=false`) |
| `GET /api/location/countries/{sigla}` | Buscar por sigla (ex: `BRA`) |
| `GET /api/location/countries/{sigla}/ufs` | Listar UFs de um país |

**Payload `POST`:**
```json
{
  "sigla": "BRA",
  "name": "Brasil",
  "ddi": "55",
  "bacen_code": "1058",
  "sis_comex": "BR"
}
```

### UFs

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/location/ufs/` | Criar UF |
| `PUT /api/location/ufs/` | Atualizar UF |
| `GET /api/location/ufs/` | Listar UFs (`?only_active=false`) |
| `GET /api/location/ufs/{sigla}` | Buscar por sigla (ex: `SP`) |

> As 27 UFs brasileiras são **pré-populadas** pela migration `000125_countries_ufs.up.sql`.

---

## 18. Classificação de Itens

Cadastro hierárquico de classificações de itens. Usa **máscaras** para definir o formato dos códigos.

### Máscaras de Classificação

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/items/classifications/masks/` | Criar máscara |
| `PUT /api/items/classifications/masks/` | Atualizar máscara |
| `GET /api/items/classifications/masks/` | Listar máscaras (`?only_active=false`) |
| `GET /api/items/classifications/masks/{code}` | Buscar máscara por código |
| `GET /api/items/classifications/masks/{maskID}/items` | Listar classificações de uma máscara |

### Classificações

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/items/classifications/` | Criar classificação |
| `PUT /api/items/classifications/` | Atualizar classificação |
| `GET /api/items/classifications/{maskCode}/{code}` | Buscar classificação por máscara + código |
| `GET /api/items/classifications/{parentID}/children` | Listar filhos de uma classificação |

**Payload `POST` classificação:**
```json
{
  "code": "01.01",
  "mask_code": 1,
  "description": "Matéria-Prima Metálica",
  "parent_code": "01"
}
```

> O nível hierárquico (`level`) é calculado automaticamente a partir do `parent_code`.

---

## 19. Preços da Tabela de Vendas

Manutenção de preços por item dentro de uma tabela de vendas (migration `000127`).

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/customers/support/sales-tables/` | Criar tabela de vendas |
| `GET /api/customers/support/sales-tables/` | Listar tabelas de vendas |
| `POST /api/customers/support/sales-tables/{tableID}/prices/` | Criar preço na tabela |
| `GET /api/customers/support/sales-tables/{tableID}/prices/` | Listar preços da tabela |
| `GET /api/customers/support/sales-tables/{tableID}/prices/{itemCode}` | Buscar preço por item |
| `PUT /api/customers/support/sales-tables/prices/` | Atualizar preço (envia `id` no body) |
| `DELETE /api/customers/support/sales-tables/prices/{id}` | Excluir preço por ID |

**Payload `POST`:**
```json
{
  "sales_table_id": 1,
  "item_code": "10001",
  "price": 149.90,
  "ume": "UN",
  "umc": "CX",
  "price_conv": 12.0,
  "situation": "ATIVO",
  "blocked": false,
  "observation": "Preço especial cliente A"
}
```

**Enums `situation`:** `ATIVO` | `INATIVO` | `PROMOCIONAL`

> O par `(sales_table_id, item_code)` é único. A conversão de preço entre unidades é gerida pelos campos `ume`, `umc` e `price_conv`.

---

## 20. Tipos de Movimento de Estoque

Cadastro de tipos de movimento de estoque — define o comportamento de cada movimentação (migration `000127`).

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/estoque/tipos-movimento/` | Criar tipo de movimento |
| `PUT /api/estoque/tipos-movimento/` | Atualizar tipo de movimento |
| `GET /api/estoque/tipos-movimento/` | Listar (`?only_active=false`) |
| `GET /api/estoque/tipos-movimento/{id}` | Buscar por ID |
| `GET /api/estoque/tipos-movimento/sigla/{sigla}` | Buscar por sigla |

**Payload `POST`:**
```json
{
  "sigla": "ENT",
  "description": "Entrada por compra",
  "usage_type": "COMPRAS",
  "entry_order": true,
  "exit_order": false,
  "considers_consumption": false,
  "updates_avg_cost": true,
  "is_adjustment": false,
  "updates_cycle_count": false,
  "shows_in_summary": true,
  "entry_exit": "ENTRADA",
  "generates_fci_movement": false,
  "is_active": true
}
```

**Enums `usage_type`:** `PRODUCAO` | `COMPRAS` | `VENDAS` | `GERAL` | `AJUSTE` | `TRANSFERENCIA`

**Enums `entry_exit`:** `ENTRADA` | `SAIDA` | `TRANSFERENCIA` | `AMBOS`

---

## 21. Tipo de Nota Fiscal Saída — Campos Estendidos

Os campos abaixo foram adicionados à entidade `Tipo de NF Saída` pela migration `000126`.

### Novos campos fiscais

| Campo | Tipo | Descrição |
|-------|------|-----------|
| `description_nf` | string | Descrição específica para o corpo da NF |
| `impostos_nfe` | enum | Impostos que incidem no documento |
| `cfop_id` | int64 | CFOP padrão associado ao tipo de NF |
| `dispositivo_legal_ipi_id` | int64 | Dispositivo legal para IPI |
| `dispositivo_legal_icms_id` | int64 | Dispositivo legal para ICMS |
| `dispositivo_legal_icms_st_id` | int64 | Dispositivo legal para ICMS-ST |
| `dispositivo_legal_pis_id` | int64 | Dispositivo legal para PIS |
| `dispositivo_legal_cofins_id` | int64 | Dispositivo legal para COFINS |
| `hierarchy_ipi/icms/icms_st/pis/cofins` | string | Hierarquia de busca de alíquota por imposto |
| `ipi_transfer_sales_table_id` | int64 | Tabela de vendas para transferência IPI |

**Enum `impostos_nfe`:** `ICMS` | `IPI` | `PIS` | `COFINS` | `ICMS_IPI` | `TODOS`

### Flags SPED/SINTEGRA

| Flag | Descrição |
|------|-----------|
| `lista_valor_contabil` | Inclui valor contábil no SPED |
| `lista_registro_saida` | Lista registro de saída |
| `lista_icms_ipi` | Lista ICMS/IPI no livro fiscal |
| `sintegra_sped_fiscal` | Inclui no SINTEGRA/SPED |

### Flags de cálculo e comportamento

| Flag | Descrição |
|------|-----------|
| `calc_fomentar` | Calcula incentivo FOMENTAR/PRODUZIR |
| `excecao_fomentar` | Exceção ao benefício FOMENTAR |
| `comp_ress_ret_st` | Complemento/ressarcimento de ICMS-ST retido |
| `calc_reducao` | Aplica redução de base de cálculo |
| `complemento_itens` | NF complementar de itens |
| `busca_tipo_nf` | Busca automática do tipo de NF |
| `icms_st_ult_entrada` | Base ICMS-ST = valor da última entrada |
| `somente_consulta_lotes` | Apenas consulta lotes, não movimenta |
| `calc_imp_ibpt` | Calcula impostos IBPT (lei da transparência) |
| `cred_presumido_icms` | Usa crédito presumido de ICMS |
| `ciap` | Integra ao CIAP (crédito IPI/ICMS ativo permanente) |
| `vlr_agregado_base_subst` | Usa valor agregado como base de substituição |
| `contrato_facon` | Operação de facção/beneficiamento |
| `desc_icms_licitacoes` | Desconto ICMS em licitações |
| `sisdeclara` | Envia para SISDECLARA |

### Códigos de classificação

| Campo | Descrição |
|-------|-----------|
| `cod_clas_trib` | Código de classificação tributária |
| `cod_clas_trib_trib_reg` | Código de classificação para regime tributário |
| `cod_motivo_rest_comp_icms_st` | Código do motivo de ressarcimento/complemento ICMS-ST |
| `cod_beneficio_fiscal` | Código do benefício fiscal (cBenef) |

---

## 22. Motivos de Transferência DAPI

Cadastro de motivos de transferência utilizados na DAPI (migration `000128`).

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/support/motivos-transferencia-dapi/` | Criar motivo |
| `PUT /api/fiscal/support/motivos-transferencia-dapi/` | Atualizar motivo |
| `GET /api/fiscal/support/motivos-transferencia-dapi/` | Listar (`?only_active=false`) |
| `GET /api/fiscal/support/motivos-transferencia-dapi/{code}` | Buscar por código |

**Payload `POST`:**
```json
{
  "code": "01",
  "reason": "Transferência entre estabelecimentos",
  "destination": "SP",
  "valid_from": "2024-01-01",
  "is_active": true
}
```

---

## 23. Códigos de Ajuste ICMS — Tabela 5.1.1

Códigos de ajuste de apuração ICMS do SPED Fiscal (Tabela 5.1.1), por UF (migration `000128`).

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/support/codigos-ajuste-apuracao-icms/` | Criar código |
| `PUT /api/fiscal/support/codigos-ajuste-apuracao-icms/` | Atualizar código |
| `GET /api/fiscal/support/codigos-ajuste-apuracao-icms/` | Listar (`?only_active=false`) |
| `GET /api/fiscal/support/codigos-ajuste-apuracao-icms/{id}` | Buscar por ID |

**Payload `POST`:**
```json
{
  "code": "SP10000000",
  "uf": "SP",
  "description": "Ajuste a crédito — ICMS antecipado",
  "valid_from": "2024-01-01",
  "is_active": true
}
```

> O par `(code, uf)` é único.

---

## 24. Códigos de Ajuste ICMS — Tabelas 5.2 / 5.3 / 5.6 / 5.7

Códigos de ajuste para operações específicas: benefícios fiscais, incentivos, contribuições e estornos (migration `000128`).

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/support/codigos-ajuste-icms/` | Criar código |
| `PUT /api/fiscal/support/codigos-ajuste-icms/` | Atualizar código |
| `GET /api/fiscal/support/codigos-ajuste-icms/` | Listar (`?only_active=false`) |
| `GET /api/fiscal/support/codigos-ajuste-icms/{id}` | Buscar por ID |

**Payload `POST`:**
```json
{
  "uf": "SP",
  "code": "SP20000100",
  "description": "Benefício fiscal — isenção parcial",
  "table_ref": "5.2",
  "valid_from": "2024-01-01",
  "is_active": true
}
```

**Enums `table_ref`:** `5.2` | `5.3` | `5.6` | `5.7`

> A chave única é `(uf, code, table_ref)`.

---

## 25. Linhas de Apuração de ICMS

Linhas do bloco E do SPED Fiscal (apuração de ICMS) (migration `000128`).

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/support/linhas-apuracao-icms/` | Criar linha |
| `PUT /api/fiscal/support/linhas-apuracao-icms/` | Atualizar linha |
| `GET /api/fiscal/support/linhas-apuracao-icms/` | Listar (`?only_active=false`) |
| `GET /api/fiscal/support/linhas-apuracao-icms/{code}` | Buscar por código |

**Payload `POST`:**
```json
{
  "code": "E110",
  "description": "Saldo credor do período anterior",
  "line_type": "CREDITO",
  "accepts_entries": true,
  "nature": "Saldo credor transportado",
  "is_active": true
}
```

**Enums `line_type`:** `DEBITO` | `CREDITO` | `SALDO` | `DEDUCAO` | `OUTROS`

---

## 26. Lançamentos Resumo de ICMS

Resumo de ICMS por período, UF e CFOP — alimenta o bloco C do SPED Fiscal (migration `000128`).

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/support/lancamentos-resumo-icms/` | Criar lançamento |
| `PUT /api/fiscal/support/lancamentos-resumo-icms/` | Atualizar lançamento |
| `GET /api/fiscal/support/lancamentos-resumo-icms/` | Listar (`?only_active=false`) |
| `GET /api/fiscal/support/lancamentos-resumo-icms/{id}` | Buscar por ID |
| `POST /api/fiscal/support/lancamentos-resumo-icms/{id}/notas` | Adicionar nota ao lançamento |
| `GET /api/fiscal/support/lancamentos-resumo-icms/{id}/notas` | Listar notas do lançamento |

**Payload `POST` lançamento:**
```json
{
  "period": "2024-01",
  "uf": "SP",
  "cfop_id": 5,
  "icms_base": 10000.00,
  "icms_value": 1200.00,
  "is_active": true
}
```

**Payload `POST` nota:**
```json
{
  "note_number": "000123456",
  "note_series": "1",
  "emitter_cnpj": "12.345.678/0001-90",
  "issue_date": "2024-01-15",
  "item_value": 5000.00,
  "icms_base": 5000.00,
  "icms_value": 600.00
}
```

> O par `(period, uf, cfop_id)` é único por lançamento.

---

## 27. Apuração do Simples Nacional

Registro da apuração mensal do Simples Nacional por anexo (migration `000129`).

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/support/apuracao-simples-nacional/` | Criar apuração |
| `PUT /api/fiscal/support/apuracao-simples-nacional/` | Atualizar apuração |
| `GET /api/fiscal/support/apuracao-simples-nacional/` | Listar (`?only_active=false`) |
| `GET /api/fiscal/support/apuracao-simples-nacional/{period}/{annex}` | Buscar por período e anexo |

**Payload `POST`:**
```json
{
  "period": "2024-01",
  "annex": "I",
  "receita_interna": 80000.00,
  "receita_externa": 20000.00,
  "folha_pagamento": 15000.00,
  "receita_bruta_12m": 1200000.00,
  "simples_recolhido": 8500.00,
  "aliquota_nominal": 7.30,
  "aliquota_efetiva": 6.84,
  "aliquota_efetiva_icms": 1.25,
  "parcela_deduzir": 5940.00,
  "observation": "Apuração referente ao mês de janeiro/2024",
  "is_active": true
}
```

**Enums `annex`:** `I` | `II` | `III` | `IV` | `V` | `VI`

> O par `(period, annex)` é único. `period` deve estar no formato `YYYY-MM`.

---

## 28. Cadastro de Redução / Substituição / Diferimento de ICMS/IPI

> **Unificado em `icms_ipi_tax_params` (VFIS0320) — migração 000433.** Este
> cadastro nunca entrou no cálculo da nota: a regra gravada aqui era ignorada.
> A migração copiou cada regra para a VFIS0320 da mesma empresa
> (`origem_reducao_id` = id daqui; item e cliente convertidos de id para código;
> fornecedor em `supplier_code`) e ampliou os percentuais da VFIS0320 para 4
> casas. Regra com vínculo de outra empresa ou sem item/NCM não é copiada (a
> migração informa quantas). `POST`/`PUT` passam a responder 422 apontando a
> VFIS0320; as leituras continuam, para o desktop antigo abrir a tela. O
> "estabelecimento" daqui era o da própria empresa e não tem equivalente.
> O que segue documenta o formato antigo.

Tabela de parametrização avançada de ICMS por item, NCM, UF, tipo de operação e segmento de cliente. Implementa a hierarquia de busca em 11 níveis (preferencial > item+máscara+cliente+estabelecimento > classificação).

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/icms-reducao/` | Criar registro |
| `PUT /api/fiscal/icms-reducao/` | Atualizar registro |
| `GET /api/fiscal/icms-reducao/` | Listar (`?uf=SP&item_id=123&active=true`) |
| `GET /api/fiscal/icms-reducao/find` | Buscar regra prioritária (`?uf=SP&item_id=1&customer_id=2&op_type=SAIDA`) |
| `GET /api/fiscal/icms-reducao/{id}` | Buscar por ID |

**Payload `POST` (campos obrigatórios mínimos):**
```json
{
  "uf": "SP",
  "operation_type": "SAIDA",
  "icms_pct_contrib": 12.0,
  "icms_pct_non_contrib": 12.0,
  "cst_icms_contrib": "00",
  "cst_icms_non_contrib": "00"
}
```

**Campos opcionais principais:**
- `item_id`, `item_mask`, `ncm_code` — escopo do item
- `customer_id`, `establishment_id`, `supplier_id`, `market_segment_id` — escopo do parceiro
- `invoice_type_out_id`, `invoice_type_in_id` — restringir ao tipo de nota
- `is_preferential: true` — sobrepõe qualquer outra regra (nível 1 da hierarquia)
- Campos de redução: `icms_red_pct_contrib`, `icms_red_target_contrib` (`BASE`|`PERCENTUAL`)
- Campos de diferimento: `icms_deferral_pct`, `icms_deferral_target`
- Campos de substituição tributária: `icms_subst_pct_contrib`, `mod_bc_icms_st`
- Campos FCI: `fci_icms_pct`, `fci_reduce_base`
- Campos DIFAL EC 87/2015: `difal_icms_red_pct`, `difal_icms_type`

**Enums:**
- `operation_type`: `ENTRADA` | `SAIDA` | `AMBAS` | `CUSTOS`
- `icms_red_target_contrib` / `icms_deferral_target` / `ipi_red_target_*`: `BASE` | `PERCENTUAL`

---

## 29. Aba Adicionais do Resumo de ICMS (C197 / Processos Judiciais)

Registros adicionais vinculados a um lançamento resumo de ICMS (tabela 5.x SPED). Mapeiam indicadores de arrecadação, processos judiciais e códigos DIEF.

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/icms-resumo-adicionais/` | Adicionar registro adicional |
| `GET /api/fiscal/icms-resumo-adicionais/{id}` | Listar adicionais do lançamento resumo `id` |

**Payload `POST`:**
```json
{
  "summary_entry_id": 42,
  "arrecadacao_indicator": "SEFAZ",
  "processo": "0012345-12.2023.8.26.0001",
  "description": "Decisão judicial — suspensão ICMS ST"
}
```

**Enums `arrecadacao_indicator`:** `SEFAZ` | `JUSTICA_FEDERAL` | `JUSTICA_ESTADUAL` | `OUTROS`

---

## 30. Restituição / Ressarcimento / Complementação de ICMS ST

Módulo para registro e geração de pedidos de restituição de ICMS ST conforme STF RE 593.849/MG. Mapeia os registros SPED Fiscal C180, C181, C185, C186, 1250 e 1251.

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/icms-st-restituicao/` | Criar pedido |
| `PUT /api/fiscal/icms-st-restituicao/` | Atualizar pedido |
| `GET /api/fiscal/icms-st-restituicao/` | Listar (`?empresa_id=1&period=2024-01&uf=SP`) |
| `GET /api/fiscal/icms-st-restituicao/{id}` | Buscar por ID |

**Payload `POST`:**
```json
{
  "empresa_id": 1,
  "period": "2024-01",
  "restitution_type": "RESTITUICAO",
  "uf": "SP",
  "orig_doc_model": "55",
  "orig_doc_number": "000001234",
  "orig_doc_date": "2024-01-15T00:00:00Z",
  "orig_emitter_cnpj": "12.345.678/0001-90",
  "item_code": "PROD-001",
  "cfop": "6102",
  "cst_icms": "10",
  "icms_st_base": 1000.00,
  "icms_st_aliq": 12.0,
  "icms_st_value": 120.00,
  "icms_st_base_restitution": 850.00,
  "icms_st_value_restitution": 102.00
}
```

**Enums `restitution_type`:** `RESTITUICAO` | `RESSARCIMENTO` | `COMPLEMENTACAO`

> `period` deve estar no formato `YYYY-MM`. O par `(empresa_id, period, uf)` pode ter múltiplos registros (um por nota/item).

---

## 31. Notas Especiais de Ajuste

Notas fiscais complementares e de ajuste emitidas para correção de apuração de ICMS. Suporta geração automática de lançamento resumo (`auto_generate_summary`). Tipo `COMPLEMENTAR` complementa base/alíquota; tipo `AJUSTE` gera linha de ajuste na apuração.

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/fiscal/notas-especiais/` | Criar nota (status inicial: RASCUNHO) |
| `PUT /api/fiscal/notas-especiais/` | Atualizar nota |
| `GET /api/fiscal/notas-especiais/` | Listar (`?empresa_id=1&period=2024-01`) |
| `GET /api/fiscal/notas-especiais/{id}` | Buscar nota por ID |
| `POST /api/fiscal/notas-especiais/{id}/itens` | Adicionar item à nota |
| `GET /api/fiscal/notas-especiais/{id}/itens` | Listar itens da nota |

**Payload `POST` nota:**
```json
{
  "empresa_id": 1,
  "purpose": "AJUSTE",
  "issue_date": "2024-01-31T00:00:00Z",
  "period": "2024-01",
  "cfop_id": 12,
  "icms_apuracao_line_id": 3,
  "adjustment_code_id": 7,
  "auto_generate_summary": true,
  "total_value": 5000.00,
  "total_icms": 600.00,
  "observation": "Ajuste referente ao diferimento parcial"
}
```

**Payload `POST` item:**
```json
{
  "item_code": "MP-001",
  "description": "Matéria Prima X",
  "quantity": 100.0,
  "unit": "KG",
  "unit_value": 50.0,
  "total_value": 5000.00,
  "icms_base": 5000.00,
  "icms_pct": 12.0,
  "icms_value": 600.00,
  "cst_icms": "00",
  "cfop_id": 12
}
```

**Enums `purpose`:** `COMPLEMENTAR` | `AJUSTE`
**Enums `status`:** `RASCUNHO` | `EMITIDA` | `CANCELADA`

> O campo `period` deve estar no formato `YYYY-MM`. A sequência dos itens é atribuída automaticamente.

---

## 32. SPED Contábil — ECD (Escrituração Contábil Digital)

Módulo de escrituração contábil com geração do arquivo SPED ECD (Blocos 0, I, J, 9). Cobre plano de contas, contas contábeis, lançamentos contábeis e demonstrativos financeiros.

### Planos de Contas

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/accounting/plans/` | Criar plano de contas |
| `GET /api/accounting/plans/` | Listar planos |

**Payload:** (`status`: `I` em montagem, `A` ativo, `X` inativo)
```json
{
  "plan_number": 1,
  "description": "Plano de Contas 2026",
  "valid_from": "2026-01-01",
  "valid_to": "",
  "status": "A"
}
```

### Contas Contábeis

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/accounting/accounts/` | Criar conta |
| `GET /api/accounting/accounts/` | Listar contas (`?plan_id=1`) |

**Payload:** (`nature_code`: `D` devedora, `C` credora; só conta analítica recebe lançamento)
```json
{
  "plan_id": 1,
  "parent_id": null,
  "account_number": "1.1.1.01",
  "description": "Caixa",
  "nature_code": "D",
  "reduced_code": null,
  "requires_cost_center": false,
  "valid_from": "2026-01-01",
  "is_analytic": true
}
```

### Lançamentos Contábeis

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/accounting/journal-entries/` | Criar lançamento (partida simples débito × crédito) |
| `GET /api/accounting/journal-entries/` | Listar (`?plan_id=1&from=2026-01-01&to=2026-01-31`) |

A empresa do lançamento é **sempre a da sessão**: `empresa_id` enviado pelo
cliente é ignorado (antes, a tela mandava 1 fixo e uma empresa lia/lançava na
contabilidade da outra).

**Payload:**
```json
{
  "plan_id": 1,
  "entry_date": "2026-01-31",
  "entry_number": "M1738281600000",
  "batch_number": "",
  "debit_account_id": 10,
  "credit_account_id": 25,
  "value": 5000.00,
  "history_code": "",
  "description": "Venda de mercadorias ref. NF 1234",
  "entry_type": "MANUAL"
}
```

### Demonstrativos Contábeis

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/accounting/demonstratives/` | Criar demonstrativo (DRE, BP, etc.) |

**Payload:**
```json
{
  "empresa_id": 1,
  "type": "DRE",
  "period": "2024-01",
  "name": "DRE Janeiro 2024"
}
```

### Geração do Arquivo SPED ECD

| Endpoint | Descrição |
|----------|-----------|
| `POST /api/accounting/sped/ecd` | Gerar arquivo SPED Contábil (ECD) |

**Payload:**
```json
{
  "empresa_id": 1,
  "period": "2024-01",
  "cnpj": "12.345.678/0001-90",
  "razao_social": "Empresa Exemplo S.A.",
  "municipio": "São Paulo",
  "uf": "SP"
}
```

O endpoint retorna o arquivo `.txt` pipe-delimitado como attachment (`Content-Disposition: attachment`), pronto para transmissão à SEFAZ via PVA.

**Blocos gerados:** `0000`, `0001`, `0990`, `I001`, `I010`, `I050`, `I100`, `I200`, `I300`, `I350`, `I990`, `J001`, `J005`, `J100`, `J150`, `J990`, `K001`, `K990`, `9001`, `9900`, `9990`, `9999`

---

## 33. Cadastro de Fornecedores (integração fiscal)

O cadastro de fornecedores/transportadoras é documentado em detalhe em
[`cadastros-fornecedor.md`](cadastros-fornecedor.md). Esta seção resume os
pontos que tocam o módulo fiscal.

### Campos fiscais do fornecedor

- **Contrib. ICMS** (`icms_contributor`): `CONTRIBUINTE`, `NAO_CONTRIBUINTE` ou
  `ISENTO` — usado no enquadramento da NF de entrada.
- **Inscrição Estadual** (`state_registration`): obrigatória, exceto para fornecedores
  do tipo `TRANSPORTADORA`, `TRANSP_REDESP` ou `REDESPACHO`.
- **Tipo Frete** (`freight_type`): default do frete no pedido de compra / NF de entrada.
- **Registro M.A.**, **Obr. Vitícola**, **MEI**, **GLN** e os campos de consulta SEFAZ
  (situação de recebimento, última consulta) compõem o cadastro.

### Vínculo por empresa (pasta Empresas → `supplier_enterprises`)

Por empresa, o fornecedor define a **conta financeira**, o checkbox **IPI**, a
**tabela de preço de compra** e o **Tipo de NF default** (`default_invoice_type_id`),
usado na entrada conforme a hierarquia do sistema (Cadastro de Redução/Substituição
de ICMS → Cadastro de Fornecedores).

### Redução / Substituição / Diferimento de ICMS

A regra de ICMS/IPI (`icms_ipi_tax_params.supplier_code`, VFIS0320 — migração
000433, que unificou a antiga `icms_reduction_substitutions`) pode ser restrita a
um fornecedor: vale só na entrada; na nota de saída é ignorada. O fornecedor tem
de ser da empresa (conferido na inclusão e na alteração).

### Provider de defaults

`GET /api/suppliers/{code}/purchasing-defaults?enterprise=<código>` retorna, num único
payload, os defaults consumidos pelo pedido de compra e pela entrada fiscal: condição
de pagamento, tipo de frete, contribuinte de ICMS, inscrição estadual, conta
financeira, Tipo de NF default e tabela de preço de compra.

---

## 34. Cadastro de Classificações Fiscais

Cadastro da **classificação fiscal de mercadorias** (migration `000137`), base para o
cálculo de I.I., IPI, PIS, COFINS e ICMS por item. Tabela `fiscal_classifications` +
filhas `fiscal_classification_languages` (idiomas) e
`fiscal_classification_export_attributes` (atributos de exportação SISCOMEX).

### Campos

- Identificação: **Classificação** (`code`), **Descrição**, **NCM**, **CEST**, **Ex Tarifário**.
- **IPI**: `ipi_rate` + `ipi_indicator` (`PERCENTUAL`/`VALOR`), **Apuração** (periodicidade),
  CST IPI entrada/saída, **UN p/ IPI**, **UN de Tributação**.
- **PIS** e **COFINS**: alíquota + indicador, CST entrada/saída, **COFINS Majorado**,
  além de variantes **ST**, **Consumo** (com CSTs), **Retenção** (com CST), **Redução**
  (com CST) e **Desconto ZF** (Zona Franca de Manaus) para PIS e COFINS.
- **ICMS**: modalidade da BC (`mod_bc_icms`) e da BC ST (`mod_bc_icms_st`).
- **CBS/IBS**: `cod_clas_trib` e `cod_clas_trib_trib_reg` (Tributação Regular).
- **Obs Fiscal** (`obs_fiscal`): texto incorporado à tag `infAdFisco` da NF-e.

### Pastas

- **Idiomas** — descrição da classificação por idioma.
- **Atributos de Exportação** — por NCM: código, descrição, domínio e vigência
  (`start_date`/`end_date`); a mesma NCM pode ter vários atributos/domínios.

### Endpoints (`/api/fiscal-classifications`)

- `POST /` — criar (gera `code`); `PUT /` — atualizar; `GET /` — listar
  (`?only_active=false` inclui inativas); `GET /{code}` — obter (com idiomas e atributos).
- `POST /languages` — adicionar/atualizar descrição por idioma.
- `POST /export-attributes` — adicionar atributo de exportação.

> Esta classificação será consumida pelo cálculo de impostos do item do Pedido de
> Compra (%IPI da classificação, hierarquia com o Cadastro de Redução/Substituição de
> ICMS — seção 28) nas fases seguintes do módulo de compras.

> O par `(empresa_id, period)` identifica um ECD. Utilize um plano de contas ativo com pelo menos uma conta analítica antes de gerar o arquivo.

---

## 34-A. CIAP — Crédito do ICMS do Ativo Permanente (VFIS0345, migração 448)

LC 87/1996, art. 20, § 5º; EFD ICMS/IPI, Bloco G (Guia Prático 3.1.8 — leiaute
de G110, G125, G130, G140, 0300, 0305, 0500 e 0600 conferido no texto do Guia).

- **Bens.** O item da nota de entrada aprovada com CFOP de ativo (x551/x406) e
  ICMS entra sozinho no CIAP (`CIAPPG.Sincronizar`, idempotente, chamado ao
  listar, ao apurar e ao gerar a EFD). Nota cancelada depois: sem parcela
  apropriada o bem sai; com parcela, fica baixado (OT). O bem anterior ao
  sistema entra à mão (saldo inicial). Simples Nacional não tem CIAP.
- **Custo e contabilização.** O ICMS (próprio e ST) desse bem não é crédito de
  uma vez na nota nem custo (`entrada.ICMSDoCIAP`): sai do custo e vai à conta
  de ICMS a recuperar dos parâmetros contábeis (sem ela, volta ao custo).
- **Apuração do mês** (`ciap.Apurar`): parcela = total ÷ parcelas (48),
  truncada em 2 casas (o PVA recusa parcela maior que total ÷ NR_PARC), a partir
  do mês da entrada (IM nesse mês, SI depois, e BA junto da última); o bem
  baixado no mês sai com SI sem parcela e AT/PE/OT. Índice = saídas tributadas
  e de exportação ÷ total de saídas (8 casas), das NF-e de saída autorizadas
  (linha com ICMS ou CFOP 7xxx), ou informadas quando a legislação da UF exclui
  operações. Crédito = soma das parcelas × índice. O mês grava e se refaz até
  ser fechado.
- **EFD.** Com a apuração gravada, a EFD automática gera 0300/0305 (centro de
  custo do bem, ou o código padrão do Guia: 3 área produtiva / 1 área
  operacional), 0500 (conta do ativo, natureza 01) e 0600, o Bloco G e o crédito
  no E111 com o código de ajuste dos parâmetros (5.1.1 de outros créditos da UF
  da empresa, conferido ao salvar). Avisos: mês com parcela sem apuração, bem
  sem conta, apuração sem código de ajuste, fornecedor do G130 sem 0150.

Rotas `/api/fiscal/ciap`: `GET/PUT /parametros`, `GET/POST /bens`,
`PUT /bens/{id}`, `POST /bens/{id}/baixa`, `DELETE /bens/{id}` (ADMIN; só o
manual sem parcela), `GET /apuracao?ano=&mes=` (prévia), `POST /apuracao`,
`POST /apuracao/fechar`, `GET /apuracoes?ano=`.

## 35. Tipos de Operação de Entrada

**Revisão de 2026-10-27.**
- A natureza é o CFOP de entrada da tabela oficial: 4 dígitos (`1.101` vira
  `1101`), iniciado por 1, 2 ou 3, existente, ativo e vigente (VFIS0300). Na
  nota, o 1º dígito acompanha a UF do fornecedor.
- Os créditos marcados têm de caber na natureza: uso e consumo (x556, x407) não
  credita ICMS nem IPI; ativo imobilizado (x551, x406) não credita IPI, e o ICMS
  dele é apropriado em parcelas no CIAP (§ 34-A), fora da nota.
- Com grupo de estados, a operação só vale para **fornecedor** de UF do grupo: a
  nota de entrada de outra UF é recusada (`entrada_servico.go`). A conferência
  "UF × natureza" abaixo (`/validate`) continua como era.
- **Sem tipo de operação**, o CFOP de entrada não é mais só a troca do dígito do
  CFOP do fornecedor: a finalidade da compra é de quem compra. Pela linha do
  pedido de compra (`utilization_type`) ou pelo tipo de uso do item
  (`supplies_type_of_use`), a venda do fornecedor (x101/x102, ou x401/x403/x405
  com ST) entra como compra para industrialização (x101/x401), uso e consumo
  (x556/x407) ou ativo (x551/x406), e uso e consumo/ativo não tomam crédito de
  ICMS nem de IPI. Compra para comercialização (x102/x403) só por tipo de
  operação. Foi assim que o clone da Tecnofer mostrou aço comprado de revenda
  (5102) lançado como 1102 em vez de 1101.

Cadastro de **Tipos de Operação de Entrada** (migration `000144`) usado na inclusão da
NF de entrada. Tabelas: `entry_operation_types` + **Grupo de Estado** (`state_groups`
+ `state_group_ufs`).

### Campos

Código, descrição, **Tipo de Nota** (`invoice_type_code`), **Natureza de Operação**
(`nature_operation`), classificação (tipo + código), **Grupo Estado**
(`state_group_code`) e **Tipo Fornecedor** (`supplier_type_code`).

### Validação UF × Natureza

O 1º dígito da natureza determina a regra contra a UF da empresa:

| 1º dígito | Significado | Regra |
| --- | --- | --- |
| `1` | dentro do estado | UF da empresa **deve** pertencer ao Grupo de Estado |
| `2` | fora do estado | UF da empresa **não deve** pertencer ao Grupo de Estado |
| `3` | fora do país | operação estrangeira (sem validação de grupo) |

`GET /api/entry-operations/{code}/validate?uf=XX` retorna `{valid, reason}`.

### Endpoints

- `/api/entry-operations` — `POST` · `PUT` · `GET` · `GET /{code}` · `GET /{code}/validate`.
- `/api/entry-operations/state-groups` — `POST` · `GET` · `GET /{code}` ·
  `POST /{code}/ufs` (adicionar UF ao grupo).

## 36. Manifestação do Destinatário e Inutilização de Numeração

Operações de eventos da NF-e via FocusNFE (exigem token configurado em §2 e o
escopo `fiscal:authorize`).

### Manifestação do Destinatário
`POST /api/fiscal/manifestacao` — body `{ "chave_nfe": "<44 dígitos>", "tipo": "ciencia|confirmacao|desconhecimento|nao_realizada", "justificativa": "..." }`.
Usa o CNPJ da empresa (config fiscal). `justificativa` é obrigatória para
`desconhecimento`/`nao_realizada`. Cliente: `focusnfe.ManifestarDestinatario`.

### Inutilização de Numeração
`POST /api/fiscal/inutilizacao` — body `{ "serie": 1, "numero_inicial": 100, "numero_final": 110, "justificativa": "..." }`.
Invalida no SEFAZ uma faixa de números **não utilizados**. Cliente:
`focusnfe.InutilizarNumeracao`.

> Junto com **Carta de Correção** (CC-e) e **Cancelamento** (§4), completam os
> eventos fiscais da NF-e.

## 37. IBPT / SCI — Carga Tributária Aproximada (Lei da Transparência) — migration 000145

Importa a tabela oficial **IBPT (TabelaIBPTax)** por UF e permite consultar a carga
tributária aproximada por NCM (Lei 12.741/2012). Tabela `ibpt_rates`
(NCM/EX/UF/versão único; %federal nacional/importado, estadual, municipal,
vigências, chave, fonte).

### Endpoints (`/api/fiscal/ibpt`)
| Ação | Endpoint | Escopo |
|---|---|---|
| Importar CSV | `POST /api/fiscal/ibpt/import` (`{ "uf": "PR", "csv": "<conteúdo do arquivo>" }`) | `admin` |
| Consultar NCM | `GET /api/fiscal/ibpt/lookup?ncm=72085400&uf=PR` | ADMIN/USER |

O parser aceita o CSV oficial (delimitado por `;`, decimais com vírgula) com as
colunas `codigo;ex;tipo;descricao;nacionalfederal;importadosfederal;estadual;municipal;vigenciainicio;vigenciafim;chave;versao;fonte`; faz **upsert** por (NCM, EX, UF, versão).

## 38. CNAB 240 — Remessa de Boletos

`POST /api/financial/cnab/remessa-240` (escopo `financial:manage`) gera o arquivo
de **remessa CNAB 240** (layout-padrão FEBRABAN) a partir de uma configuração de
cedente/banco e uma lista de títulos. Retorna `text/plain` (anexo `remessa.rem`),
com registros de 240 colunas: header de arquivo/lote, segmentos **P** e **Q** por
título, trailers de lote/arquivo. Gerador: `internal/infrastructure/cnab`.

**Perfis por banco.** O gerador agora resolve um **perfil por código de banco**
(`internal/infrastructure/cnab` → `bankProfiles`) que ajusta os campos que mais
divergem dentro do padrão FEBRABAN: **carteira** (segmento P, pos. 058), **espécie
do título** (pos. 107-108) e as **versões de layout** do arquivo (pos. 164-166) e do
lote (pos. 014-016). Os trailers de lote/arquivo passam a gravar o **código do
banco** (antes fixo em `000`). Perfis embutidos: Itaú `341`, Bradesco `237`,
Santander `033`, Banco do Brasil `001` e Caixa `104`; bancos não mapeados usam um
perfil padrão. Qualquer campo pode ser sobreposto explicitamente em `RemessaConfig`
(`Carteira`, `EspecieTitulo`, `LayoutArquivo`, `LayoutLote`).

> ⚠️ Os perfis cobrem as divergências mais comuns, mas a composição do
> **nosso-número** e blocos de convênio ainda variam por contrato/carteira —
> **homologar com o banco** antes de uso em produção.

### 38.1 Pagamento pelo banco — remessa e retorno CNAB 240 (mig. 542)

VFIN0610 › aba Pagamentos. Regras puras em `internal/domain/financial/pagamento`
(remessa, leitura do retorno, linha digitável → código de 44 dígitos com DV
conferido); gravação em `repository/financial/pagamento_banco_pg.go`; caso de
uso `financial_uc/pagamento_banco_uc.go`.

- Candidatos: títulos do contas a pagar em aberto, **aprovados** e fora de
  remessa ativa. Meio por título: código de barras (boleto → segmento J + J-52;
  começa com 8 → conta/tributo, segmento O); senão, líquido da folha pela conta
  do funcionário (mesmo banco → crédito em conta, forma 01; outro → TED, 41) ou
  pela chave PIX (forma 45, chave no segmento B). Sem meio, o motivo aparece
  (sem CPF, sem conta/PIX, falta a linha digitável, valor do código diferente).
- Lotes por serviço/forma (salário = 30, fornecedor = 20, tributo = 22/11).
  O "seu número" é o id do item (`payment_remittance_items`); um título só
  fica numa remessa ativa por vez (índice único parcial). NSA sequencial por
  conta bancária.
- Retorno (A/J/O): `00` = pago → baixa normal do contas a pagar (contabiliza)
  com a data e o valor do banco; `BD` = agendado; demais = rejeitado com o
  motivo, e o título volta para pagar. Reprocessar não paga de novo. Pago numa
  remessa cancelada vira aviso para conferência manual.
- A folha grava em `contas_pagar.codigo_barras` o código da guia (DV conferido no
  lançamento da folha).
- Homologar com cada banco antes do uso real (convênio, versão do layout, PIX).
- Combinado por conta (mig. 547, `bank_account_cnab_settings`): convênio, DV da
  agência, carteira, espécie e último NSA da **cobrança**. A aba Remessa reserva o
  número no servidor (`ReservarNSACobranca`: o seguinte ao último ou o digitado,
  se maior, numa só instrução) — duas pessoas gerando ao mesmo tempo recebem
  números diferentes. Gravar a configuração nunca volta o número.
  Gerar remessa: perfis com `financial:manage` (ADMIN e USER).

## 39. Balancete (Contábil)

`GET /api/accounting/balancete?plan_id=&from=YYYY-MM-DD&to=YYYY-MM-DD`
agrega os **lançamentos contábeis** da empresa da sessão no período, por conta (débitos e créditos),
devolvendo saldo por conta, totais e o indicador `balanced` (partidas dobradas:
total de débitos = total de créditos). Implementado em
`accounting_uc.BalanceteUseCase`.

> Os demais relatórios gerenciais — **DRE** (`/api/financial/relatorios/dre`),
> **Curva ABC** de clientes/produtos e **conciliação de extrato** — já existem no
> módulo financeiro (§12–§13).

---

## 40. Adiantamentos (Advance Payments) — migration 000148

Controle de **adiantamentos** a fornecedores (PAGAR) e de clientes (RECEBER), com
aplicação do saldo sobre contas a pagar/receber. Tabelas: `adiantamentos` (saldo) e
`adiantamento_aplicacoes` (auditoria de cada aplicação). Use case:
`financial_uc` (`CreateAdiantamentoUseCase`, `AplicarAdiantamentoUseCase`, etc.).

`adiantamentos.enterprise_id` isola por empresa (`tenant.ID`); criar exige conta
bancária da empresa da sessão, e consultar, listar, aplicar e cancelar filtram a
empresa.

**Travas da aplicação** (no repositório, com `FOR UPDATE` no adiantamento e no
título): mesmo lado (PAGAR→conta a pagar, RECEBER→conta a receber), **mesmo
parceiro** (`fornecedor_id`/`cliente_id` do título = `parceiro_id`), título ativo e
não PAGO/RECEBIDO/CANCELADO, valor ≤ saldo do adiantamento e ≤ saldo do título.
Erros tipados: 422 (validação), 409 (cancelado), 404.

**Cancelamento** — `POST /api/financial/adiantamentos/{id}/cancelar` com
`{"motivo": "..."}` (≥ 5 letras): só sem `valor_utilizado`; lança o fluxo de caixa
inverso (`CURRENT_DATE`), devolve o saldo bancário, marca `CANCELADO` e anexa o
motivo à descrição. `Saldo()` de adiantamento cancelado é zero.

**Contabilização** (migração 000456): com `contabilizar_pagamentos` (PAGAR) ou
`contabilizar_recebimentos` (RECEBER) ligado, `loteAdiantamento` grava, na mesma
transação do caixa, `ADIANTAMENTO`: D `adiantamento_fornecedores_account_id` / C banco
(PAGAR) ou D banco / C `adiantamento_clientes_account_id` (RECEBER). A aplicação grava
`ADIANTAMENTO_APLIC` reaproveitando `contabilizacao.Pagamento/Recebimento` com a conta
do adiantamento no papel do banco — a contrapartida é a mesma da baixa
(`partesPagamento`/`partesRecebimento`: Fornecedores/Clientes se a nota foi
contabilizada, senão a despesa/receita do rateio). Só contabiliza a aplicação se a
entrada do adiantamento foi contabilizada. O cancelamento chama `journal.Estornar`
(`ADIANTAMENTO_ESTORNO`). Conta ausente com a chave ligada recusa a operação dizendo o
que falta. Teste: `TestIntegration_AdiantamentoContabilizado`.

### `POST /api/financial/adiantamentos/create`

Registra um adiantamento e **movimenta o caixa** na mesma transação: tipo `PAGAR`
gera saída (paga-se o fornecedor antecipadamente); tipo `RECEBER` gera entrada
(cliente paga antecipadamente). Atualiza o saldo da conta bancária.

**Request:**
```json
{
  "tipo": "PAGAR",
  "parceiro_id": 3,
  "conta_bancaria_id": 1,
  "numero_documento": "ADV-001",
  "data_adiantamento": "2024-05-10",
  "valor_original": 2000.00,
  "descricao": "Sinal de pedido de compra 15"
}
```

**Resposta esperada (`201 Created`):** o adiantamento com `status: "ABERTO"` e
`valor_utilizado: 0`.

### `POST /api/financial/adiantamentos/{id}/aplicar`

Aplica parte (ou todo) o saldo do adiantamento sobre um título. **Não move caixa**
(o dinheiro já se moveu na criação) — apenas quita o título contra o adiantamento.

**Request:**
```json
{ "conta_tipo": "PAGAR", "conta_id": 42, "valor": 500.00, "data_aplicacao": "2024-06-10" }
```

**Regras:** valida que o tipo do adiantamento casa com `conta_tipo`, que há saldo no
adiantamento e que o valor não excede o saldo do título. Para `PAGAR`, abate em
`valor_adiantamento_abatido` e marca `PAGO` quando quitado; para `RECEBER`, soma em
`valor_recebido` e marca `RECEBIDO` quando quitado. Atualiza o `valor_utilizado` e o
status do adiantamento (`ABERTO`→`PARCIAL`→`QUITADO`).

### `GET /api/financial/adiantamentos/list`

Lista adiantamentos. Filtros opcionais: `?tipo=PAGAR` e `?parceiro_id=3`.

### `GET /api/financial/adiantamentos/{id}`

Retorna o adiantamento com o **saldo** e o histórico de **aplicações**.

---

## 41. NFS-e (Nota Fiscal de Serviços eletrônica) — migration 000150

Módulo de **NFS-e** (modelo ABRASF) emitida via Focus. O prestador é a empresa
(config fiscal); a tabela `nfse` guarda o RPS, o tomador, o serviço e o resultado da
autorização. Use cases em `nfse_uc`.

### `POST /api/fiscal/nfse/create`

Cria a NFS-e em rascunho e **calcula o ISS** (`base = valor_servicos − deducoes`,
`ISS = base × aliquota_iss`) e o valor líquido (se `iss_retido`, desconta o ISS).
`aliquota_iss` vai em **fração** (`0.05` = 5%), de 0 a 0,05 (teto da LC 116/2003);
fora disso, ou com deduções negativas ou maiores que o serviço, a NFS-e é recusada (400). Na
emissão a Focus recebe o percentual (`servico.aliquota: 5`) e o corpo no formato
da API: `prestador`, `tomador` (endereço em `tomador.endereco`) e `servico`.

**Request:**
```json
{
  "numero_rps": 100,
  "serie_rps": "1",
  "tipo_rps": 1,
  "data_emissao": "2024-05-15",
  "natureza_operacao": 1,
  "optante_simples": false,
  "tomador_cnpj_cpf": "98765432000188",
  "tomador_razao_social": "Cliente Serviços SA",
  "tomador_email": "financeiro@cliente.com",
  "tomador_codigo_municipio": "3550308",
  "tomador_uf": "SP",
  "item_lista_servico": "14.01",
  "codigo_tributario_municipio": "140100",
  "discriminacao": "Manutenção de equipamento industrial",
  "codigo_municipio": "4106902",
  "valor_servicos": 1000.00,
  "valor_deducoes": 0.00,
  "aliquota_iss": 0.05,
  "iss_retido": false
}
```

**Resposta esperada (`201 Created`):** a NFS-e com `status: "RASCUNHO"`, `valor_iss`
e `valor_liquido` calculados.

### `POST /api/fiscal/nfse/{code}/authorize`

Transmite a NFS-e para a prefeitura via Focus (escopo `fiscal:authorize`). Monta o
payload ABRASF (prestador da config fiscal + tomador + serviço), faz *poll* até
estado terminal e, autorizada, grava `numero_nfse`, `codigo_verificacao`, `url` e
`focus_ref` com `status: "AUTORIZADA"`.

O prestador leva `cnpj`, `codigo_municipio` e `inscricao_municipal` — esta vem de
`fiscal_configs.inscricao_municipal` (migration `000485`), mantida na
identificação da empresa (`PUT /api/enterprise/identificacao`, campo
`inscricao_municipal`; ausente no corpo mantém a gravada, `""` apaga) e também
aceita no cadastro da empresa. A maioria das prefeituras recusa a nota sem ela.
**Título a receber (migration `000486`).** A NFS-e aceita `customer_code`
(cliente do cadastro, conferido na empresa da sessão; o tomador em branco é
preenchido com o documento e o nome dele) e `data_vencimento` (`AAAA-MM-DD`;
vazio = emissão + 30 dias, antes da emissão é recusado). Com cliente, a
autorização gera **um** título pelo `valor_liquido` (serviço menos o ISS
retido), documento `NFS-e <número>`, ligado por `contas_receber.nfse_id`. O
título é gravado depois da autorização: se falhar, a nota segue autorizada e a
resposta pede o lançamento manual (nunca retransmite). O cancelamento é
recusado com título recebido e cancela o título em aberto junto. Sem cliente, a
nota não gera título.

### `POST /api/fiscal/nfse/{code}/cancel`

Cancela uma NFS-e autorizada na prefeitura. **Request:** `{ "justificativa": "..." }`
(mínimo 15 caracteres).

### `GET /api/fiscal/nfse/list` · `GET /api/fiscal/nfse/{code}`

Lista as NFS-e e retorna uma por ID.

> **Observação:** o layout da NFS-e **varia por município**. Os campos
> `item_lista_servico`, `codigo_tributario_municipio` e `codigo_municipio` devem
> seguir a tabela da prefeitura; homologue com o município antes de produção.

---

## 42. SPED Fiscal — EFD ICMS/IPI automática

`POST /api/fiscal/sped/efd/automatico` monta a EFD do mês a partir das notas da
empresa do contexto (`internal/domain/fiscal/sped/efd_montagem.go`, função pura;
leitura em `repository/fiscal/sped_pg.go`).

```json
{
  "ano": 2026, "mes": 9, "finalidade": "0", "perfil": "A", "ind_atividade": "0",
  "contabilista_nome": "Fulano", "contabilista_cpf": "11122233344",
  "saldo_credor_anterior_icms": 0, "saldo_credor_anterior_ipi": 0,
  "cod_receita_icms": "1015", "vencimento_icms": "2026-10-12"
}
```

Resposta: `{arquivo, nome_arquivo, resumo, avisos}` — o resumo traz as
contagens e a apuração; `avisos` lista o que o PVA vai cobrar e só o cadastro
resolve (participante sem município, item sem NCM, CT-e sem municípios, ICMS a
recolher sem código de receita). O arquivo é texto com CRLF; a tela converte
para ISO-8859-1 ao baixar.

| Origem | Registros | Regra |
|---|---|---|
| NF-e de entrada `APPROVED`/`WRITTEN_OFF`, modelo 01/1B/04/55, pela `data_entrada` | C100, C170, C190 | CFOP de entrada (`cfop_entrada`, ou o do emitente convertido 5→1, 6→2, 7→3); ICMS só do item com crédito; CST = origem + tributação (CSOSN vira origem + 90); item sem cadastro usa `NFE{id da linha}` |
| NF-e própria autorizada, pela `data_emissao` | C100, C190 | sem C170; frete, seguro e desconto rateados no `VL_OPR` para o C190 fechar no `VL_DOC` |
| NF-e própria cancelada | C100 | só identificação, `COD_SIT` 02 |
| Frete lançado, pela data do lançamento | D100, D190 | CFOP de entrada; município de origem/destino do XML do CT-e |
| Apuração | E110, E116, E500/E510/E520 | E110 soma os C190/D190 (débito de CFOP 5/6/7, crédito do resto) menos o saldo credor anterior; saldo devedor gera E116; IPI só para o contribuinte (padrão: atividade industrial) |
| Cadastros | 0150, 0190, 0200, 0220 | só os referenciados; 0220 quando a unidade da nota difere da de estoque (fator da conferência) |

- **E111** — as notas especiais de ajuste (VFIS0560) com finalidade AJUSTE,
  emitidas no mês: o código (tabela 5.1.1, da nota ou da linha de apuração) define
  o campo do E110 pelo 4º caractere (0 outros débitos, 1 estorno de créditos, 2
  outros créditos, 3 estorno de débitos, 4 deduções, 5 débitos especiais — este
  vira E116 090). Código de ST/DIFAL fica fora, com aviso.
  A nota nasce `RASCUNHO`; `POST /api/fiscal/notas-especiais/{id}/emitir` passa a
  `EMITIDA` (exige finalidade AJUSTE, código de ajuste ou linha, e ICMS > 0) e
  `.../{id}/cancelar` a `CANCELADA`. Só o rascunho se altera (`PUT` mantém a
  situação gravada e grava período, data, código e linha — a linha confere a
  empresa).
- **Bloco H** a pedido (`inventario_data`, `inventario_motivo`): estoque próprio
  na data, por item — quantidade e valor somados dos movimentos até o fim do dia
  (custo médio do momento de cada saída; AJUSTE_CUSTO só valor); item de terceiro
  fica fora; COD_CTA é a conta de Estoque dos parâmetros contábeis.
- **TIPO_ITEM (0200)** vem do cadastro: uso e consumo/imobilizado (tipo de uso) →
  07/08; CFOP conclusivo; embalagem 02; serviço 09; fabricado 04; comprado para
  revenda 00; comprado 01.
- Alíquotas das notas (fração) saem em % no arquivo.

Valores somam em `decimal` e viram texto com 2 casas. Datas do período vão à
consulta como `AAAA-MM-DD`, para o fuso do banco não deslocar o dia. Inventário
O `POST /api/fiscal/sped/efd` antigo, com os registros no corpo, continua aceito.

## 43. Reforma Tributária — IBS/CBS parametrizado (migration 000411)

Tela **VFIS0670 — Reforma Tributária (IBS/CBS)**. Rotas em `/api/fiscal/reforma`
(leitura ADMIN/USER, gravação ADMIN):

| Rota | O que faz |
|---|---|
| `GET /classificacoes?cst=&busca=&somente_nfe=` | Tabela oficial de cClassTrib/CST (IT 2025.002, Portal da Conformidade Fácil, publicação 01/10/2026; 173 códigos, 104 admitidos na NF-e). Nacional, só leitura — atualizar = nova migração. |
| `GET /aliquotas` | Anos 2026–2033 com a alíquota que vale e a origem: `EMPRESA`, `LEI` ou `PENDENTE`. |
| `PUT /aliquotas/{ano}` · `DELETE` | Cadastro da empresa (IBS UF, IBS município, CBS e fundamento). Excluir volta o ano para a lei. |
| `GET /cfop` · `PUT /cfop/{cfop}` · `DELETE` | cClassTrib padrão por CFOP de saída, por empresa (bonificação, transferência, exportação…). |
| `GET /prontidao` | Pendências da empresa para emitir em 2027, cada uma com `nivel` (`ATENCAO`/`INFO`), `assunto`, `mensagem` e a `tela` que resolve: contas contábeis de IBS/CBS (VCTB0200), modo "só o modelo atual" gravado, cobrança POR_FORA/EMBUTIDO não confirmada, CFOPs especiais (x910, x911, x949, x151/x152, x901–x925, 7xxx) usados em notas autorizadas nos últimos 12 meses sem cClassTrib da empresa. Simples Nacional: pendência enquanto faltarem as alíquotas efetivas do DAS (obrigatórias a partir de 01/03/2027, Ato Conjunto RFB/CGIBS nº 7/2026). |
| `PUT /api/fiscal/exits/{id}/itens/{itemId}/cclass-trib` | cClassTrib próprio de uma linha de nota em rascunho/rejeitada (`null` volta ao padrão). |

**Alíquotas.** Sem cadastro vale a lei: 2026 CBS 0,9% e IBS UF 0,1% (arts. 343 e
346); 2027–2028 IBS UF 0,05% e município 0,05% (art. 344). A CBS de 2027 em diante
é a alíquota de referência fixada pelo Senado menos 0,1 ponto (art. 347): para
2027 a referência publicada é 10,5%, então a CBS de lei é **10,4%** (fonte `LEI`,
no código em `reforma/tabela.go`); a empresa pode sobrescrever pelo cadastro. De
2029 em diante, sem cadastro, a nota é recusada antes da SEFAZ (pendência
`itens.ibs_cbs`).

**cClassTrib por linha** (`reforma.EscolherClassTrib`): linha da nota › CFOP da
empresa › classificação fiscal de venda do item vigente na emissão
(`fiscal_classifications.cod_clas_trib`, validado contra a tabela no cadastro) ›
`000001`. O CST são os 3 primeiros dígitos. Código fora da tabela, fora da
vigência ou não admitido na NF-e é recusado na autorização com a linha e a origem.

**Cálculo** (`reforma.Calcular`): CST sem exigência de tributo (isenção 400,
imunidade/não incidência 410…) leva só CST e cClassTrib, sem o grupo de valores;
CST com redução leva `*_percentual_reducao_aliquota` (pRedAliq) e
`*_aliquota_efetiva` (pAliqEfet) — alíquota × (1 − redução), 4 casas — para IBS
UF, IBS município e CBS.

**Convivência dos dois modelos** (migration 000414, `GET|PUT /reforma/modo`).
A reforma só ACRESCENTA o grupo IBS/CBS ao item: ICMS, ICMS-ST, IPI, PIS/COFINS,
cBenef, rateios, totais, partes e pagamento saem exatamente como antes. Modo da
empresa: `AUTOMATICO` (padrão — modelo atual + grupo IBS/CBS no regime normal) ou
`SOMENTE_ATUAL` (só o modelo atual; exige motivo e a prévia avisa; **vale só para nota emitida até 28/02/2027** — de 01/03/2027 a CBS é devida e o grupo vai sempre, `reforma.Modo.DesligaGrupoEm`) — válvula para
continuar emitindo se a SEFAZ ou a Focus recusarem o grupo novo, sem versão nova.
Simples Nacional nunca leva o grupo. Provas: `reforma_compatibilidade_test.go`
(mesma nota com e sem a reforma, campos do modelo atual idênticos, nomes de campo
da referência da Focus, casas decimais do formato Focus) e simulação com as 762
notas do banco de demonstração gerando payload idêntico byte a byte entre a v1.7.5
e esta versão.

**CST suportados na emissão:** 000, 010, 011, 200, 400, 410 e 550 — os que só
usam o grupo padrão, a redução (`gRed`) ou nenhum grupo de valores (IT 2025.002,
tabela CST). Os demais (220/221 alíquota fixa, 222 redutor de base, 510/515
diferimento, 620 monofásico, 800/810/811/820/830) exigem grupos que a emissão
ainda não preenche e são recusados no cadastro (CFOP, classificação fiscal,
linha) e antes da transmissão.

**Retrato.** Antes de transmitir, a autorização grava em `fiscal_exit_items` o
CST/cClassTrib enviado, a origem, a base, a alíquota efetiva e os valores, e em
`fiscal_exits` os totais `valor_ibs`/`valor_cbs` (base da apuração a partir de
2027). A resposta da nota traz `cclass_trib` e `ibs_cbs_enviado` por linha.

**PIS/COFINS em 2027.** A LC 214 revoga PIS e COFINS a partir de 1º/01/2027
(art. 542), mas o STF adiou para 01/03/2027: nota com emissão ≥ 01/03/2027 sai sem PIS/COFINS (ver "2027 por data de
emissão" abaixo). Nota até 28/02/2027 continua exatamente como antes.

**Apuração e contabilização (migration 000416).** 2026 é o ano de teste: o
destaque é obrigatório, mas quem cumpre as obrigações acessórias está dispensado
do recolhimento. Por isso `reforma.Recolhivel` (data ≥ 2027) decide:

- **Apuração** (`POST /api/financial/apuracao-impostos`, competência `MM/AAAA`):
  a partir de 01/2027 entram as linhas `IBS` e `CBS`. O débito é a soma de
  `fiscal_exits.valor_ibs`/`valor_cbs` (o retrato transmitido) das notas
  autorizadas. O crédito é a soma de `valor_ibs`/`valor_cbs` dos itens de
  entrada aprovados com `gera_credito_ibscbs`. Saldo devedor gera o título
  `APUR-IBS-MMAAAA`/`APUR-CBS-MMAAAA`, com vencimento no **último dia útil do mês
  seguinte** (`reforma.VencimentoIBSCBS`; Decreto 12.955/2026). De janeiro a outubro
  de 2027 o Ato Conjunto RFB/CGIBS nº 15/2026 manda pagar nessa data o valor
  estimado e o saldo definitivo depois (jan–mai: último dia útil do 2º mês seguinte;
  jun–out: dia 15 do 2º mês seguinte) — o título fica na primeira data. Dia útil =
  segunda a sexta (feriado não é considerado).
- **Contabilização da NF-e de saída:** D IBS/CBS sobre vendas × C IBS/CBS a
  recolher (contas `ibs_vendas_account_id`, `ibs_recolher_account_id`,
  `cbs_vendas_account_id`, `cbs_recolher_account_id` dos parâmetros, tela
  VCTB0200). Em 2027 o IBS/CBS vai por fora (cobrança `POR_FORA`): Clientes
  recebe produtos + IBS + CBS e o IBS/CBS vai direto a recolher. Nota de 2026
  não lança nada. Nota de 2027 com IBS/CBS e sem as contas cadastradas não é
  contabilizada e volta um aviso dizendo qual conta falta.

### 2027 por data de emissão (migrations 000526–000529)

Regra única: **só a data de emissão ≥ 01/03/2027 (`reforma.CobrancaIniciada`) muda o cálculo**
(`reforma.PISCOFINSExtintos`, `reforma.SomaNoTotalDoItem`,
`reforma.IPIReduzidoAZero`). Nota até 28/02/2027 continua com PIS, COFINS, IPI e ICMS e
com o grupo IBS/CBS só informativo (art. 348). Pedido e orçamento usam a data de
entrega prevista do item (senão a do orçamento, senão hoje) para estimar.

- **Base do IBS/CBS** (art. 12): valor da operação menos ICMS devido, PIS, COFINS
  e ISS (com diferimento parcial do ICMS, desconta o ICMS devido).
- **NF-e 2027:** sem PIS/COFINS (linha sem CST de PIS/COFINS gravado não leva
  o grupo; CST explícito só é mantido em nota que se refere a outra — finalidade 2, 3 ou 4, como a devolução de venda de 2026; o CST 49 do retorno de beneficiamento e da remessa para industrialização sai). A nota de beneficiamento de 2027 não calcula mais PIS 0,65%/COFINS 3% no serviço (`NotaDeRetorno.semPISCOFINSEm`); IPI CST 51 zerado, salvo NCM marcado
  `ncm_tax_table.ipi_mantido_zfm` (Zona Franca; salvar o NCM sem o campo,
  como faz o desktop anterior, mantém o valor gravado); CBS 10,4%, IBS UF 0,05%, IBS
  município 0,05%; `vItem` = produto + IBS + CBS (NT 2026.008) e `vNFTot` no total
  (W60a; obrigatórios só a partir de 29/03/2027 em homologação e 26/04/2027 em
  produção). Pagamento e duplicatas cobrem o `vNFTot`.
- **Cobrança por empresa** (`ibscbs_parametros.cobranca`, `GET|PUT /reforma/modo`,
  campo `cobranca`): `POR_FORA` (padrão; cliente paga preço + IBS + CBS) ou
  `EMBUTIDO` (preço negociado já contém o IBS/CBS: a linha vinda de pedido — faturamento
  do pedido, da carga, inclusive com vários pedidos, ou do romaneio — faz
  `vProd = ValorSemTributoEmbutido(preço)` e o total pago fica no negociado).
- **NF-e de entrada 2027:** valor a pagar = `vNFTot` (sem ele no XML, vNF + IBS +
  CBS + IS); o custo não desconta IBS/CBS que não foi pago; crédito de IBS/CBS
  só a partir de 2027 (`entrada.GeraCreditoIBSCBS`); uso e consumo sem crédito
  leva o IBS/CBS ao custo.
- **CT-e:** payload no JSON plano da Focus (`POST /v2/cte`, `cte_focus.go`), com
  grupo IBS/CBS sobre a prestação sem o ICMS; em 2027 `valor_total_dfe` e valor
  a receber = prestação + IBS + CBS (salvo `EMBUTIDO`).
- **NFS-e Nacional** (`fiscal_configs.nfse_padrao`, padrão `NACIONAL`;
  `MUNICIPAL` mantém o ABRASF da prefeitura): `POST /v2/nfsen`, ref com prefixo
  `nfsen`. A DPS leva só códigos (CST 000, cClassTrib 000001 e cIndOp 100301 por
  padrão; colunas novas em `nfse`); o ambiente nacional calcula o IBS/CBS.
  Regras vistas na homologação de 10/12/2026: NBS obrigatória quando há IBS/CBS;
  alíquota do ISS só para o Simples ME/EPP (fora dele vem da parametrização do
  município); fora do Simples, a DPS leva os valores aproximados de tributos
  pela IBPT do serviço (linha da NBS, senão do item da lista sem ponto, na UF
  da empresa); sem a tabela, só o ISS no municipal — o "não informar" é recusado.
- **IBS/CBS de CT-e e NFS-e na apuração** (migration 000529, `valor_ibs` e
  `valor_cbs` em `fiscal_cte` e `nfse`): o valor é gravado ANTES da transmissão
  (estimativa do ERP, `EstimarIBSCBSDoServico`, base = serviço − ISS) e entra
  no débito de IBS/CBS do mês (`GetFiscalDebits`) para CT-e `AUTORIZADO` com
  `focus_ref` (só os emitidos; os recebidos de transportadora ficam fora) e
  NFS-e `AUTORIZADA`. Simples Nacional não calcula. Em 2027 o título da NFS-e
  Nacional soma IBS + CBS ao líquido (salvo `EMBUTIDO`); no padrão MUNICIPAL
  (ABRASF, sem grupo IBS/CBS no RPS) o título fica no líquido e o valor só
  vai para a apuração; em 2026 nada muda.
- **Pedido de venda:** a sugestão de tributos usa a entrega da linha; na
  alteração sem data, a entrega já gravada.
- **Simples Nacional 2027:** ver "Fase 2" abaixo (NT 2026.005: `cAtivSN`,
  `gTribSN` ou regime regular; obrigatório em 01/03/2027).
- **cClassTrib** republicados em 30/10/2026 (410003, 410026, 410999): migration 000528.

Homologação de 10/12/2026 (cópias locais das bases, Focus em homologação):
NF-e Tecnofer nº 76 (SEFAZ-PR) e Usimac nº 1 (SEFAZ-SP), cStat 100, iguais à
prévia; NFS-e Nacional Tecnofer nº 1 autorizada; CT-e aceito pelo esquema e
recusado pela SEFAZ por CNAE (203, emitente não é transportador); prévias de
2027 da Tecnofer, Usimac e Líder Aço com `vItem`/`vNFTot` e sem PIS/COFINS.

**Fora do escopo (não aplicável ao segmento):** o diferimento (CST 510/515)
existe na tabela oficial só para energia elétrica (510001, art. 28) e insumos
agropecuários e aquícolas (515001, art. 138). O monofásico (620) é de
combustíveis. Nenhum dos três ocorre em indústria metalúrgica ou moveleira, e a
emissão os recusa com mensagem. O crédito presumido (`cCredPres`) e o Imposto
Seletivo continuam sem cálculo.

### Início da cobrança em 01/03/2027 (STF, ADIs 8.053/8.071)

A decisão homologada em 21/12/2026 mantém o regime de 31/12/2026 em janeiro e
fevereiro de 2027. Toda a virada passa por `reforma.CobrancaIniciada(data)`
(`InicioCobranca` = 01/03/2027; `InicioCobrancaSQL` nas consultas):
`PISCOFINSExtintos`, `IPIReduzidoAZero`, `SomaNoTotalDoItem`, `Recolhivel`,
`Modo.DesligaGrupoEm`, venda ao governo e nota de crédito/débito. As alíquotas de
IBS/CBS vêm de `AnoDasAliquotas(data)`: jan/fev de 2027 usam as de teste de 2026
(CBS 0,9%, IBS 0,1%), inclusive no espelho da devolução. Competências 01 e
02/2027 não apuram IBS/CBS; crédito presumido de resíduos vale de 01/03/2027
(000560). Front: `INICIO_COBRANCA` em `src/utils/reforma2027.ts`.

### Fase 3 da reforma (migrations 000559–000560)

- **Venda ao governo (000559).** `customers.ente_governamental` (1–4) e
  `ibscbs_redutor_compra_gov (ano, redutor)` global. Em 2027–2028 a nota a cliente
  marcado leva `gCompraGov` (`tipo_compra_governamental`, redutor, `tipo_operacao_governamental`
  = 1) e, por item, `gTribCompraGov`. A alíquota efetiva é
  `p × (1 − pRedAliq) × (1 − redutor)`. Na União o IBS vai a zero e a CBS soma as três
  alíquotas; no Estado/DF o IBS UF soma UF+município; no Município, o IBS municipal.
  Sem redutor do ano a prévia recusa. 2029+ recusado. Cadastro: VFIS0670 › Venda ao governo.
- **Crédito presumido de resíduos (000560).** `ibscbs_credito_presumido_residuos
  (vigente_desde, perc_cbs, perc_ibs)`, global, semeada pelo art. 170 §2º. Relatório
  `GET /api/fiscal/reforma/credito-presumido?competencia=MM/AAAA`: notas de entrada
  próprias de compra (finalidade 1, ativas, autorizadas) e recebidas aprovadas com
  cClassTrib 410016, sem CFOP de devolução/retorno. NCM 7404 com zero (§3º). Não entra na apuração: a apropriação é por evento.
- **Notas de crédito 01/03/06.** 01 (multa e juros) sem teto, `data_fato` como data de
  emissão; não abate título nem conta no teto das outras notas. 03 todas as linhas
  pelo que resta; 06 linhas escolhidas. Débito 06 (pagamento antecipado) recusado.

### Fase 2 da reforma (migrations 000556–000558)

- **Alíquota interna de ICMS por data (000556).** `icms_internal_agenda (uf,
  vigente_desde, aliq_icms, aliq_fcp)`, global como `icms_internal`. A nota usa
  a linha mais recente com `vigente_desde <= data da nota` (o FCP vazio herda o
  vigente); sem nenhuma, a de `icms_internal`. Semeada: MS 19% a partir de
  11/03/2027 (Lei 6.666/2026 de MS). A alteração pela tela (`UpsertICMSInternal`)
  com agenda já em vigor grava uma linha com a data do dia — os documentos de
  antes continuam com a alíquota da época; sem agenda em vigor, muda a base.
  `GetICMSInternal`/`ListICMSInternal` recebem a data (emissão da nota, entrada
  do fornecedor, data do simulador; zero = hoje).
- **Simples Nacional na NF-e (000557, NT 2026.005).** `ibscbs_parametros` ganha
  `simples_aliq_ibs`, `simples_aliq_cbs` (alíquotas efetivas do DAS, informadas
  pelo contador), `simples_atividade` (`cAtivSN` 01–04, padrão 01) e
  `simples_regime_regular`. Sem regime regular: cada item leva `cAtivSN` e o
  grupo `gTribSN` (`gIBSSN`/`gCBSSN`, base × alíquota efetiva), sem `gIBSCBS` e
  sem o total `IBSCBSTot` (a Focus totaliza); CST sem tributo leva `cAtivSN`
  90. Com regime regular: `tpRegimeIBSCBS` = 1 e os grupos normais. Até
  28/02/2027 a nota sem as alíquotas sai sem o grupo e a prévia avisa; a partir
  de 01/03/2027 (Ato Conjunto RFB/CGIBS nº 7/2026) a transmissão é recusada
  (`ParametrosSimples.ConferirParaEmissao`). Campos Focus:
  `regime_apuracao_ibs_cbs_emitente`, `codigo_atividade_simples_nacional`,
  `ibs|cbs_aliquota_simples_nacional`, `ibs|cbs_valor_simples_nacional`. A NF-e
  recebida com `gTribSN` é lida (valores do DAS).
- **Devolução espelha a nota devolvida (NT 2026.005, 2.4).** Na finalidade 4 o
  grupo IBS/CBS do item leva o cClassTrib que a linha devolvida transmitiu
  (`ibscbs_cclass_enviado` da venda; `cclass_trib` da nota do fornecedor) e as
  alíquotas do ano da nota devolvida (origem `ESPELHO`). A devolução em 2027 de
  uma venda de 2026 não ganha a CBS de 2027.
- **Nota de crédito e de débito (000558, NT 2025.002, finNFe 5 e 6).**
  `POST /api/fiscal/exits/{id}/nota-ajuste` (`{tipo: CREDITO|DEBITO, codigo:
  "04", motivo, itens: [{fiscal_exit_item_id, valor}]}`) grava o rascunho sobre
  uma venda autorizada de 2027 em diante; transmite-se pela listagem como as
  demais. `fiscal_exits.tipo_nota_ajuste` e `nota_ajustada_id` (gatilho
  `erp_confere_nota_ajustada`: só nota da mesma empresa). Crédito 04 (redução de
  valores): tpNF 0, CFOP 1949/2949, teto por linha = valor − parte devolvida −
  créditos anteriores, conferido na gravação com a venda travada. Débito 04
  (multa e juros): tpNF 1, CFOP 5949/6949, sem teto. As duas levam só o
  IBS/CBS (sem ICMS/IPI/PIS/COFINS), forma de pagamento 90, `notas_referenciadas`
  e as alíquotas do ano da venda. Autorizada, a de crédito abate os títulos em
  aberto da venda pelo vNFTot (da última parcela para a primeira; a sobra vira
  adiantamento do cliente, uma vez só) e é contabilizada (D Receita e IBS/CBS a
  recolher × C Clientes); a de débito lança D IBS/CBS sobre vendas × C a
  recolher. Venda com nota de ajuste ativa não se cancela; nota de crédito já
  abatida também não; devolução de linha já creditada é recusada. Na apuração,
  NF-e de entrada própria (crédito, devolução de venda) reduz o débito de
  IBS/CBS só quando a venda de origem é de 2027 em diante.
- **Eventos da NF-e recebida (211134, 211122):** fora — a Focus não os aceita
  no endpoint de eventos.

### Destinatário, local de entrega, frete e transportadora (000492)

- **Destinatário** = endereço cadastral do cliente (`enderecoDaNota`: COMERCIAL →
  COBRANÇA → OUTRO → ENTREGA; no mesmo tipo, o padrão). A IE e a UF do
  destinatário são desse endereço, e a UF decide CFOP e DIFAL.
- **Local de entrega** (grupo `entrega`, campos `*_entrega` da Focus): o
  endereço de ENTREGA do pedido (`shipping_address_code`) ou o de entrega
  padrão do cliente, quando difere do destinatário. A Focus resolve o código do
  município pelo nome e UF. Cadastro só com endereço de entrega sai como antes,
  sem o grupo.
- **Frete** (`fiscal_exits.tipo_frete`): o informado no faturamento, senão o do
  pedido, senão o do cliente. `modFrete` = CIF 0, FOB 1, TERCEIROS 2,
  SEM_FRETE 9; sem tipo, frete na nota é 0 e sem frete é 9
  (`entity.ModalidadeFreteNFe`). Antes a nota ignorava o CIF/FOB do pedido.
  O pedido convertido do orçamento traz o tipo comercial; `entity.TipoFreteDaNota`
  traduz: CIF contratado/próprio, DAF e cortesia → CIF; FOB contratado/próprio
  e retira → FOB; "SEM FRETE" → SEM_FRETE. CONVENIO não tem equivalente: o
  pedido fica sem tipo e vale o do cliente ou o valor do frete — não trava o
  faturamento. Transporte próprio (modFrete 3/4) ainda não é distinguido.
- **Conferência antes da transmissão**: transportadora com CNPJ/CPF ou UF
  inválidos e local de entrega sem logradouro, número, bairro, município ou UF
  impedem a nota. A IE do destinatário e a da transportadora têm o dígito
  conferido pela regra da UF (`validation.IEValida`, roteiros SINTEGRA) como
  AVISO: uma divergência da nossa regra não trava nota boa, e a SEFAZ ainda
  recusa IE válida mas não cadastrada (233).
- **CST com origem**: a regra de ICMS/IPI (`cst_icms_*`, VARCHAR(3)) aceita o
  formato legado origem + CST ("000", "041"). `engine.SemOrigem` tira a origem
  (a NF-e manda origem em campo próprio); antes o "000" travava a prévia como
  "CSOSN do Simples" e o "041" não zerava o ICMS. CSOSN fica intacto.
- Validado em homologação (Tecnofer, 2026-11-15): NF 67, cStat 100, com
  destinatário comercial, grupo de entrega, `modFrete` 1 + transportadora e DIFAL;
  NF 68 (cStat 100) sem frete: `modFrete` 9 e sem transportadora, mesmo informada.
- **Transportadora** (`shipping_carrier_id` + foto em `transportador` JSONB):
  a informada, senão a preferencial do cliente. Os dados (CNPJ, nome, IE,
  endereço) vêm do fornecedor da transportadora no momento da nota. Não vai
  com SEM_FRETE. A impressão do pedido de venda e do romaneio usa a mesma
  transportadora (a da NF-e; sem nota, a preferencial do cliente): antes ela
  procurava o `carrier_code` — que é o portador de cobrança — entre os
  fornecedores e imprimia um fornecedor qualquer.
- **NF-e recebidas com token recusado:** `ListarNFesRecebidas` devolvia erro em
  texto, e o 401 da Focus virava "tente de novo em instantes" (com a busca
  automática repetindo a cada hora). Agora devolve `HTTPError`, e a tela diz para
  conferir o token na VFIS0100.
- **Lei da Transparência (Lei 12.741/2012)** (`transparencia.go`):
  - **Quando:** na venda a consumidor final (não contribuinte, ou compra para uso e consumo), a nota leva nas informações complementares o valor aproximado dos tributos: federais, estaduais e municipais. O Decreto 8.264/2014 aceita esse texto ali.
  - **De onde vem:** da tabela IBPT da VFIS0110, pela UF da empresa. O federal usa a alíquota nacional ou a de importado, conforme a origem (1, 2, 3 e 8). IBPT vencida ou NCM sem IBPT ficam fora; sem nenhuma, não há texto.
  - **Antes:** a IBPT era importada e consultada, mas não chegava a nota nenhuma.
- **Telas VFIS aposentadas em 16/11/2026:** nada as lia, e produção (Tecnofer e Usimac) não tinha dado nelas. As rotas da API continuam.
  - **VFIS0220 (CT-e):** gravava um CT-e (`fiscal_cte`) que nada lia (nem rateio, nem SPED, nem título) e oferecia emitir CT-e, que é documento de transportadora. O frete recebido é a aba *Fretes (CT-e)* da VFIS0210 (`fiscal_freight_documents`), que gera o título e entra no D100.
  - **VFIS0340 (Apuração do Simples):** era só um formulário de números digitados. A apuração é feita no PGDAS-D, e o crédito de ICMS do Simples na nota (pCredSN) vem da VFIS0100.
  - **VFIS0550 (Restituição/Ressarcimento ST):** registro sem saída nenhuma (nem SPED nem e-Ressarcimento).
  - **Abas e recursos sem uso que saíram:**
    - na VFIS0510, as abas *Ajuste de ICMS (5.2 a 5.7)* (o SPED não gera C197/E220) e *Motivos de transferência DAPI* (declaração de MG);
    - na VFIS0350, *Idiomas* e *Atributos de exportação*.
- **SUFRAMA e Zona Franca (000495, 000497)**:
  - **SUFRAMA na nota:** a inscrição do cliente, válida na data, fica gravada (`fiscal_exits.suframa_destinatario`) e vai como `inscricao_suframa_destinatario` (ISUF). Vencida, não vai e a prévia avisa.
  - **Dígito da inscrição:** módulo 11, pesos 9 a 2 (`validation.SuframaValida`), conferido ao gravar o cliente. Em homologação a SEFAZ aceitou 200100122 e recusou 200100123 (235).
  - **Tipo de NF** com `exige_suframa` não gera a nota sem a inscrição válida.
  - **Benefício:** a regra da VFIS0320 com `uses_icms_zona_franca` aplica `engine.zonaFranca` quando a operação é interestadual, a empresa é do regime normal, o destinatário tem SUFRAMA válida e não é consumidor final (o Convênio ICM 65/88 só isenta comercialização e industrialização). Com isso:
    - ICMS em CST 40, com o valor que seria devido em `icms_valor_desonerado`, motivo 7 e `icms_deducao_desoneracao = 1`, que vira o indDeduzDeson. O motivo 7 exige essa dedução (rejeição 652), e o total da nota desconta o desonerado.
    - PIS/COFINS em CST 06, alíquota zero.
    - CFOP 6101/6107 → 6109 e 6102/6108 → 6110 (rejeição 626 com outro CFOP).
    - No PR, cBenef PR810175 (item 175 do Anexo V do RICMS/2017, tabela V27), salvo outro informado na regra.
    - IPI pelo CST e pelo `ipi_codigo_enquadramento` (cEnq) da regra; vazio = 999.
  - **Fora dessas condições:** tributação normal, e a nota explica o motivo na linha.
  - **Validação em homologação Tecnofer, 16/11/2026:** a NF-e 69 foi autorizada com esse grupo (cStat 100) e depois cancelada. O nome `icms_deducao_desoneracao` não está na documentação pública da Focus; foi confirmado nesse teste.
- **Tipo de NF do pedido no faturamento** (`FaturarPedidoUseCase.tipoNotaDoPedido`):
  `sales_orders.default_nf_type` e `sales_order_items.nf_type` eram gravados e
  ignorados — a nota faturada saía sem tipo. Agora, sem tipo escolhido no
  faturamento, vale o das linhas faturadas (linha sem tipo segue o do pedido).
  Linhas de tipos diferentes não vão na mesma nota: o faturamento recusa e a
  prévia só avisa (`avisos`), para não travar o faturamento por linha. Tipo
  inexistente ou inativo: aviso na prévia, recusa no faturamento. Os tipos são
  códigos gravados como texto, convertidos no id da empresa.
- **Transportadora × portador (000494)**: romaneio, carga, pedido de compra
  (inclusive o redespacho) e aviso de recebimento tinham só `carrier_code`, que
  a tela preenchia com um PORTADOR embora chamasse de "Transportadora". Agora
  têm `shipping_carrier_id` (cadastro de transportadoras), conferido por
  `repository/transportadora.Conferir` (da empresa e ativa). `carrier_code`
  ficou como portador legado, sem conversão. A NF-e gerada pela carga leva a
  transportadora da carga; o romaneio exportado e os documentos impressos usam
  a transportadora, não o portador. Sem transportadora informada, o romaneio
  de pedido de venda herda a preferencial do cliente (exceto pedido SEM FRETE)
  e o romaneio de pedido de compra e o aviso de recebimento herdam a do pedido
  de compra — sempre só se ativa.
- O destinatário agora também leva complemento, telefone e o código IBGE do
  município quando a nota os tem.
- **Cliente da nota** (`fiscal_exits.customer_code`): a 000369 criou a coluna sem
  preencher as notas antigas, e a Visão 360 não via o faturamento delas. A
  000493 preenche pelo pedido da nota e, sem pedido, pelo CNPJ/CPF quando ele é
  de um único cliente da empresa. Daqui para a frente, a nota avulsa digitada com
  o documento de um cliente cadastrado também fica ligada a ele.

### Colunas aposentadas (000499)

As colunas que nenhuma regra lia saíram do banco: 30 da `icms_ipi_tax_params`
(acréscimos e modalidades da ST, FCP-ST, CSTs de entrada/devolução, campos de
custo/FCI), 5 da `cfops` (utilização, indicador, tipo de utilização, DIFAL,
doação), `fiscal_classifications.apuracao`, 3 da `entry_operation_types`
(classificação e tipo de fornecedor), 3 da `special_adjustment_notes` (CFOP,
valor total, gera resumo) e a tabela `special_adjustment_note_items`, 56 da
`invoice_types`, 6 da `carriers` e 20 da `tax_types`. Ficaram as que o motor lê:
`supplier_code`, `item_config_mask`, `customer_establishment_code` e
`invoice_type_entry_id` (impedem regra de entrada de valer na venda) e
`invoice_types.exige_suframa`. O conteúdo foi para `<tabela>_campos_retirados`
(o down devolve, conferido por diff de esquema); nas bases de produção nenhuma
delas tinha valor preenchido. A API ignora campo desconhecido, então o desktop
antigo que ainda manda esses campos continua funcionando.

## Rodada de validação (22/11/2026)

- **DF-e**: a sincronização pré-lança (ciência + XML + entrada PENDENTE) até 50 NF-e de fornecedor ativo cadastrado por rodada.
- **SPED**: Bloco H separa o saldo do almoxarifado TERCEIRO (IND_PROP 1); Bloco K opcional (`bloco_k: true`) no leiaute restrito aos saldos (K010=2, K100, K200 com a posse).
- **DRE com CMV**: usa o valor que a NF-e autorizada baixou (antes, custo médio de hoje ou preço × 0,6).
- **Cobrança**: `POST /api/financial/retorno-bancario` (CNAB 240 T/U; baixa pelo nosso número com os encargos do banco; repetir não duplica); `POST /api/financial/contas-receber/{id}/pix` (porta `CobrancaBancaria`, adaptador desligado); `POST .../{id}/aviso` (e-mail ou WhatsApp).
- **Projeções**: `GET /api/financial/fluxo-projetado-pedidos` (títulos + pedidos abertos, por semana) e `GET /api/financial/dre-gerencial` (lançamentos por conta do plano).
