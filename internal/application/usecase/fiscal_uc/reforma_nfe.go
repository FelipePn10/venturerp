package fiscal_uc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

// TributacaoReforma é o que a NF-e precisa para o grupo IBS/CBS: as alíquotas
// do ano e a classificação tributária de cada linha (pelo ID da linha).
type TributacaoReforma struct {
	// Aplica é falso no Simples Nacional, que não leva o grupo, e quando a
	// empresa escolheu emitir só com o modelo atual.
	Aplica bool
	// SomenteAtual: a empresa desligou o grupo IBS/CBS (configuração; só
	// vale para nota emitida até 2026 — reforma.Modo.DesligaGrupoEm).
	SomenteAtual bool
	Aliquotas    reforma.Aliquotas
	PorItem      map[int64]ClassificacaoDaLinha
	// Simples: emitente do Simples Nacional em nota de 2027 em diante (NT
	// 2026.005); nil nos demais. Sem a opção pelo regime regular, a linha leva
	// o gTribSN no lugar do gIBSCBS.
	Simples *reforma.ParametrosSimples
	// CompraGov: cliente da nota é ente governamental (gCompraGov); nil nos demais.
	CompraGov *reforma.CompraGov
}

// gTribSN: Simples sem a opção pelo regime regular.
func (rt TributacaoReforma) gTribSN() bool { return rt.Simples != nil && !rt.Simples.RegimeRegular }

// ClassificacaoDaLinha é a classificação aplicada e de onde ela veio.
type ClassificacaoDaLinha struct {
	Classificacao reforma.Classificacao
	Origem        string
	CreditoOrigem *decimal.Decimal // devolução de compra: IBS+CBS creditado na entrada
}

