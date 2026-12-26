// Package contrato traz as regras do contrato de fornecedor programado
// (VCON0200): quando cada liberação acontece no calendário da empresa, como o
// índice reajusta o preço e como o contrato se renova sozinho.
package contrato

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

const (
	// TipoMaterial: cada liberação vira um pedido de compra aprovado; a nota e a
	// entrada no estoque acontecem quando o material chega.
	TipoMaterial = "MATERIAL"
	// TipoServico: cada liberação vira um título a pagar.
	TipoServico = "SERVICO"

	// RegraDiaDoMes: no dia X do mês; dia sem expediente vai para o próximo dia útil.
	RegraDiaDoMes = "DIA_DO_MES"
	// RegraDiaUtil: no X-ésimo dia útil do mês.
	RegraDiaUtil = "DIA_UTIL"

	// IndiceFixo: percentual fixo combinado no contrato.
	IndiceFixo = "FIXO"
)

var cem = decimal.NewFromInt(100)

// Termos é a programação, o reajuste e a renovação de um contrato.
type Termos struct {
	Tipo string
	// PrazoMeses é a duração de cada período; a renovação soma outro período.
	PrazoMeses    int
	RenovaSozinho bool
	// NaoRenovar: alguém avisou que o contrato não continua (denúncia).
	NaoRenovar bool
	// Indice é o código do índice (IPCA, IGPM…), FIXO ou vazio (sem reajuste).
	Indice              string
	PercentualFixo      *decimal.Decimal
	MesesEntreReajustes int
	PermiteReducao      bool
	ProximoReajuste     *time.Time
	// FrequenciaMeses: 0 = sem liberação programada; 1, 2, 3, 6 ou 12.
	FrequenciaMeses    int
	Regra              string
	Dia                int
	ProximaCompetencia *time.Time
	// VencimentoDias: título do serviço vence tantos dias depois da liberação.
	VencimentoDias int
}

// Validar recusa a programação que não faria sentido.
func (t Termos) Validar() error {
	switch t.Tipo {
	case TipoMaterial, TipoServico:
	default:
		return fmt.Errorf("tipo de contrato %q inválido: use material ou serviço", t.Tipo)
	}
	if t.PrazoMeses < 0 || t.PrazoMeses > 120 {
		return errors.New("o prazo do contrato vai de 1 a 120 meses")
	}
	if t.RenovaSozinho && t.PrazoMeses == 0 {
		return errors.New("para renovar sozinho, informe o prazo de cada período em meses")
	}
	if t.Indice != "" {
		if t.MesesEntreReajustes < 1 || t.MesesEntreReajustes > 60 {
			return errors.New("o reajuste acontece a cada 1 a 60 meses")
		}
		if t.Indice == IndiceFixo && (t.PercentualFixo == nil || t.PercentualFixo.IsZero()) {
			return errors.New("informe o percentual do reajuste fixo")
		}
	}
	if t.FrequenciaMeses != 0 {
		switch t.FrequenciaMeses {
		case 1, 2, 3, 6, 12:
		default:
			return errors.New("a liberação programada é mensal, bimestral, trimestral, semestral ou anual")
		}
		switch t.Regra {
		case RegraDiaDoMes:
			if t.Dia < 1 || t.Dia > 31 {
				return errors.New("o dia da liberação vai de 1 a 31")
			}
		case RegraDiaUtil:
			if t.Dia < 1 || t.Dia > 23 {
				return errors.New("o dia útil da liberação vai do 1º ao 23º")
			}
		default:
			return errors.New("escolha se a liberação é num dia do mês ou num dia útil")
		}
	}
	if t.VencimentoDias < 0 || t.VencimentoDias > 365 {
		return errors.New("o vencimento do título vai de 0 a 365 dias depois da liberação")
	}
	return nil
}

func inicioDoMes(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
func ultimoDia(t time.Time) int { return inicioDoMes(t).AddDate(0, 1, -1).Day() }

// proximoUtil é o próprio dia, se útil, ou o próximo dia útil (até um ano).
func proximoUtil(d time.Time, util func(time.Time) bool) time.Time {
	for i := 0; i < 366; i++ {
		if util(d) {
			return d
		}
		d = d.AddDate(0, 0, 1)
	}
	return d
}

// DataDaLiberacao é o dia em que a liberação da competência acontece:
//   - dia do mês: o dia X (ou o último do mês, se ele for menor); caindo em
//     domingo, feriado ou dia sem expediente, o próximo dia útil;
//   - dia útil: o X-ésimo dia útil do mês (o último, se o mês tiver menos).
func DataDaLiberacao(competencia time.Time, regra string, dia int, util func(time.Time) bool) time.Time {
	ini := inicioDoMes(competencia)
	if regra == RegraDiaUtil {
		var ultimo time.Time
		n := 0
		for d := ini; d.Month() == ini.Month(); d = d.AddDate(0, 0, 1) {
			if util(d) {
				n++
				ultimo = d
				if n == dia {
					return d
				}
			}
		}
		if !ultimo.IsZero() {
			return ultimo
		}
		return proximoUtil(ini.AddDate(0, 1, 0), util)
	}
	if dia > ultimoDia(ini) {
		dia = ultimoDia(ini)
	}
	return proximoUtil(ini.AddDate(0, 0, dia-1), util)
}

// ProximaCompetencia é a competência seguinte, a cada `meses`.
func ProximaCompetencia(competencia time.Time, meses int) time.Time {
	return inicioDoMes(competencia).AddDate(0, meses, 0)
}

// Acumulado é a variação acumulada, em %, dos percentuais mensais (juros
// compostos): (1+p1)(1+p2)… − 1. Quatro casas.
func Acumulado(mensais []decimal.Decimal) decimal.Decimal {
	f := decimal.NewFromInt(1)
	for _, p := range mensais {
		f = f.Mul(decimal.NewFromInt(1).Add(p.Div(cem)))
	}
	return f.Sub(decimal.NewFromInt(1)).Mul(cem).Round(4)
}

// JanelaDoReajuste são as competências que o reajuste acumula: os `meses`
// meses inteiros antes do mês do aniversário.
func JanelaDoReajuste(aniversario time.Time, meses int) (de, ate time.Time) {
	ate = inicioDoMes(aniversario).AddDate(0, -1, 0)
	return ate.AddDate(0, -(meses - 1), 0), ate
}

// NovoPreco aplica o reajuste. Índice negativo só reduz o preço se o contrato
// tiver a cláusula de redução. Quatro casas, como o preço do contrato.
func NovoPreco(preco, pct decimal.Decimal, permiteReducao bool) decimal.Decimal {
	if pct.IsNegative() && !permiteReducao {
		return preco
	}
	return preco.Mul(decimal.NewFromInt(1).Add(pct.Div(cem))).Round(4)
}

// Renovar soma um período ao fim da vigência. Vigência que termina no último
// dia do mês continua terminando no último dia do mês.
func Renovar(fim time.Time, meses int) time.Time {
	fim = time.Date(fim.Year(), fim.Month(), fim.Day(), 0, 0, 0, 0, time.UTC)
	alvo := inicioDoMes(fim).AddDate(0, meses, 0)
	if fim.Day() == ultimoDia(fim) || fim.Day() > ultimoDia(alvo) {
		return alvo.AddDate(0, 0, ultimoDia(alvo)-1)
	}
	return alvo.AddDate(0, 0, fim.Day()-1)
}
