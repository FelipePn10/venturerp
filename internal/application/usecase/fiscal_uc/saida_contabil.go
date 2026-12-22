package fiscal_uc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/accounting/contabilizacao"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
)

// SaidaContabil é o que a NF-e de saída precisa para contabilizar a venda
// (receita, impostos sobre vendas e CMV) e para desfazer tudo no cancelamento.
type SaidaContabil interface {
	AccountingParams(ctx context.Context) (*repository.AccountingPostingParams, error)
	ValidAccountingAccounts(ctx context.Context, planID int64, ids []int64) (map[int64]bool, error)
	CustoDaSaida(ctx context.Context, exitID int64) (decimal.Decimal, error)
	// TributosReformaDaSaida devolve o IBS e a CBS transmitidos (retrato
	// gravado na autorização); zero quando a nota não levou o grupo.
	TributosReformaDaSaida(ctx context.Context, exitID int64) (ibs, cbs decimal.Decimal, err error)
	GravarLoteContabil(ctx context.Context, lote contabilizacao.Lote) error
	EstornarLoteContabil(ctx context.Context, origem string, id int64, origemEstorno, prefixo string, data time.Time) (int, error)
	EstornarEstoqueDaSaida(ctx context.Context, exitID int64, userID uuid.UUID) (int, error)
}

func moedaF(v decimal.Decimal) decimal.Decimal { return v.Round(2) }

// contabilizarSaida lança a venda depois da autorização. A NF-e já existe na
// SEFAZ e não se desfaz: falta de conta ou erro viram aviso na resposta, para
// alguém completar a configuração e lançar.
func contabilizarSaida(ctx context.Context, c SaidaContabil, exit *entity.FiscalExit, items []*entity.FiscalExitItem, geraReceita bool) []string {
	if c == nil {
		return nil
	}
	p, err := c.AccountingParams(ctx)
	if err != nil {
		return []string{"contabilização da venda não feita: " + err.Error()}
	}
	if p == nil || !p.ContabilizarSaidas {
		return nil
	}
	cmv, err := c.CustoDaSaida(ctx, exit.ID)
	if err != nil {
		return []string{"contabilização da venda não feita: " + err.Error()}
	}
	// IBS e CBS só viram passivo a partir de 2027; em 2026 o destaque é
	// informativo e lançá-lo criaria um imposto a recolher que não existe.
	var ibs, cbs decimal.Decimal
	if reforma.Recolhivel(exit.DataEmissao) {
		if ibs, cbs, err = c.TributosReformaDaSaida(ctx, exit.ID); err != nil {
			return []string{"contabilização da venda não feita: " + err.Error()}
		}
	}
	ls, faltando := contabilizacao.NotaSaida(contabilizacao.Saida{
		// O material do cliente que volta (5902/5903) não é receita nem conta a
		// receber: a venda é só o que a nota cobra.
		Total: entity.ValorCobrado(exit, items), IPI: moedaF(exit.ValorIPI), ICMSST: moedaF(exit.ValorICMSST),
		ICMS: moedaF(exit.ValorICMS), PIS: moedaF(exit.ValorPIS), COFINS: moedaF(exit.ValorCOFINS), CMV: cmv.Round(2),
		IBS: ibs.Round(2), CBS: cbs.Round(2), IBSCBSPorFora: reforma.SomaNoTotalDoItem(exit.DataEmissao),
		GeraReceita: geraReceita, Historico: fmt.Sprintf("NF-e %d/%s", exit.NumeroNF, exit.Serie),
	}, contabilizacao.ContasSaida{
		Clientes: p.ClientesAccountID, Receita: p.ReceitaVendasAccountID, IPIRecolher: p.IPIRecolherAccountID,
		ICMSSTRecolher: p.ICMSSTRecolherAccountID, ICMSVendas: p.ICMSVendasAccountID, ICMSRecolher: p.ICMSRecolherAccountID,
		PISVendas: p.PISVendasAccountID, PISRecolher: p.PISRecolherAccountID, COFINSVendas: p.COFINSVendasAccountID,
		COFINSRec: p.COFINSRecolherAccountID, CMV: p.CMVAccountID, Estoque: p.EstoqueAccountID,
		IBSVendas: p.IBSVendasAccountID, IBSRecolher: p.IBSRecolherAccountID, CBSVendas: p.CBSVendasAccountID, CBSRecolher: p.CBSRecolherAccountID,
	})
	if len(faltando) > 0 {
		return []string{"a contabilização das saídas está ligada, mas " + strings.Join(faltando, "; ") + ": a venda não foi contabilizada"}
	}
	return gravarLoteDaSaida(ctx, c, p, exit, ls, "da venda")
}