// resolverReformaDaNota decide alíquotas e classificação de cada linha antes
// da transmissão, e recusa o que a SEFAZ rejeitaria: ano sem alíquota,
// cClassTrib fora da tabela oficial, fora de vigência ou não admitido na NF-e.
//
// Sem repositório (dublês de teste), vale a lei e a tributação integral.
func resolverReformaDaNota(ctx context.Context, repo repository.ReformaTributariaRepository, exit *entity.FiscalExit,
	items []*entity.FiscalExitItem, cfg *entity.FiscalConfig) (TributacaoReforma, error) {
	var simples *reforma.ParametrosSimples
	if regimeSimples(cfg) {
		// Antes do início da cobrança o Simples não leva o grupo (só avisa se
		// faltar o cadastro, obrigatório em 01/03/2027); depois depende dele.
		if repo == nil {
			return TributacaoReforma{}, nil
		}
		par, err := repo.Parametros(ctx)
		if err != nil {
			return TributacaoReforma{}, err
		}
		if !reforma.SomaNoTotalDoItem(exit.DataEmissao) {
			if exit.DataEmissao.Year() >= reforma.InicioCobranca.Year() && !par.Simples.Pronto() {
				return TributacaoReforma{Simples: &par.Simples}, nil
			}
			return TributacaoReforma{}, nil
		}
		if err := par.Simples.ConferirParaEmissao(exit.DataEmissao); err != nil {
			return TributacaoReforma{}, errorsuc.NewValidationError(err.Error())
		}
		simples = &par.Simples
		if !simples.Pronto() {
			return TributacaoReforma{Simples: simples}, nil
		}
	} else if repo != nil {
		par, err := repo.Parametros(ctx)
		if err != nil {
			return TributacaoReforma{}, err
		}
		if par.Modo.DesligaGrupoEm(exit.DataEmissao) {
			return TributacaoReforma{SomenteAtual: true}, nil
		}
	}
	ano := reforma.AnoDasAliquotas(exit.DataEmissao)
	var candidatos map[int64]reforma.Candidatos
	if repo != nil {
		var err error
		if candidatos, err = repo.CandidatosDaNota(ctx, exit.ID); err != nil {
			return TributacaoReforma{}, err
		}
		// Devolução e nota de crédito/débito: as alíquotas são as do ano da
		// nota devolvida/ajustada (espelho do que foi debitado).
		if espelhaOrigem(exit) {
			for _, it := range items {
				if c := candidatos[it.ID]; c.AnoOrigem > 0 {
					ano = c.AnoOrigem
					break
				}
			}
		}
	}
	var cadastro *reforma.Aliquotas
	if repo != nil {
		var err error
		if cadastro, err = repo.AliquotasDoAno(ctx, ano); err != nil {
			return TributacaoReforma{}, err
		}
	}
	aliq, err := reforma.ResolverAliquotas(ano, cadastro)
	if err != nil {
		return TributacaoReforma{}, err
	}
	rt := TributacaoReforma{Aplica: true, Aliquotas: aliq, PorItem: map[int64]ClassificacaoDaLinha{}, Simples: simples}
	if repo != nil && !rt.gTribSN() {
		cg, err := repo.CompraGovDaNota(ctx, exit.ID)
		if err != nil {
			return TributacaoReforma{}, err
		}
		if cg.Ente != 0 && reforma.CobrancaIniciada(exit.DataEmissao) {
			if err := cg.Validar(exit.DataEmissao); err != nil {
				return TributacaoReforma{}, errorsuc.NewValidationError(err.Error())
			}
			rt.CompraGov = &cg
		}
	}
	if repo == nil {
		for _, it := range items {
			rt.PorItem[it.ID] = ClassificacaoDaLinha{Classificacao: reforma.ClassificacaoPadrao(), Origem: reforma.OrigemPadrao}
		}
		return rt, nil
	}
	escolhas := make(map[int64][2]string, len(items))
	espelhos := map[int64]string{}
	codigos := []string{}
	vistos := map[string]bool{}
	incluir := func(codigo string) {
		if !vistos[codigo] {
			vistos[codigo] = true
			codigos = append(codigos, codigo)
		}
	}
	for _, it := range items {
		c := candidatos[it.ID]
		codigo, origem := reforma.EscolherClassTrib(c.DoItem, c.DoCFOP, c.DaClassificacao)
		escolhas[it.ID] = [2]string{codigo, origem}
		incluir(codigo)
		// O cClassTrib trocado na linha (diferente do espelho) é escolha manual e vence.
		if espelhaOrigem(exit) && c.Espelho != "" && (c.DoItem == "" || c.DoItem == c.Espelho) {
			espelhos[it.ID] = c.Espelho
			incluir(c.Espelho)
		}
	}
	tabela, err := repo.BuscarClassificacoes(ctx, codigos)
	if err != nil {
		return TributacaoReforma{}, err
	}
	for _, it := range items {
		codigo, origem := escolhas[it.ID][0], escolhas[it.ID][1]
		// Espelho que a emissão não monta (CST sem grupo, fora da NF-e ou vencido)
		// cai na regra normal em vez de travar a devolução.
		if e, ok := espelhos[it.ID]; ok {
			if of, existe := tabela[e]; existe && of.ValidarParaNFe(exit.DataEmissao) == nil {
				codigo, origem = e, reforma.OrigemEspelho
			}
		}
		oficial, ok := tabela[codigo]
		if !ok {
			return TributacaoReforma{}, errorsuc.NewValidationError(fmt.Sprintf(
				"linha %d: o cClassTrib %q (%s) não existe na tabela oficial de classificação tributária do IBS/CBS",
				it.Sequence, codigo, descreverOrigem(origem)))
		}
		if err := oficial.ValidarParaNFe(exit.DataEmissao); err != nil {
			return TributacaoReforma{}, errorsuc.NewValidationError(fmt.Sprintf("linha %d (%s): %s", it.Sequence, descreverOrigem(origem), err.Error()))
		}
		rt.PorItem[it.ID] = ClassificacaoDaLinha{Classificacao: oficial.Classificacao, Origem: origem, CreditoOrigem: candidatos[it.ID].CreditoOrigem}
	}
	return rt, nil
}

