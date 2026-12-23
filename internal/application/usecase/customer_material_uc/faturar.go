package customer_material_uc

// Faturamento do beneficiamento: cria a nota de saída que cobra o serviço e devolve
// o material do cliente, e baixa o saldo de terceiro que essa nota representa.
//
// A ORDEM importa e é deliberada:
//
//	1. monta e valida as linhas (puro, sem efeito)
//	2. cria a nota de saída — em RASCUNHO, ainda não transmitida
//	3. baixa o saldo no razão de terceiros, vinculado à nota
//	4. (passo separado) autoriza na SEFAZ, conferindo antes que a baixa existe
//
// Não há transação entre os dois módulos, então a ordem é a proteção. Uma falha
// entre 2 e 3 deixa uma nota em rascunho sem baixa: recuperável repetindo, porque
// a baixa é idempotente pela nota, e inofensiva porque nada foi transmitido. O
// inverso — nota autorizada na SEFAZ sem o saldo baixado — seria material do
// cliente que saiu fiscalmente e continua aparecendo como presente, e é justamente
// isso que a ordem torna impossível.

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/fiscal_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/customer_material/entity"
	domrepo "github.com/FelipePn10/panossoerp/internal/domain/customer_material/repository"
	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// EscritorDeNota é o mínimo que o faturamento precisa do módulo fiscal. A
// interface é estreita de propósito: o beneficiamento não depende do repositório
// fiscal inteiro, e assim o caso de uso é testável com um dublê pequeno.
type EscritorDeNota interface {
	GetNextNFNumber(ctx context.Context) (int64, error)
	CreateExit(ctx context.Context, e *fiscalentity.FiscalExit) (*fiscalentity.FiscalExit, error)
	CreateExitItem(ctx context.Context, item *fiscalentity.FiscalExitItem) (*fiscalentity.FiscalExitItem, error)
	// RascunhoDeBeneficiamento devolve o rascunho já criado para a remessa (nulo se
	// não houver). É o que torna a repetição do faturamento segura de verdade: sem
	// ela, repetir pedia número novo e criava OUTRA nota em vez de concluir a
	// original.
	RascunhoDeBeneficiamento(ctx context.Context, remessaID int64) (*fiscalentity.FiscalExit, error)
	// GetExitItems diz quais linhas o rascunho já tem, para a retomada criar apenas
	// as que faltam.
	GetExitItems(ctx context.Context, fiscalExitID int64) ([]*fiscalentity.FiscalExitItem, error)
	// GetFiscalConfig dá a UF da empresa e o texto legal da nota de retorno.
	GetFiscalConfig(ctx context.Context) (*fiscalentity.FiscalConfig, error)
	// GetExitByID e CancelExitWithMotivo servem ao descarte da nota não autorizada.
	GetExitByID(ctx context.Context, id int64) (*fiscalentity.FiscalExit, error)
	CancelExitWithMotivo(ctx context.Context, id int64, motivo string, userID uuid.UUID) (*fiscalentity.FiscalExit, error)
}

// ResolvedorDeDestinatario resolve os dados fiscais do cliente. Vem de fora porque
// a regra de qual endereço vale (entrega → cobrança → padrão → primeiro) mora no
// módulo fiscal; duplicá-la faria a nota de beneficiamento sair com endereço
// diferente da nota de venda do mesmo cliente.
type ResolvedorDeDestinatario interface {
	DadosFiscaisDoCliente(ctx context.Context, code int64) (*DadosDoDestinatario, error)
}

// DadosDoDestinatario é o que a NF-e exige do cliente.
//
// É um ALIAS do tipo do módulo fiscal, não uma cópia: os dois lados falam a mesma
// estrutura e o resolvedor de lá satisfaz a interface daqui sem adaptador. Uma cópia
// com os mesmos campos exigiria conversão manual, que é onde um campo novo some.
type DadosDoDestinatario = fiscal_uc.DadosFiscaisDoDestinatario

