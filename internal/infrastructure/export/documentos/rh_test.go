package documentos

import (
	"bytes"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	uc "github.com/FelipePn10/panossoerp/internal/application/usecase/impressao_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/ponto"
)

func TestDescreverJornada(t *testing.T) {
	seg := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	casos := []struct {
		j    ponto.Jornada
		quer string
	}{
		{ponto.Jornada{Ciclo: []int{528, 528, 528, 528, 528, 0, 0}, Ancora: seg}, "seg a sex 8:48 · sáb e dom folga"},
		{ponto.Jornada{Ciclo: []int{480, 480, 480, 480, 480, 240, 0}, Ancora: seg}, "seg a sex 8:00 · sáb 4:00 · dom folga"},
		{ponto.Jornada{Ciclo: []int{720, 0}, Ancora: seg}, "escala de 2 dias: 1º 12:00 · 2º folga"},
	}
	for _, c := range casos {
		if got := descreverJornada(c.j); got != c.quer {
			t.Errorf("descreverJornada = %q, quer %q", got, c.quer)
		}
	}
}

func TestDocumentosDoRHGeramPDF(t *testing.T) {
	cab := uc.Cabecalho{Emitente: uc.Emitente{Parte: uc.Parte{Nome: "Empresa Teste", CNPJCPF: "12345678000199"}}, Gerado: time.Now()}
	d := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	e := employee.EspelhoImpresso{Mes: d, CPF: "12345678909", Jornada: ponto.Jornada{Nome: "44h", Ciclo: []int{528, 528, 528, 528, 528, 0, 0}, Ancora: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)}}
	e.Codigo, e.Nome = 1001, "Carlos"
	for i := 0; i < 31; i++ {
		dia := d.AddDate(0, 0, i)
		e.Dias = append(e.Dias, ponto.Dia{Data: dia, Prevista: 528, Trabalhada: 540, Saldo: 12,
			Batidas: []ponto.Batida{{Momento: dia.Add(8 * time.Hour)}, {Momento: dia.Add(17 * time.Hour), Origem: "MANUAL"}}})
	}
	if pdf := (RH{}).EspelhoDePonto(cab, e); !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatal("espelho não gerou PDF")
	}
	r := employee.RelatorioDoTitular{Codigo: 1001, Nome: "Carlos", Dados: []entity.Secao{{Tabela: "employees", Total: 1, Linhas: []map[string]any{{"name": "Carlos", "id": 1, "cpf": nil}}}, {Tabela: "production_orders", Total: 3}},
		Acessos: []entity.Acesso{{Em: time.Now(), Usuario: "Admin", OQue: "Consultou dados pessoais"}}}
	if pdf := (RH{}).RelatorioDoTitular(cab, r); !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatal("relatório não gerou PDF")
	}
}
