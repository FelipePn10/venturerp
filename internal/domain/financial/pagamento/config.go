package pagamento

import (
	"fmt"
	"regexp"
	"strings"
)

// ConfigCNAB é o que a empresa combinou com o banco para a conta: convênio,
// dígito da agência, carteira e espécie da cobrança, e o último número de
// remessa de cobrança enviado.
type ConfigCNAB struct {
	ContaBancariaID   int64  `json:"conta_bancaria_id"`
	Convenio          string `json:"convenio"`
	AgenciaDV         string `json:"agencia_dv"`
	Carteira          string `json:"carteira"`
	Especie           string `json:"especie"`
	UltimoNSACobranca int    `json:"ultimo_nsa_cobranca"`
	// ProximoNSACobranca = último + 1 (o que a tela propõe).
	ProximoNSACobranca int `json:"proximo_nsa_cobranca"`
}

var (
	soAlfanumerico = regexp.MustCompile(`^[A-Za-z0-9]*$`)
	soDigitos      = regexp.MustCompile(`^[0-9]{1,3}$`)
)

// Normalizar limpa e confere os campos.
func (c *ConfigCNAB) Normalizar() error {
	c.Convenio = strings.TrimSpace(c.Convenio)
	c.AgenciaDV = strings.ToUpper(strings.TrimSpace(c.AgenciaDV))
	c.Carteira = strings.TrimSpace(c.Carteira)
	c.Especie = strings.TrimSpace(c.Especie)
	if c.Carteira == "" {
		c.Carteira = "1"
	}
	if c.Especie == "" {
		c.Especie = "02"
	}
	switch {
	case len(c.Convenio) > 20 || !soAlfanumerico.MatchString(c.Convenio):
		return fmt.Errorf("convênio: só letras e números, até 20")
	case len(c.AgenciaDV) > 1 || !soAlfanumerico.MatchString(c.AgenciaDV):
		return fmt.Errorf("dígito da agência: um caractere")
	case !soDigitos.MatchString(c.Carteira):
		return fmt.Errorf("carteira: de 1 a 3 dígitos")
	case c.Especie != "02" && c.Especie != "04" && c.Especie != "12" && c.Especie != "17":
		return fmt.Errorf("espécie do título inválida")
	case c.UltimoNSACobranca < 0 || c.UltimoNSACobranca > 999999:
		return fmt.Errorf("número da remessa: de 0 a 999999")
	}
	c.ProximoNSACobranca = c.UltimoNSACobranca + 1
	return nil
}
