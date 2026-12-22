package fiscal_uc

import (
	"context"
	"strings"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

const (
	chaveNF17242 = "41261111444777000161550020000172421000000015"
	chaveNF17250 = "41261111444777000161550020000172501000000019"
	// A mesma numeração na série 3 (o DV não é conferido aqui).
	chaveNF17242Serie3 = "41261111444777000161550030000172421000000015"
)

func TestCompletarDadosAdicionais(t *testing.T) {
	casos := []struct {
		nome, txt, po, quer string
		refs                []string
	}{
		{"número e pedido entram", "DIFERIMENTO", "OC-4512", "DIFERIMENTO - REF. NF-e 17242 série 2 - PEDIDO DE COMPRA: OC-4512", []string{chaveNF17242}},
		{"já citado não repete", "RETORNO REF NF 17242", "", "RETORNO REF NF 17242 - REF. NF-e 17250 série 2", []string{chaveNF17242, chaveNF17250}},
		{"pedido já no texto", "PEDIDO OC-4512", "OC-4512", "PEDIDO OC-4512", nil},
		{"texto vazio", "", "PC 9", "PEDIDO DE COMPRA: PC 9", nil},
		{"número parecido não conta", "LOTE 172420", "", "LOTE 172420 - REF. NF-e 17242 série 2", []string{chaveNF17242}},
		{"número solto não é citação", "CAT 22/2007 PEDIDO 17242", "", "CAT 22/2007 PEDIDO 17242 - REF. NF-e 17242 série 2", []string{chaveNF17242}},
		{"NF com nº e ponto de milhar", "DEVOLUCAO REF. NF-e nº 17.242", "", "DEVOLUCAO REF. NF-e nº 17.242", []string{chaveNF17242}},
		// QA-121: número de lei não é citação do pedido — só conta com rótulo de pedido.
		{"pedido igual a número de lei", "CAT 22/2007", "22", "CAT 22/2007 - PEDIDO DE COMPRA: 22", nil},
		{"artigo com o número do pedido", "ICMS DIFERIDO ART. 402 CAT 22/2007", "402", "ICMS DIFERIDO ART. 402 CAT 22/2007 - PEDIDO DE COMPRA: 402", nil},
		{"pedido com rótulo e nº", "SEU PEDIDO Nº 402", "402", "SEU PEDIDO Nº 402", nil},
		{"ordem de compra abreviada", "CONFORME OC 402", "402", "CONFORME OC 402", nil},
		// Mesmo número em séries diferentes: sem a série no texto, as duas entram.
		{"mesmo número, outra série", "RETORNO REF NF 17242", "", "RETORNO REF NF 17242 - REF. NF-e 17242 série 2, NF-e 17242 série 3", []string{chaveNF17242, chaveNF17242Serie3}},
		{"série citada", "RETORNO REF NF 17242 SÉRIE 2", "", "RETORNO REF NF 17242 SÉRIE 2 - REF. NF-e 17242 série 3", []string{chaveNF17242, chaveNF17242Serie3}},
		{"pedido curto não confunde", "ART 122", "22", "ART 122 - PEDIDO DE COMPRA: 22", nil},
	}
	for _, c := range casos {
		p := focusnfe.NFEPayload{InformacoesAdicionais: c.txt, PedidoCompra: c.po}
		for _, k := range c.refs {
			p.NotasReferenciadas = append(p.NotasReferenciadas, focusnfe.NFERef{ChaveNFe: k})
		}
		completarDadosAdicionais(&p)
		if p.InformacoesAdicionais != c.quer {
			t.Errorf("%s: veio %q", c.nome, p.InformacoesAdicionais)
		}
	}
}

type chavesFake []string

func (c chavesFake) ChavesDasRemessasDaNota(context.Context, int64) ([]string, error) { return c, nil }

// Nota de retorno com material de duas NF-e do cliente referencia as duas.
func TestReferenciarRemessasDoBeneficiamento(t *testing.T) {
	remessa := int64(5)
	exit := &entity.FiscalExit{ID: 1, CustomerMaterialRemittanceID: &remessa, NFeReferenciada: strp(chaveNF17242)}
	p := focusnfe.NFEPayload{NotasReferenciadas: []focusnfe.NFERef{{ChaveNFe: chaveNF17242}}}
	if err := referenciarRemessasDoBeneficiamento(context.Background(), chavesFake{chaveNF17242, chaveNF17250}, exit, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.NotasReferenciadas) != 2 || p.NotasReferenciadas[1].ChaveNFe != chaveNF17250 {
		t.Fatalf("refs: %+v", p.NotasReferenciadas)
	}
	// A nota relida do banco vem sem o vínculo com a remessa: as chaves entram mesmo assim.
	relida := focusnfe.NFEPayload{}
	_ = referenciarRemessasDoBeneficiamento(context.Background(), chavesFake{chaveNF17242, chaveNF17250}, &entity.FiscalExit{ID: 2}, &relida)
	if len(relida.NotasReferenciadas) != 2 {
		t.Fatalf("nota relida sem as chaves: %+v", relida.NotasReferenciadas)
	}
	// Repositório sem a consulta (testes antigos): não quebra.
	if err := referenciarRemessasDoBeneficiamento(context.Background(), struct{}{}, exit, &relida); err != nil {
		t.Fatal(err)
	}
}

// Texto já no limite do infCpl: o complemento não faz a nota passar de 5.000
// caracteres (a SEFAZ rejeitaria pelo schema).
func TestCompletarDadosAdicionaisRespeitaOLimite(t *testing.T) {
	p := focusnfe.NFEPayload{InformacoesAdicionais: strings.Repeat("Á", 4990), PedidoCompra: "PC-123"}
	completarDadosAdicionais(&p)
	if n := len([]rune(p.InformacoesAdicionais)); n != 5000 {
		t.Fatalf("infCpl com %d caracteres, máximo 5000", n)
	}
}
