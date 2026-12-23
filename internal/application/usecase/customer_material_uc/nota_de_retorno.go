package customer_material_uc

// Nota de saída do beneficiamento: fatura o serviço e devolve o material do
// cliente na MESMA nota.
//
// As regras abaixo foram confirmadas pela contadora da Usimac em 29/09/2026, sobre
// a NF-e 5.911 de 02/09/2026 (a única emitida de verdade que temos como referência).
// Antes disso, o levantamento do cliente dizia "ICMS = 5,93%" para o serviço, o que
// não confere com a nota real — a contadora confirmou que a nota está certa e que
// não há hoje situação em que os 5,93% sejam destacados.
//
//	linha            CFOP   CST ICMS              PIS/COFINS
//	serviço          5124   051 (diferimento)     CST 01 — 0,65% e 3,00%
//	material         5902   050 (suspensão)       sem destaque
//	sobra e sucata   5903   050 (suspensão)       sem destaque
//
// A nota pode sair SEM serviço quando só sobra e sucata voltam (5903): não há o
// que cobrar, a nota declara "sem pagamento" e não gera duplicata. O processado
// (5902) continua exigindo o serviço — é o material aplicado no que se cobra.
//
// IRPJ (1,2%) e CSLL (1,08%) NÃO são indicados na NF-e, por orientação da contadora.
//
// Somente CFOP interno: a Usimac não faz industrialização interestadual hoje. Os
// CFOPs 6124/6902/6903 exigem nova validação fiscal antes do primeiro uso, e por
// isso este construtor recusa destinatário de outra UF em vez de inventar o CFOP.

import (
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/fiscal_uc"
	"strconv"
	"strings"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/customer_material/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/shopspring/decimal"
)

// CFOPs internos da operação. Confirmados pela contadora; interestadual fica
// deliberadamente de fora.
const (
	CFOPServico  = "5124" // industrialização efetuada para outra empresa
	CFOPRetorno  = "5902" // retorno de mercadoria utilizada na industrialização
	CFOPSobra    = "5903" // retorno de mercadoria não aplicada no processo
	CFOPDiferido = CFOPServico
)

// CST confirmados pela contadora.
const (
	// ⚠️ CST tem DOIS dígitos. A origem da mercadoria vai em campo SEPARADO
	// (`OrigemMercadoria`), e "051"/"050" é a notação de conversa — origem 0 + CST
	// 51/50 — que não vale no documento. A NF-e 5.956 da Usimac, anexada ao
	// levantamento, traz `<orig>0</orig>` e `<CST>51</CST>` em campos distintos;
	// mandar três dígitos ao provedor causa rejeição na autorização.
	CSTICMSServico = "51" // diferimento — Portaria CAT 22/2007
	CSTICMSRetorno = "50" // suspensão
	// CSTPISCOFINS vale para a linha de SERVIÇO: operação tributável com alíquota
	// básica.
	CSTPISCOFINS = "01"
	// O material que VOLTA não é operação tributável de saída: a nota real usa CST
	// 49 ("outras operações de saída"). Deixar o campo vazio faria o autorizador
	// cair no padrão "01" e declarar o material como tributado.
	CSTPISCOFINSRetorno = "49"
)

// Alíquotas de PIS e COFINS sobre o serviço de industrialização.
var (
	AliquotaPIS    = decimal.RequireFromString("0.0065") // 0,65%
	AliquotaCOFINS = decimal.RequireFromString("0.03")   // 3,00%
)

// EmitenteDaNota é o que a nota de retorno precisa da empresa, lido da configuração
// fiscal dela. Destinatário em outra UF muda todos os CFOPs e exige validação fiscal
// nova, então o construtor para em vez de adivinhar.
type EmitenteDaNota struct {
	UF string
	// ObservacaoLegal é o texto da legislação da UF. Vazio só é aceito em SP.
	ObservacaoLegal string
	// CBenefDiferimento vai na linha do serviço (CST 51), quando a UF exige.
	CBenefDiferimento string
	// CBenefSuspensao vai nas linhas do material que volta (CST 50).
	CBenefSuspensao string
	// ObservacaoSemServico é o texto legal da nota sem serviço (só 5903). Vazio só
	// é aceito em SP.
	ObservacaoSemServico string
}

