package production_order_uc

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/domain/arquivo"
	"github.com/FelipePn10/panossoerp/internal/domain/ofdocumento"
)

// documentosDaFicha: os documentos da OF (congelados ou, OF aberta, a prévia)
// e os arquivos deles.
type documentosDaFicha interface {
	Listar(ctx context.Context, ordem int64) ([]ofdocumento.Documento, error)
	AbrirArquivo(ctx context.Context, ordem, documentoID int64, arquivoID uuid.UUID) (*arquivo.Arquivo, io.ReadSeekCloser, error)
}

// LimiteDosAnexosNaImpressao: acima disto os arquivos não entram na OF
// impressa (a lista manda consultar no posto) — protege a memória da API.
const LimiteDosAnexosNaImpressao = 64 << 20

// DocumentoDaFicha: linha da lista de documentos na OF impressa.
type DocumentoDaFicha struct {
	Etapa, Codigo, Titulo, Observacao string
	Revisao                           int
}

// AnexoDaFicha: o que vai impresso junto: instrução em texto (Arquivo nil)
// ou arquivo PDF/imagem.
type AnexoDaFicha struct {
	Etapa, Codigo, Titulo string
	Revisao               int
	Texto                 string
	Arquivo               *arquivo.Arquivo
	Conteudo              []byte
}

func etapaDoDocumento(d ofdocumento.Documento) string {
	if d.Sequencia == nil {
		return ""
	}
	return strconv.Itoa(int(*d.Sequencia))
}

// imprimivel: PDF e imagem PNG/JPEG entram na OF; o resto (3D, DXF, vídeo,
// planilha) é aberto no posto.
func imprimivel(a arquivo.Arquivo) bool {
	switch a.Formato {
	case arquivo.PDF:
		return true
	case arquivo.Imagem:
		return a.MIME == "image/png" || a.MIME == "image/jpeg"
	}
	return false
}

// documentosParaImpressao monta a lista e os anexos da OF impressa: entra na
// lista o documento que vai ao posto ou à OF; vai impresso junto o que está
// marcado "imprimir com a OF".
func documentosParaImpressao(ctx context.Context, src documentosDaFicha, ordem int64) ([]DocumentoDaFicha, []AnexoDaFicha, error) {
	docs, err := src.Listar(ctx, ordem)
	if err != nil {
		return nil, nil, err
	}
	var lista []DocumentoDaFicha
	var anexos []AnexoDaFicha
	usado := int64(0)
	for _, d := range docs {
		if !d.MostrarNoPosto && !d.ImprimirComOF {
			continue
		}
		linha := DocumentoDaFicha{Etapa: etapaDoDocumento(d), Codigo: d.Codigo, Titulo: d.Titulo, Revisao: d.Revisao}
		var obs []string
		if d.RevisaoID == 0 {
			obs = append(obs, "SEM REVISÃO VIGENTE")
		}
		if d.RevisaoNova() {
			obs = append(obs, fmt.Sprintf("existe a rev. %d: o PCP precisa atualizar a OF", *d.RevisaoVigente))
		}
		base := AnexoDaFicha{Etapa: linha.Etapa, Codigo: d.Codigo, Titulo: d.Titulo, Revisao: d.Revisao}
		if d.ImprimirComOF && d.Conteudo != nil && strings.TrimSpace(*d.Conteudo) != "" {
			a := base
			a.Texto = *d.Conteudo
			anexos = append(anexos, a)
		}
		for _, arq := range d.Arquivos {
			nome := arq.Nome
			switch {
			case !d.ImprimirComOF:
			case !imprimivel(arq.Arquivo):
				nome += " (abrir no posto)"
			case usado+arq.Tamanho > LimiteDosAnexosNaImpressao:
				nome += " (grande demais para a impressão: abrir no posto)"
			default:
				meta, r, err := src.AbrirArquivo(ctx, ordem, d.DocumentoID, arq.ID)
				if err != nil {
					nome += " (indisponível: abrir no posto)"
					break
				}
				conteudo, err := io.ReadAll(io.LimitReader(r, arq.Tamanho+1))
				_ = r.Close()
				if err != nil || int64(len(conteudo)) != arq.Tamanho {
					nome += " (indisponível: abrir no posto)"
					break
				}
				usado += arq.Tamanho
				a := base
				a.Arquivo, a.Conteudo = meta, conteudo
				anexos = append(anexos, a)
			}
			obs = append(obs, nome)
		}
		linha.Observacao = strings.Join(obs, " · ")
		lista = append(lista, linha)
	}
	return lista, anexos, nil
}