// gravarLoteDaSaida confere as contas no plano e grava o lote da nota (origem
// saída: o cancelamento o estorna).
func gravarLoteDaSaida(ctx context.Context, c SaidaContabil, p *repository.AccountingPostingParams, exit *entity.FiscalExit, ls []contabilizacao.Lancamento, oque string) []string {
	if len(ls) == 0 {
		return nil
	}
	ids := map[int64]bool{}
	for _, l := range ls {
		ids[l.DebitoID], ids[l.CreditoID] = true, true
	}
	lista := make([]int64, 0, len(ids))
	for id := range ids {
		lista = append(lista, id)
	}
	validas, err := c.ValidAccountingAccounts(ctx, p.PlanID, lista)
	if err != nil {
		return []string{"contabilização " + oque + " não feita: " + err.Error()}
	}
	for _, id := range lista {
		if !validas[id] {
			return []string{fmt.Sprintf("a conta contábil %d não é analítica do plano configurado: o lançamento %s não foi feito", id, oque)}
		}
	}
	lote := contabilizacao.Lote{PlanID: p.PlanID, Data: exit.DataEmissao, Prefixo: "NFS", SourceType: contabilizacao.OrigemSaida, SourceID: exit.ID, Lancamentos: ls}
	if err := c.GravarLoteContabil(ctx, lote); err != nil {
		return []string{"contabilização " + oque + " não feita: " + err.Error()}
	}
	return nil
}

// contabilizarAjuste lança a nota de crédito/débito autorizada pelo IBS/CBS
// transmitido (retrato). Falta de conta vira aviso, como na venda.
func contabilizarAjuste(ctx context.Context, c SaidaContabil, exit *entity.FiscalExit) []string {
	if c == nil || exit == nil || !exit.NotaDeAjuste() {
		return nil
	}
	p, err := c.AccountingParams(ctx)
	if err != nil {
		return []string{"contabilização da nota de ajuste não feita: " + err.Error()}
	}
	if p == nil || !p.ContabilizarSaidas {
		return nil
	}
	ibs, cbs, err := c.TributosReformaDaSaida(ctx, exit.ID)
	if err != nil {
		return []string{"contabilização da nota de ajuste não feita: " + err.Error()}
	}
	credito := exit.Finalidade == entity.FinalidadeNotaCredito
	ls, faltando := contabilizacao.NotaAjuste(contabilizacao.Ajuste{Credito: credito, Valor: moedaF(exit.ValorProdutos), IBS: moedaF(ibs), CBS: moedaF(cbs),
		Historico: fmt.Sprintf("NF-e %d/%s", exit.NumeroNF, exit.Serie)}, contabilizacao.ContasSaida{
		Clientes: p.ClientesAccountID, Receita: p.ReceitaVendasAccountID,
		IBSVendas: p.IBSVendasAccountID, IBSRecolher: p.IBSRecolherAccountID, CBSVendas: p.CBSVendasAccountID, CBSRecolher: p.CBSRecolherAccountID,
	})
	if len(faltando) > 0 {
		return []string{"a contabilização das saídas está ligada, mas " + strings.Join(faltando, "; ") + ": a nota de ajuste não foi contabilizada"}
	}
	return gravarLoteDaSaida(ctx, c, p, exit, ls, "da nota de ajuste")
}

// desfazerSaida devolve o estoque e estorna a contabilização da nota cancelada.
func desfazerSaida(ctx context.Context, c SaidaContabil, exit *entity.FiscalExit, userID uuid.UUID) []string {
	if c == nil {
		return nil
	}
	var avisos []string
	if _, err := c.EstornarEstoqueDaSaida(ctx, exit.ID, userID); err != nil {
		avisos = append(avisos, "a NF-e foi cancelada, mas o estoque não voltou: "+err.Error())
	}
	if _, err := c.EstornarLoteContabil(ctx, contabilizacao.OrigemSaida, exit.ID, contabilizacao.OrigemSaidaEstorno, "NFSE", time.Now()); err != nil {
		avisos = append(avisos, "a NF-e foi cancelada, mas a contabilização não foi estornada: "+err.Error())
	}
	return avisos
}