// PedidoDeFaturamento é o que a tela envia.
type PedidoDeFaturamento struct {
	RemittanceID int64
	// RemessasAdicionais: outras remessas (NF-e) do mesmo cliente cujo material
	// volta nesta nota — o produto feito de matéria-prima vinda em duas notas.
	// O serviço é cobrado uma vez só; a nota referencia todas as NF-e.
	RemessasAdicionais []int64
	Servico            ServicoFaturado
	// SemServico emite a nota que só devolve sobra e sucata (5903), sem cobrar
	// nada: Servico tem de vir vazio.
	SemServico bool
	Devolucoes []DevolucaoDeMaterial
	// Destinatario é opcional: vazio, o cadastro do cliente da remessa é consultado.
	// A tela não precisa montar endereço fiscal, e não deve — isso é do cadastro.
	Destinatario *DadosDoDestinatario
	// Serie da nota. Vazio usa "1", a série da operação.
	Serie string
	// DataEmissao vazia usa hoje.
	DataEmissao *time.Time
}

// ResultadoDoFaturamento devolve o que a tela precisa mostrar.
type ResultadoDoFaturamento struct {
	FiscalExitID int64
	NumeroNF     int64
	Serie        string
	Nota         *NotaDeRetorno
	Movimentos   []*entity.Movimento
	// SaldoRestante é o que continua em poder da empresa depois desta nota.
	SaldoRestante decimal.Decimal
}

// Faturar cria a nota e baixa o saldo. A nota nasce em rascunho: a transmissão é
// um passo separado, feito pelo autorizador fiscal.
func (uc *UseCase) Faturar(ctx context.Context, pedido PedidoDeFaturamento, usuario string) (*ResultadoDoFaturamento, error) {
	if uc.Notas == nil {
		return nil, errorsuc.NewValidationError("a emissão de notas não está disponível nesta instalação: fale com o suporte")
	}
	if strings.TrimSpace(usuario) == "" {
		return nil, errorsuc.NewValidationError("sua sessão não identificou o usuário: entre no sistema novamente")
	}
	autor, err := uuid.Parse(strings.TrimSpace(usuario))
	if err != nil {
		return nil, errorsuc.NewValidationError("sua sessão não identificou o usuário: entre no sistema novamente")
	}

	remessa, err := uc.Repo.BuscarPorID(ctx, pedido.RemittanceID)
	if err != nil {
		return nil, err
	}
	remessas, err := uc.remessasDaNota(ctx, remessa, pedido.RemessasAdicionais)
	if err != nil {
		return nil, err
	}

	// Destinatário: o informado vence; sem ele, resolve do cadastro do cliente da
	// remessa. Sem nenhum dos dois, a nota não teria destinatário.
	destinatario := pedido.Destinatario
	if destinatario == nil {
		if uc.Clientes == nil {
			return nil, errorsuc.NewValidationError(
				"os dados do cliente não estão disponíveis para esta nota: fale com o suporte")
		}
		resolvido, err := uc.Clientes.DadosFiscaisDoCliente(ctx, remessa.CustomerCode)
		if err != nil {
			return nil, err
		}
		destinatario = resolvido
	}

	// O serviço vem do pedido de beneficiamento: a linha, o preço e o saldo. O
	// que a tela mandou prevalece; a quantidade não passa do saldo da linha.
	var servico ServicoFaturado
	if pedido.SemServico {
		if servicoInformado(pedido.Servico) {
			return nil, errorsuc.NewValidationError(
				"a nota sem serviço não cobra serviço: limpe os dados do serviço ou desmarque \"sem serviço\"")
		}
	} else if servico, err = uc.servicoDoPedido(ctx, remessa, pedido.Servico); err != nil {
		return nil, err
	}

	// Serviço com diferimento é operação entre contribuintes: a SEFAZ rejeita o CST 51
	// sem inscrição estadual (508). Recusar aqui evita baixar o saldo de uma nota que
	// não vai passar. A nota sem serviço não tem CST 51.
	if !pedido.SemServico && strings.TrimSpace(destinatario.IE) == "" {
		return nil, errorsuc.NewValidationError(
			"cadastre a inscrição estadual do cliente: a nota de beneficiamento é operação entre contribuintes")
	}

	// 1. Monta e valida. Nada foi gravado ainda, então uma recusa aqui não deixa
	//    rastro — é onde CFOP, CST, saldo e UF são conferidos.
	config, err := uc.Notas.GetFiscalConfig(ctx)
	if err != nil {
		if _, naoTem := errorsuc.AsNotFound(err); naoTem {
			return nil, errorsuc.NewValidationError("preencha a tela Configuração Fiscal (VFIS0100) antes de faturar o beneficiamento")
		}
		return nil, err
	}
	emitente := EmitenteDaNota{UF: config.UFEmpresa}
	if config.ObsRetornoIndustrializacao != nil {
		emitente.ObservacaoLegal = *config.ObsRetornoIndustrializacao
	}
	if config.CBenefDiferimento != nil {
		emitente.CBenefDiferimento = *config.CBenefDiferimento
	}
	if config.CBenefSuspensao != nil {
		emitente.CBenefSuspensao = *config.CBenefSuspensao
	}
	if config.ObsRetornoSemServico != nil {
		emitente.ObservacaoSemServico = *config.ObsRetornoSemServico
	}
	servicoDaNota := &servico
	if pedido.SemServico {
		servicoDaNota = nil
	}
	nota, err := montarNota(remessas, emitente, destinatario.UF, servicoDaNota, pedido.Devolucoes)
	if err != nil {
		return nil, err
	}
	pedidoCompra, err := uc.pedidoDeCompraDaNota(ctx, remessas)
	if err != nil {
		return nil, err
	}
	if pedidoCompra != "" {
		nota.Observacao += " - PEDIDO DE COMPRA: " + pedidoCompra
	}

	// 2. RETOMA o rascunho pendente desta remessa, se houver.
	//
	// Este passo é a correção de um defeito real: quando a criação das linhas ou a
	// baixa falhava, o rascunho ficava gravado e a mensagem mandava repetir — mas
	// repetir pedia número novo e criava OUTRA nota. A repetição anunciada como
	// segura produzia duplicata. Não há transação possível entre os dois módulos;
	// retomar é o que resolve.
	criada, err := uc.Notas.RascunhoDeBeneficiamento(ctx, pedido.RemittanceID)
	if err != nil {
		return nil, fmt.Errorf("procurar nota em aberto desta remessa: %w", err)
	}
	retomada := criada != nil

	// A data da nota decide os tributos: a retomada vale pela data do rascunho.
	emissao := uc.agora()
	if pedido.DataEmissao != nil {
		emissao = *pedido.DataEmissao
	}
	if retomada {
		emissao = criada.DataEmissao
	}
	nota.semPISCOFINSEm(emissao)

	if !retomada {
		serie := strings.TrimSpace(pedido.Serie)
		if serie == "" {
			serie = "1"
		}
		criada, err = uc.criarRascunhoNumerado(ctx, pedido, remessa, nota, destinatario, serie, emissao, autor)
		if err != nil {
			return nil, err
		}
	}

	// 3. Cria as linhas que ainda faltam. Numa retomada, as já gravadas ficam como
	//    estão: recriá-las duplicaria a linha na nota.
	jaGravadas := map[int]bool{}
	if retomada {
		existentes, err := uc.Notas.GetExitItems(ctx, criada.ID)
		if err != nil {
			return nil, fmt.Errorf("ler as linhas da nota em aberto: %w", err)
		}
		if err := conferirRetomada(criada, existentes, nota, pedidoDaNota(remessa, nota)); err != nil {
			return nil, err
		}
		for _, it := range existentes {
			jaGravadas[it.Sequence] = true
		}
	}

	if err := uc.gravarLinhas(ctx, criada.ID, nota, jaGravadas); err != nil {
		return nil, err
	}

	return uc.concluirFaturamento(ctx, remessas, nota, criada, usuario, retomada)
}

