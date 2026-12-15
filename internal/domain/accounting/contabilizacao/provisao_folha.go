package contabilizacao

import (
	"github.com/shopspring/decimal"
)

// Origens da provisão de férias e 13º (até 20 caracteres).
const (
	OrigemProvisaoFolha        = "PROVISAO_FOLHA"
	OrigemProvisaoFolhaEstorno = "PROVISAO_FOLHA_EST"
	OrigemBaixaProvisao        = "BAIXA_PROV_FOLHA"
	OrigemBaixaProvisaoEstorno = "BAIXA_PROV_EST"
)

// ContasProvisao são as contas da provisão de férias e 13º.
type ContasProvisao struct {
	DespesaFerias, ProvisaoFerias, Despesa13, Provisao13 *int64
}

// Faltando diz quais contas não foram configuradas.
func (c ContasProvisao) Faltando() []string {
	var f []string
	for _, x := range []struct {
		id   *int64
		nome string
	}{{c.DespesaFerias, "despesa com férias"}, {c.ProvisaoFerias, "provisão de férias"}, {c.Despesa13, "despesa com 13º salário"}, {c.Provisao13, "provisão de 13º salário"}} {
		if x.id == nil {
			f = append(f, "falta a conta de "+x.nome+" nos parâmetros contábeis")
		}
	}
	return f
}

// ProvisaoCC é a provisão do mês de um centro de custo (já com encargos).
type ProvisaoCC struct {
	CC     *int64
	Ferias decimal.Decimal
	Decimo decimal.Decimal
}

var (
	doze       = decimal.NewFromInt(12)
	umTerco    = decimal.NewFromInt(4).Div(decimal.NewFromInt(3))
	cem        = decimal.NewFromInt(100)
	encSimples = decimal.RequireFromString("8")    // FGTS
	encGeral   = decimal.RequireFromString("36.8") // INSS patronal 20% + RAT/terceiros 8,8% + FGTS 8%
)

// EncargosPatronais é o percentual que incide sobre férias e 13º: no Simples
// (anexos sem CPP) só o FGTS; nos demais, INSS patronal, RAT, terceiros e FGTS.
func EncargosPatronais(regime string) decimal.Decimal {
	if regime == "SIMPLES" {
		return encSimples
	}
	return encGeral
}

// EncargosDoVinculo: o aprendiz recolhe FGTS de 2% (Lei 10.097/2000), não 8%;
// o resto dos encargos é o mesmo.
func EncargosDoVinculo(pct decimal.Decimal, vinculo string) decimal.Decimal {
	if vinculo == "APRENDIZ" {
		return pct.Sub(decimal.NewFromInt(6))
	}
	return pct
}

// ProvisaoPessoa é o avo do mês de uma pessoa: férias = salário ÷ 12 × 4/3
// (com o terço constitucional) e 13º = salário ÷ 12, os dois com os encargos.
func ProvisaoPessoa(salarioMensal, encargosPct decimal.Decimal) (ferias, decimo decimal.Decimal) {
	if !salarioMensal.IsPositive() {
		return decimal.Zero, decimal.Zero
	}
	fator := decimal.NewFromInt(1).Add(encargosPct.Div(cem))
	avo := salarioMensal.Div(doze)
	return avo.Mul(umTerco).Mul(fator).Round(2), avo.Mul(fator).Round(2)
}

// ProvisaoFolha: D Despesa com férias (centro de custo) × C Provisão de férias e
// D Despesa com 13º × C Provisão de 13º, uma partida por centro de custo.
func ProvisaoFolha(linhas []ProvisaoCC, c ContasProvisao, competencia string) ([]Lancamento, []string) {
	if f := c.Faltando(); len(f) > 0 {
		return nil, f
	}
	var out []Lancamento
	for _, l := range linhas {
		if pos(l.Ferias) {
			out = append(out, Lancamento{DebitoID: *c.DespesaFerias, CreditoID: *c.ProvisaoFerias, DebitoCC: l.CC, Valor: l.Ferias,
				Historico: "Provisão de férias e encargos " + competencia})
		}
		if pos(l.Decimo) {
			out = append(out, Lancamento{DebitoID: *c.Despesa13, CreditoID: *c.Provisao13, DebitoCC: l.CC, Valor: l.Decimo,
				Historico: "Provisão de 13º salário e encargos " + competencia})
		}
	}
	return out, nil
}

// BaixaProvisao: o que a folha pagou de férias e 13º sai da provisão. O
// pagamento já entrou como despesa de salários pelos títulos da folha; a baixa
// devolve a despesa provisionada (D Provisão × C Despesa), rateada pelos
// centros de custo da folha, para não contar a mesma despesa duas vezes.
func BaixaProvisao(ferias, decimo decimal.Decimal, partes []Parte, c ContasProvisao, competencia string) ([]Lancamento, []string) {
	if !pos(ferias) && !pos(decimo) {
		return nil, nil
	}
	if f := c.Faltando(); len(f) > 0 {
		return nil, f
	}
	if len(partes) == 0 {
		partes = []Parte{{Peso: decimal.NewFromInt(1)}}
	}
	var out []Lancamento
	for _, x := range []struct {
		valor         decimal.Decimal
		prov, despesa int64
		nome          string
	}{{ferias, *c.ProvisaoFerias, *c.DespesaFerias, "férias"}, {decimo, *c.Provisao13, *c.Despesa13, "13º salário"}} {
		if !pos(x.valor) {
			continue
		}
		for i, v := range dividir(x.valor, partes) {
			if pos(v) {
				out = append(out, Lancamento{DebitoID: x.prov, CreditoID: x.despesa, CreditoCC: partes[i].CC, Valor: v,
					Historico: "Baixa da provisão de " + x.nome + " pago na folha " + competencia})
			}
		}
	}
	return out, nil
}
