package contrato

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func dia(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

// Segunda a sexta, menos os feriados da lista.
func uteis(feriados ...string) func(time.Time) bool {
	f := map[string]bool{}
	for _, d := range feriados {
		f[d] = true
	}
	return func(t time.Time) bool {
		return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday && !f[t.Format("2006-01-02")]
	}
}

func TestDataDaLiberacao(t *testing.T) {
	casos := []struct {
		nome, competencia, regra string
		dia                      int
		feriados                 []string
		quer                     string
	}{
		// 15/11/2026 é domingo: vai para segunda, 16.
		{"dia 15 no domingo", "2026-11-01", RegraDiaDoMes, 15, nil, "2026-11-16"},
		// 15/12/2026 é terça, dia útil: fica.
		{"dia 15 útil", "2026-12-01", RegraDiaDoMes, 15, nil, "2026-12-15"},
		// Feriado na terça 15: vai para quarta, 16.
		{"dia 15 feriado", "2026-12-01", RegraDiaDoMes, 15, []string{"2026-12-15"}, "2026-12-16"},
		// Dia 31 em fevereiro: o último dia do mês (28/02/2027, domingo) → 01/03.
		{"dia 31 em fevereiro", "2027-02-01", RegraDiaDoMes, 31, nil, "2027-03-01"},
		// 5º dia útil de dezembro/2026: 1,2,3,4 (ter-sex) e 7 (seg).
		{"5º dia útil", "2026-12-01", RegraDiaUtil, 5, nil, "2026-12-07"},
		// Com feriado no dia 2, o 5º dia útil passa para 8.
		{"5º dia útil com feriado", "2026-12-01", RegraDiaUtil, 5, []string{"2026-12-02"}, "2026-12-08"},
	}
	for _, c := range casos {
		got := DataDaLiberacao(dia(c.competencia), c.regra, c.dia, uteis(c.feriados...))
		if got.Format("2006-01-02") != c.quer {
			t.Errorf("%s: %s, queria %s", c.nome, got.Format("2006-01-02"), c.quer)
		}
	}
}

func TestProximaCompetencia(t *testing.T) {
	if got := ProximaCompetencia(dia("2026-11-01"), 1); !got.Equal(dia("2026-12-01")) {
		t.Fatal(got)
	}
	if got := ProximaCompetencia(dia("2026-11-01"), 3); !got.Equal(dia("2027-02-01")) {
		t.Fatal(got)
	}
}

func TestAcumuladoDoIndice(t *testing.T) {
	// 1% e 2%: 1,01 × 1,02 = 1,0302 → 3,02%.
	got := Acumulado([]decimal.Decimal{decimal.RequireFromString("1"), decimal.RequireFromString("2")})
	if !got.Equal(decimal.RequireFromString("3.02")) {
		t.Fatal(got)
	}
	// Deflação no meio: 1% e −1% → 1,01 × 0,99 = 0,9999 → −0,01%.
	got = Acumulado([]decimal.Decimal{decimal.RequireFromString("1"), decimal.RequireFromString("-1")})
	if !got.Equal(decimal.RequireFromString("-0.01")) {
		t.Fatal(got)
	}
}

func TestJanelaDoReajuste(t *testing.T) {
	// Reajuste em 10/01/2027 com 12 meses: competências de jan/2026 a dez/2026.
	de, ate := JanelaDoReajuste(dia("2027-01-10"), 12)
	if de.Format("2006-01") != "2026-01" || ate.Format("2006-01") != "2026-12" {
		t.Fatalf("%s a %s", de, ate)
	}
}

func TestNovoPreco(t *testing.T) {
	p := decimal.RequireFromString("100")
	if got := NovoPreco(p, decimal.RequireFromString("4.5"), false); !got.Equal(decimal.RequireFromString("104.5")) {
		t.Fatal(got)
	}
	// Índice negativo sem cláusula de redução: o preço fica.
	if got := NovoPreco(p, decimal.RequireFromString("-2"), false); !got.Equal(p) {
		t.Fatal(got)
	}
	if got := NovoPreco(p, decimal.RequireFromString("-2"), true); !got.Equal(decimal.RequireFromString("98")) {
		t.Fatal(got)
	}
	// Quatro casas, como o preço do contrato.
	if got := NovoPreco(decimal.RequireFromString("3.3333"), decimal.RequireFromString("3.333333"), false); !got.Equal(decimal.RequireFromString("3.4444")) {
		t.Fatal(got)
	}
}

func TestRenovacao(t *testing.T) {
	// Contrato de 12 meses vencido em 31/12/2026: renova até 31/12/2027.
	if got := Renovar(dia("2026-12-31"), 12); got.Format("2006-01-02") != "2027-12-31" {
		t.Fatal(got)
	}
	// Vencimento no fim de fevereiro não "anda" o dia: 28/02/2027 + 12 → 29/02/2028 (bissexto).
	if got := Renovar(dia("2027-02-28"), 12); got.Format("2006-01-02") != "2028-02-29" {
		t.Fatal(got)
	}
	// 31/01 + 1 mês: último dia de fevereiro, não 03/03.
	if got := Renovar(dia("2027-01-31"), 1); got.Format("2006-01-02") != "2027-02-28" {
		t.Fatal(got)
	}
}

func TestValidarTermos(t *testing.T) {
	ok := Termos{Tipo: TipoMaterial, PrazoMeses: 12, RenovaSozinho: true, Indice: "IPCA", MesesEntreReajustes: 12,
		FrequenciaMeses: 1, Regra: RegraDiaDoMes, Dia: 15}
	if err := ok.Validar(); err != nil {
		t.Fatal(err)
	}
	ruins := map[string]Termos{
		"renova sem prazo":     {Tipo: TipoMaterial, RenovaSozinho: true},
		"tipo desconhecido":    {Tipo: "OUTRO"},
		"fixo sem percentual":  {Tipo: TipoMaterial, Indice: IndiceFixo, MesesEntreReajustes: 12},
		"frequência inválida":  {Tipo: TipoMaterial, FrequenciaMeses: 5, Regra: RegraDiaDoMes, Dia: 1},
		"dia fora do mês":      {Tipo: TipoMaterial, FrequenciaMeses: 1, Regra: RegraDiaDoMes, Dia: 32},
		"dia útil acima de 23": {Tipo: TipoMaterial, FrequenciaMeses: 1, Regra: RegraDiaUtil, Dia: 24},
		"programação sem dia":  {Tipo: TipoMaterial, FrequenciaMeses: 1, Regra: RegraDiaDoMes},
	}
	for nome, tt := range ruins {
		if err := tt.Validar(); err == nil {
			t.Errorf("%s: devia recusar", nome)
		}
	}
}