// pedidoDeCompraDaNota: o pedido de compra do cliente, que toda nota cita
// (ajuste da Usimac). A nota sem serviço não leva o pedido de venda, e sem
// isto a NF-e não o acharia. As remessas da nota são do mesmo pedido ou de nenhum.
func (uc *UseCase) pedidoDeCompraDaNota(ctx context.Context, remessas []*entity.Remessa) (string, error) {
	if uc.Pedidos == nil {
		return "", nil
	}
	for _, r := range remessas {
		if r.SalesOrderCode == nil {
			continue
		}
		p, err := uc.Pedidos.PedidoDeBeneficiamento(ctx, *r.SalesOrderCode, r.ID)
		if err != nil {
			if errorsuc.EhNaoEncontrado(err) {
				return "", nil
			}
			return "", fmt.Errorf("ler o pedido de compra do cliente: %w", err)
		}
		return strings.TrimSpace(p.PedidoCompra), nil
	}
	return "", nil
}

const maxRemessasAdicionais = 30

// remessasDaNota devolve a principal e as adicionais, conferidas: mesmo cliente,
// mesmo pedido (ou nenhum) e sem outra nota em aberto. Bloqueio, cancelamento,
// encerramento e saldo são conferidos na montagem da nota.
func (uc *UseCase) remessasDaNota(ctx context.Context, principal *entity.Remessa, adicionais []int64) ([]*entity.Remessa, error) {
	// Limite da requisição: cada remessa é uma leitura, e a NF-e aceita poucas
	// dezenas de notas referenciadas na prática.
	if len(adicionais) > maxRemessasAdicionais {
		return nil, errorsuc.NewValidationError(fmt.Sprintf(
			"uma nota junta no máximo %d outras remessas: divida o retorno em mais de uma nota", maxRemessasAdicionais))
	}
	// A principal que já está na nota de OUTRA remessa não abre nota própria: o
	// material ficaria em duas notas abertas. A nota dela mesma segue a regra de
	// sempre (o rascunho é retomado).
	if p := principal.NotaPendente; p != nil && p.DeOutraRemessa {
		return nil, errorsuc.NewConflictError(fmt.Sprintf(
			"a remessa da NF %d já está na nota %d/%s, de outra NF-e do cliente, ainda não autorizada: transmita ou descarte essa nota antes",
			principal.NFeNumber, p.Numero, p.Serie))
	}
	out := []*entity.Remessa{principal}
	vistas := map[int64]bool{principal.ID: true}
	// O pedido da nota é o primeiro que aparecer — na principal ou numa adicional:
	// a principal sem pedido não libera juntar adicionais de pedidos diferentes.
	pedidoDaNota := principal.SalesOrderCode
	var rascunho *fiscalentity.FiscalExit
	for _, id := range adicionais {
		if vistas[id] {
			continue
		}
		vistas[id] = true
		r, err := uc.Repo.BuscarPorID(ctx, id)
		if err != nil {
			return nil, err
		}
		if r.CustomerCode != principal.CustomerCode {
			return nil, errorsuc.NewValidationError(fmt.Sprintf(
				"a remessa da NF %d é de outro cliente: a nota de retorno junta só material do mesmo cliente", r.NFeNumber))
		}
		if r.SalesOrderCode != nil {
			if pedidoDaNota == nil {
				pedidoDaNota = r.SalesOrderCode
			} else if *r.SalesOrderCode != *pedidoDaNota {
				return nil, errorsuc.NewValidationError(fmt.Sprintf(
					"a remessa da NF %d é de outro pedido de beneficiamento: junte só remessas do mesmo pedido", r.NFeNumber))
			}
		}
		if r.NotaPendente != nil {
			// A pendência que é o próprio rascunho desta remessa (retomada do
			// faturamento) não impede. Lido do vínculo da nota, não da pendência
			// exibida, que mostra a nota mais recente.
			if rascunho == nil {
				if rascunho, err = uc.Notas.RascunhoDeBeneficiamento(ctx, principal.ID); err != nil {
					return nil, fmt.Errorf("procurar nota em aberto desta remessa: %w", err)
				}
			}
			if rascunho != nil && rascunho.ID == r.NotaPendente.ID {
				out = append(out, r)
				continue
			}
			return nil, errorsuc.NewConflictError(fmt.Sprintf(
				"a remessa da NF %d já está na nota %d/%s, ainda não autorizada: transmita ou descarte essa nota antes",
				r.NFeNumber, r.NotaPendente.Numero, r.NotaPendente.Serie))
		}
		out = append(out, r)
	}
	// Ordem fixa: a observação ("RETORNO REF NF a, b") não pode mudar com a ordem
	// em que a tela marcou as remessas, senão a retomada vê "outro conteúdo".
	sort.SliceStable(out[1:], func(i, j int) bool { return out[1+i].NFeNumber < out[1+j].NFeNumber })
	return out, nil
}