// avisoCFOPEspecialNoPadrao: remessa, transferência, bonificação ou outra saída
// que em regra não é venda, sem cClassTrib no CFOP, no item nem na classificação,
// sai como tributação integral (000001). A prontidão só acusa CFOPs de notas já
// autorizadas; o primeiro uso de um CFOP desses depois da virada passaria calado.
func avisoCFOPEspecialNoPadrao(items []*entity.FiscalExitItem, rt TributacaoReforma) []response.PreviaPendenciaNFe {
	if !rt.Aplica {
		return nil
	}
	var cfops []string
	visto := map[string]bool{}
	for _, it := range items {
		if rt.PorItem[it.ID].Origem == reforma.OrigemPadrao && reforma.CFOPEspecial(it.Cfop) && !visto[it.Cfop] {
			visto[it.Cfop] = true
			cfops = append(cfops, it.Cfop)
		}
	}
	if len(cfops) == 0 {
		return nil
	}
	return []response.PreviaPendenciaNFe{{
		Nivel: NivelAtencao, Campo: "itens.ibs_cbs",
		Mensagem:     fmt.Sprintf("CFOP %s sem cClassTrib cadastrado: o IBS/CBS sai como tributação integral de venda (000001)", strings.Join(cfops, ", ")),
		ComoResolver: "confira com o contador e cadastre o cClassTrib do CFOP em VFIS0670 — Reforma Tributária (ou troque o da linha na prévia)",
	}}
}

// avisoDevolucaoAcimaDoCredito: a devolução de compra espelha o cClassTrib e as
// alíquotas da entrada, mas o IBS/CBS que ela debita pode passar do que a compra
// creditou (fornecedor do Simples, que credita só o DAS; uso e consumo, sem
// crédito). A NT não diz como espelhar o grupo do Simples numa nota do regime
// regular: a nota sai pelo cálculo normal e a prévia avisa.
func avisoDevolucaoAcimaDoCredito(exit *entity.FiscalExit, items []*entity.FiscalExitItem, itens []focusnfe.NFEItem, rt TributacaoReforma) []response.PreviaPendenciaNFe {
	if exit.Finalidade != 4 || !rt.Aplica {
		return nil
	}
	var out []response.PreviaPendenciaNFe
	for i, it := range items {
		c := rt.PorItem[it.ID]
		if c.CreditoOrigem == nil || i >= len(itens) || itens[i].IBSCBS == nil {
			continue
		}
		g := itens[i].IBSCBS
		debito := decimal.NewFromFloat(g.ValorIBS).Add(decimal.NewFromFloat(g.ValorCBS))
		if debito.Sub(*c.CreditoOrigem).GreaterThan(decimal.RequireFromString("0.01")) {
			out = append(out, response.PreviaPendenciaNFe{
				Nivel: NivelAtencao, Campo: "itens.ibs_cbs",
				Mensagem: fmt.Sprintf("linha %d: a devolução debita %s de IBS/CBS e a compra creditou %s (fornecedor do Simples ou compra sem crédito)",
					it.Sequence, strings.Replace(debito.StringFixed(2), ".", ",", 1), strings.Replace(c.CreditoOrigem.StringFixed(2), ".", ",", 1)),
				ComoResolver: "confira com o contador o cClassTrib da linha antes de transmitir (pode ser trocado na prévia)",
			})
		}
	}
	return out
}

// espelhaOrigem: notas cujo IBS/CBS espelha a linha da nota de origem.
func espelhaOrigem(exit *entity.FiscalExit) bool {
	return exit.Finalidade == 4 || exit.NotaDeAjuste()
}

func descreverOrigem(origem string) string {
	switch origem {
	case reforma.OrigemItem:
		return "informado na linha da nota"
	case reforma.OrigemCFOP:
		return "padrão do CFOP"
	case reforma.OrigemClassificacao:
		return "da classificação fiscal do item"
	case reforma.OrigemEspelho:
		return "espelho da linha da nota devolvida"
	}
	return "tributação integral padrão"
}