// ObservacaoCAT22 é o texto da nota em São Paulo.
const ObservacaoCAT22 = "DIFERIMENTO DO ICMS - PORTARIA CAT 22/2007 INDUSTRIALIZACAO COM SAIDA"

// observacaoDaNota devolve o texto legal: nenhum dispositivo é presumido fora de SP.
func (e EmitenteDaNota) observacaoDaNota() (string, error) {
	if texto := strings.TrimSpace(e.ObservacaoLegal); texto != "" {
		return texto, nil
	}
	if e.UF == "SP" {
		return ObservacaoCAT22, nil
	}
	return "", errorsuc.NewValidationError(fmt.Sprintf(
		"informe na Configuração Fiscal o texto legal da nota de retorno de industrialização em %s: "+
			"a Portaria CAT 22/2007 vale só em São Paulo", e.UF))
}

// ObservacaoSuspensaoSP é o texto da nota sem serviço em São Paulo: sem a linha do
// serviço não há diferimento, só a suspensão do material que volta.
const ObservacaoSuspensaoSP = "SUSPENSAO DO ICMS - ART. 402 DO RICMS/SP - RETORNO DE MERCADORIA NAO APLICADA NA INDUSTRIALIZACAO"

// cbenef devolve o código configurado ou, em SP, o da industrialização por
// encomenda: nenhum código é presumido fora de SP.
func (e EmitenteDaNota) cbenef(configurado string) string {
	if c := strings.ToUpper(strings.TrimSpace(configurado)); c != "" {
		return c
	}
	if e.UF == "SP" {
		return fiscal_uc.CBenefIndustrializacaoSP
	}
	return ""
}

// NaturezaSemServico é a natureza da nota que só devolve sobra e sucata.
const NaturezaSemServico = "Retorno de mercadoria nao aplicada na industrializacao"

// observacaoSemServico devolve o texto legal da nota sem serviço, com a mesma
// regra da nota com serviço: nenhum dispositivo é presumido fora de SP.
func (e EmitenteDaNota) observacaoSemServico() (string, error) {
	if texto := strings.TrimSpace(e.ObservacaoSemServico); texto != "" {
		return texto, nil
	}
	if e.UF == "SP" {
		return ObservacaoSuspensaoSP, nil
	}
	return "", errorsuc.NewValidationError(fmt.Sprintf(
		"informe na Configuração Fiscal o texto legal da nota de retorno sem serviço em %s: "+
			"o art. 402 do RICMS/SP vale só em São Paulo", e.UF))
}

// NCMServico é o NCM da linha de serviço na nota real: serviço não tem NCM de
// mercadoria, e a nota sai com zeros.
const NCMServico = "00000000"

// LinhaDaNota é uma linha pronta para virar item de saída fiscal.
type LinhaDaNota struct {
	Sequencia   int
	Descricao   string
	NCM         string
	CFOP        string
	CSTICMS     string
	Unidade     string
	Quantidade  decimal.Decimal
	ValorUnit   decimal.Decimal
	ValorTotal  decimal.Decimal
	AliqPIS     decimal.Decimal
	ValorPIS    decimal.Decimal
	AliqCOFINS  decimal.Decimal
	ValorCOFINS decimal.Decimal
	CSTPIS      string
	CSTCOFINS   string
	// CodigoProduto é o `cProd` da linha na NF-e. No serviço é o código do produto
	// beneficiado; no material que volta é o código DO CLIENTE, porque o material de
	// terceiro não existe no nosso cadastro.
	CodigoProduto string
	// ItemDaRemessa é a linha de origem, quando a linha devolve material. Nulo na
	// linha de serviço. É o que liga a nota ao saldo que ela vai baixar.
	ItemDaRemessa *entity.ItemRemessa
	// Movimento diz qual baixa esta linha representa, para o faturamento gravar o
	// movimento certo no razão do material de terceiro.
	Movimento entity.TipoMovimento
	// SalesOrderItemCode liga a linha de serviço à linha do pedido de venda.
	SalesOrderItemCode *int64
	// CBenef é o código de benefício fiscal do diferimento, na UF que o exige.
	CBenef string
}

