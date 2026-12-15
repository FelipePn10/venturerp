package pdfcorte

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/export/pdfkit"
)

func TestPaginas(t *testing.T) {
	d := pdfkit.New()
	for i := 1; i <= 4; i++ {
		d.AddPage().Text(40, 60, pdfkit.FontRegular, 12, pdfkit.Black, fmt.Sprintf("HOLERITE %d", i))
	}
	b, err := Cortador{}.Paginas(bytes.NewReader(d.Render()), []int{2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := api.PageCount(bytes.NewReader(b), nil); err != nil || n != 2 {
		t.Fatalf("páginas: %d %v", n, err)
	}
	if _, err := (Cortador{}).Paginas(bytes.NewReader(d.Render()), []int{9}); err == nil {
		t.Fatal("cortou página que não existe")
	}
	if n, err := (Cortador{}).Contar(bytes.NewReader(d.Render())); err != nil || n != 4 {
		t.Fatalf("contar: %d %v", n, err)
	}
	if _, err := (Cortador{}).Paginas(bytes.NewReader([]byte("não é pdf")), []int{1}); err == nil {
		t.Fatal("aceitou arquivo que não é PDF")
	}
}
