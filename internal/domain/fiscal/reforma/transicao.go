package reforma

import (
	"time"

	"github.com/shopspring/decimal"
)

// Marcos da transição que mudam os tributos ATUAIS. Tudo é decidido pela data
// do fato gerador (a emissão da nota): documento de 2026 continua com PIS,
// COFINS e IPI como sempre.

// AnoExtincaoPISCOFINS: a LC 214/2025 revoga o PIS e a COFINS a partir de
// 1º/01/2027 (art. 542), quando a CBS passa a ser cobrada de fato. A partir
// dessa data a NF-e dispensa os grupos do PIS e da COFINS (NT 2025.002, regras
// Q01-20 e S01-20, exceção 2).
const AnoExtincaoPISCOFINS = 2027

// PISCOFINSExtintos diz se o PIS e a COFINS deixaram de existir na data.
func PISCOFINSExtintos(data time.Time) bool { return data.Year() >= AnoExtincaoPISCOFINS }

// AnoIPIZero: a partir de 1º/01/2027 as alíquotas do IPI ficam reduzidas a
// zero (ADCT, art. 126, III, "a"; LC 214/2025, art. 454), exceto nos produtos
// com industrialização incentivada na Zona Franca de Manaus — a lista vem de
// decreto e fica marcada no NCM (ncm_tax_config.ipi_mantido_zfm).
const AnoIPIZero = 2027

// IPIReduzidoAZero diz se a data já está no regime de IPI zero.
func IPIReduzidoAZero(data time.Time) bool { return data.Year() >= AnoIPIZero }

// CSTIPIAliquotaZero é o CST da saída tributável com alíquota zero.
const CSTIPIAliquotaZero = "51"

// SomaNoTotalDoItem: de 2027 em diante o IBS e a CBS (por fora) entram no
// valor total do item (vItem) e no total da nota com IBS/CBS (vNFTot); em
// 2026 não (NT 2026.008, regra VB01-10, exceção 1).
func SomaNoTotalDoItem(data time.Time) bool { return data.Year() >= 2027 }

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
