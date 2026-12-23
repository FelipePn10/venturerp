package fiscal_uc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/pkg/validation"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	customerentity "github.com/FelipePn10/panossoerp/internal/domain/customer/entity"
	fiscalentity "github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	"github.com/google/uuid"
)

func notaBase() *fiscalentity.FiscalExit {
	return &fiscalentity.FiscalExit{
		ID: 7, NumeroNF: 101, Serie: "1",
		DataEmissao:             time.Date(2026, 9, 27, 0, 0, 0, 0, time.UTC),
		CnpjDestinatario:        strp("11222333000181"),
		RazaoSocialDestinatario: strp("CLIENTE TESTE LTDA"),
		IEDestinatario:          strp("9012345678"),
		UFDestinatario:          strp("SP"),
		DestLogradouro:          strp("RUA DAS OFICINAS"),
		DestNumero:              strp("450"),
		DestBairro:              strp("DISTRITO INDUSTRIAL"),
		DestMunicipio:           strp("CAMPINAS"),
		DestCEP:                 strp("13050000"),
		DestEmail:               strp("compras@cliente.com.br"),
		Cfop:                    "6101",
		NaturezaOperacao:        "VENDA DE PRODUCAO DO ESTABELECIMENTO",
		ValorProdutos:           decimal.NewFromFloat(1000),
		ValorIPI:                decimal.NewFromFloat(50),
		ValorICMS:               decimal.NewFromFloat(120),
		ValorTotal:              decimal.NewFromFloat(1050),
		Status:                  fiscalentity.ExitStatusDraft,
	}
}

func configBase() *fiscalentity.FiscalConfig {
	return &fiscalentity.FiscalConfig{
		CnpjEmpresa: "22333444000155", RazaoSocial: "TECNOFER LTDA",
		IEEmpresa: strp("9099999999"), UFEmpresa: "PR",
		Logradouro: "AVENIDA DAS INDUSTRIAS", Numero: "1200", Bairro: "CENTRO",
		Municipio: "MANDAGUARI", CodigoMunicipio: "4114203", CEP: "86975000",
		FocusNfeToken: strp("token-valido"), FocusNfeAmbiente: "producao",
	}
}

func itemBase() []*fiscalentity.FiscalExitItem {
	return []*fiscalentity.FiscalExitItem{{
		Sequence: 1, ItemCode: i64p(5), Ncm: strp("73269000"), Cfop: "6101",
		Quantity: decimal.NewFromFloat(10), UnitPrice: decimal.NewFromFloat(100), TotalPrice: decimal.NewFromFloat(1000), Description: strp("BALANCA RN-01001"),
	}}
}

// ─── Endereço do destinatário no payload ────────────────────────────────────

// O endereço do destinatário é obrigatório na NF-e. Antes ele não existia nem no
// banco, então o payload saía sem logradouro/bairro/município/CEP e a SEFAZ
// recusava a autorização.
func TestPayloadLevaEnderecoDoDestinatario(t *testing.T) {
	p, _ := montarPayloadNFe(notaBase(), itemBase(), configBase(), PlanoDaNota{}, reformaPelaLei(t, notaBase(), itemBase(), configBase()))
	d := p.Destinatario
	if d.Logradouro != "RUA DAS OFICINAS" || d.Numero != "450" || d.Bairro != "DISTRITO INDUSTRIAL" ||
		d.Municipio != "CAMPINAS" || d.CEP != "13050000" {
		t.Fatalf("endereço do destinatário não foi para o payload: %+v", d)
	}
	if d.Email != "compras@cliente.com.br" {
		t.Fatalf("e-mail do destinatário ausente: %+v", d)
	}
	if p.LocalDestino != 2 {
		t.Fatalf("PR → SP deveria ser interestadual (2), veio %d", p.LocalDestino)
	}
}

// ─── Forma de pagamento e duplicatas ────────────────────────────────────────