// tentativasDeNumerar cobre a disputa rara pelo número; passar disso é outra falha.
const tentativasDeNumerar = 3

// criarRascunhoNumerado pede o número e grava a capa. O número é o maior + 1: duas
// notas ao mesmo tempo tiram o mesmo e uma perde no índice único. Esta tenta de novo
// com o próximo, a não ser que a disputa tenha sido pela própria remessa.
func (uc *UseCase) criarRascunhoNumerado(
	ctx context.Context, pedido PedidoDeFaturamento, remessa *entity.Remessa,
	nota *NotaDeRetorno, destinatario *DadosDoDestinatario,
	serie string, emissao time.Time, autor uuid.UUID,
) (*fiscalentity.FiscalExit, error) {
	var ultimoErro error
	for tentativa := 0; tentativa < tentativasDeNumerar; tentativa++ {
		numero, err := uc.Notas.GetNextNFNumber(ctx)
		if err != nil {
			return nil, fmt.Errorf("obter o número da nota: %w", err)
		}
		criada, err := uc.criarRascunho(ctx, pedido, remessa, nota, destinatario, numero, serie, emissao, autor)
		if err == nil {
			return criada, nil
		}
		ultimoErro = err
		if outra, errBusca := uc.Notas.RascunhoDeBeneficiamento(ctx, pedido.RemittanceID); errBusca == nil && outra != nil {
			return nil, errorsuc.NewConflictError("esta remessa acabou de ser faturada: atualize a tela para ver a nota")
		}
	}
	return nil, ultimoErro
}

