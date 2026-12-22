package fiscal_uc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/accounting/contabilizacao"
	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
)

type vendaParaAjuste struct {
	repository.FiscalRepository
	venda *fiscalentity.FiscalExit
	itens []*fiscalentity.FiscalExitItem
}

func (f *vendaParaAjuste) GetExitByID(_ context.Context, id int64) (*fiscalentity.FiscalExit, error) {
	if f.venda == nil || id != f.venda.ID {
		return nil, errorsuc.NewNotFoundError("nota não encontrada")
	}
	return f.venda, nil
}
func (f *vendaParaAjuste) GetExitItems(context.Context, int64) ([]*fiscalentity.FiscalExitItem, error) {
	return f.itens, nil
}

type ajustesGravados struct {
	repository.NotaAjusteRepository
	anteriores map[int64]decimal.Decimal
	devolvido  map[int64]decimal.Decimal
	nota       *fiscalentity.FiscalExit
	itens      []*fiscalentity.FiscalExitItem
}

func (a *ajustesGravados) AjustadoPorLinha(context.Context, int64, int) (map[int64]decimal.Decimal, error) {
	return a.anteriores, nil
}
func (a *ajustesGravados) DevolvidoPorLinha(context.Context, int64) (map[int64]decimal.Decimal, error) {
	return a.devolvido, nil
}
func (a *ajustesGravados) GravarNotaDeAjuste(_ context.Context, n *fiscalentity.FiscalExit, it []*fiscalentity.FiscalExitItem) (*fiscalentity.FiscalExit, error) {
	n.ID, a.nota, a.itens = 77, n, it
	return n, nil
}

// vendaAutorizada: venda interestadual de 2027 (CFOP 6101), linha de R$ 1.000
// que levou o cClassTrib 000001.
func vendaAutorizada() *vendaParaAjuste {
	nota, itens := notaDaTransicao(time.Date(2027, 3, 20, 0, 0, 0, 0, time.UTC))
	chave := chaveDaVenda
	nota.ID, nota.Status, nota.ChaveAcesso, nota.NumeroNF, nota.Finalidade = 900, fiscalentity.ExitStatusAuthorized, &chave, 1234, 1
	nota.CustomerCode = i64p(55)
	itens[0].ReformaEnviada = &fiscalentity.ReformaEnviada{CST: "000", ClassTrib: "000001"}
	return &vendaParaAjuste{venda: nota, itens: itens}
}

func TestNotaDeCreditoReduzValorDaVenda(t *testing.T) {
	ctx := context.Background()
	f, aj := vendaAutorizada(), &ajustesGravados{}
	uc := &NotaDeAjusteUseCase{Fiscal: f, Ajustes: aj, Auth: authReforma{}, Agora: func() time.Time { return time.Date(2027, 3, 10, 9, 0, 0, 0, time.UTC) }}
	_, err := uc.Criar(ctx, NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "credito", Codigo: "04", Motivo: "desconto comercial negociado",
		Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: decimal.NewFromInt(100)}}})
	if err != nil {
		t.Fatal(err)
	}
	n := aj.nota
	if n.Finalidade != 5 || *n.TipoDocumento != 0 || *n.TipoNotaAjuste != "04" || *n.NotaAjustadaID != 900 || *n.NFeReferenciada != chaveDaVenda ||
		n.Status != fiscalentity.ExitStatusDraft || n.Cfop != "2949" || !n.ValorTotal.Equal(decimal.NewFromInt(100)) || *n.CustomerCode != 55 {
		t.Fatalf("capa: %+v", n)
	}
	if !strings.Contains(*n.InformacoesComplementares, "1234") || !strings.Contains(*n.InformacoesComplementares, "desconto comercial negociado") {
		t.Fatalf("informações complementares: %q", *n.InformacoesComplementares)
	}
	it := aj.itens[0]
	if it.Cfop != "2949" || !it.TotalPrice.Equal(decimal.NewFromInt(100)) || *it.FiscalExitItemOrigemID != 31 || *it.ClassTribIBSCBS != "000001" ||
		!it.ValorICMS.IsZero() || it.CstICMS != nil || !it.Quantity.Equal(decimal.NewFromInt(10)) || !it.UnitPrice.Equal(decimal.NewFromInt(10)) {
		t.Fatalf("linha: %+v", it)
	}
}

func TestNotaDeDebitoDeJurosESaida(t *testing.T) {
	ctx := context.Background()
	f, aj := vendaAutorizada(), &ajustesGravados{}
	uc := &NotaDeAjusteUseCase{Fiscal: f, Ajustes: aj, Auth: authReforma{}}
	if _, err := uc.Criar(ctx, NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "DEBITO", Codigo: "04",
		Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: decimal.NewFromInt(35)}}}); err != nil {
		t.Fatal(err)
	}
	if n := aj.nota; n.Finalidade != 6 || *n.TipoDocumento != 1 || n.Cfop != "6949" || aj.itens[0].Cfop != "6949" {
		t.Fatalf("débito: %+v", n)
	}
}