func planoEm3Parcelas(totalD decimal.Decimal, emissao time.Time) PlanoDaNota {
	total := totalD.InexactFloat64()
	t30 := emissao.AddDate(0, 0, 28)
	t60 := emissao.AddDate(0, 0, 56)
	return PlanoDaNota{
		CondicaoCode: i64p(3), CondicaoDescricao: "30% entrada, 28/56", Origem: "PEDIDO_DE_VENDA",
		Parcelas: []customerentity.ParcelaCalculada{
			{Numero: 1, Percentual: decimal.NewFromInt(30), Valor: decimal.NewFromFloat(total * 0.30), Vencimento: emissao, Evento: customerentity.BaseEntrada, DiasPrazo: 0, Descricao: "entrada"},
			{Numero: 2, Percentual: decimal.NewFromInt(35), Valor: decimal.NewFromFloat(total * 0.35), Vencimento: t30, Evento: customerentity.BaseEmissao, DiasPrazo: 28, Descricao: "28 dias"},
			{Numero: 3, Percentual: decimal.NewFromInt(35), Valor: decimal.NewFromFloat(total * 0.35), Vencimento: t60, Evento: customerentity.BaseEmissao, DiasPrazo: 56, Descricao: "56 dias"},
		},
	}
}

// Uma venda a prazo declarada como "dinheiro no ato" é informação fiscal errada,
// e sem duplicata o cliente recebe a nota sem saber quanto paga em cada data.
func TestVendaAPrazoLevaDuplicataEBoleto(t *testing.T) {
	nota := notaBase()
	p, _ := montarPayloadNFe(nota, itemBase(), configBase(), planoEm3Parcelas(nota.ValorTotal, nota.DataEmissao), reformaPelaLei(t, nota, itemBase(), configBase()))

	if len(p.FormaPagamento) != 3 {
		t.Fatalf("esperava 3 formas de pagamento (uma por parcela), veio %d", len(p.FormaPagamento))
	}
	if p.FormaPagamento[0].FormaPagamento != "01" {
		t.Fatalf("a entrada no ato deveria ser dinheiro (01), veio %s", p.FormaPagamento[0].FormaPagamento)
	}
	if p.FormaPagamento[1].FormaPagamento != "15" || p.FormaPagamento[2].FormaPagamento != "15" {
		t.Fatalf("parcelas a prazo deveriam ser boleto (15): %+v", p.FormaPagamento)
	}
	if len(p.Duplicatas) != 2 {
		t.Fatalf("esperava duplicata só para as 2 parcelas a prazo, veio %d", len(p.Duplicatas))
	}
	if p.Duplicatas[0].DataVencimento != nota.DataEmissao.AddDate(0, 0, 28).Format("2006-01-02") {
		t.Fatalf("vencimento da duplicata errado: %s", p.Duplicatas[0].DataVencimento)
	}
	var soma float64
	for _, f := range p.FormaPagamento {
		soma += f.Valor
	}
	if vt := nota.ValorTotal.InexactFloat64(); soma < vt-0.01 || soma > vt+0.01 {
		t.Fatalf("as formas de pagamento somam %.2f e a nota vale %s", soma, nota.ValorTotal)
	}
}

func TestVendaAVistaNaoLevaDuplicata(t *testing.T) {
	nota := notaBase()
	plano := PlanoDaNota{Parcelas: []customerentity.ParcelaCalculada{{
		Numero: 1, Valor: nota.ValorTotal, Vencimento: nota.DataEmissao,
		Evento: customerentity.BaseEmissao, DiasPrazo: 0,
	}}}
	p, _ := montarPayloadNFe(nota, itemBase(), configBase(), plano, reformaPelaLei(t, nota, itemBase(), configBase()))
	if len(p.Duplicatas) != 0 {
		t.Fatalf("venda à vista não tem duplicata, veio %d", len(p.Duplicatas))
	}
	if p.FormaPagamento[0].FormaPagamento != "01" {
		t.Fatalf("à vista deveria ser dinheiro (01), veio %s", p.FormaPagamento[0].FormaPagamento)
	}
}

// ─── Conferência prévia ─────────────────────────────────────────────────────

func TestNotaCompletaNaoTemImpedimento(t *testing.T) {
	nota := notaBase()
	nota.SalesOrderCode = i64p(900)
	pend := conferirNota(nota, itemBase(), configBase(), planoEm3Parcelas(nota.ValorTotal, nota.DataEmissao))
	for _, p := range pend {
		if p.Nivel == NivelImpede {
			t.Fatalf("nota completa não deveria ter impedimento, veio %s: %s", p.Campo, p.Mensagem)
		}
	}
}