// criarRascunho grava a capa da nota em RASCUNHO, vinculada à remessa.
func (uc *UseCase) criarRascunho(
	ctx context.Context, pedido PedidoDeFaturamento, remessa *entity.Remessa,
	nota *NotaDeRetorno, destinatario *DadosDoDestinatario,
	numero int64, serie string, emissao time.Time, autor uuid.UUID,
) (*fiscalentity.FiscalExit, error) {
	// 2. Cria a nota em rascunho.
	saida := &fiscalentity.FiscalExit{
		NumeroNF:    numero,
		Serie:       serie,
		DataEmissao: emissao,
		// O CFOP da capa é o da primeira linha: 5124 com serviço, 5903 sem.
		Cfop:             nota.Linhas[0].CFOP,
		NaturezaOperacao: nota.NaturezaOperacao,
		ValorProdutos:    nota.ValorTotal,
		ValorPIS:         nota.ValorPIS,
		ValorCOFINS:      nota.ValorCOFINS,
		ValorTotal:       nota.ValorTotal,
		// Rascunho de propósito: a transmissão é passo separado, e é ela que confere
		// se o saldo já foi baixado.
		Status:         fiscalentity.ExitStatusDraft,
		IsActive:       true,
		CreatedBy:      autor,
		CustomerCode:   &remessa.CustomerCode,
		SalesOrderCode: pedidoDaNota(remessa, nota),
		SourceType:     textoOuNil("BENEFICIAMENTO"),
		// O texto legal do diferimento e da suspensão é exigência da nota: sem ele a
		// operação sai sem o fundamento do ICMS zero.
		InformacoesComplementares: textoOuNil(nota.Observacao),
		// A nota do cliente que originou o material, quando a chave foi informada.
		NFeReferenciada: chaveDaRemessa(remessa),
		// O vínculo com a remessa é o que permite RETOMAR este rascunho quando o
		// faturamento falha depois daqui.
		CustomerMaterialRemittanceID: &pedido.RemittanceID,
	}
	aplicarDestinatario(saida, *destinatario)

	criada, err := uc.Notas.CreateExit(ctx, saida)
	if err != nil {
		return nil, fmt.Errorf("criar a nota de beneficiamento: %w", err)
	}
	return criada, nil
}