// ServicoFaturado é o que a Usimac cobra pelo beneficiamento.
type ServicoFaturado struct {
	// CodigoItem é o código do serviço na nota (faixa 25xxxxxx na operação atual).
	CodigoItem string
	Descricao  string
	Unidade    string
	Quantidade string
	ValorUnit  string
	// SalesOrderItemCode é a linha do pedido de beneficiamento que este serviço
	// fatura. Vai para a linha da nota, e a autorização soma ao atendido do
	// pedido — é o que fecha o pedido quando todo o serviço foi faturado.
	SalesOrderItemCode *int64
}

// DevolucaoDeMaterial é uma linha de material do cliente voltando.
type DevolucaoDeMaterial struct {
	RemittanceItemID int64
	// Quantidade a devolver. Não pode passar do saldo em poder da empresa.
	Quantidade string
	// Tipo distingue retorno com o faturamento (5902) de sobra e sucata (5903).
	Tipo entity.TipoMovimento
}

// NotaDeRetorno é o resultado: as linhas e os totais da nota.
type NotaDeRetorno struct {
	NaturezaOperacao string
	UF               string
	Linhas           []LinhaDaNota
	ValorServico     decimal.Decimal
	ValorMaterial    decimal.Decimal
	ValorTotal       decimal.Decimal
	ValorPIS         decimal.Decimal
	ValorCOFINS      decimal.Decimal
	// Observacao vai nos dados adicionais. O diferimento precisa estar escrito na
	// nota: é o que sustenta o ICMS zero na linha do serviço.
	Observacao string
}

// MontarNotaDeRetorno monta as linhas da nota a partir da remessa, do serviço
// cobrado e do material que volta.
//
// Recusa em vez de adivinhar, em três situações que dariam nota errada: saldo
// insuficiente, remessa bloqueada e destinatário fora da UF da empresa.
func MontarNotaDeRetorno(
	remessa *entity.Remessa,
	emitente EmitenteDaNota,
	ufDestinatario string,
	servico ServicoFaturado,
	devolucoes []DevolucaoDeMaterial,
) (*NotaDeRetorno, error) {
	return montarNota([]*entity.Remessa{remessa}, emitente, ufDestinatario, &servico, devolucoes)
}

// MontarNotaDeRetornoSemServico monta a nota que só devolve sobra e sucata (5903),
// sem cobrar serviço. Recusa o processado (5902): ele volta com o serviço cobrado.
func MontarNotaDeRetornoSemServico(
	remessa *entity.Remessa,
	emitente EmitenteDaNota,
	ufDestinatario string,
	devolucoes []DevolucaoDeMaterial,
) (*NotaDeRetorno, error) {
	return montarNota([]*entity.Remessa{remessa}, emitente, ufDestinatario, nil, devolucoes)
}

