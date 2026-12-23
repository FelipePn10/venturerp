package reforma

import (
	"time"

	"github.com/shopspring/decimal"
)

// Marcos da transição que mudam os tributos ATUAIS. Tudo é decidido pela data
// do fato gerador (a emissão da nota): documento de antes do início da
// cobrança continua com PIS, COFINS e IPI como sempre.

// InicioCobranca: a cobrança da CBS e do IBS de 2027 (com a extinção do PIS e
// da COFINS e o IPI a zero fora da Zona Franca) começa em 1º/03/2027, e não em
// 1º/01 como na LC 214/2025: o STF (ADIs 8.053 e 8.071, acordo entre União,
// Comitê Gestor do IBS e confederações homologado em 21/12/2026) manteve
// integralmente em janeiro e fevereiro de 2027 o regime de 31/12/2026 — PIS,
// COFINS e IPI cobrados, IBS/CBS só destacados como em 2026. É o único lugar
// da data no Go; o SQL usa InicioCobrancaSQL.
var InicioCobranca = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)

// InicioCobrancaSQL é InicioCobranca para as consultas (DATE '...').
const InicioCobrancaSQL = "2027-03-01"

// CobrancaIniciada diz se a data (no fuso em que foi gravada) já está no
// regime de 2027: IBS/CBS cobrados, PIS/COFINS extintos, IPI a zero.
func CobrancaIniciada(data time.Time) bool {
	return !time.Date(data.Year(), data.Month(), data.Day(), 0, 0, 0, 0, time.UTC).Before(InicioCobranca)
}

// AnoDasAliquotas: o ano cujas alíquotas de IBS/CBS valem na data. Antes do
// início da cobrança, janeiro e fevereiro de 2027 seguem as de teste de 2026.
func AnoDasAliquotas(data time.Time) int {
	if data.Year() == InicioCobranca.Year() && !CobrancaIniciada(data) {
		return data.Year() - 1
	}
	return data.Year()
}

// PISCOFINSExtintos diz se o PIS e a COFINS deixaram de existir na data. A LC
// 214/2025 os revoga (art. 542) quando a CBS passa a ser cobrada; a NF-e então
// dispensa os grupos (NT 2025.002, regras Q01-20 e S01-20, exceção 2).
func PISCOFINSExtintos(data time.Time) bool { return CobrancaIniciada(data) }

// IPIReduzidoAZero diz se a data já está no regime de IPI zero (ADCT, art.
// 126, III, "a"; LC 214/2025, art. 454), exceto nos produtos com
// industrialização incentivada na Zona Franca de Manaus — a lista vem de
// decreto e fica marcada no NCM (ncm_tax_config.ipi_mantido_zfm).
func IPIReduzidoAZero(data time.Time) bool { return CobrancaIniciada(data) }

// CSTIPIAliquotaZero é o CST da saída tributável com alíquota zero.
const CSTIPIAliquotaZero = "51"

// SomaNoTotalDoItem: com a cobrança iniciada o IBS e a CBS (por fora) entram
// no valor total do item (vItem) e no total da nota com IBS/CBS (vNFTot);
// antes não (NT 2026.008, regra VB01-10, exceção 1).
func SomaNoTotalDoItem(data time.Time) bool { return CobrancaIniciada(data) }

// ValorSemTributoEmbutido: com o preço já contendo o IBS/CBS (cobrança
// EMBUTIDO), o valor do produto é o que, somado ao IBS/CBS calculado sobre
// ele, dá o preço negociado. O tributo é proporcional à BASE da linha
// B = P + outros (outros = frete + seguro − desconto rateados, que também
// são base); com T o IBS/CBS calculado sobre B: a base sem o tributo é
// B' = B × B / (B + T) e vProd = B' − outros. Antes a conta ignorava os
// outros e o total cobrado errava em reais com frete ou desconto (QA-081).
// Fica a diferença de arredondamento de centavos.
func ValorSemTributoEmbutido(preco, outros, tributoSobreBase decimal.Decimal) decimal.Decimal {
	base := preco.Add(outros)
	if !preco.IsPositive() || !base.IsPositive() || !tributoSobreBase.IsPositive() {
		return preco
	}
	return base.Mul(base).Div(base.Add(tributoSobreBase)).Sub(outros)
}

// DesligaGrupoEm diz se o modo tira o grupo IBS/CBS de um documento com essa
// data. A válvula SOMENTE_ATUAL só vale até 2026: a partir de 2027 a CBS é
// devida (LC 214/2025, art. 347) e nota sem o grupo deixaria de declará-la.
func (m Modo) DesligaGrupoEm(data time.Time) bool {
	return m == ModoSomenteAtual && !CobrancaIniciada(data)
}
