package production_order_uc

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/domain/ofdocumento"
	"github.com/FelipePn10/panossoerp/internal/domain/quality/documento"
)

type fonteDeDocs struct {
	docs    []ofdocumento.Documento
	abertos []uuid.UUID
}

type leitorFechavel struct{ *bytes.Reader }

func (leitorFechavel) Close() error { return nil }

func (f *fonteDeDocs) Listar(context.Context, int64) ([]ofdocumento.Documento, error) {
	return f.docs, nil
}
func (f *fonteDeDocs) AbrirArquivo(_ context.Context, _, _ int64, id uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error) {
	f.abertos = append(f.abertos, id)
	for _, d := range f.docs {
		for _, a := range d.Arquivos {
			if a.ID == id {
				meta := a.Arquivo
				return &meta, leitorFechavel{bytes.NewReader(bytes.Repeat([]byte("x"), int(a.Tamanho)))}, nil
			}
		}
	}
	return nil, nil, io.EOF
}

func arq(nome string, f arquivo.Formato, mime string, tam int64) documento.ArquivoDaRevisao {
	return documento.ArquivoDaRevisao{Arquivo: arquivo.Arquivo{ID: uuid.New(), Nome: nome, Formato: f, MIME: mime, Tamanho: tam}}
}

func TestDocumentosParaImpressao(t *testing.T) {
	seq := int16(10)
	vig := 3
	texto := "Fixar na placa."
	pdf := arq("des.pdf", arquivo.PDF, "application/pdf", 100)
	step := arq("eixo.stp", arquivo.STEP, "model/step", 100)
	webp := arq("foto.webp", arquivo.Imagem, "image/webp", 100)
	enorme := arq("scan.pdf", arquivo.PDF, "application/pdf", LimiteDosAnexosNaImpressao)
	src := &fonteDeDocs{docs: []ofdocumento.Documento{
		{DocumentoID: 1, Codigo: "DES-1", Revisao: 2, RevisaoID: 9, RevisaoVigente: &vig, Distribuicao: documento.Distribuicao{MostrarNoPosto: true, ImprimirComOF: true},
			Arquivos: []documento.ArquivoDaRevisao{pdf, step, webp, enorme}},
		{DocumentoID: 2, Codigo: "IT-1", Sequencia: &seq, RevisaoID: 8, Conteudo: &texto, Distribuicao: documento.Distribuicao{ImprimirComOF: true}},
		{DocumentoID: 3, Codigo: "M3D", RevisaoID: 7, Distribuicao: documento.Distribuicao{MostrarNoPosto: true}, Arquivos: []documento.ArquivoDaRevisao{arq("m.pdf", arquivo.PDF, "application/pdf", 10)}},
		{DocumentoID: 4, Codigo: "INTERNO", RevisaoID: 6}, // nem posto nem OF: fora
	}}
	lista, anexos, err := documentosParaImpressao(context.Background(), src, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(lista) != 3 || lista[1].Etapa != "10" {
		t.Fatalf("lista: %+v", lista)
	}
	obs := lista[0].Observacao
	for _, want := range []string{"rev. 3: o PCP precisa atualizar", "eixo.stp (abrir no posto)", "foto.webp (abrir no posto)", "scan.pdf (grande demais"} {
		if !strings.Contains(obs, want) {
			t.Fatalf("observação sem %q: %s", want, obs)
		}
	}
	// Vão impressos: o PDF do desenho e o texto da IT. O documento só de posto
	// (M3D) é listado mas não impresso nem lido.
	if len(anexos) != 2 || anexos[0].Arquivo == nil || anexos[0].Arquivo.ID != pdf.ID || len(anexos[0].Conteudo) != 100 || anexos[1].Texto != texto {
		t.Fatalf("anexos: %+v", anexos)
	}
	if len(src.abertos) != 1 {
		t.Fatalf("arquivos lidos: %d (só o PDF a imprimir deveria ser lido)", len(src.abertos))
	}
}