func TestItemSemNcmImpedeEmissao(t *testing.T) {
	items := itemBase()
	items[0].Ncm = nil
	pend := conferirNota(notaBase(), items, configBase(), PlanoDaNota{})
	if !temPendencia(pend, NivelImpede, "itens[1].ncm") {
		t.Fatalf("item sem NCM tem de impedir a emissão: %+v", pend)
	}
}

func TestDestinatarioSemEnderecoImpedeEmissao(t *testing.T) {
	nota := notaBase()
	nota.DestLogradouro, nota.DestBairro, nota.DestMunicipio, nota.DestCEP = nil, nil, nil, nil
	pend := conferirNota(nota, itemBase(), configBase(), PlanoDaNota{})
	for _, campo := range []string{"destinatario.logradouro", "destinatario.bairro", "destinatario.municipio", "destinatario.cep"} {
		if !temPendencia(pend, NivelImpede, campo) {
			t.Fatalf("%s deveria impedir a emissão: %+v", campo, pend)
		}
	}
}

// O código do município zerado NÃO impede a NF-e (o provedor resolve o município
// pelo nome + UF), mas quebra CT-e, NFS-e e os arquivos do SPED. Dizer "a nota
// será rejeitada" seria mentira, e o time perderia a confiança na conferência.
func TestCodigoDeMunicipioZeradoEApenasAtencao(t *testing.T) {
	cfg := configBase()
	cfg.CodigoMunicipio = "0000000"
	pend := conferirNota(notaBase(), itemBase(), cfg, PlanoDaNota{})
	if temPendencia(pend, NivelImpede, "emitente.codigo_municipio") {
		t.Fatal("código de município zerado não pode impedir a NF-e")
	}
	if !temPendencia(pend, NivelAtencao, "emitente.codigo_municipio") {
		t.Fatalf("código de município zerado tem de aparecer como atenção: %+v", pend)
	}
	for _, p := range pend {
		if p.Campo == "emitente.codigo_municipio" && !strings.Contains(p.Mensagem, "SPED") {
			t.Fatalf("a mensagem precisa dizer o que realmente quebra: %s", p.Mensagem)
		}
	}
}

func TestHomologacaoAvisaQueNotaNaoTemValorFiscal(t *testing.T) {
	cfg := configBase()
	cfg.FocusNfeAmbiente = "homologacao"
	pend := conferirNota(notaBase(), itemBase(), cfg, PlanoDaNota{})
	if !temPendencia(pend, NivelAtencao, "ambiente") {
		t.Fatalf("homologação precisa avisar: %+v", pend)
	}
}

func TestEnderecoProvisorioDaEmpresaImpedeEmissao(t *testing.T) {
	cfg := configBase()
	cfg.Logradouro, cfg.Bairro, cfg.Municipio, cfg.CEP = "A preencher", "A preencher", "A preencher", "00000000"
	cfg.IEEmpresa = nil
	pend := conferirNota(notaBase(), itemBase(), cfg, PlanoDaNota{})
	for _, campo := range []string{"emitente.logradouro", "emitente.bairro", "emitente.municipio", "emitente.cep", "emitente.ie"} {
		if !temPendencia(pend, NivelImpede, campo) {
			t.Errorf("%s provisório deveria impedir a emissão: %+v", campo, pend)
		}
	}
}

func TestSemTokenImpedeEmissao(t *testing.T) {
	cfg := configBase()
	cfg.FocusNfeToken = nil
	pend := conferirNota(notaBase(), itemBase(), cfg, PlanoDaNota{})
	if !temPendencia(pend, NivelImpede, "token_focus") {
		t.Fatalf("sem token não há emissão: %+v", pend)
	}
}

func TestNotaSemPedidoAvisaQueEstoqueNaoBaixa(t *testing.T) {
	pend := conferirNota(notaBase(), itemBase(), configBase(), PlanoDaNota{})
	if !temPendencia(pend, NivelAtencao, "pedido_de_venda") {
		t.Fatalf("nota solta precisa avisar sobre estoque e pedido: %+v", pend)
	}
}

