package entity

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// SistemaAmortizacao diz como cada parcela se divide entre principal e juros.
type SistemaAmortizacao string

const (
	// SistemaPrice: parcelas iguais; os juros caem e a amortização sobe (tabela Price).
	SistemaPrice SistemaAmortizacao = "PRICE"
	// SistemaSAC: amortização igual; a parcela cai porque os juros caem.
	SistemaSAC SistemaAmortizacao = "SAC"
	// SistemaParcelaFixa: o contrato informa o valor da parcela (é o que o banco
	// cobra). Com o valor financiado informado, a taxa implícita é calculada e
	// cada parcela é separada em principal e juros; sem ele, tudo é principal.
	SistemaParcelaFixa SistemaAmortizacao = "PARCELA_FIXA"
	// SistemaSemJuros: o valor financiado dividido em parcelas iguais (parcelamento
	// de imposto sem correção, consórcio quitado, compra parcelada sem juros).
	SistemaSemJuros SistemaAmortizacao = "SEM_JUROS"
)

type FinanciamentoTipo string

const (
	FinanciamentoTipoFinanciamento FinanciamentoTipo = "FINANCIAMENTO"
	FinanciamentoTipoEmprestimo    FinanciamentoTipo = "EMPRESTIMO"
	FinanciamentoTipoLeasing       FinanciamentoTipo = "LEASING"
	FinanciamentoTipoConsorcio     FinanciamentoTipo = "CONSORCIO"
	FinanciamentoTipoParcelamento  FinanciamentoTipo = "PARCELAMENTO"
)

type FinanciamentoStatus string

const (
	FinanciamentoAtivo     FinanciamentoStatus = "ATIVO"
	FinanciamentoQuitado   FinanciamentoStatus = "QUITADO"
	FinanciamentoCancelado FinanciamentoStatus = "CANCELADO"
)

// MaxParcelasFinanciamento: 50 anos de parcelas mensais cobre financiamento
// imobiliário; mais do que isso é erro de digitação.
const MaxParcelasFinanciamento = 600

var minTaxaMensal = decimal.New(1, -8)

var (
	// maxTaxaMensal: acima de 100% ao mês é erro de digitação (ou valor
	// financiado digitado errado, na parcela fixa) — e não cabe na coluna.
	maxTaxaMensal = decimal.NewFromInt(100)
	// maxValor: as colunas de dinheiro são NUMERIC(15,2).
	maxValor = decimal.RequireFromString("9999999999999.99")
)

// Financiamento é o contrato (financiamento, empréstimo, leasing, consórcio ou
// parcelamento) que gera, de uma vez, todos os títulos a pagar das parcelas.
type Financiamento struct {
	ID              int64
	NumeroContrato  string
	Descricao       string
	Tipo            FinanciamentoTipo
	Sistema         SistemaAmortizacao
	FornecedorID    *int64
	Credor          *string
	ContaBancariaID *int64
	FormaPagamento  *string

	DataContratacao    time.Time
	PrimeiroVencimento time.Time
	QuantidadeParcelas int

	ValorFinanciado decimal.Decimal
	// TaxaMensal em percentual ao mês (1.25 = 1,25% a.m.).
	TaxaMensal   decimal.Decimal
	ValorParcela decimal.Decimal
	TotalJuros   decimal.Decimal
	TotalPagar   decimal.Decimal

	PlanoContasPrincipalID int64
	PlanoContasJurosID     *int64
	CentroCustoID          *int64

	Status     FinanciamentoStatus
	Observacao *string
	CriadoPor  uuid.UUID
	CreatedAt  time.Time
	UpdatedAt  time.Time

	Parcelas []FinanciamentoParcela
}

type FinanciamentoParcela struct {
	ID             int64
	Numero         int
	DataVencimento time.Time
	Valor          decimal.Decimal
	Principal      decimal.Decimal
	Juros          decimal.Decimal
	SaldoDevedor   decimal.Decimal
	ContaPagarID   *int64

	// Situação do título gerado (preenchida na leitura).
	StatusTitulo  *string
	ValorPago     decimal.Decimal
	DataPagamento *time.Time
}