// gravarLinhas cria as linhas da nota, pulando as sequências que já existem.
func (uc *UseCase) gravarLinhas(ctx context.Context, notaID int64, nota *NotaDeRetorno, jaGravadas map[int]bool) error {
	for _, linha := range nota.Linhas {
		if jaGravadas[linha.Sequencia] {
			continue // retomada: recriar duplicaria a linha na nota
		}
		item := &fiscalentity.FiscalExitItem{
			FiscalExitID:     notaID,
			Sequence:         linha.Sequencia,
			Ncm:              textoOuNil(linha.NCM),
			Cfop:             linha.CFOP,
			Quantity:         linha.Quantidade,
			UnitPrice:        linha.ValorUnit,
			TotalPrice:       linha.ValorTotal,
			CstICMS:          textoOuNil(linha.CSTICMS),
			Description:      textoOuNil(linha.Descricao),
			OrigemMercadoria: "0",
			// ⚠️ Unidade e código do produto (migração 000374). Sem eles o autorizador
			// manda `uCom` fixo em "UN" e `cProd` "0": a nota de retorno do
			// beneficiamento tem linhas em KG com o código DO CLIENTE, e sairia
			// descrevendo outra mercadoria.
			UnidadeComercial: textoOuNil(linha.Unidade),
			CodigoProduto:    textoOuNil(linha.CodigoProduto),
			// Linha do pedido de beneficiamento (só no serviço).
			SalesOrderItemCode:    linha.SalesOrderItemCode,
			CodigoBeneficioFiscal: textoOuNil(linha.CBenef),
			// Só no serviço: é o que leva o pDif de 100% à nota (rejeição 929 sem ele).
			ICMSDiferimentoPct: diferimentoDaLinha(linha.CSTICMS),
			// ICMS zero nas duas pontas: diferimento no serviço, suspensão no
			// material. Explícito para ninguém supor que faltou calcular.
			BaseICMS:  decimal.NewFromFloat(0),
			AliqICMS:  decimal.NewFromFloat(0),
			ValorICMS: decimal.NewFromFloat(0),
		}
		// O CST de PIS/COFINS vai SEMPRE, mesmo com valor zero: no material que volta
		// é o CST 49 ("outras operações de saída"), e deixar o campo vazio faria o
		// autorizador cair no padrão "01", declarando o material como tributado.
		if linha.CSTPIS != "" {
			item.CstPIS = textoOuNil(linha.CSTPIS)
			item.AliqPIS = linha.AliqPIS
			item.ValorPIS = linha.ValorPIS
		}
		if linha.CSTCOFINS != "" {
			item.CstCOFINS = textoOuNil(linha.CSTCOFINS)
			item.AliqCOFINS = linha.AliqCOFINS
			item.ValorCOFINS = linha.ValorCOFINS
		}
		if _, err := uc.Notas.CreateExitItem(ctx, item); err != nil {
			return fmt.Errorf("gravar a linha %d da nota: %w", linha.Sequencia, err)
		}
	}
	return nil
}

