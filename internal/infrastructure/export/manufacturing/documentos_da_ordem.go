package manufacturing

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"github.com/FelipePn10/panossoerp/internal/domain/production_order/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/export/pdfkit"
)

func init() {
	// Sem isto o pdfcpu grava config.yml na pasta do usuário e, se não
	// conseguir (container com home somente leitura), chama os.Exit(1) —
	// derrubaria a API na primeira impressão.
	model.ConfigPath = "disable"
}

// DocumentoImpresso: linha da seção "Documentos controlados" da OF.
type DocumentoImpresso struct {
	Etapa, Codigo, Revisao, Titulo, Observacao string
}

// AnexoDaOrdem: o que vai impresso junto da OF — a instrução em texto, uma
// imagem ou um PDF da revisão congelada.
type AnexoDaOrdem struct {
	Codigo  string
	Revisao int
	Titulo  string
	Etapa   string
	Texto   string // instrução em texto (sem arquivo)
	Nome    string // arquivo (PDF ou imagem)
	PDF     bool
	Bytes   []byte
}

func (a AnexoDaOrdem) identificacao() string {
	return fmt.Sprintf("%s rev. %d", a.Codigo, a.Revisao)
}

// carimbo: a cópia impressa é controlada — identifica documento, revisão, OF
// e a hora da impressão (quem acha a folha no posto sabe se ela vale).
func carimbo(a AnexoDaOrdem, of string, em time.Time) string {
	return fmt.Sprintf("CÓPIA CONTROLADA · %s · OF %s · impressa em %s", a.identificacao(), of, em.Format("02/01/2006 15:04"))
}

// carimbarPDF põe o carimbo no rodapé de todas as páginas do PDF.
func carimbarPDF(conteudo []byte, texto string) ([]byte, error) {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	wm, err := api.TextWatermark(texto, "font:Helvetica, points:7, pos:bc, offset:0 8, scale:1 abs, rot:0, fillcolor:#B00000, op:1", true, false, types.POINTS)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := api.AddWatermarks(bytes.NewReader(conteudo), &out, nil, wm, conf); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// RenderFichaComDocumentos desenha a OF com a lista dos documentos controlados,
// as instruções em texto e as imagens em folhas próprias, e junta no fim os
// PDFs das revisões congeladas, cada página carimbada como cópia controlada.
// PDF que não abre (protegido ou corrompido) não derruba a impressão: a lista
// avisa que ele tem de ser consultado no posto.
func RenderFichaComDocumentos(f *entity.FichaDaOrdem, b Branding, gerado time.Time, emitidaPor string, docs []DocumentoImpresso, anexos []AnexoDaOrdem) ([]byte, error) {
	o := MontarOrdemImpressa(f, gerado)
	o.EmitidaPor = strings.TrimSpace(emitidaPor)
	o.Documentos = append([]DocumentoImpresso(nil), docs...)

	var pdfs [][]byte
	for _, a := range anexos {
		if !a.PDF {
			o.Folhas = append(o.Folhas, a)
			continue
		}
		carimbado, err := carimbarPDF(a.Bytes, carimbo(a, o.Numero, gerado))
		if err != nil {
			marcarFalha(o.Documentos, a, "PDF "+a.Nome+" não pôde ser anexado (protegido ou corrompido): consulte no posto")
			continue
		}
		pdfs = append(pdfs, carimbado)
	}
	ficha := desenharOrdem(o, b)
	if len(pdfs) == 0 {
		return ficha, nil
	}
	leitores := []io.ReadSeeker{bytes.NewReader(ficha)}
	for _, p := range pdfs {
		leitores = append(leitores, bytes.NewReader(p))
	}
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	var out bytes.Buffer
	if err := api.MergeRaw(leitores, &out, false, conf); err != nil {
		return nil, fmt.Errorf("juntando os documentos à OF: %w", err)
	}
	return out.Bytes(), nil
}

func marcarFalha(docs []DocumentoImpresso, a AnexoDaOrdem, msg string) {
	for i := range docs {
		if docs[i].Codigo == a.Codigo && docs[i].Etapa == a.Etapa {
			docs[i].Observacao = juntar(" · ", docs[i].Observacao, msg)
			return
		}
	}
}

// documentos: a lista do que vale para a OF, com a revisão congelada.
func (f *folha) documentos() {
	f.secao("Documentos controlados", "revisão congelada na liberação; a cópia impressa vale só para esta OF")
	cols := []coluna{{"Etapa", 0.5, pdfkit.AlignCenter}, {"Documento", 1.1, pdfkit.AlignLeft}, {"Rev.", 0.4, pdfkit.AlignCenter},
		{"Título", 2.3, pdfkit.AlignLeft}, {"Arquivos / observação", 3.2, pdfkit.AlignLeft}}
	ws := f.cabecalhoTabela(cols)
	for _, d := range f.o.Documentos {
		if f.cabe(16) {
			ws = f.cabecalhoTabela(cols)
		}
		f.linhaTabela(cols, ws, []string{d.Etapa, d.Codigo, d.Revisao, d.Titulo, d.Observacao}, 16, pdfkit.FontRegular, f.th.Text, nil)
	}
	f.y += 10
}

// folhas: instrução em texto e imagem, cada uma começando em folha nova.
func (f *folha) folhas() {
	for _, a := range f.o.Folhas {
		f.p = f.doc.AddPage()
		f.y = f.cabecalhoCurto()
		titulo := a.identificacao() + " · " + a.Titulo
		if a.Etapa != "" {
			titulo = "Etapa " + a.Etapa + " · " + titulo
		}
		f.p.FillRect(mg, f.y, 3, 11, f.th.Brand)
		f.p.Text(mg+8, f.y+9, pdfkit.FontBold, 9, f.th.Title, fit(strings.ToUpper(titulo), pdfkit.FontBold, 9, f.cw-8))
		f.y += 16
		f.p.Text(mg, f.y+6, pdfkit.FontOblique, 6.8, corApagar, carimbo(a, f.o.Numero, f.gerado))
		f.y += 14
		if len(a.Bytes) > 0 {
			img, err := f.doc.AddImage(a.Bytes)
			if err != nil {
				f.p.Text(mg, f.y+10, pdfkit.FontOblique, 8, f.th.Text, "Imagem "+a.Nome+" não pôde ser impressa: consulte no posto.")
				continue
			}
			lw, lh := img.Fit(f.cw, f.limite()-f.y)
			f.p.DrawImage(img, mg+(f.cw-lw)/2, f.y, lw, lh)
			continue
		}
		for _, l := range quebrarTexto(a.Texto, larguraEmCaracteres(f.cw)*7/9) {
			if f.cabe(12) {
				f.y += 4
			}
			f.p.Text(mg, f.y+9, pdfkit.FontRegular, 9, f.th.Text, fit(l[0], pdfkit.FontRegular, 9, f.cw))
			f.y += 12
		}
	}
}