// aplicarReforma calcula o grupo IBS/CBS de cada linha do payload (mesma ordem
// dos itens da nota) e devolve o retrato do que vai ser transmitido.
func aplicarReforma(rt TributacaoReforma, items []*entity.FiscalExitItem, itens []focusnfe.NFEItem) []reforma.RetratoItem {
	if !rt.Aplica {
		return nil
	}
	retrato := make([]reforma.RetratoItem, 0, len(itens))
	for i := range itens {
		if i >= len(items) {
			break
		}
		it := &itens[i]
		linha, ok := rt.PorItem[items[i].ID]
		if !ok {
			linha = ClassificacaoDaLinha{Classificacao: reforma.ClassificacaoPadrao(), Origem: reforma.OrigemPadrao}
		}
		comp := composicaoDoItem(*it)
		g := reforma.Calcular(rt.Aliquotas, linha.Classificacao, comp)
		if rt.CompraGov != nil {
			g = rt.CompraGov.CalcularValidada(rt.Aliquotas, linha.Classificacao, comp)
		}
		if rt.Simples != nil {
			sn := reforma.CalcularSimples(*rt.Simples, linha.Classificacao, comp)
			it.AtividadeSimples = sn.Atividade
			if rt.gTribSN() {
				// O IBS/CBS do DAS já está no preço e não vai à apuração: o
				// retrato fica só com os códigos.
				g = reforma.Grupo{CST: g.CST, ClassTrib: g.ClassTrib, FonteAliquotas: g.FonteAliquotas}
				it.IBSCBS = grupoFocus(g)
				if sn.ComValores {
					it.IBSCBS.Simples = &focusnfe.NFEItemSimplesSN{AliqIBS: sn.AliqIBS.InexactFloat64(), ValorIBS: sn.IBS.InexactFloat64(),
						AliqCBS: sn.AliqCBS.InexactFloat64(), ValorCBS: sn.CBS.InexactFloat64()}
				}
				retrato = append(retrato, reforma.RetratoItem{ItemID: items[i].ID, Origem: linha.Origem, Grupo: g})
				continue
			}
		}
		it.IBSCBS = grupoFocus(g)
		retrato = append(retrato, reforma.RetratoItem{ItemID: items[i].ID, Origem: linha.Origem, Grupo: g})
	}
	return retrato
}

// composicaoDoItem: os valores da linha transmitida que formam a base do
// IBS/CBS (LC 214/2025, art. 12). O ICMS é o destacado — no CST 51, o da
// operação menos o diferido —, e o DIFAL e o FCP da partilha também saem.
func composicaoDoItem(it focusnfe.NFEItem) reforma.ComposicaoBase {
	f := decimal.NewFromFloat
	c := reforma.ComposicaoBase{
		Produto: f(it.ValorBruto), Frete: f(it.ValorFrete), Seguro: f(it.ValorSeguro), Desconto: f(it.ValorDesconto),
		PIS: f(it.ValorPIS), COFINS: f(it.ValorCOFINS),
	}
	if cstComICMSDestacado[it.CodigoSituacaoTributariaICMS] {
		c.ICMS = f(it.ValorICMS)
		if it.CodigoSituacaoTributariaICMS == "51" && it.ValorICMSDiferido != nil {
			c.ICMS = c.ICMS.Sub(f(*it.ValorICMSDiferido))
		}
	}
	if u := it.UFDest; u != nil {
		c.ICMSUFDest, c.FCPUFDest = f(u.ValorDestino), f(u.ValorFCP)
	}
	return c
}

// cstComICMSDestacado: CST/CSOSN cujo vICMS vai na nota (os mesmos que a
// Focus recebe com base, alíquota e valor).
var cstComICMSDestacado = map[string]bool{"00": true, "10": true, "20": true, "51": true, "70": true, "90": true, "900": true}