// concluirFaturamento baixa o saldo vinculado à nota e monta o resultado.
func (uc *UseCase) concluirFaturamento(
	ctx context.Context, remessas []*entity.Remessa, nota *NotaDeRetorno,
	criada *fiscalentity.FiscalExit, usuario string, retomada bool,
) (*ResultadoDoFaturamento, error) {
	// 4. Baixa o saldo, vinculado à nota. Idempotente: se esta etapa falhar, basta
	//    repetir o faturamento — a nota é RETOMADA, não recriada.
	baixas := make([]domrepo.MovimentoDaNota, 0, len(nota.Linhas))
	for _, linha := range nota.Linhas {
		if linha.ItemDaRemessa == nil {
			continue // linha de serviço não baixa saldo
		}
		baixas = append(baixas, domrepo.MovimentoDaNota{
			RemittanceItemID: linha.ItemDaRemessa.ID,
			MovementType:     linha.Movimento,
			Quantity:         linha.Quantidade.String(),
			UnitValue:        linha.ValorUnit.String(),
			CFOP:             linha.CFOP,
			ScrapDestination: destinoDaSucataNaNota(linha.Movimento),
		})
	}

	movimentos, err := uc.Repo.RegistrarMovimentosDaNota(ctx, criada.ID, baixas, usuario)
	if err != nil {
		// Requisição simultânea já baixou por esta nota: a baixa aconteceu.
		if existentes, errBusca := uc.Repo.MovimentosDaNota(ctx, criada.ID); errBusca == nil && len(existentes) > 0 {
			movimentos, err = existentes, nil
		}
	}
	if err != nil {
		// A nota fica em rascunho, sem baixa. A mensagem diz o que fazer, porque
		// deixar o operador adivinhando é o que gera nota duplicada.
		slog.ErrorContext(ctx, "nota de beneficiamento criada sem a baixa do saldo", "nota", criada.ID, "erro", err)
		return nil, errorsuc.NewConflictError(
			"a nota foi criada, mas o saldo do cliente NÃO foi baixado. " +
				"Repita o faturamento desta remessa para concluir: o sistema retoma esta " +
				"mesma nota em vez de criar outra, e a baixa não duplica")
	}

	_ = retomada // a retomada já foi decidida antes; aqui só o resultado importa
	// O saldo que fica é o de todas as remessas da nota, não só o da principal.
	saldo := decimal.Zero
	for _, r := range remessas {
		atualizada, err := uc.Repo.BuscarPorID(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		saldo = saldo.Add(atualizada.SaldoTotal())
	}

	return &ResultadoDoFaturamento{
		FiscalExitID:  criada.ID,
		NumeroNF:      criada.NumeroNF,
		Serie:         criada.Serie,
		Nota:          nota,
		Movimentos:    movimentos,
		SaldoRestante: saldo,
	}, nil
}

// ConferirBaixaDaNota é a trava antes de transmitir: uma nota de beneficiamento só
// pode ir para a SEFAZ se o saldo que ela devolve já foi baixado. Sem isso, o
// material sai fiscalmente e continua aparecendo como presente.
func (uc *UseCase) ConferirBaixaDaNota(ctx context.Context, fiscalExitID int64) error {
	movimentos, err := uc.Repo.MovimentosDaNota(ctx, fiscalExitID)
	if err != nil {
		return err
	}
	if len(movimentos) == 0 {
		return errorsuc.NewConflictError(
			"o saldo do cliente desta nota de beneficiamento ainda não foi baixado: " +
				"refaça o faturamento da remessa antes de transmitir")
	}
	return nil
}

func aplicarDestinatario(saida *fiscalentity.FiscalExit, d DadosDoDestinatario) {
	saida.CnpjDestinatario = textoOuNil(d.CNPJ)
	saida.RazaoSocialDestinatario = textoOuNil(d.RazaoSocial)
	saida.IEDestinatario = textoOuNil(d.IE)
	saida.UFDestinatario = textoOuNil(d.UF)
	saida.DestLogradouro = textoOuNil(d.Logradouro)
	saida.DestNumero = textoOuNil(d.Numero)
	saida.DestComplemento = textoOuNil(d.Complemento)
	saida.DestBairro = textoOuNil(d.Bairro)
	saida.DestMunicipio = textoOuNil(d.Municipio)
	saida.DestCodigoMunicipio = textoOuNil(d.CodigoMunicipio)
	saida.DestCEP = textoOuNil(d.CEP)
	saida.DestEmail = textoOuNil(d.Email)
	saida.DestTelefone = textoOuNil(d.Telefone)
}

func diferimentoDaLinha(cst string) decimal.Decimal {
	if cst == CSTICMSServico {
		return decimal.NewFromInt(100)
	}
	return decimal.Zero
}

// DescartarNota desfaz a nota de beneficiamento que não foi autorizada e devolve o
// saldo ao cliente. Sem isto, nota rejeitada ou rascunho errado prendiam o material:
// só a nota autorizada pode ser cancelada na SEFAZ. Devolve o número que ficou sem uso.
//
// O estorno vem antes do cancelamento porque é idempotente: se a segunda etapa falhar,
// repetir a operação conclui sem somar saldo de novo.
func (uc *UseCase) DescartarNota(ctx context.Context, fiscalExitID int64, usuario, motivo string) (int64, error) {
	if uc.Notas == nil {
		return 0, errorsuc.NewValidationError("a emissão de notas não está disponível nesta instalação: fale com o suporte")
	}
	autor, err := uuid.Parse(strings.TrimSpace(usuario))
	if err != nil {
		return 0, errorsuc.NewValidationError("sua sessão não identificou o usuário: entre no sistema novamente")
	}
	nota, err := uc.Notas.GetExitByID(ctx, fiscalExitID)
	if err != nil {
		return 0, err
	}
	if nota.SourceType == nil || *nota.SourceType != "BENEFICIAMENTO" {
		return 0, errorsuc.NewConflictError("só nota de beneficiamento é descartada por aqui")
	}
	if nota.Status != fiscalentity.ExitStatusDraft && nota.Status != fiscalentity.ExitStatusRejected {
		return 0, errorsuc.NewConflictError(
			"só nota em rascunho ou rejeitada pode ser descartada; a autorizada é cancelada na SEFAZ")
	}
	if _, err := uc.EstornarNota(ctx, fiscalExitID, usuario, motivo); err != nil {
		return 0, err
	}
	if _, err := uc.Notas.CancelExitWithMotivo(ctx, fiscalExitID, strings.TrimSpace(motivo), autor); err != nil {
		return 0, fmt.Errorf("descartar a nota %d: %w", nota.NumeroNF, err)
	}
	return nota.NumeroNF, nil
}

// chaveDaRemessa devolve a chave da NF-e do cliente, só quando tem os 44 dígitos.
func chaveDaRemessa(remessa *entity.Remessa) *string {
	if remessa.NFeKey == nil || len(strings.TrimSpace(*remessa.NFeKey)) != 44 {
		return nil
	}
	return textoOuNil(*remessa.NFeKey)
}

// conferirRetomada só deixa retomar o rascunho quando o pedido é a MESMA nota. As
// linhas casam pela sequência: um rascunho com serviço retomado como nota sem
// serviço, ou com outra quantidade, ficaria com o conteúdo antigo e a baixa com o
// novo — nota dizendo uma coisa e saldo baixado de outra.
func conferirRetomada(criada *fiscalentity.FiscalExit, existentes []*fiscalentity.FiscalExitItem, nota *NotaDeRetorno, pedido *int64) error {
	recusar := func() error {
		tipo := "sem serviço"
		if strings.TrimSpace(criada.Cfop) == CFOPServico {
			tipo = "com serviço"
		}
		return errorsuc.NewConflictError(fmt.Sprintf(
			"a remessa já tem a nota %d em rascunho %s, com outro conteúdo: transmita ou descarte essa nota antes de emitir outra",
			criada.NumeroNF, tipo))
	}
	if strings.TrimSpace(criada.Cfop) != nota.Linhas[0].CFOP {
		return recusar()
	}
	// A capa não é recalculada ao gravar linhas: totais diferentes deixariam a
	// soma dos itens longe do vNF (rejeição 564/610) depois de baixar o saldo.
	mesmoValor := func(a, b decimal.Decimal) bool { return a.Round(2).Equal(b.Round(2)) }
	if !mesmoValor(criada.ValorTotal, nota.ValorTotal) || !mesmoValor(criada.ValorProdutos, nota.ValorTotal) ||
		!mesmoValor(criada.ValorPIS, nota.ValorPIS) || !mesmoValor(criada.ValorCOFINS, nota.ValorCOFINS) ||
		strings.TrimSpace(criada.NaturezaOperacao) != strings.TrimSpace(nota.NaturezaOperacao) {
		return recusar()
	}
	// O pedido decide a condição e o fechamento na autorização; os dados
	// adicionais levam o texto legal e a NF de entrada do cliente.
	mesmoTexto := func(a *string, b string) bool {
		return a != nil && strings.TrimSpace(*a) == strings.TrimSpace(b) || a == nil && strings.TrimSpace(b) == ""
	}
	mesmoPedido := (criada.SalesOrderCode == nil) == (pedido == nil) && (pedido == nil || *criada.SalesOrderCode == *pedido)
	if !mesmoPedido || !mesmoTexto(criada.InformacoesComplementares, nota.Observacao) {
		return recusar()
	}
	porSequencia := make(map[int]LinhaDaNota, len(nota.Linhas))
	for _, l := range nota.Linhas {
		porSequencia[l.Sequencia] = l
	}
	for _, it := range existentes {
		l, ok := porSequencia[it.Sequence]
		codigo := ""
		if it.CodigoProduto != nil {
			codigo = *it.CodigoProduto
		}
		if !ok || it.Cfop != l.CFOP || !it.Quantity.Equal(l.Quantidade) || !it.TotalPrice.Equal(l.ValorTotal) ||
			codigo != strings.TrimSpace(l.CodigoProduto) {
			return recusar()
		}
	}
	return nil
}

// destinoDaSucataNaNota: a sucata que sai na nota volta ao CLIENTE. Sem destino o
// banco recusa a sucata, e a nota ficava em rascunho sem baixa a cada tentativa.
func destinoDaSucataNaNota(tipo entity.TipoMovimento) *entity.DestinoSucata {
	if tipo != entity.MovimentoSucata {
		return nil
	}
	destino := entity.DestinoCliente
	return &destino
}

// pedidoDaNota liga a nota ao pedido só quando ela fatura o serviço. Nota sem
// serviço ligada ao pedido não tem linha dele, e a autorização trata nota de
// pedido sem linha ligada como pedido todo faturado — fecharia o pedido de
// beneficiamento antes de cobrar o serviço.
func pedidoDaNota(remessa *entity.Remessa, nota *NotaDeRetorno) *int64 {
	if nota.ValorServico.IsZero() {
		return nil
	}
	return remessa.SalesOrderCode
}

// servicoInformado diz se a tela mandou algum dado de serviço.
func servicoInformado(s ServicoFaturado) bool {
	return strings.TrimSpace(s.CodigoItem+s.Descricao+s.Unidade+s.Quantidade+s.ValorUnit) != "" || s.SalesOrderItemCode != nil
}

func textoOuNil(valor string) *string {
	limpo := strings.TrimSpace(valor)
	if limpo == "" {
		return nil
	}
	return &limpo
}