// montarNota é o montador das duas notas; servico nulo é a nota sem serviço.
// remessas traz a principal primeiro e, depois, as outras NF-e do mesmo cliente
// cujo material volta na mesma nota (produto feito de matéria-prima de 2 notas).
func montarNota(
	remessas []*entity.Remessa,
	emitente EmitenteDaNota,
	ufDestinatario string,
	servico *ServicoFaturado,
	devolucoes []DevolucaoDeMaterial,
) (*NotaDeRetorno, error) {
	if len(remessas) == 0 || remessas[0] == nil {
		return nil, errorsuc.NewValidationError("informe a remessa de origem")
	}
	remessa := remessas[0]
	for _, r := range remessas {
		// Na principal a mensagem de sempre; nas outras, qual NF travou.
		qual := "a remessa"
		if r != remessa {
			qual = fmt.Sprintf("a remessa da NF %d", r.NFeNumber)
		}
		if r.Blocked {
			return nil, errorsuc.NewConflictError(qual + " está bloqueada; regularize antes de faturar o beneficiamento")
		}
		if r.Status == entity.StatusCancelada {
			return nil, errorsuc.NewConflictError(qual + " está cancelada")
		}
		// Encerrar com saldo é a decisão registrada de que esse material não volta.
		if r.Status == entity.StatusEncerrada {
			return nil, errorsuc.NewConflictError(qual + " está encerrada")
		}
	}

	// Interestadual muda 5124/5902/5903 para 6124/6902/6903 e exige validação
	// fiscal nova. A contadora confirmou que hoje não se aplica; emitir com CFOP
	// interno para outra UF é nota rejeitada ou, pior, aceita e errada.
	emitente.UF = strings.ToUpper(strings.TrimSpace(emitente.UF))
	if emitente.UF == "" {
		return nil, errorsuc.NewValidationError("informe a UF da empresa na Configuração Fiscal antes de faturar o beneficiamento")
	}
	uf := strings.ToUpper(strings.TrimSpace(ufDestinatario))
	if uf != "" && uf != emitente.UF {
		return nil, errorsuc.NewValidationError(fmt.Sprintf(
			"destinatário em %s: a industrialização interestadual usa os CFOPs 6124/6902/6903 "+
				"e ainda não foi validada pelo responsável fiscal", uf))
	}

	if len(devolucoes) == 0 {
		if servico == nil {
			return nil, errorsuc.NewValidationError(
				"informe a sobra ou a sucata que retorna: a nota sem serviço só devolve material ao cliente")
		}
		return nil, errorsuc.NewValidationError(
			"informe o material que retorna: a nota de beneficiamento devolve o material do cliente junto com o serviço")
	}

	nota := &NotaDeRetorno{
		// A natureza é a que a nota real usa. Manter o texto igual evita divergência
		// entre o que o cliente conhece e o que o sistema emite.
		NaturezaOperacao: "Venda de mercadoria para industrializacao",
		UF:               emitente.UF,
	}
	var err error
	if servico == nil {
		nota.NaturezaOperacao = NaturezaSemServico
		nota.Observacao, err = emitente.observacaoSemServico()
	} else {
		nota.Observacao, err = emitente.observacaoDaNota()
	}
	if err != nil {
		return nil, err
	}
	// A Usimac cita a NF de entrada do cliente pelo número nos dados adicionais;
	// a chave completa continua no grupo de nota referenciada (NFref) do XML.
	if ref := citacaoDaNFDeEntrada(remessas); ref != "" {
		nota.Observacao += " - " + ref
	}

	sequencia := 1

	// ── Linha 1: o serviço, quando há o que cobrar ────────────────────────────
	if servico != nil {
		linhaServico, err := montarLinhaDeServico(*servico, sequencia)
		if err != nil {
			return nil, err
		}
		linhaServico.CBenef = emitente.cbenef(emitente.CBenefDiferimento)
		nota.Linhas = append(nota.Linhas, *linhaServico)
		nota.ValorServico = linhaServico.ValorTotal
		nota.ValorPIS = linhaServico.ValorPIS
		nota.ValorCOFINS = linhaServico.ValorCOFINS
		sequencia++
	}

	// Toda remessa da nota devolve alguma coisa: a observação cita todas ("RETORNO
	// REF NF a, b") e a remessa sem linha ficaria citada sem movimento nem NFref.
	if len(remessas) > 1 {
		devolvidos := map[int64]bool{}
		for _, dev := range devolucoes {
			devolvidos[dev.RemittanceItemID] = true
		}
		for _, r := range remessas {
			algum := false
			for _, item := range r.Itens {
				algum = algum || devolvidos[item.ID]
			}
			if !algum {
				return nil, errorsuc.NewValidationError(fmt.Sprintf(
					"a remessa da NF %d não devolve nada nesta nota: informe a quantidade ou desmarque-a", r.NFeNumber))
			}
		}
	}

	// ── Linhas seguintes: o material do cliente voltando ──────────────────────
	// Acumula por linha de remessa para conferir o saldo uma vez só: duas
	// devoluções da mesma linha na mesma nota somam contra o mesmo saldo.
	porItem := map[int64]decimal.Decimal{}
	itens := map[int64]*entity.ItemRemessa{}
	for _, r := range remessas {
		for _, item := range r.Itens {
			itens[item.ID] = item
		}
	}

	// A baixa de cada linha é idempotente por (nota, item, tipo): o mesmo par duas
	// vezes criaria o rascunho e falharia na segunda baixa, sem saída pela tela.
	type itemETipo struct {
		item int64
		tipo entity.TipoMovimento
	}
	repetido := map[itemETipo]bool{}
	for _, dev := range devolucoes {
		item, achou := itens[dev.RemittanceItemID]
		if !achou {
			if len(remessas) > 1 {
				return nil, errorsuc.NewValidationError(
					"um dos itens escolhidos não pertence às remessas desta nota: inclua a remessa dele ou atualize a tela")
			}
			return nil, errorsuc.NewValidationError(fmt.Sprintf(
				"um dos itens escolhidos não pertence à remessa %d: atualize a tela e tente de novo", remessa.NFeNumber))
		}
		chave := itemETipo{dev.RemittanceItemID, dev.Tipo}
		if repetido[chave] {
			return nil, errorsuc.NewValidationError(fmt.Sprintf(
				"o item %s aparece duas vezes como %s: some as quantidades numa linha só", item.CustomerItemCode, dev.Tipo))
		}
		repetido[chave] = true
		quantidade, err := decimal.NewFromString(strings.TrimSpace(dev.Quantidade))
		if err != nil {
			return nil, errorsuc.NewValidationError(
				"quantidade a devolver inválida no item " + item.CustomerItemCode)
		}
		if !quantidade.IsPositive() {
			return nil, errorsuc.NewValidationError(
				"a quantidade a devolver do item " + item.CustomerItemCode + " deve ser maior que zero")
		}
		porItem[item.ID] = porItem[item.ID].Add(quantidade)
		if porItem[item.ID].GreaterThan(item.BalanceQty) {
			return nil, errorsuc.NewValidationError(fmt.Sprintf(
				"a devolução de %s do item %s passa do saldo de %s em poder da empresa",
				numeroBR(porItem[item.ID]), item.CustomerItemCode, numeroBR(item.BalanceQty)))
		}

		cfop := CFOPRetorno
		movimento := dev.Tipo
		switch dev.Tipo {
		case entity.MovimentoRetorno, "":
			if servico == nil {
				return nil, errorsuc.NewValidationError(
					"o item " + item.CustomerItemCode + " está como processado (5902): o processado volta com a cobrança " +
						"do serviço. Na nota sem serviço devolva só sobra ou sucata (5903)")
			}
			cfop = CFOPRetorno
			movimento = entity.MovimentoRetorno
		case entity.MovimentoSobra, entity.MovimentoSucata:
			// Sobra e sucata saem por 5903, ambas com CST 050.
			cfop = CFOPSobra
		default:
			return nil, errorsuc.NewValidationError(
				"a nota de beneficiamento devolve retorno, sobra ou sucata; ajuste não vai na nota")
		}

		// O valor unitário é o da nota de ENTRADA. Devolver com outro valor
		// mudaria o valor do material do cliente no documento fiscal.
		total := quantidade.Mul(item.UnitValue).Round(2)
		nota.Linhas = append(nota.Linhas, LinhaDaNota{
			Sequencia: sequencia,
			Descricao: item.Description,
			// O NCM é o da nota de entrada: o retorno tem de sair com a mesma
			// classificação que o cliente enviou.
			NCM:           item.NCM,
			CFOP:          cfop,
			CSTICMS:       CSTICMSRetorno,
			Unidade:       item.UOM,
			Quantidade:    quantidade,
			ValorUnit:     item.UnitValue,
			ValorTotal:    total,
			ItemDaRemessa: item,
			Movimento:     movimento,
			// Sem VALOR de PIS/COFINS — a suspensão cobre o material que volta —, mas
			// COM o CST 49: é o que a nota real declara, e o campo vazio cairia no
			// padrão "01" do autorizador, declarando o material como tributado.
			CSTPIS:      CSTPISCOFINSRetorno,
			CSTCOFINS:   CSTPISCOFINSRetorno,
			AliqPIS:     decimal.Zero,
			ValorPIS:    decimal.Zero,
			AliqCOFINS:  decimal.Zero,
			ValorCOFINS: decimal.Zero,
			// CodigoProduto é o código DO CLIENTE: o material de terceiro não existe
			// no nosso cadastro, e a nota tem de sair com o código que o cliente usa
			// (10014485, 10014670 na NF-e 5.956).
			CodigoProduto: item.CustomerItemCode,
		})
		nota.ValorMaterial = nota.ValorMaterial.Add(total)
		sequencia++
	}

	nota.ValorTotal = nota.ValorServico.Add(nota.ValorMaterial)
	suspensao := emitente.cbenef(emitente.CBenefSuspensao)
	for i := range nota.Linhas {
		if nota.Linhas[i].ItemDaRemessa != nil && nota.Linhas[i].CSTICMS == CSTICMSRetorno {
			nota.Linhas[i].CBenef = suspensao
		}
	}

	return nota, nil
}

