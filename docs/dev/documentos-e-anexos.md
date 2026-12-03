# Documentos técnicos e anexos (arquivos, documento controlado, OF e posto)

Tarefa: `.ai/tasks/documentos-e-anexos-enterprise.md`. Migrações 000514 a 000516.

Um desenho, um modelo 3D ou uma instrução de trabalho é um **documento
controlado** (o cadastro da Qualidade, VINS0800) com revisões. Cada revisão
leva arquivos de verdade, e o documento se vincula ao item, à etapa do roteiro,
à operação de biblioteca e ao plano de inspeção. Na liberação, a OF **congela**
a revisão vigente de cada documento. O posto vê essa revisão, confirma a leitura
quando o documento pede e imprime a OF com as folhas carimbadas como cópia
controlada.

## 1. Serviço de arquivos (`/api/arquivos`, migração 000514)

- **Onde fica o conteúdo:** em disco, em `ARQUIVOS_DIR/<empresa>/<ab>/<cd>/<sha256>`.
  Não fica no banco. O mesmo conteúdo enviado duas vezes na empresa ocupa espaço
  uma vez só. A gravação é atômica (temporário seguido de `rename`) e o sha256 é
  conferido a cada leitura. `ARQUIVOS_DIR` vazio desliga o envio.
- **Envio em partes retomável:**
  - O envio começa com `POST /envios {nome, tamanho}`.
  - Cada parte vai em `PUT /envios/{id}/partes?inicio=N` (octet-stream, até
    `tamanho_da_parte`, 8 MB).
  - `GET /envios/{id}` devolve `recebido`, e uma queda retoma desse ponto.
  - `POST /envios/{id}/concluir` fecha o envio, e `DELETE /envios/{id}` o cancela.
- **Formatos aceitos:**
  - Formatos de engenharia: PDF, imagens, vídeo, DXF/DWG, STEP/IGES, STL/OBJ/GLB,
    3MF, CAD nativo (OLE).
  - Formatos de escritório: Office, texto/CSV e ZIP.
  - A classificação confere a **assinatura do conteúdo**, não só a extensão.
    Executável ou script renomeado é recusado, por exemplo "o conteúdo do arquivo
    não confere com a extensão .pdf".
- **Cota e tamanho máximo por empresa** (tela VADM0300):
  - **Quem altera:** só a VentureERP, por `deploy/production/limite-arquivos.sh`
    (grava `alterado_por` e `observacao`, `updated_by` nulo). A API só lê:
    `GET /parametros` (ADMIN e USER); não existe `PUT`. O banco confere as faixas
    (`arquivo_parametros_faixas`) e exige autor (`arquivo_parametros_autor`).
  - **Padrões e faixas:** sem linha em `arquivo_parametros` vale o padrão, 2 GB de
    cota e 500 MB por arquivo, e a resposta vem com `personalizado: false`. A cota
    aceita de 100 MB a 10 TB, o arquivo de 1 MB a 4 GB, e o arquivo não pode
    passar da cota.
  - **Uso:** é a soma dos conteúdos distintos (por sha256) mais as reservas dos
    envios em andamento. A cota pode ficar abaixo do uso: os arquivos atuais
    continuam e só os novos envios são recusados.
  - **O que mais a resposta traz:** `arquivos`, `atualizado_em/por`,
    `armazenamento_ativo` e o disco do servidor (`disco_livre/total`). O disco é
    compartilhado entre as empresas da VPS e serve só de informação. Vêm também os
    limites e os padrões, para a tela não repetir as regras.
  - **Reserva do disco:** a cota é por empresa, mas o disco é de todas e, em
    geral, também do banco. `dom.ConferirDisco` recusa o envio quando sobraria
    menos que `ReservaDoDisco(total)`, o maior entre 10% do disco e 2 GB. A
    conferência acontece na abertura, com o tamanho inteiro, e em cada parte,
    porque envios simultâneos passam juntos pela abertura. A resposta traz
    `disco_reserva`, e a VADM0300 avisa quando o disco chega a ela. O alerta do
    backup, em 85% de uso, dispara antes da trava, que age em 90%.