func TestNotaDeAjusteRecusada(t *testing.T) {
	ctx := context.Background()
	cem := decimal.NewFromInt(100)
	casos := []struct {
		nome   string
		mexe   func(*vendaParaAjuste, *ajustesGravados)
		dto    NotaDeAjusteDTO
		contem string
	}{
		{"tipo não suportado", nil, NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "05"}, "tipo"},
		{"sem linhas", nil, NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "04"}, "linha"},
		{"valor zero", nil, NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "04", Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31}}}, "valor"},
		{"linha de outra nota", nil, NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "04", Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 99, Valor: cem}}}, "linha"},
		{"crédito maior que a linha", nil, NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "04", Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: decimal.NewFromInt(1001)}}}, "1000,00"},
		{"crédito somado aos anteriores", func(_ *vendaParaAjuste, a *ajustesGravados) {
			a.anteriores = map[int64]decimal.Decimal{31: decimal.NewFromInt(950)}
		},
			NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "04", Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: cem}}}, "50,00"},
		{"venda não autorizada", func(v *vendaParaAjuste, _ *ajustesGravados) { v.venda.Status = fiscalentity.ExitStatusDraft },
			NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "04", Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: cem}}}, "autorizada"},
		{"venda de 2026", func(v *vendaParaAjuste, _ *ajustesGravados) {
			v.venda.DataEmissao = time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
		},
			NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "04", Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: cem}}}, "2027"},
		{"devolução não é venda", func(v *vendaParaAjuste, _ *ajustesGravados) { v.venda.Finalidade = 4 },
			NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "04", Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: cem}}}, "venda"},
		{"exportação", func(v *vendaParaAjuste, _ *ajustesGravados) { v.itens[0].Cfop = "7101" },
			NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "04", Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: cem}}}, "exterior"},
		{"outra empresa", func(v *vendaParaAjuste, _ *ajustesGravados) { v.venda = nil },
			NotaDeAjusteDTO{Tipo: "CREDITO", Codigo: "04", Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: cem}}}, ""},
	}
	for _, c := range casos {
		f, aj := vendaAutorizada(), &ajustesGravados{}
		if c.mexe != nil {
			c.mexe(f, aj)
		}
		c.dto.FiscalExitID = 900
		uc := &NotaDeAjusteUseCase{Fiscal: f, Ajustes: aj, Auth: authReforma{}}
		_, err := uc.Criar(ctx, c.dto)
		if err == nil || !strings.Contains(err.Error(), c.contem) || aj.nota != nil {
			t.Errorf("%s: deveria recusar (%q): %v", c.nome, c.contem, err)
		}
	}
	// Débito não tem teto: juros podem passar do valor da linha.
	f, aj := vendaAutorizada(), &ajustesGravados{}
	uc := &NotaDeAjusteUseCase{Fiscal: f, Ajustes: aj, Auth: authReforma{}}
	if _, err := uc.Criar(ctx, NotaDeAjusteDTO{FiscalExitID: 900, Tipo: "DEBITO", Codigo: "04", Itens: []NotaDeAjusteItemDTO{{FiscalExitItemID: 31, Valor: decimal.NewFromInt(5000)}}}); err != nil {
		t.Fatal(err)
	}
}

type abatimentoFeito struct {
	ajustesGravados
	ab       fiscalentity.AbatimentoDaNota
	chamadas int
	feito    bool
}

func (a *abatimentoFeito) AbaterNotaDeCredito(context.Context, int64, time.Time, uuid.UUID) (fiscalentity.AbatimentoDaNota, error) {
	a.chamadas++
	return a.ab, nil
}
func (a *abatimentoFeito) TemAbatimento(context.Context, int64) (bool, error) { return a.feito, nil }

// Autorizada, a nota de crédito abate os títulos da venda (o resto vira
// crédito do cliente); a de débito não mexe no financeiro (os juros já
// entraram na baixa). Com o abatimento feito, a nota não se cancela.
func TestNotaDeCreditoAutorizadaAbateOTitulo(t *testing.T) {
	ctx := context.Background()
	adiant := int64(8)
	aj := &abatimentoFeito{ab: fiscalentity.AbatimentoDaNota{Abatido: decimal.RequireFromString("80"), CreditoCliente: decimal.RequireFromString("30.5"), AdiantamentoID: &adiant}}
	uc := &NotaDeAjusteUseCase{Ajustes: aj, Auth: authReforma{}}
	credito, _ := notaDeAjuste(5)
	av := uc.AoAutorizar(ctx, credito, uuid.New())
	if aj.chamadas != 1 || len(av) != 2 || !strings.Contains(av[0], "R$ 80,00") || !strings.Contains(av[1], "R$ 30,50") {
		t.Fatalf("avisos: %v (%d chamadas)", av, aj.chamadas)
	}
	debito, _ := notaDeAjuste(6)
	if av := uc.AoAutorizar(ctx, debito, uuid.New()); len(av) != 0 || aj.chamadas != 1 {
		t.Fatalf("débito não mexe no financeiro: %v", av)
	}
	if err := uc.PodeCancelarNF(ctx, credito); err != nil {
		t.Fatalf("sem abatimento cancela: %v", err)
	}
	aj.feito = true
	if err := uc.PodeCancelarNF(ctx, credito); err == nil {
		t.Fatal("nota de crédito já abatida no financeiro não se cancela")
	}
	if err := uc.PodeCancelarNF(ctx, debito); err != nil {
		t.Fatalf("débito cancela: %v", err)
	}
}

