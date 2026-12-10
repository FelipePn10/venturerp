package fiscal_uc

import (
	"context"
	"fmt"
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
	// SomenteAtual: a empresa desligou o grupo IBS/CBS (configuração).
	SomenteAtual bool
	Aliquotas    reforma.Aliquotas
	PorItem      map[int64]ClassificacaoDaLinha
}

// ClassificacaoDaLinha é a classificação aplicada e de onde ela veio.
type ClassificacaoDaLinha struct {
	Classificacao reforma.Classificacao
	Origem        string
}

// resolverReformaDaNota decide alíquotas e classificação de cada linha antes
// da transmissão, e recusa o que a SEFAZ rejeitaria: ano sem alíquota,
// cClassTrib fora da tabela oficial, fora de vigência ou não admitido na NF-e.
//
// Sem repositório (dublês de teste), vale a lei e a tributação integral.
func resolverReformaDaNota(ctx context.Context, repo repository.ReformaTributariaRepository, exit *entity.FiscalExit,
	items []*entity.FiscalExitItem, cfg *entity.FiscalConfig) (TributacaoReforma, error) {
	if regimeSimples(cfg) {
		return TributacaoReforma{}, nil
	}
	if repo != nil {
		par, err := repo.Parametros(ctx)
		if err != nil {
			return TributacaoReforma{}, err
		}
		if par.Modo == reforma.ModoSomenteAtual {
			return TributacaoReforma{SomenteAtual: true}, nil
		}
	}
	ano := exit.DataEmissao.Year()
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
	rt := TributacaoReforma{Aplica: true, Aliquotas: aliq, PorItem: map[int64]ClassificacaoDaLinha{}}
	if repo == nil {
		for _, it := range items {
			rt.PorItem[it.ID] = ClassificacaoDaLinha{Classificacao: reforma.ClassificacaoPadrao(), Origem: reforma.OrigemPadrao}
		}
		return rt, nil
	}
	candidatos, err := repo.CandidatosDaNota(ctx, exit.ID)
	if err != nil {
		return TributacaoReforma{}, err
	}
	escolhas := make(map[int64][2]string, len(items))
	codigos := []string{}
	vistos := map[string]bool{}
	for _, it := range items {
		c := candidatos[it.ID]
		codigo, origem := reforma.EscolherClassTrib(c.DoItem, c.DoCFOP, c.DaClassificacao)
		escolhas[it.ID] = [2]string{codigo, origem}
		if !vistos[codigo] {
			vistos[codigo] = true
			codigos = append(codigos, codigo)
		}
	}
	tabela, err := repo.BuscarClassificacoes(ctx, codigos)
	if err != nil {
		return TributacaoReforma{}, err
	}
	for _, it := range items {
		codigo, origem := escolhas[it.ID][0], escolhas[it.ID][1]
		oficial, ok := tabela[codigo]
		if !ok {
			return TributacaoReforma{}, errorsuc.NewValidationError(fmt.Sprintf(
				"linha %d: o cClassTrib %q (%s) não existe na tabela oficial de classificação tributária do IBS/CBS",
				it.Sequence, codigo, descreverOrigem(origem)))
		}
		if err := oficial.ValidarParaNFe(exit.DataEmissao); err != nil {
			return TributacaoReforma{}, errorsuc.NewValidationError(fmt.Sprintf("linha %d (%s): %s", it.Sequence, descreverOrigem(origem), err.Error()))
		}
		rt.PorItem[it.ID] = ClassificacaoDaLinha{Classificacao: oficial.Classificacao, Origem: origem}
	}
	return rt, nil
}

func descreverOrigem(origem string) string {
	switch origem {
	case reforma.OrigemItem:
		return "informado na linha da nota"
	case reforma.OrigemCFOP:
		return "padrão do CFOP"
	case reforma.OrigemClassificacao:
		return "da classificação fiscal do item"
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
		g := reforma.Calcular(rt.Aliquotas, linha.Classificacao, composicaoDoItem(*it))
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
func fecharTotaisReforma(payload *focusnfe.NFEPayload, retrato []reforma.RetratoItem, emissao time.Time) {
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

// avisoPISCOFINSExtintos: a LC 214/2025 revoga o PIS e a COFINS a partir de
// 1º/01/2027 (art. 542). O motor já não os calcula para essa data; nota de
// 2027 com valor deles foi calculada antes da mudança de data — avisa para
// recalcular.
func avisoPISCOFINSExtintos(exit *entity.FiscalExit, items []*entity.FiscalExitItem) []response.PreviaPendenciaNFe {
	if exit.DataEmissao.Year() < 2027 {
		return nil
	}
	for _, it := range items {
		if it.ValorPIS.IsPositive() || it.ValorCOFINS.IsPositive() {
			return []response.PreviaPendenciaNFe{{
				Nivel: NivelAtencao, Campo: "itens.pis_cofins",
				Mensagem:     fmt.Sprintf("a linha %d tem PIS/COFINS, extintos a partir de 1º/01/2027 (LC 214/2025, art. 542)", it.Sequence),
				ComoResolver: "recalcule os impostos da nota (salve-a de novo com a data de emissão de 2027): o PIS e a COFINS saem e a CBS os substitui",
			}}
		}
	}
	return nil
}

// avisoSimples2027: a NT 2026.005 criou para o Simples Nacional o código de
// atividade por item (cAtivSN) e a composição do IBS/CBS do DAS (gTribSN).
// São opcionais no leiaute e a Focus ainda não os recebe; a nota sai sem eles
// (e sem o grupo IBS/CBS do regime regular), como em 2026.
func avisoSimples2027(exit *entity.FiscalExit, cfg *entity.FiscalConfig) []response.PreviaPendenciaNFe {
	if cfg == nil || !regimeSimples(cfg) || !reforma.SomaNoTotalDoItem(exit.DataEmissao) {
		return nil
	}
	return []response.PreviaPendenciaNFe{{
		Nivel: NivelAtencao, Campo: "emitente.simples_nacional",
		Mensagem:     "Simples Nacional em 2027: a nota sai sem o código de atividade (cAtivSN) e sem a composição do IBS/CBS do DAS (gTribSN) — opcionais na NT 2026.005 e ainda não aceitos pela emissora",
		ComoResolver: "nenhuma ação na nota; se a empresa optar pelo regime regular do IBS/CBS, avise o suporte para ativar o grupo do regime regular",
	}}
}

// semPISCOFINSPadrao: de 2027 em diante a linha SEM CST de PIS/COFINS gravado
// não leva o grupo — o "01" que buildFocusItems assume é da época do PIS e
// iria sem base nem valor (rejeição). O motor já grava o CST vazio em 2027;
// isto cobre as linhas criadas por outros caminhos. CST explícito fica: a
// devolução de uma venda de 2026 espelha a nota original.
func semPISCOFINSPadrao(itens []focusnfe.NFEItem, items []*entity.FiscalExitItem, emissao time.Time) {
	if !reforma.PISCOFINSExtintos(emissao) {
		return
	}
	for i := range itens {
		if i >= len(items) {
			break
		}
		if items[i].CstPIS == nil {
			itens[i].CodigoSituacaoTributariaPIS = ""
		}
		if items[i].CstCOFINS == nil {
			itens[i].CodigoSituacaoTributariaCOFINS = ""
		}
	}
}