- **Detalhe do uso e liberação de espaço** (VADM0300, migração 517):
  - `GET /espaco` (ADMIN e USER): `dom.MontarUso` agrupa por conteúdo (sha256),
    cada um na situação mais forte — VIGENTE > RASCUNHO > OBSOLETA_EM_OF >
    OBSOLETA_REMOVIVEL > SEM_VINCULO > ENVIO_EM_ANDAMENTO —, por tipo de
    documento, os 10 maiores e os removíveis. Só é removível o vínculo cujo
    conteúdo não está em nenhuma revisão viva nem em OF: removê-lo libera disco.
  - `POST /espaco/remover` (ADMIN), `{vinculos, motivo}` (motivo de 5 a 500,
    até 500 vínculos): uma transação trava vínculos e revisões (`FOR UPDATE`),
    confere cada um (`dom.ConferirRemocao`: vigente, rascunho, em OF ou já
    removido = 422; outra empresa = 404; pedido misto = nada sai), marca o
    vínculo, marca o arquivo quando nenhum vínculo vivo o usa
    (`arquivo_conteudo_em_uso`) e apaga do disco, sob a trava consultiva por
    (empresa, sha), só quando nenhum outro arquivo vivo tem o mesmo conteúdo.
  - O banco repete as travas: o gatilho de arquivos congelados só deixa marcar a
    remoção em revisão OBSOLETA sem OF; vínculo novo para arquivo removido é
    recusado; conteúdo removido não volta. A linha do arquivo fica (a varredura
    usa `arquivo_em_uso`, que conta o vínculo removido) — é o histórico.
  - A revisão mostra `removido_em/por/motivo` no arquivo, e baixar dá 404 com a
    data e o motivo. Reenviar o mesmo arquivo cria um registro novo.
- **Download:** não existe download genérico. Quem entrega o arquivo é o dono
  dele, a revisão do documento ou a OF, depois de conferir a empresa e o vínculo.
  O download aceita `Range` e envia ETag (sha256) e `nosniff`. Só PDF, imagem e
  vídeo saem `inline`.
- **Varredura** (agendada): apaga envios expirados e conteúdo órfão com mais de
  24 h. "Órfão" é o que `arquivo_em_uso(id)` não encontra em nenhuma tabela que
  referencia arquivo.

## 2. Documento controlado (`/api/quality/documentos`, migração 000515)

É a evolução do controle de documentos da Qualidade (migração 000421). Não
existe um segundo cadastro de documentos.

- **Tipos:** IT, procedimento, formulário, plano de inspeção, especificação,
  **desenho, modelo 3D, norma, FISPQ, certificado** e outro.
- **Revisão:** RASCUNHO → VIGENTE → OBSOLETA.
  - Quem elaborou não aprova.
  - A revisão aprovada não muda nem de arquivo (gatilho).
  - Cada revisão tem **vários arquivos** (`quality_document_revision_files`), e o
    rascunho novo parte dos arquivos da vigente.
  - O arquivo legado em `bytea` continua legível.
- **Vínculos N:N** (`quality_document_links`): item, etapa do roteiro, operação
  de biblioteca e plano de inspeção.
  - Cada vínculo confere a empresa do alvo. A empresa do item é a do item.
  - A descrição do vínculo ao item segue a regra da estrutura (descrição técnica,
    senão o nome, conforme `cadastros-item.md`) e acompanha a troca de nome.
- **Distribuição** (o padrão vem do tipo e pode ser alterado):

  | Parâmetro | Efeito | Padrão |
  |---|---|---|
  | `mostrar_no_posto` | aparece na aba Documentos da OF | desenho, IT, modelo 3D, plano, FISPQ |
  | `imprimir_com_of` | sai na OF impressa (lista + folhas) | desenho, IT |
  | `exige_ciencia` | a etapa só começa depois da leitura | IT |
  | `exige_vigente_para_of` | sem revisão vigente a OF não é liberada | desenho |

- **Listagem:** `GET ?item_code=|item=&etapa=&operacao=&plano=&tipo=&busca=&todos=`
  devolve a revisão **vigente e o rascunho completos, com arquivos**. Essa é a
  consulta que os painéis de item, etapa e plano usam. As revisões e os arquivos
  vêm em lote, sem consulta por documento.
- **Download do arquivo de uma revisão:**
  `GET /revisoes/{rev}/arquivos/{arquivo}/download`. Só sai o arquivo que é
  daquela revisão.
- `operation_documents`, a referência por caminho ou link da etapa, continua
  existindo como "referência sem arquivo". Não foi migrada, porque não tem
  aprovador para virar revisão vigente.

## 3. OF e posto (`/api/production-order/{id}/documents`, migração 000516)

- **Prévia:** com a OF aberta, a listagem mostra as revisões vigentes de hoje
  (linhas com `id = 0`).
- **Congelamento na liberação:**
  - `StartProductionOrder` e o leitor do chão (`ScanStart`, que roda dentro da
    mesma transação) gravam em `production_order_documents` o documento e a
    revisão vigente.
  - Os documentos vêm do item (valem para a OF toda), da etapa, da operação da
    etapa e dos planos de inspeção do item.
  - Um documento ligado ao item não se repete por etapa.
  - Documento com `exige_vigente_para_of` e sem revisão vigente **bloqueia a
    liberação**.
