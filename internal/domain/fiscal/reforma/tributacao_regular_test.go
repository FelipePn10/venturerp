package reforma

import (
	"strings"
	"testing"
	"time"
)

// A tabela oficial (IT 2025.002) marca tributação regular nas 550xxx e nas
// 200022/200024, e a Focus documenta o gTribRegular como grupo obrigatório
// nelas. O emissor não monta esse grupo: a classificação é recusada antes da
// SEFAZ, como as de outros grupos que o emissor não preenche.
func TestClassificacaoComTributacaoRegularNaoEmite(t *testing.T) {
	emissao := time.Date(2027, 3, 10, 0, 0, 0, 0, time.UTC)
	vig := time.Date(2025, 5, 5, 0, 0, 0, 0, time.UTC)
	casos := []ClassificacaoOficial{
		{Classificacao: Classificacao{ClassTrib: "550001", CST: "550"}, CSTDescricao: "Suspensão", Descricao: "Exportações de bens materiais", TributacaoRegular: true, AceitaNFe: true, VigenciaInicio: vig},
		{Classificacao: Classificacao{ClassTrib: "200022", CST: "200"}, CSTDescricao: "Alíquota reduzida", Descricao: "ZFM", TributacaoRegular: true, AceitaNFe: true, VigenciaInicio: vig},
	}
	for _, c := range casos {
		if c.SuportadaNaEmissao() {
			t.Fatalf("%s não deveria ser emitida sem o gTribRegular", c.ClassTrib)
		}
		err := c.ValidarParaNFe(emissao)
		if err == nil || !strings.Contains(err.Error(), "tributação regular") {
			t.Fatalf("%s: esperava recusa citando a tributação regular, veio %v", c.ClassTrib, err)
		}
		if c.ValidarParaOutroDocumento(emissao) == nil {
			t.Fatalf("%s: CT-e também não monta o grupo", c.ClassTrib)
		}
	}
	comum := ClassificacaoOficial{Classificacao: Classificacao{ClassTrib: "200003", CST: "200"}, Descricao: "reduzida", AceitaNFe: true, VigenciaInicio: vig}
	if !comum.SuportadaNaEmissao() || comum.ValidarParaNFe(emissao) != nil {
		t.Fatal("classificação de CST 200 sem tributação regular continua aceita")
	}
}
