package entity

import (
	"testing"
	"time"
)

func TestCalcularGuarda(t *testing.T) {
	d := func(s string) *time.Time { x, _ := time.Parse("2006-01-02", s); return &x }
	hoje := *d("2026-12-14")
	if g := CalcularGuarda(nil, false, hoje, nil); g.PodeAnonimizar || g.Desligado {
		t.Fatalf("ativo: %+v", g)
	}
	if g := CalcularGuarda(d("2021-12-14"), false, hoje, nil); !g.PodeAnonimizar || g.Ate.Format("2006-01-02") != "2026-12-14" {
		t.Fatalf("5 anos completos hoje: %+v", g)
	}
	if g := CalcularGuarda(d("2021-12-15"), false, hoje, nil); g.PodeAnonimizar {
		t.Fatalf("falta um dia: %+v", g)
	}
	if g := CalcularGuarda(d("2015-01-01"), true, hoje, nil); g.PodeAnonimizar || g.Ate.Year() != 2035 {
		t.Fatalf("com ASO, 20 anos: %+v", g)
	}
	if g := CalcularGuarda(d("2000-01-01"), true, hoje, d("2026-01-01")); g.PodeAnonimizar || g.Motivo != "dados já anonimizados" {
		t.Fatalf("já anonimizado: %+v", g)
	}
	for rota, quer := range map[string]string{
		"GET /api/employee-rh/{code}/personal":        "Consultou dados pessoais (documentos, endereço, salário, banco)",
		"GET /api/employee-rh/{code}/exams/{id}/file": "Consultou o arquivo do ASO",
		"GET /api/employee-rh/health/absences":        "Consultou as ausências de todos",
		"PUT /api/employee-rh/{code}/personal":        "Alterou dados pessoais (documentos, endereço, salário, banco)",
		"GET /api/employee-rh/ponto/month/{code}":     "Consultou o espelho de ponto",
		"GET /api/employee-rh/ponto/month":            "Consultou o banco de horas de todos",
		"GET /api/employee-rh/payroll/{id}":           "Consultou a folha do mês (todos)",
	} {
		var m, r string
		for i := range rota {
			if rota[i] == ' ' {
				m, r = rota[:i], rota[i+1:]
				break
			}
		}
		if got := RotuloDaLeitura(m, r); got != quer {
			t.Errorf("%s: %q", rota, got)
		}
	}
}