// fecharTotaisReforma: a partir de 2027 o IBS e a CBS somam no total do item
// (vItem) e da nota (vNFTot) — NT 2026.008, regra VB01-10 (exceção 1 só para
// 2025 e 2026). Em 2026 nada vai: a Focus totaliza e o total não muda.
//
// vItem = vProd − vDesc − vICMSDeson (motivo com dedução) + vICMSST + vFrete +
// vSeg + vIPI + vIBS + vCBS. vNFTot = Σ vItem; vNF (valor_total) segue sem o
// IBS/CBS.
func fecharTotaisReforma(payload *focusnfe.NFEPayload, rt TributacaoReforma, retrato []reforma.RetratoItem, emissao time.Time) {
	if len(retrato) == 0 || !reforma.SomaNoTotalDoItem(emissao) {
		return
	}
	f := decimal.NewFromFloat
	var base, ibsUF, ibsMun, ibs, cbs, total decimal.Decimal
	for i := range payload.Items {
		if i >= len(retrato) {
			break
		}
		it := &payload.Items[i]
		g := retrato[i].Grupo
		v := f(it.ValorBruto).Sub(f(it.ValorDesconto)).Add(f(it.ValorFrete)).Add(f(it.ValorSeguro)).Add(f(it.ValorIPI))
		if it.ValorICMSST != nil {
			v = v.Add(f(*it.ValorICMSST))
		}
		if it.MotivoDesoneracao != "" && it.ValorICMSDesonerado > 0 {
			v = v.Sub(f(it.ValorICMSDesonerado))
		}
		v = v.Add(g.IBS).Add(g.CBS.Valor).Round(2)
		vi := v.InexactFloat64()
		it.ValorTotalItem = &vi
		base, ibsUF, ibsMun = base.Add(g.Base), ibsUF.Add(g.IBSUF.Valor), ibsMun.Add(g.IBSMun.Valor)
		ibs, cbs, total = ibs.Add(g.IBS), cbs.Add(g.CBS.Valor), total.Add(v)
	}
	if rt.gTribSN() {
		// Simples sem regime regular: a Focus totaliza o gTribSN (W59h).
		return
	}
	payload.TotaisIBSCBS = &focusnfe.NFETotaisIBSCBS{
		Base: base.InexactFloat64(), IBSUF: ibsUF.InexactFloat64(), IBSMun: ibsMun.InexactFloat64(),
		IBS: ibs.InexactFloat64(), CBS: cbs.InexactFloat64(), TotalNota: total.InexactFloat64(),
	}
}

// tributosPorForaDaNota: o IBS e a CBS que a nota soma ao que o cliente paga
// (2027 em diante). Calculado pela mesma montagem do payload, antes dele, para
// a condição de pagamento parcelar o total certo.
func tributosPorForaDaNota(rt TributacaoReforma, exit *entity.FiscalExit, items []*entity.FiscalExitItem, cfg *entity.FiscalConfig) (ibs, cbs decimal.Decimal) {
	if !rt.Aplica || exit == nil || !reforma.SomaNoTotalDoItem(exit.DataEmissao) {
		return decimal.Zero, decimal.Zero
	}
	itens := buildFocusItems(items, cfg)
	ratearAcessoriasNFe(itens, exit)
	return totaisDoRetrato(aplicarReforma(rt, items, itens))
}

func grupoFocus(g reforma.Grupo) *focusnfe.NFEItemIBSCBS {
	out := &focusnfe.NFEItemIBSCBS{CST: g.CST, ClassTrib: g.ClassTrib, SemValores: !g.ComValores}
	if !g.ComValores {
		return out
	}
	out.Base = g.Base.InexactFloat64()
	out.AliqIBSUF, out.ValorIBSUF = g.IBSUF.Aliquota.InexactFloat64(), g.IBSUF.Valor.InexactFloat64()
	out.AliqIBSMun, out.ValorIBSMun = g.IBSMun.Aliquota.InexactFloat64(), g.IBSMun.Valor.InexactFloat64()
	out.AliqCBS, out.ValorCBS = g.CBS.Aliquota.InexactFloat64(), g.CBS.Valor.InexactFloat64()
	out.ValorIBS = g.IBS.InexactFloat64()
	if g.ComReducao {
		out.ComReducao = true
		out.RedIBSUF, out.EfetIBSUF = g.IBSUF.PercReducao.InexactFloat64(), g.IBSUF.AliquotaEfetiva.InexactFloat64()
		out.RedIBSMun, out.EfetIBSMun = g.IBSMun.PercReducao.InexactFloat64(), g.IBSMun.AliquotaEfetiva.InexactFloat64()
		out.RedCBS, out.EfetCBS = g.CBS.PercReducao.InexactFloat64(), g.CBS.AliquotaEfetiva.InexactFloat64()
	}
	if gv := g.Gov; gv != nil {
		out.Gov = &focusnfe.NFEItemCompraGov{
			AliqIBSUF: gv.IBSUF.AliquotaEfetiva.InexactFloat64(), ValorIBSUF: gv.IBSUF.Valor.InexactFloat64(),
			AliqIBSMun: gv.IBSMun.AliquotaEfetiva.InexactFloat64(), ValorIBSMun: gv.IBSMun.Valor.InexactFloat64(),
			AliqCBS: gv.CBS.AliquotaEfetiva.InexactFloat64(), ValorCBS: gv.CBS.Valor.InexactFloat64(),
		}
	}
	return out
}

