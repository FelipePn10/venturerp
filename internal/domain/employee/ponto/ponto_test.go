package ponto

import (
	"strings"
	"testing"
	"time"
)

func d(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }
func h(s string) time.Time { t, _ := time.Parse("2006-01-02 15:04", s); return t }

func TestLerAFD671e1510(t *testing.T) {
	afd671 := strings.Join([]string{
		"000000000" + "1" + "1" + "12345678000195" + strings.Repeat(" ", 100),
		"000000001" + "3" + "2027-01-04T07:58:00-0300" + "011144477735" + "ABCD",
		"000000002" + "7" + "2027-01-04T12:01:00-0300" + "011144477735" + "2027-01-04T12:01:05-0300" + "01" + "1" + strings.Repeat("a", 64),
		"000000003" + "4" + strings.Repeat("0", 40),
		"999999999" + "9" + strings.Repeat("0", 20),
	}, "\r\n")
	a, err := LerAFD(afd671)
	if err != nil {
		t.Fatal(err)
	}
	if a.Formato != "671" || a.CNPJ != "12345678000195" || len(a.Marcacoes) != 2 || a.Ignoradas != 1 {
		t.Fatalf("671: %+v", a)
	}
	m := a.Marcacoes[0]
	if m.CPF != "11144477735" || !m.ComFuso || m.NSR != 1 || m.Momento.UTC().Format("15:04") != "10:58" {
		t.Fatalf("marcação 671: %+v", m)
	}
	a, err = LerAFD("000000001" + "3" + "04012027" + "0758" + "012345678901")
	if err != nil || a.Formato != "1510" || a.Marcacoes[0].PIS != "12345678901" || a.Marcacoes[0].Momento != h("2027-01-04 07:58") || a.Marcacoes[0].ComFuso {
		t.Fatalf("1510: %v %+v", err, a)
	}
	if _, err := LerAFD("000000001" + "3" + "2027-13-04T07:58:00-0300" + "011144477735" + "ABCD"); err == nil {
		t.Fatal("data inválida passou")
	}
	// QA-113: marcação do REP-A não leva o CRC-16 — a linha tem 46 posições.
	a, err = LerAFD("000000005" + "3" + "2027-01-04T07:58:00-0300" + "011144477735")
	if err != nil || a.Formato != "671" || a.Marcacoes[0].CPF != "11144477735" {
		t.Fatalf("REP-A (46 posições): %v %+v", err, a)
	}
	if _, err := LerAFD("qualquer coisa"); err == nil {
		t.Fatal("arquivo sem marcação passou")
	}
}

func batidas(hs ...string) []Batida {
	var out []Batida
	for i, x := range hs {
		out = append(out, Batida{ID: int64(i + 1), Momento: h(x), Origem: "AFD"})
	}
	return out
}