func montarLinhaDeServico(servico ServicoFaturado, sequencia int) (*LinhaDaNota, error) {
	if strings.TrimSpace(servico.Descricao) == "" {
		return nil, errorsuc.NewValidationError("informe a descrição do serviço de industrialização")
	}
	quantidade, err := decimal.NewFromString(strings.TrimSpace(servico.Quantidade))
	if err != nil {
		return nil, errorsuc.NewValidationError("quantidade do serviço inválida")
	}
	if !quantidade.IsPositive() {
		return nil, errorsuc.NewValidationError("informe a quantidade do serviço: ela tem de ser maior que zero")
	}
	valorUnit, err := decimal.NewFromString(strings.TrimSpace(servico.ValorUnit))
	if err != nil {
		return nil, errorsuc.NewValidationError("valor do serviço inválido")
	}
	if !valorUnit.IsPositive() {
		return nil, errorsuc.NewValidationError("informe o valor do serviço: ele tem de ser maior que zero")
	}

	total := quantidade.Mul(valorUnit).Round(2)
	unidade := strings.ToUpper(strings.TrimSpace(servico.Unidade))
	if unidade == "" {
		unidade = "PC"
	}

	// PIS e COFINS sobre o valor do serviço, CST 01. Arredondados a duas casas,
	// como vão na nota.
	valorPIS := total.Mul(AliquotaPIS).Round(2)
	valorCOFINS := total.Mul(AliquotaCOFINS).Round(2)

	return &LinhaDaNota{
		Sequencia: sequencia,
		Descricao: servico.Descricao,
		NCM:       NCMServico,
		CFOP:      CFOPServico,
		CSTICMS:   CSTICMSServico,
		Unidade:   unidade,
		// `CodigoItem` já vinha no pedido e era DESCARTADO: a linha saía sem código
		// de produto, e o autorizador serializava "0" no `cProd`.
		CodigoProduto: strings.TrimSpace(servico.CodigoItem),
		Quantidade:    quantidade,
		ValorUnit:     valorUnit,
		ValorTotal:    total,
		AliqPIS:       AliquotaPIS,
		ValorPIS:      valorPIS,
		AliqCOFINS:    AliquotaCOFINS,
		ValorCOFINS:   valorCOFINS,
		CSTPIS:        CSTPISCOFINS,
		CSTCOFINS:     CSTPISCOFINS,
		Movimento:     "",
		// Linha do pedido: a autorização soma ao atendido. A linha NÃO leva
		// item_code — serviço não tem estoque, e com ele a autorização baixaria
		// o serviço do almoxarifado.
		SalesOrderItemCode: servico.SalesOrderItemCode,
	}, nil
}