// totaisDoRetrato soma IBS e CBS transmitidos.
func totaisDoRetrato(retrato []reforma.RetratoItem) (ibs, cbs decimal.Decimal) {
	for _, r := range retrato {
		ibs = ibs.Add(r.Grupo.IBS)
		cbs = cbs.Add(r.Grupo.CBS.Valor)
	}
	return ibs, cbs
}

// avisoPISCOFINSExtintos: o PIS e a COFINS deixam de existir com o início da
// cobrança da CBS (01/03/2027; LC 214/2025, art. 542, e a decisão do STF). O
// motor já não os calcula para essa data; nota com valor deles foi calculada
// antes da mudança de data — avisa para recalcular.
func avisoPISCOFINSExtintos(exit *entity.FiscalExit, items []*entity.FiscalExitItem) []response.PreviaPendenciaNFe {
	if !reforma.PISCOFINSExtintos(exit.DataEmissao) {
		return nil
	}
	for _, it := range items {
		if it.ValorPIS.IsPositive() || it.ValorCOFINS.IsPositive() {
			return []response.PreviaPendenciaNFe{{
				Nivel: NivelAtencao, Campo: "itens.pis_cofins",
				Mensagem:     fmt.Sprintf("a linha %d tem PIS/COFINS, extintos a partir de 01/03/2027, início da cobrança da CBS (LC 214/2025, art. 542; STF, ADIs 8.053/8.071)", it.Sequence),
				ComoResolver: "recalcule os impostos da nota (salve-a de novo com a data de emissão a partir de 01/03/2027): o PIS e a COFINS saem e a CBS os substitui",
			}}
		}
	}
	return nil
}

// avisoSimples2027: de janeiro a fevereiro de 2027 o IBS/CBS do Simples é
// opcional na NF-e (NT 2026.005; obrigatório em 01/03/2027 pelo Ato Conjunto
// RFB/CGIBS nº 7/2026). Sem as alíquotas efetivas a nota sai sem ele e avisa.
func avisoSimples2027(exit *entity.FiscalExit, cfg *entity.FiscalConfig, rt TributacaoReforma) []response.PreviaPendenciaNFe {
	if cfg == nil || !regimeSimples(cfg) || rt.Simples == nil || rt.Simples.Pronto() {
		return nil
	}
	return []response.PreviaPendenciaNFe{{
		Nivel: NivelAtencao, Campo: "emitente.simples_nacional",
		Mensagem:     "Simples Nacional: a nota sai sem o IBS/CBS do DAS (cAtivSN e gTribSN da NT 2026.005), que passa a ser obrigatório em 01/03/2027",
		ComoResolver: "cadastre as alíquotas efetivas do IBS e da CBS do DAS (contador) em VFIS0670 — Reforma Tributária",
	}}
}

// semPISCOFINSPadrao: de 2027 em diante a linha SEM CST de PIS/COFINS gravado
// não leva o grupo — o "01" que buildFocusItems assume é da época do PIS e
// iria sem base nem valor (rejeição). O motor já grava o CST vazio em 2027;
// isto cobre as linhas criadas por outros caminhos. CST explícito só fica em
// nota que se refere a outra (finalidade 2 complementar, 3 ajuste, 4
// devolução): a devolução de uma venda de 2026 espelha a nota original. Na nota
// normal (finalidade 1) ele sai — ex.: o CST 49 do retorno de beneficiamento.
func semPISCOFINSPadrao(itens []focusnfe.NFEItem, items []*entity.FiscalExitItem, emissao time.Time, finalidade int) {
	if !reforma.PISCOFINSExtintos(emissao) {
		return
	}
	for i := range itens {
		if i >= len(items) {
			break
		}
		normal := finalidade <= 1
		// Sem CST o valor iria sozinho (pis_valor > 0) e a SEFAZ rejeitaria: sai junto.
		if normal || items[i].CstPIS == nil {
			itens[i].CodigoSituacaoTributariaPIS, itens[i].AliquotaPIS, itens[i].ValorPIS = "", 0, 0
		}
		if normal || items[i].CstCOFINS == nil {
			itens[i].CodigoSituacaoTributariaCOFINS, itens[i].AliquotaCOFINS, itens[i].ValorCOFINS = "", 0, 0
		}
	}
}
