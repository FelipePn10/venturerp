// Package pdfcorte separa páginas de um PDF (holerite por pessoa).
package pdfcorte

import (
	"bytes"
	"fmt"
	"io"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func init() { model.ConfigPath = "disable" } // sem config.yml na pasta do usuário (container somente leitura)

type Cortador struct{}

// Paginas devolve um PDF só com as páginas pedidas (numeradas a partir de 1), na ordem.
func (Cortador) Paginas(pdf io.ReadSeeker, paginas []int) ([]byte, error) {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	sel := make([]string, len(paginas))
	for i, p := range paginas {
		sel[i] = fmt.Sprint(p)
	}
	var out bytes.Buffer
	if err := api.Collect(pdf, &out, sel, conf); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Contar devolve o número de páginas do PDF.
func (Cortador) Contar(pdf io.ReadSeeker) (int, error) {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	return api.PageCount(pdf, conf)
}