func TestApurar(t *testing.T) {
	semana := Jornada{Ciclo: []int{480, 480, 480, 480, 480, 0, 0}, Ancora: d("2027-01-04")} // segunda
	r := Regras{Jornada: semana, Tolerancia: 10,
		Feriado: func(x time.Time) string {
			return map[string]string{"2027-01-08": "Feriado municipal"}[x.Format("2006-01-02")]
		},
		Ausencia: func(x time.Time) string {
			return map[string]string{"2027-01-13": "ATESTADO", "2027-01-14": "FALTA", "2027-01-15": "FOLGA"}[x.Format("2006-01-02")]
		},
	}
	bs := batidas(
		"2027-01-04 08:00", "2027-01-04 12:00", "2027-01-04 13:00", "2027-01-04 17:05", // +5: tolerância → 0
		"2027-01-05 07:00", "2027-01-05 12:00", "2027-01-05 12:30", "2027-01-05 19:00", // 11h30: +210, intervalo 30, +2h
		"2027-01-06 08:00", "2027-01-06 12:00", "2027-01-06 13:00", // ímpar → pendente
		// 07: sem marcação → pendente
		"2027-01-08 08:00", "2027-01-08 12:00", // feriado trabalhado: +240
		"2027-01-11 22:00", "2027-01-12 02:00", "2027-01-12 03:00", "2027-01-12 06:00", // noturno: 7 h no dia 11 → -60
	)
	dias := Apurar(bs, d("2027-01-04"), d("2027-01-15"), r)
	por := map[string]Dia{}
	for _, x := range dias {
		por[x.Data.Format("2006-01-02")] = x
	}
	casos := []struct {
		dia           string
		trab, saldo   int
		pend          bool
		abono, ocorre string
	}{
		{"2027-01-04", 485, 0, false, "", ""},
		{"2027-01-05", 690, 210, false, "", "intervalo de 30 min"},
		{"2027-01-06", 240, 0, true, "", "marcação ímpar"},
		{"2027-01-07", 0, 0, true, "", "sem marcação"},
		{"2027-01-08", 240, 240, false, "Feriado", ""},
		{"2027-01-09", 0, 0, false, "", ""},
		{"2027-01-11", 420, -60, false, "", ""},
		{"2027-01-12", 0, -480, false, "", ""}, // a madrugada ficou no dia 11; dia 12 sem batida própria → pendente? não: tem batidas do dia 11
		{"2027-01-13", 0, 0, false, "Atestado", ""},
		{"2027-01-14", 0, 0, false, "Falta", ""},
		{"2027-01-15", 0, -480, false, "Folga", ""},
	}
	for _, c := range casos {
		x, ok := por[c.dia]
		if c.dia == "2027-01-12" {
			// dia 12 é dia de trabalho sem jornada própria: pendente (sem marcação)
			if !ok || !x.Pendente {
				t.Errorf("%s: o turno da noite não pode cobrir o dia seguinte: %+v", c.dia, x)
			}
			continue
		}
		if !ok || x.Trabalhada != c.trab || x.Saldo != c.saldo || x.Pendente != c.pend || !strings.Contains(x.Abono, c.abono) ||
			(c.ocorre != "" && !strings.Contains(strings.Join(x.Ocorrencias, "|"), c.ocorre)) {
			t.Errorf("%s: %+v", c.dia, x)
		}
	}
	if !por["2027-01-14"].Falta || !strings.Contains(strings.Join(por["2027-01-05"].Ocorrencias, "|"), "mais de 2 h extras") {
		t.Error("falta ou alerta de extra")
	}
	// Interjornada: sai 19:00 do dia 05 e entra 04:00 do dia 06 = 9 h.
	bs2 := batidas("2027-01-05 08:00", "2027-01-05 19:00", "2027-01-06 04:00", "2027-01-06 08:00")
	x := Apurar(bs2, d("2027-01-06"), d("2027-01-06"), r)
	if len(x) != 1 || !strings.Contains(strings.Join(x[0].Ocorrencias, "|"), "interjornada de 9:00") {
		t.Fatalf("interjornada: %+v", x)
	}
	// Fora do vínculo não apura.
	r.Admissao = d("2027-01-10")
	if x := Apurar(nil, d("2027-01-04"), d("2027-01-12"), r); len(x) != 3 || x[0].Data != d("2027-01-10") {
		t.Fatalf("admissão: %+v", x)
	}
	// 12x36 com âncora.
	j := Jornada{Ciclo: []int{720, 0}, Ancora: d("2027-01-01")}
	if j.Prevista(d("2027-01-03")) != 720 || j.Prevista(d("2027-01-04")) != 0 || j.Prevista(d("2026-12-31")) != 0 {
		t.Fatal("12x36")
	}
	if JornadaPadrao(44).Prevista(d("2027-01-04")) != 528 || JornadaPadrao(44).Prevista(d("2027-01-09")) != 0 {
		t.Fatal("jornada padrão")
	}
	if (Jornada{Ciclo: []int{0, 0}, Ancora: d("2027-01-01")}).Validar() == nil || (Jornada{Ciclo: []int{1500}}).Validar() == nil {
		t.Fatal("jornada inválida passou")
	}
}

func TestBancoComValidade(t *testing.T) {
	dia := func(s string, saldo int) Dia { return Dia{Data: d(s), Saldo: saldo} }
	dias := []Dia{
		dia("2027-01-10", 120),  // crédito jan, vence 10/07
		dia("2027-02-10", -30),  // compensa 30 do crédito de jan
		dia("2027-03-10", -200), // compensa os 90 restantes, sobra débito de 110 (vence 10/09)
		dia("2027-04-10", 50),   // compensa 50 do débito (sobra 60)
		dia("2027-08-01", 0),
	}
	mar := Banco(dias, 6, d("2027-03-01"), d("2027-03-31"))
	if mar.SaldoAnterior != 90 || mar.Debitos != 200 || mar.SaldoFinal != -110 {
		t.Fatalf("março: %+v", mar)
	}
	set := Banco(dias, 6, d("2027-09-01"), d("2027-09-30"))
	if set.SaldoAnterior != -60 || set.VencidoDesc != 60 || set.SaldoFinal != 0 {
		t.Fatalf("setembro: o débito vence e vai a desconto: %+v", set)
	}
	// Crédito que ninguém compensa vence e vira hora extra a pagar, uma vez só.
	dias2 := []Dia{dia("2027-01-10", 300), dia("2027-02-10", -100)}
	jul := Banco(dias2, 6, d("2027-07-01"), d("2027-07-31"))
	ago := Banco(dias2, 6, d("2027-08-01"), d("2027-08-31"))
	if jul.VencidoPagar != 200 || jul.SaldoFinal != 0 || ago.VencidoPagar != 0 || ago.SaldoAnterior != 0 {
		t.Fatalf("validade: jul %+v ago %+v", jul, ago)
	}
	if doze := Banco(dias2, 12, d("2027-07-01"), d("2027-07-31")); doze.VencidoPagar != 0 || doze.SaldoFinal != 200 {
		t.Fatalf("12 meses: %+v", doze)
	}
	// Conta sempre fecha: anterior + créditos − débitos − pagar + descontar = final.
	for _, m := range []string{"2027-01", "2027-02", "2027-03", "2027-04", "2027-07", "2027-09"} {
		ini := d(m + "-01")
		r := Banco(dias, 6, ini, ini.AddDate(0, 1, -1))
		if r.SaldoAnterior+r.Creditos-r.Debitos-r.VencidoPagar+r.VencidoDesc != r.SaldoFinal {
			t.Errorf("%s não fecha: %+v", m, r)
		}
	}
}

