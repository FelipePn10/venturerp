package manufacturing

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/export/pdfkit"
)

func pdfDePaginas(t *testing.T, n int) []byte {
	t.Helper()
	d := pdfkit.New()
	for i := 0; i < n; i++ {
		d.AddPage().Text(40, 60, pdfkit.FontRegular, 12, pdfkit.Black, "Desenho do cliente")
	}
	return d.Render()
}

func pngDeTeste(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for x := 0; x < 40; x++ {
		img.Set(x, 10, color.Black)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func paginas(t *testing.T, pdf []byte) int {
	t.Helper()
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	n, err := api.PageCount(bytes.NewReader(pdf), conf)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A OF sai com a lista dos documentos, a instrução em texto e a imagem em
// folhas próprias e os PDFs juntados no fim; PDF que não abre não derruba a
// impressão — a lista avisa.
func TestFichaComDocumentosJuntaOsPDFsEAvisaOQueNaoAbre(t *testing.T) {
	agora := time.Date(2026, 12, 2, 14, 30, 0, 0, time.Local)
	base := RenderFichaDaOrdem(fichaDeTeste(), Branding{}, agora)
	nBase := paginas(t, base)

	docs := []DocumentoImpresso{{Codigo: "DES-1", Revisao: "2", Titulo: "Eixo"}, {Etapa: "10", Codigo: "IT-7", Revisao: "0", Titulo: "Torneamento"},
		{Codigo: "DES-RUIM", Revisao: "1", Titulo: "Arquivo quebrado"}}
	anexos := []AnexoDaOrdem{
		{Codigo: "DES-1", Revisao: 2, Titulo: "Eixo", PDF: true, Nome: "des1.pdf", Bytes: pdfDePaginas(t, 2)},
		{Codigo: "IT-7", Revisao: 0, Titulo: "Torneamento", Etapa: "10", Texto: "Fixar na placa de 3 castanhas.\nConferir o batimento."},
		{Codigo: "IT-7", Revisao: 0, Titulo: "Torneamento", Etapa: "10", Nome: "foto.png", Bytes: pngDeTeste(t)},
		{Codigo: "DES-RUIM", Revisao: 1, Titulo: "Arquivo quebrado", PDF: true, Nome: "ruim.pdf", Bytes: []byte("%PDF-1.7 lixo sem estrutura")},
	}
	pdf, err := RenderFichaComDocumentos(fichaDeTeste(), Branding{}, agora, "PCP", docs, anexos)
	if err != nil {
		t.Fatal(err)
	}
	// ficha + folha do texto + folha da imagem + 2 páginas do PDF (o ruim fica de fora).
	if got := paginas(t, pdf); got != nBase+2+2 {
		t.Fatalf("páginas = %d, esperado %d", got, nBase+4)
	}
	// O carimbo de cópia controlada está nas páginas do PDF juntado.
	if c := carimbo(anexos[0], "OF", agora); !strings.Contains(c, "DES-1 rev. 2") || !strings.Contains(c, "02/12/2026 14:30") {
		t.Fatalf("carimbo: %s", c)
	}
	o := MontarOrdemImpressa(fichaDeTeste(), agora)
	o.Documentos = append([]DocumentoImpresso(nil), docs...)
	marcarFalha(o.Documentos, anexos[3], "não pôde ser anexado")
	if !strings.Contains(o.Documentos[2].Observacao, "não pôde ser anexado") || o.Documentos[0].Observacao != "" {
		t.Fatalf("aviso do PDF ruim: %+v", o.Documentos)
	}
}

// Sem documentos a impressão é a de sempre.
func TestFichaSemDocumentosNaoMuda(t *testing.T) {
	agora := time.Date(2026, 12, 2, 14, 30, 0, 0, time.Local)
	pdf, err := RenderFichaComDocumentos(fichaDeTeste(), Branding{}, agora, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if paginas(t, pdf) != paginas(t, RenderFichaDaOrdem(fichaDeTeste(), Branding{}, agora)) {
		t.Fatal("ficha sem documentos mudou de tamanho")
	}
}

func TestCarimbarPDF(t *testing.T) {
	out, err := carimbarPDF(pdfDePaginas(t, 3), "CÓPIA CONTROLADA · X rev. 1")
	if err != nil {
		t.Fatal(err)
	}
	if paginas(t, out) != 3 || bytes.Equal(out, pdfDePaginas(t, 3)) {
		t.Fatal("carimbo não aplicado")
	}
	if _, err := carimbarPDF([]byte("não é pdf"), "x"); err == nil {
		t.Fatal("aceitou lixo como PDF")
	}
}