// A nota de beneficiamento (com ou sem serviço) é da remessa: não baixa estoque
// próprio, e o aviso de "estoque baixado pela nota" confundia quem emite a sobra.
func TestNotaDeBeneficiamentoNaoAvisaSobrePedido(t *testing.T) {
	nota := notaBase()
	remessa := int64(1)
	nota.CustomerMaterialRemittanceID = &remessa
	if pend := conferirNota(nota, itemBase(), configBase(), PlanoDaNota{}); temPendencia(pend, NivelAtencao, "pedido_de_venda") {
		t.Fatalf("nota de beneficiamento não deveria avisar sobre pedido e estoque: %+v", pend)
	}
}

func temPendencia(pend []response.PreviaPendenciaNFe, nivel, campo string) bool {
	for _, p := range pend {
		if p.Nivel == nivel && p.Campo == campo {
			return true
		}
	}
	return false
}

// ─── Numeração da nota ──────────────────────────────────────────────────────

type repoNumeracao struct {
	repository.FiscalRepository
	numeroUsado bool
	proximo     int64
	criada      *fiscalentity.FiscalExit
	chamouNext  int
}

func (r *repoNumeracao) GetNextNFNumber(context.Context) (int64, error) {
	r.chamouNext++
	return r.proximo, nil
}
func (r *repoNumeracao) NFNumberExists(context.Context, int64, string) (bool, error) {
	return r.numeroUsado, nil
}
func (r *repoNumeracao) GetFiscalConfig(context.Context) (*fiscalentity.FiscalConfig, error) {
	return configBase(), nil
}
func (r *repoNumeracao) ListNcmTaxes(context.Context) ([]*fiscalentity.NcmTaxTable, error) {
	return nil, nil
}
func (r *repoNumeracao) ListICMSInterstate(context.Context) (map[string]decimal.Decimal, error) {
	return map[string]decimal.Decimal{}, nil
}
func (r *repoNumeracao) ListICMSInternal(context.Context, time.Time) (map[string]struct{ ICMS, FCP decimal.Decimal }, error) {
	return map[string]struct{ ICMS, FCP decimal.Decimal }{}, nil
}
func (r *repoNumeracao) CreateExit(_ context.Context, e *fiscalentity.FiscalExit) (*fiscalentity.FiscalExit, error) {
	e.ID = 1
	r.criada = e
	return e, nil
}
func (r *repoNumeracao) CreateExitItem(_ context.Context, it *fiscalentity.FiscalExitItem) (*fiscalentity.FiscalExitItem, error) {
	return it, nil
}
func (r *repoNumeracao) GetExitItems(context.Context, int64) ([]*fiscalentity.FiscalExitItem, error) {
	return nil, nil
}

type authLiberado struct{ ports.AuthService }

func (authLiberado) CanCreateFiscalExit(context.Context) bool { return true }
func (authLiberado) UserID(context.Context) (uuid.UUID, error) {
	return uuid.MustParse("00000000-0000-0000-0000-000000000001"), nil
}

// Digitar à mão um número já usado criava uma segunda nota com ele: a SEFAZ só
// recusava na transmissão, e o rascunho já existia.
func TestNumeroDigitadoJaUsadoERecusado(t *testing.T) {
	repo := &repoNumeracao{numeroUsado: true}
	uc := &CreateFiscalExitUseCase{Repo: repo, Auth: authLiberado{}}
	_, err := uc.Execute(context.Background(), request.CreateFiscalExitDTO{
		NumeroNF: 763, Serie: "1", DataEmissao: "2026-09-27", Cfop: "5101", NaturezaOperacao: "VENDA",
		Itens: []request.CreateFiscalExitItemDTO{{Sequence: 1, Cfop: "5101", Quantity: decimal.NewFromFloat(1), UnitPrice: decimal.NewFromFloat(10), TotalPrice: decimal.NewFromFloat(10), OrigemMercadoria: "0"}},
	})
	var conflito *errorsuc.ConflictError
	if !errors.As(err, &conflito) {
		t.Fatalf("queria recusa por número repetido, veio %v", err)
	}
	if repo.criada != nil {
		t.Fatal("a nota foi criada com o número repetido")
	}
}