// CondicoesFinanciamento são os dados do contrato que decidem as parcelas.
type CondicoesFinanciamento struct {
	Sistema            SistemaAmortizacao
	ValorFinanciado    decimal.Decimal
	TaxaMensal         decimal.Decimal // % a.m.
	ValorParcela       decimal.Decimal
	QuantidadeParcelas int
	PrimeiroVencimento time.Time
}

// Cronograma é o resultado do cálculo: parcelas e totais.
type Cronograma struct {
	Parcelas        []FinanciamentoParcela
	ValorFinanciado decimal.Decimal
	TaxaMensal      decimal.Decimal
	ValorParcela    decimal.Decimal // primeira parcela (no SAC a parcela cai)
	TotalJuros      decimal.Decimal
	TotalPagar      decimal.Decimal
}

var (
	cem          = decimal.NewFromInt(100)
	casasDaTaxa  = int32(8)
	ErrCondicoes = errors.New("condições do financiamento inválidas")
)

// reais formata o valor da mensagem como o usuário lê: R$ 25.000,00.
func reais(v decimal.Decimal) string {
	txt := v.Abs().StringFixed(2)
	inteiro, centavos := txt[:len(txt)-3], txt[len(txt)-2:]
	var b strings.Builder
	for i, c := range inteiro {
		if i > 0 && (len(inteiro)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	sinal := ""
	if v.IsNegative() {
		sinal = "-"
	}
	return "R$ " + sinal + b.String() + "," + centavos
}

func erroCondicao(msg string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrCondicoes, fmt.Sprintf(msg, args...))
}

// SistemaValido diz se o texto é um sistema de amortização conhecido.
func SistemaValido(s string) (SistemaAmortizacao, bool) {
	switch v := SistemaAmortizacao(strings.ToUpper(strings.TrimSpace(s))); v {
	case SistemaPrice, SistemaSAC, SistemaParcelaFixa, SistemaSemJuros:
		return v, true
	}
	return "", false
}

// TipoValido diz se o texto é um tipo de contrato conhecido.
func TipoValido(s string) (FinanciamentoTipo, bool) {
	switch v := FinanciamentoTipo(strings.ToUpper(strings.TrimSpace(s))); v {
	case FinanciamentoTipoFinanciamento, FinanciamentoTipoEmprestimo, FinanciamentoTipoLeasing,
		FinanciamentoTipoConsorcio, FinanciamentoTipoParcelamento:
		return v, true
	}
	return "", false
}

// VencimentoMensal devolve o vencimento da parcela n (1 = o primeiro): todo mês
// no mesmo dia do primeiro vencimento. Mês sem esse dia (31 em abril, 30 em
// fevereiro) vence no último dia do mês — sem escorregar para o mês seguinte e
// sem perder o dia nos meses que o têm.
func VencimentoMensal(primeiro time.Time, n int) time.Time {
	ano, mes, dia := primeiro.Date()
	alvo := time.Date(ano, mes+time.Month(n-1), 1, 0, 0, 0, 0, time.UTC)
	ultimo := alvo.AddDate(0, 1, -1).Day()
	if dia > ultimo {
		dia = ultimo
	}
	return time.Date(alvo.Year(), alvo.Month(), dia, 0, 0, 0, 0, time.UTC)
}

// CalcularCronograma monta as parcelas do contrato. Dinheiro sempre em
// centavos arredondados; a última parcela fecha o saldo, então a soma do
// principal é exatamente o valor financiado.
func CalcularCronograma(c CondicoesFinanciamento) (*Cronograma, error) {
	cr, err := calcularCronograma(c)
	if err != nil {
		return nil, err
	}
	if cr.TotalPagar.GreaterThan(maxValor) {
		return nil, erroCondicao("o total a pagar passa do limite do sistema: confira o valor financiado e a taxa")
	}
	// Título de R$ 0,00 não existe: valor pequeno demais para tantas parcelas.
	for _, p := range cr.Parcelas {
		if !p.Valor.IsPositive() {
			return nil, erroCondicao("o valor não chega a um centavo por parcela em %d parcelas: confira o valor e a quantidade", c.QuantidadeParcelas)
		}
	}
	return cr, nil
}

func calcularCronograma(c CondicoesFinanciamento) (*Cronograma, error) {
	n := c.QuantidadeParcelas
	if n < 1 {
		return nil, erroCondicao("informe a quantidade de parcelas")
	}
	if n > MaxParcelasFinanciamento {
		return nil, erroCondicao("no máximo %d parcelas", MaxParcelasFinanciamento)
	}
	if c.PrimeiroVencimento.IsZero() {
		return nil, erroCondicao("informe o vencimento da primeira parcela")
	}
	p := c.ValorFinanciado.Round(2)
	taxa := c.TaxaMensal
	if p.IsNegative() || taxa.IsNegative() || c.ValorParcela.IsNegative() {
		return nil, erroCondicao("valores e taxa não podem ser negativos")
	}
	if taxa.GreaterThan(maxTaxaMensal) {
		return nil, erroCondicao("a taxa de %s%% ao mês passa de 100%%: informe a taxa ao MÊS, em percentual (1,25 = 1,25%% a.m.)", strings.Replace(taxa.String(), ".", ",", 1))
	}
	if p.GreaterThan(maxValor) || c.ValorParcela.Round(2).Mul(decimal.NewFromInt(int64(n))).GreaterThan(maxValor) {
		return nil, erroCondicao("valor fora do limite do sistema: confira o valor financiado e o da parcela")
	}

	switch c.Sistema {
	case SistemaPrice, SistemaSAC:
		if !p.IsPositive() {
			return nil, erroCondicao("informe o valor financiado")
		}
		if !taxa.IsPositive() {
			return nil, erroCondicao("informe a taxa de juros ao mês (sem juros, use o sistema 'sem juros')")
		}
		// A coluna guarda 8 casas; abaixo disso a conta do Price divide por zero.
		if taxa.LessThan(minTaxaMensal) {
			return nil, erroCondicao("a taxa mínima é 0,00000001%% ao mês (sem juros, use o sistema 'sem juros')")
		}
		if c.Sistema == SistemaSAC && amortizacaoBase(p, n).IsZero() {
			return nil, erroCondicao("o valor financiado não chega a um centavo por parcela")
		}
		if c.Sistema == SistemaPrice {
			return price(p, taxa, n, c.PrimeiroVencimento), nil
		}
		return sac(p, taxa, n, c.PrimeiroVencimento), nil
	case SistemaSemJuros:
		if !p.IsPositive() {
			return nil, erroCondicao("informe o valor financiado")
		}
		if amortizacaoBase(p, n).IsZero() {
			return nil, erroCondicao("o valor financiado não chega a um centavo por parcela")
		}
		return semJuros(p, n, c.PrimeiroVencimento), nil
	case SistemaParcelaFixa:
		pmt := c.ValorParcela.Round(2)
		if !pmt.IsPositive() {
			return nil, erroCondicao("informe o valor da parcela")
		}
		total := pmt.Mul(decimal.NewFromInt(int64(n)))
		if !p.IsPositive() || p.Equal(total) {
			// Sem valor financiado (ou igual ao total), não há juros a separar.
			return parcelaFixaSemJuros(pmt, n, c.PrimeiroVencimento), nil
		}
		if p.GreaterThan(total) {
			return nil, erroCondicao("o valor financiado (%s) é maior que a soma das parcelas (%s)", reais(p), reais(total))
		}
		i := taxaImplicita(p, pmt, n)
		if i.GreaterThan(maxTaxaMensal) {
			return nil, erroCondicao("com financiado de %s e %d parcelas de %s, os juros passariam de 100%% ao mês: confira o valor financiado", reais(p), n, reais(pmt))
		}
		return parcelaFixa(p, pmt, i, n, c.PrimeiroVencimento), nil
	}
	return nil, erroCondicao("sistema de amortização %q desconhecido", c.Sistema)
}

func novoCronograma(p, taxa decimal.Decimal, parcelas []FinanciamentoParcela) *Cronograma {
	cr := &Cronograma{Parcelas: parcelas, ValorFinanciado: p, TaxaMensal: taxa}
	for _, x := range parcelas {
		cr.TotalJuros = cr.TotalJuros.Add(x.Juros)
		cr.TotalPagar = cr.TotalPagar.Add(x.Valor)
	}
	if len(parcelas) > 0 {
		cr.ValorParcela = parcelas[0].Valor
	}
	return cr
}

func price(p, taxaPct decimal.Decimal, n int, primeiro time.Time) *Cronograma {
	i := taxaPct.Div(cem)
	// PMT = P·i·(1+i)^n / ((1+i)^n − 1)
	fator := decimal.NewFromInt(1).Add(i).Pow(decimal.NewFromInt(int64(n)))
	pmt := p.Mul(i).Mul(fator).Div(fator.Sub(decimal.NewFromInt(1)))
	return novoCronograma(p, taxaPct, anuidade(p, pmt, i, n, primeiro))
}

// anuidade monta parcelas iguais (Price e parcela fixa). O saldo devedor segue
// a conta exata (sem arredondar a parcela) e o principal de cada mês é a
// diferença entre os saldos exatos arredondados ao centavo. Assim toda parcela
// vale o mesmo, o principal soma exatamente o valor financiado e o centavo
// arredondado da parcela não se acumula com juros por 600 meses — o que zerava
// o saldo antes do fim e deixava parcelas de R$ 0,00.
func anuidade(p, pmt, i decimal.Decimal, n int, primeiro time.Time) []FinanciamentoParcela {
	um := decimal.NewFromInt(1)
	pmtR := pmt.Round(2)
	exato, saldo := p, p
	out := make([]FinanciamentoParcela, n)
	for k := 1; k <= n; k++ {
		var principal, juros decimal.Decimal
		if k == n {
			principal = saldo
		} else {
			exato = exato.Mul(um.Add(i)).Sub(pmt).Round(10)
			if exato.IsNegative() {
				exato = decimal.Zero
			}
			principal = decimal.Min(decimal.Max(saldo.Sub(exato.Round(2)), decimal.Zero), pmtR, saldo)
		}
		juros = pmtR.Sub(principal)
		if juros.IsNegative() {
			// Só na última, quando a taxa arredondada deixa resíduo: o
			// principal que sobrou é pago com os juros do mês.
			juros = saldo.Mul(i).Round(2)
		}
		saldo = saldo.Sub(principal)
		out[k-1] = FinanciamentoParcela{Numero: k, DataVencimento: VencimentoMensal(primeiro, k),
			Valor: principal.Add(juros), Principal: principal, Juros: juros, SaldoDevedor: saldo}
	}
	return out
}

// amortizacaoBase divide o principal em n partes truncadas no centavo: a soma
// das n−1 primeiras nunca passa do total e a última leva a diferença. Arredondar
// para cima (1.000 em 600 = 1,67) zerava o saldo antes do fim.
func amortizacaoBase(p decimal.Decimal, n int) decimal.Decimal {
	return p.Div(decimal.NewFromInt(int64(n))).RoundDown(2)
}

func sac(p, taxaPct decimal.Decimal, n int, primeiro time.Time) *Cronograma {
	i := taxaPct.Div(cem)
	amortPadrao := amortizacaoBase(p, n)
	saldo := p
	out := make([]FinanciamentoParcela, n)
	for k := 1; k <= n; k++ {
		juros := saldo.Mul(i).Round(2)
		amort := amortPadrao
		if k == n {
			amort = saldo
		}
		saldo = saldo.Sub(amort)
		out[k-1] = FinanciamentoParcela{Numero: k, DataVencimento: VencimentoMensal(primeiro, k),
			Valor: amort.Add(juros), Principal: amort, Juros: juros, SaldoDevedor: saldo}
	}
	return novoCronograma(p, taxaPct, out)
}

func semJuros(p decimal.Decimal, n int, primeiro time.Time) *Cronograma {
	padrao := amortizacaoBase(p, n)
	saldo := p
	out := make([]FinanciamentoParcela, n)
	for k := 1; k <= n; k++ {
		amort := padrao
		if k == n {
			amort = saldo
		}
		saldo = saldo.Sub(amort)
		out[k-1] = FinanciamentoParcela{Numero: k, DataVencimento: VencimentoMensal(primeiro, k),
			Valor: amort, Principal: amort, SaldoDevedor: saldo}
	}
	return novoCronograma(p, decimal.Zero, out)
}

func parcelaFixaSemJuros(pmt decimal.Decimal, n int, primeiro time.Time) *Cronograma {
	total := pmt.Mul(decimal.NewFromInt(int64(n)))
	saldo := total
	out := make([]FinanciamentoParcela, n)
	for k := 1; k <= n; k++ {
		saldo = saldo.Sub(pmt)
		out[k-1] = FinanciamentoParcela{Numero: k, DataVencimento: VencimentoMensal(primeiro, k),
			Valor: pmt, Principal: pmt, SaldoDevedor: saldo}
	}
	return novoCronograma(total, decimal.Zero, out)
}

// parcelaFixa: toda parcela vale o que o contrato diz; os juros saem da taxa
// implícita sobre o saldo.
func parcelaFixa(p, pmt, taxaPct decimal.Decimal, n int, primeiro time.Time) *Cronograma {
	return novoCronograma(p, taxaPct, anuidade(p, pmt, taxaPct.Div(cem), n, primeiro))
}

// taxaImplicita acha, por bisseção, a taxa mensal (em %) que faz n parcelas de
// pmt valerem p hoje. A taxa não é dinheiro: o cálculo em ponto flutuante é só
// a busca da raiz, e o resultado é fixado com 8 casas antes de virar juros.
func taxaImplicita(p, pmt decimal.Decimal, n int) decimal.Decimal {
	pv, _ := p.Float64()
	parcela, _ := pmt.Float64()
	presente := func(i float64) float64 {
		return parcela * (1 - math.Pow(1+i, -float64(n))) / i
	}
	lo, hi := 1e-12, 1.0
	for presente(hi) > pv && hi < 1e6 {
		hi *= 2
	}
	for range 200 {
		mid := (lo + hi) / 2
		if presente(mid) > pv {
			lo = mid
		} else {
			hi = mid
		}
	}
	return decimal.NewFromFloat((lo + hi) / 2 * 100).Round(casasDaTaxa)
}

// StatusEfetivo: ativo com todas as parcelas pagas (ou canceladas, e ao menos
// uma paga) já é quitado. A situação da parcela é a da cadeia de títulos dela
// — o residual "/P" da baixa parcial em aberto mantém a parcela em aberto.
func (f *Financiamento) StatusEfetivo() FinanciamentoStatus {
	if f.Status != FinanciamentoAtivo || len(f.Parcelas) == 0 {
		return f.Status
	}
	pagas := 0
	for _, p := range f.Parcelas {
		switch {
		case p.StatusTitulo != nil && *p.StatusTitulo == string(ContaPagarStatusPago):
			pagas++
		case p.StatusTitulo != nil && *p.StatusTitulo == string(ContaPagarStatusCancelado):
		default:
			return f.Status
		}
	}
	if pagas == 0 {
		return f.Status
	}
	return FinanciamentoQuitado
}