- **Ciência** (`POST /{id}/documents/{linha}/ack`, OPERATOR com permissão de
  apontamento):
  - Fica registrada por **usuário e revisão**.
  - `AdvanceOperation` e o apontamento pelo leitor (`ScanAppoint`) recusam
    iniciar a etapa quando falta a leitura de um documento que a exige: "antes de
    iniciar a etapa, confirme a leitura de: COD rev. N".
- **Revisão nova depois da liberação:**
  - A OF continua na revisão congelada, e a listagem traz `revisao_vigente` para
    o aviso.
  - O PCP (`POST /{id}/documents/refresh {motivo}`, ADMIN/USER, mínimo de 5
    caracteres, só com a OF em produção) troca para a revisão vigente.
  - A troca grava `production_order_document_events` (`GET /{id}/documents/events`).
  - A leitura da revisão antiga deixa de valer.
- **Download pelo posto:** `GET /{id}/documents/{doc}/files/{arquivo}/download`.
  Só sai o arquivo da revisão **congelada** na OF; o arquivo da revisão anterior
  devolve 404.
- **OF impressa** (`GET /{id}/pdf`):
  - Ganha a seção "Documentos controlados", com código, revisão, etapa e
    observação ("SEM REVISÃO VIGENTE", "existe a rev. N: o PCP precisa atualizar
    a OF", "(abrir no posto)" para CAD/3D).
  - Depois da ficha vêm as folhas dos documentos `imprimir_com_of`: o texto da
    instrução vira página, e PDF e imagem são anexados com carimbo vermelho
    "CÓPIA CONTROLADA · COD rev. N · OF x · impressa em …" (pdfcpu v0.11.1, com
    `ConfigPath = "disable"` para não gravar configuração nem encerrar o
    processo).
  - Os anexos somam no máximo 64 MB. O PDF que não aceita o carimbo é listado
    com aviso e não entra.

## 4. Telas (front)

| Onde | O que mudou |
|---|---|
| VENT0200 › aba **Documentos** | painel de documentos do item (desenho 2D/3D, especificação) |
| VENT0202 › etapa › **Documentos** | documentos controlados da etapa (IT, fixação, vídeo); a referência por caminho fica abaixo |
| Planos de inspeção › **Características e documentos** | documentos do plano |
| VINS0800 | distribuição, vínculos, vários arquivos por revisão com envio em partes e visualizador |
| VPRO0900 › aba **Documentos** | agrupada por OF toda e por etapa; "Li e entendi"; aviso de revisão nova com "Atualizar documentos da OF" (PCP); histórico |

**Visualizador único** (`VisualizadorDeArquivo`):

- Carrega as bibliotecas sob demanda, com `import()`:
  - PDF: `pdfjs-dist`, com o worker no próprio build;
  - imagem e vídeo: suporte nativo do navegador;
  - STL, OBJ e GLB: `three`;
  - STEP e IGES: `occt-import-js`, em WASM;
  - DXF: `dxf-viewer`.
- O resto é baixado.
- O canvas das bibliotecas fica num nó sem filhos do React. Antes,
  `{estado && …}` com texto vazio apagava o canvas do DXF.
- Uma peça sem cor (preto puro, típico do IGES) aparece no cinza padrão.

A CSP do Tauri ganhou `'wasm-unsafe-eval'` (STEP), `worker-src 'self' blob:`,
`blob:` em `connect-src` e `media-src 'self' blob:`.

## 5. Testes

- **Unitários:**
  - `internal/domain/arquivo`
  - `internal/domain/ofdocumento`
  - `export/manufacturing/documentos_da_ordem_test.go`
  - `production_order_uc/ficha_documentos_uc_test.go`
  - `start_production_order_uc_test.go`
- **Integração com duas empresas:**
  - `arquivo_uc`
  - `documento_uc` (vínculos, arquivos, rótulo do item, lista com revisões
    completas)
  - `of_documento_uc` (liberação, ciência por usuário e revisão, leitor do chão,
    `AdvanceOperation`, atualização com motivo, download só da revisão congelada,
    isolamento).
- **Simulação ponta a ponta** feita na entrega: API (upload de 18 MB com queda e
  retomada, executável recusado, aprovação segregada, liberação, ciência, revisão
  nova, atualização pelo PCP, OF impressa) e navegador (Playwright: VENT0200,
  VINS0800, VPRO0900 como PCP e como operador, PDF, STL, STEP, IGES e DXF).