// O número da NF-e é sequência fiscal. Toda nota digitada nascia com número 0 —
// e duas notas com o mesmo número é problema com a Receita.
func TestNotaSemNumeroRecebeOProximoDaSequencia(t *testing.T) {
	repo := &repoNumeracao{proximo: 42}
	uc := &CreateFiscalExitUseCase{Repo: repo, Auth: authLiberado{}}
	_, err := uc.Execute(context.Background(), request.CreateFiscalExitDTO{
		DataEmissao: "2026-09-27", Cfop: "5101", NaturezaOperacao: "VENDA",
		Itens: []request.CreateFiscalExitItemDTO{{Sequence: 1, Cfop: "5101", Quantity: decimal.NewFromFloat(1), UnitPrice: decimal.NewFromFloat(10), TotalPrice: decimal.NewFromFloat(10)}},
	})
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if repo.criada.NumeroNF != 42 {
		t.Fatalf("número da nota = %d, queria 42 (próximo da sequência)", repo.criada.NumeroNF)
	}
	if repo.criada.Serie != "1" {
		t.Fatalf("série vazia deveria virar \"1\", veio %q", repo.criada.Serie)
	}
}

// Quem precisa retomar uma numeração existente informa o número, e o sistema
// respeita: não pode sobrescrever a escolha do fiscal.
func TestNumeroInformadoEhRespeitado(t *testing.T) {
	repo := &repoNumeracao{proximo: 42}
	uc := &CreateFiscalExitUseCase{Repo: repo, Auth: authLiberado{}}
	_, err := uc.Execute(context.Background(), request.CreateFiscalExitDTO{
		NumeroNF: 907, Serie: "2", DataEmissao: "2026-09-27", Cfop: "5101", NaturezaOperacao: "VENDA",
		Itens: []request.CreateFiscalExitItemDTO{{Sequence: 1, Cfop: "5101", Quantity: decimal.NewFromFloat(1), UnitPrice: decimal.NewFromFloat(10), TotalPrice: decimal.NewFromFloat(10)}},
	})
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if repo.criada.NumeroNF != 907 || repo.criada.Serie != "2" {
		t.Fatalf("número/série informados não foram respeitados: %d/%s", repo.criada.NumeroNF, repo.criada.Serie)
	}
	if repo.chamouNext != 0 {
		t.Fatal("não deveria consultar a sequência quando o número foi informado")
	}
}

func TestDataHoraEmissaoNoFusoDeBrasilia(t *testing.T) {
	// 03:11 UTC = 00:11 em Brasília do mesmo dia: hora da transmissão.
	agora := time.Date(2026, 10, 7, 3, 11, 49, 0, time.UTC)
	if got := dataHoraEmissao(time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC), agora); got != "2026-10-07T00:11:49-03:00" {
		t.Errorf("hoje = %s", got)
	}
	if got := dataHoraEmissao(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), agora); got != "2026-10-05T00:00:00-03:00" {
		t.Errorf("data passada = %s", got)
	}
}

