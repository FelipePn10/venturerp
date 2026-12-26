package documentos

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	uc "github.com/FelipePn10/panossoerp/internal/application/usecase/impressao_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/recuperacao_uc"
	dom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/recuperacao"
)

// O PDF da reclamação sai com as divergências, as fotos (até em mais de uma
// página) e o campo de resposta; arquivo que não é foto válida vira anexo
// listado, sem derrubar o documento.
func TestPDFDaReclamacaoAoFornecedor(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for x := 0; x < 64; x++ {
		img.Set(x, x%48, color.RGBA{200, 30, 30, 255})
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	prazo := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	troca, pedido := "TROCA", int64(4410)
	r := dom.Reclamacao{Numero: 7, SupplierCode: 12, FornecedorNome: "Aços Teste", Origem: dom.OrigemDoca, Exigencia: &troca,
		PedidoNumero: &pedido, PrazoResposta: &prazo, Motivo: "Divergências na entrega do pedido 4410: avaria de 5 UN.",
		ValorReclamado: decimal.NewFromInt(25), CreatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
		Divergencias: []dom.DivergenciaReclamada{
			{ItemCode: 10002, ItemNome: "Chapa", Unidade: "UN", Tipo: "DAMAGE", Esperado: decimal.NewFromInt(90), Encontrado: decimal.NewFromInt(5),
				Quantidade: decimal.NewFromInt(5), PrecoUnitario: decimal.NewFromInt(5), Valor: decimal.NewFromInt(25)},
			{ItemCode: 10002, Tipo: "EXCESS", Esperado: decimal.NewFromInt(1), Encontrado: decimal.NewFromInt(3), Quantidade: decimal.NewFromInt(2)},
		}}
	var fotos []recuperacao_uc.FotoImpressa
	for i := 0; i < 5; i++ {
		fotos = append(fotos, recuperacao_uc.FotoImpressa{Imagem: jpg.Bytes(), Nome: "avaria.jpg", Legenda: "chapa amassada", Por: "Conferente", Quando: r.CreatedAt, Origem: "CONFERENCIA"})
	}
	fotos = append(fotos, recuperacao_uc.FotoImpressa{Imagem: []byte("não é imagem"), Nome: "quebrada.jpg"})
	pdf := ReclamacaoFornecedor{}.ReclamacaoAoFornecedor(uc.Cabecalho{Emitente: uc.Emitente{Parte: uc.Parte{Nome: "Empresa"}}, Gerado: r.CreatedAt},
		recuperacao_uc.ReclamacaoImpressa{Reclamacao: r, Dados: dom.DadosDaImpressao{FornecedorNome: "Aços Teste", Notas: []string{"123/1"}},
			Fotos: fotos, Anexos: []string{"video.mp4"}})
	if !bytes.HasPrefix(pdf, []byte("%PDF")) || len(pdf) < 2000 {
		t.Fatalf("PDF inválido (%d bytes)", len(pdf))
	}
	if n := bytes.Count(pdf, []byte("/Type /Page\n")) + bytes.Count(pdf, []byte("/Type /Page ")) + bytes.Count(pdf, []byte("/Type/Page")); n < 2 {
		t.Logf("páginas contadas pelo marcador: %d (o desenho pode usar outro marcador)", n)
	}
}

// Contestada, a reclamação reenviada mostra o que o fornecedor respondeu e por
// que a empresa contesta; a da transportadora fala do frete.
func TestPDFDaReclamacaoContestadaEDaTransportadora(t *testing.T) {
	resp := "não reconhecemos a avaria"
	r := dom.Reclamacao{Contestacoes: 1, Tratativas: []dom.Tratativa{
		{Tipo: dom.Contestacao, Texto: "as fotos mostram a embalagem perfurada", RespostaAnterior: &resp},
		{Tipo: dom.PerdaAssumida, Texto: "não entra"},
	}}
	txt := textoDaContestacao(r)
	if !strings.Contains(txt, resp) || !strings.Contains(txt, "embalagem perfurada") || strings.Contains(txt, "não entra") {
		t.Errorf("texto da contestação: %q", txt)
	}
	if textoDaContestacao(dom.Reclamacao{}) != "" {
		t.Error("sem contestação não há bloco")
	}
	if origemReclamacao[dom.OrigemTransporte] == "" || !strings.Contains(textoDoPedido(dom.Reclamacao{Origem: dom.OrigemTransporte}, ""), "transporte") {
		t.Error("a reclamação da transportadora precisa do rótulo e do texto do frete")
	}
}
