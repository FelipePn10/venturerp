package contabilizacao

import "github.com/shopspring/decimal"

// Ajuste: nota de crédito ou de débito da reforma (finNFe 5 e 6). Valor é o
// dos produtos ajustados, sem o IBS/CBS.
type Ajuste struct {
	Credito         bool
	Valor, IBS, CBS decimal.Decimal
	Historico       string
}

// NotaAjuste: crédito — D Receita × C Clientes (valor) e D IBS/CBS a recolher
// × C Clientes (o desconto estorna a parte da venda). Débito (multa e juros,
// que entram na baixa do título) — só D IBS/CBS sobre vendas × C a recolher.
func NotaAjuste(a Ajuste, c ContasSaida) ([]Lancamento, []string) {
	var out []Lancamento
	var faltando []string
	par := func(deb, cred *int64, valor decimal.Decimal, hist, nomeDeb, nomeCred string) {
		if !pos(valor) {
			return
		}
		if deb == nil {
			faltando = append(faltando, "falta a conta de "+nomeDeb)
		}
		if cred == nil {
			faltando = append(faltando, "falta a conta de "+nomeCred)
		}
		if deb != nil && cred != nil {
			out = append(out, Lancamento{DebitoID: *deb, CreditoID: *cred, Valor: valor.Round(2), Historico: a.Historico + " — " + hist})
		}
	}
	if a.Credito {
		par(c.Receita, c.Clientes, a.Valor, "desconto concedido após a venda", "receita de vendas", "clientes")
		par(c.IBSRecolher, c.Clientes, a.IBS, "IBS estornado", "IBS a recolher", "clientes")
		par(c.CBSRecolher, c.Clientes, a.CBS, "CBS estornada", "CBS a recolher", "clientes")
		return out, unicos(faltando)
	}
	par(c.IBSVendas, c.IBSRecolher, a.IBS, "IBS sobre multa e juros", "IBS sobre vendas", "IBS a recolher")
	par(c.CBSVendas, c.CBSRecolher, a.CBS, "CBS sobre multa e juros", "CBS sobre vendas", "CBS a recolher")
	return out, unicos(faltando)
}