// No PR, CST com benefício sem cBenef é rejeitado pela SEFAZ (930): a prévia
// barra antes. Com o código, ou com CST sem benefício, passa.
func TestCSTComBeneficioSemCodigoImpedeNoPR(t *testing.T) {
	items := itemBase()
	items[0].CstICMS = strp("51")
	if pend := conferirTributacao(notaBase(), items, configBase()); !temPendencia(pend, NivelImpede, "itens[1].codigo_beneficio_fiscal") {
		t.Fatalf("CST 51 sem cBenef no PR tem de impedir: %+v", pend)
	}
	items[0].CodigoBeneficioFiscal = strp("PR830001")
	if pend := conferirTributacao(notaBase(), items, configBase()); temPendencia(pend, NivelImpede, "itens[1].codigo_beneficio_fiscal") {
		t.Fatal("com o cBenef informado não deveria impedir")
	}
	items[0].CstICMS, items[0].CodigoBeneficioFiscal = strp("00"), nil
	if pend := conferirTributacao(notaBase(), items, configBase()); temPendencia(pend, NivelImpede, "itens[1].codigo_beneficio_fiscal") {
		t.Fatal("CST 00 não exige cBenef")
	}
	// SP também exige (a Usimac teve a nota 5903 rejeitada com 930 em 07/12/2026).
	cfg := configBase()
	cfg.UFEmpresa = "SP"
	items[0].CstICMS = strp("50")
	if pend := conferirTributacao(notaBase(), items, cfg); !temPendencia(pend, NivelImpede, "itens[1].codigo_beneficio_fiscal") {
		t.Fatal("CST 50 sem cBenef em SP tem de impedir antes da SEFAZ")
	}
	cfg.UFEmpresa = "MG"
	if pend := conferirTributacao(notaBase(), items, cfg); temPendencia(pend, NivelImpede, "itens[1].codigo_beneficio_fiscal") {
		t.Fatal("UF fora da lista não exige cBenef")
	}
	// Bug S: a remessa 5901 (CST 50) sem cBenef no PR é barrada antes da SEFAZ.
	remessa := notaBase()
	src := SourceRemessaIndustrializacao
	remessa.SourceType = &src
	items[0].CstICMS = strp("50")
	if pend := conferirTributacao(remessa, items, configBase()); !temPendencia(pend, NivelImpede, "itens[1].codigo_beneficio_fiscal") {
		t.Fatalf("remessa CST 50 sem cBenef no PR tem de impedir: %+v", pend)
	}
}

func TestConferirCodigoIBGE(t *testing.T) {
	for _, c := range []struct {
		codigo, uf string
		ok         bool
	}{{"", "PR", true}, {"0", "PR", true}, {"4106902", "PR", true}, {"3550308", "PR", false}, {"41069", "PR", false}, {"41O6902", "PR", false}, {"3550308", "SP", true}} {
		if got := conferirCodigoIBGE(c.codigo, c.uf) == ""; got != c.ok {
			t.Errorf("conferirCodigoIBGE(%q, %q) ok=%v, quer %v", c.codigo, c.uf, got, c.ok)
		}
	}
}

// reformaPelaLei resolve a reforma sem repositório: alíquotas da lei e
// tributação integral em todas as linhas.
func reformaPelaLei(t *testing.T, exit *fiscalentity.FiscalExit, items []*fiscalentity.FiscalExitItem, cfg *fiscalentity.FiscalConfig) TributacaoReforma {
	t.Helper()
	rt, err := resolverReformaDaNota(context.Background(), nil, exit, items, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

// A duplicata vai no formato que a SEFAZ pede: três dígitos, em sequência.
func TestDuplicatasEmSequenciaDeTresDigitos(t *testing.T) {
	nota := notaBase()
	p, _ := montarPayloadNFe(nota, itemBase(), configBase(), planoEm3Parcelas(nota.ValorTotal, nota.DataEmissao), reformaPelaLei(t, nota, itemBase(), configBase()))
	for i, d := range p.Duplicatas {
		if want := fmt.Sprintf("%03d", i+1); d.Numero != want {
			t.Fatalf("duplicata %d = %q, queria %q", i, d.Numero, want)
		}
	}
}

// Antes da autorização a nota não tem número nem série: quem dá é a emissora.
func TestNumeroSoDepoisDaAutorizacao(t *testing.T) {
	rascunho := &fiscalentity.FiscalExit{NumeroNF: 42, Serie: "1", Status: fiscalentity.ExitStatusDraft}
	if numeroDefinitivo(rascunho) != 0 || serieDefinitiva(rascunho) != "" {
		t.Fatal("rascunho não tem número fiscal")
	}
	if r := toFiscalExitResponse(rascunho); r.NumeroNF != 0 {
		t.Fatalf("a tela não pode mostrar o número provisório: %d", r.NumeroNF)
	}
	chave := validation.MontarChaveNFe("41", "2611", cnpjEmitenteTeste, 1, 42, 1)
	autorizada := &fiscalentity.FiscalExit{NumeroNF: 42, Serie: "1", Status: fiscalentity.ExitStatusAuthorized, ChaveAcesso: &chave}
	if numeroDefinitivo(autorizada) != 42 || serieDefinitiva(autorizada) != "1" {
		t.Fatal("nota autorizada mostra o número da autorização")
	}
}