// numeroBR escreve a quantidade como o usuário lê nas mensagens: 2,5 e não 2.5.
func numeroBR(q decimal.Decimal) string { return strings.Replace(q.String(), ".", ",", 1) }

// citacaoDaNFDeEntrada: "RETORNO REF NF 17242", o texto que a Usimac já usa nas
// notas de retorno que emitia antes do sistema; com duas remessas,
// "RETORNO REF NF 17242, 17250".
func citacaoDaNFDeEntrada(remessas []*entity.Remessa) string {
	var nums []string
	for _, r := range remessas {
		if r != nil && r.NFeNumber > 0 {
			nums = append(nums, strconv.FormatInt(r.NFeNumber, 10))
		}
	}
	if len(nums) == 0 {
		return ""
	}
	return "RETORNO REF NF " + strings.Join(nums, ", ")
}

// semPISCOFINSEm tira PIS e COFINS da nota emitida a partir de 2027 (LC
// 214/2025, art. 542): sem alíquota, valor nem CST — CST vazio faz a NF-e sair
// sem os grupos (NT 2025.002, Q01-20/S01-20). Até 2026 nada muda.
func (n *NotaDeRetorno) semPISCOFINSEm(emissao time.Time) {
	if !reforma.PISCOFINSExtintos(emissao) {
		return
	}
	n.ValorPIS, n.ValorCOFINS = decimal.Zero, decimal.Zero
	for i := range n.Linhas {
		l := &n.Linhas[i]
		l.CSTPIS, l.CSTCOFINS = "", ""
		l.AliqPIS, l.ValorPIS, l.AliqCOFINS, l.ValorCOFINS = decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
	}
}