func TestDozePorTrintaESeisNoturno(t *testing.T) {
	r := Regras{Jornada: Jornada{Ciclo: []int{660, 0}, Ancora: d("2027-01-04")}, Tolerancia: 10}
	// 19:00 → 07:00 com 1 h de intervalo (11 h), folga, e de novo; e um plantão sem intervalo (12 h direto).
	bs := batidas("2027-01-04 19:00", "2027-01-05 00:00", "2027-01-05 01:00", "2027-01-05 07:00",
		"2027-01-06 19:00", "2027-01-07 07:00")
	dias := Apurar(bs, d("2027-01-04"), d("2027-01-07"), r)
	if len(dias) != 4 || dias[0].Trabalhada != 660 || dias[0].Saldo != 0 || dias[1].Prevista != 0 || len(dias[1].Batidas) != 0 ||
		dias[2].Trabalhada != 720 || dias[2].Saldo != 60 || dias[3].Pendente {
		t.Fatalf("12x36: %+v", dias)
	}
}

// Dia com marcação ímpar não pode engolir o dia seguinte (batida dupla ou saída esquecida).
func TestMarcacaoImparNaoEngoleODiaSeguinte(t *testing.T) {
	r := Regras{Jornada: JornadaPadrao(44), Tolerancia: 10}
	bs := batidas("2025-08-06 07:30", "2025-08-06 07:31", "2025-08-06 12:00", "2025-08-06 13:00", "2025-08-06 17:18",
		"2025-08-07 07:30", "2025-08-07 12:00", "2025-08-07 13:00", "2025-08-07 17:18",
		"2025-08-08 07:30", "2025-08-08 12:00", "2025-08-08 13:00") // esqueceu a saída na sexta
	dias := Apurar(bs, d("2025-08-06"), d("2025-08-08"), r)
	if len(dias[0].Batidas) != 5 || !dias[0].Pendente || len(dias[1].Batidas) != 4 || dias[1].Pendente || dias[1].Saldo != 0 || len(dias[2].Batidas) != 3 || !dias[2].Pendente {
		t.Fatalf("ímpar engoliu o dia seguinte: %+v", dias)
	}
}

// QA-122: café de 15 min antes do almoço de 1 h não é violação do art. 71 —
// vale o maior intervalo da jornada.
func TestArt71OlhaOMaiorIntervalo(t *testing.T) {
	dias := Apurar(batidas("2027-01-04 07:00", "2027-01-04 09:00", "2027-01-04 09:15", "2027-01-04 12:00", "2027-01-04 13:00", "2027-01-04 17:00"),
		h("2027-01-04 00:00"), h("2027-01-04 00:00"), Regras{Jornada: JornadaPadrao(44)})
	for _, o := range dias[0].Ocorrencias {
		if strings.Contains(o, "art. 71") {
			t.Fatalf("almoço de 1 h depois do café acusado como violação: %v", dias[0].Ocorrencias)
		}
	}
	dias = Apurar(batidas("2027-01-04 07:00", "2027-01-04 11:00", "2027-01-04 11:30", "2027-01-04 17:00"),
		h("2027-01-04 00:00"), h("2027-01-04 00:00"), Regras{Jornada: JornadaPadrao(44)})
	if !strings.Contains(strings.Join(dias[0].Ocorrencias, ";"), "intervalo de 30 min") {
		t.Fatalf("almoço de 30 min tem de ser acusado: %v", dias[0].Ocorrencias)
	}
}
