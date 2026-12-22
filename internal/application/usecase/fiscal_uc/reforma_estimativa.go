package fiscal_uc

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
)

// EstimativaReforma é o IBS/CBS de uma operação que ainda não virou nota —
// simulador, pedido, orçamento e a nota em criação. Usa as mesmas regras da
// transmissão: alíquotas do ano, cClassTrib do CFOP ou da classificação fiscal
// do item vigente na data e a base do art. 12.
type EstimativaReforma struct {
	// Aplica é falso no Simples Nacional e com a empresa em SOMENTE_ATUAL
	// (este, só para data até 2026).
	Aplica    bool
	Aliquotas reforma.Aliquotas
	Cobranca  reforma.Cobranca
	// SomaNoTotal: 2027 em diante — o IBS/CBS entra no total cobrado.
	SomaNoTotal bool
	Grupos      []reforma.Grupo
	IBS, CBS    decimal.Decimal
}

// linhaEstimativa: a linha da operação com o que o motor calculou.
type linhaEstimativa struct {
	ItemCode  *int64
	NCM, CFOP string
	Base      reforma.ComposicaoBase
	// ForaDaNFe: linha de outro documento (CT-e) — a marca "aceita NF-e" da
	// tabela não se aplica (QA-093); valem o CST suportado e a vigência.
	ForaDaNFe bool
}

// estimarReforma calcula o IBS/CBS das linhas na data. Sem repositório vale
// a lei e a tributação integral (dublês de teste).
func estimarReforma(ctx context.Context, repo repository.ReformaTributariaRepository, simples bool, data time.Time,
	linhas []linhaEstimativa) (EstimativaReforma, error) {
	est := EstimativaReforma{Cobranca: reforma.CobrancaPorFora, SomaNoTotal: reforma.SomaNoTotalDoItem(data)}
	if simples && repo == nil {
		return est, nil
	}
	var cadastro *reforma.Aliquotas
	if repo != nil {
		par, err := repo.Parametros(ctx)
		if err != nil {
			return est, err
		}
		// Simples só leva os grupos normais se optou pelo regime regular do
		// IBS/CBS; sem a opção o IBS/CBS está no DAS (gTribSN), fora do preço.
		if simples && !(par.Simples.RegimeRegular && est.SomaNoTotal) {
			return est, nil
		}
		if par.Modo.DesligaGrupoEm(data) {
			return est, nil
		}
		if par.Cobranca != "" {
			est.Cobranca = par.Cobranca
		}
		if cadastro, err = repo.AliquotasDoAno(ctx, reforma.AnoDasAliquotas(data)); err != nil {
			return est, err
		}
	}
	aliq, err := reforma.ResolverAliquotas(reforma.AnoDasAliquotas(data), cadastro)
	if err != nil {
		return est, err
	}
	est.Aplica, est.Aliquotas = true, aliq

	classes := make([]reforma.Classificacao, len(linhas))
	for i := range classes {
		classes[i] = reforma.ClassificacaoPadrao()
	}
	if repo != nil && len(linhas) > 0 {
		cand := make([]reforma.LinhaCandidata, len(linhas))
		for i, l := range linhas {
			cand[i] = reforma.LinhaCandidata{ItemCode: l.ItemCode, NCM: l.NCM, CFOP: l.CFOP}
		}
		achados, err := repo.CandidatosDasLinhas(ctx, data, cand)
		if err != nil {
			return est, err
		}
		codigos, escolhidos := []string{}, make([]string, len(linhas))
		for i, c := range achados {
			escolhidos[i], _ = reforma.EscolherClassTrib(c.DoItem, c.DoCFOP, c.DaClassificacao)
			codigos = append(codigos, escolhidos[i])
		}
		tabela, err := repo.BuscarClassificacoes(ctx, codigos)
		if err != nil {
			return est, err
		}
		for i, codigo := range escolhidos {
			oficial, ok := tabela[codigo]
			if !ok {
				return est, errorsuc.NewValidationError(fmt.Sprintf("linha %d: o cClassTrib %q não existe na tabela oficial do IBS/CBS", i+1, codigo))
			}
			validar := oficial.ValidarParaNFe
			if linhas[i].ForaDaNFe {
				validar = oficial.ValidarParaOutroDocumento
			}
			if err := validar(data); err != nil {
				return est, errorsuc.NewValidationError(fmt.Sprintf("linha %d: %s", i+1, err.Error()))
			}
			classes[i] = oficial.Classificacao
		}
	}
	est.Grupos = make([]reforma.Grupo, len(linhas))
	for i, l := range linhas {
		g := reforma.Calcular(aliq, classes[i], l.Base)
		est.Grupos[i] = g
		est.IBS, est.CBS = est.IBS.Add(g.IBS), est.CBS.Add(g.CBS.Valor)
	}
	return est, nil
}

// Cobrado: o IBS/CBS que soma no que o cliente paga (zero em 2026).
func (e EstimativaReforma) Cobrado() decimal.Decimal {
	if !e.Aplica || !e.SomaNoTotal {
		return decimal.Zero
	}
	return e.IBS.Add(e.CBS)
}

// Embutida: o preço negociado já contém o IBS/CBS e a nota precisa tirá-lo.
func (e EstimativaReforma) Embutida() bool {
	return e.Aplica && e.SomaNoTotal && e.Cobranca == reforma.CobrancaEmbutida
}

// EstimarIBSCBSDoServico: o IBS/CBS de uma prestação de serviço (NFS-e) na
// data — base = valor do serviço menos o ISS (art. 12, § 2º). classTrib vazio
// = tributação integral (000001); outro código vem da tabela oficial.
func EstimarIBSCBSDoServico(ctx context.Context, repo repository.ReformaTributariaRepository, simples bool,
	data time.Time, base reforma.ComposicaoBase, classTrib string) (EstimativaReforma, error) {
	est, err := estimarReforma(ctx, repo, simples, data, []linhaEstimativa{{Base: base}})
	if err != nil || !est.Aplica || classTrib == "" || classTrib == reforma.ClassTribPadrao || repo == nil {
		return est, err
	}
	tabela, err := repo.BuscarClassificacoes(ctx, []string{classTrib})
	if err != nil {
		return est, err
	}
	oficial, ok := tabela[classTrib]
	if !ok {
		return est, errorsuc.NewValidationError(fmt.Sprintf("a classificação do IBS/CBS %q não existe na tabela oficial", classTrib))
	}
	if err := oficial.ValidarVigencia(data); err != nil { // QA-071
		return est, errorsuc.NewValidationError(err.Error())
	}
	g := reforma.Calcular(est.Aliquotas, oficial.Classificacao, base)
	est.Grupos = []reforma.Grupo{g}
	est.IBS, est.CBS = g.IBS, g.CBS.Valor
	return est, nil
}