// A venda com nota de crédito/débito ativa não se cancela (a nota seguiria
// autorizada referenciando NF-e cancelada); e a nota de ajuste confere a venda
// de novo antes de transmitir — ela pode ter sido cancelada depois do rascunho.
func TestVendaComNotaDeAjusteNaoCancelaEAjusteConfereAVenda(t *testing.T) {
	ctx := context.Background()
	f := vendaAutorizada()
	aj := &abatimentoFeito{}
	uc := &NotaDeAjusteUseCase{Fiscal: f, Ajustes: aj, Auth: authReforma{}}
	if err := uc.PodeCancelarNF(ctx, f.venda); err != nil {
		t.Fatalf("venda sem ajuste cancela: %v", err)
	}
	aj.anteriores = map[int64]decimal.Decimal{31: decimal.NewFromInt(10)}
	if err := uc.PodeCancelarNF(ctx, f.venda); err == nil || !strings.Contains(err.Error(), "nota de crédito/débito") {
		t.Fatalf("venda com ajuste ativo não pode cancelar: %v", err)
	}

	credito, _ := notaDeAjuste(5)
	venda := f.venda.ID
	credito.NotaAjustadaID = &venda
	if err := uc.ConferirAntesDeTransmitir(ctx, credito); err != nil {
		t.Fatalf("venda autorizada: %v", err)
	}
	f.venda.Status = fiscalentity.ExitStatusCancelled
	if err := uc.ConferirAntesDeTransmitir(ctx, credito); err == nil || !strings.Contains(err.Error(), "autorizada") {
		t.Fatalf("venda cancelada depois do rascunho: %v", err)
	}
	f.venda.Status = fiscalentity.ExitStatusAuthorized
	if err := uc.ConferirAntesDeTransmitir(ctx, f.venda); err != nil {
		t.Fatalf("nota que não é de ajuste passa direto: %v", err)
	}
}

type contabilFake struct {
	SaidaContabil
	lotes []contabilizacao.Lote
}

func (c *contabilFake) AccountingParams(context.Context) (*repository.AccountingPostingParams, error) {
	id := func(n int64) *int64 { return &n }
	return &repository.AccountingPostingParams{ContabilizarSaidas: true, PlanID: 1, ClientesAccountID: id(1), ReceitaVendasAccountID: id(2),
		IBSVendasAccountID: id(3), IBSRecolherAccountID: id(4), CBSVendasAccountID: id(5), CBSRecolherAccountID: id(6)}, nil
}
func (c *contabilFake) ValidAccountingAccounts(_ context.Context, _ int64, ids []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	for _, i := range ids {
		out[i] = true
	}
	return out, nil
}
func (c *contabilFake) TributosReformaDaSaida(context.Context, int64) (decimal.Decimal, decimal.Decimal, error) {
	return decimal.RequireFromString("0.10"), decimal.RequireFromString("10.40"), nil
}
func (c *contabilFake) GravarLoteContabil(_ context.Context, l contabilizacao.Lote) error {
	c.lotes = append(c.lotes, l)
	return nil
}

// Autorizadas, as notas de crédito e de débito são contabilizadas (origem
// saída: o cancelamento estorna o lote como o da venda).
func TestNotaDeAjusteAutorizadaEContabilizada(t *testing.T) {
	ctx := context.Background()
	cont := &contabilFake{}
	uc := &NotaDeAjusteUseCase{Ajustes: &abatimentoFeito{}, Auth: authReforma{}, Contabil: cont}
	credito, _ := notaDeAjuste(5)
	credito.ValorProdutos = decimal.NewFromInt(100)
	if av := uc.AoAutorizar(ctx, credito, uuid.New()); len(cont.lotes) != 1 || len(cont.lotes[0].Lancamentos) != 3 || cont.lotes[0].SourceType != contabilizacao.OrigemSaida {
		t.Fatalf("crédito contabilizado: %+v %v", cont.lotes, av)
	}
	debito, _ := notaDeAjuste(6)
	if av := uc.AoAutorizar(ctx, debito, uuid.New()); len(cont.lotes) != 2 || len(cont.lotes[1].Lancamentos) != 2 {
		t.Fatalf("débito contabilizado: %+v %v", cont.lotes, av)
	}
}
