package documentos

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	uc "github.com/FelipePn10/panossoerp/internal/application/usecase/impressao_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/ponto"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/export/pdfkit"
)

// RH desenha os documentos do RH: o espelho de ponto (para a pessoa conferir e
// assinar) e o relatório do titular da LGPD.
type RH struct{}

var _ employee.DesenhoDoRH = RH{}

var verdeRH = cor{R: 36, G: 92, B: 62}

var semanaCurta = [...]string{"dom", "seg", "ter", "qua", "qui", "sex", "sáb"}

// hm escreve minutos como 8:48; sinal só quando pedido.
func hm(min int, sinal bool) string {
	s := ""
	if min < 0 {
		s, min = "-", -min
	} else if sinal && min > 0 {
		s = "+"
	}
	return fmt.Sprintf("%s%d:%02d", s, min/60, min%60)
}

// descreverJornada: "seg a sex 8:48 · sáb e dom folga" ou "escala de 2 dias: 1º 12:00 · 2º folga".
func descreverJornada(j ponto.Jornada) string {
	if len(j.Ciclo) == 7 && j.Ancora.Weekday() == time.Monday {
		por := map[int][]string{}
		var ordem []int
		for i, m := range j.Ciclo {
			if _, ok := por[m]; !ok {
				ordem = append(ordem, m)
			}
			por[m] = append(por[m], semanaCurta[(i+1)%7])
		}
		var partes []string
		for _, m := range ordem {
			dias := por[m]
			nome := strings.Join(dias, ", ")
			if len(dias) > 2 {
				nome = dias[0] + " a " + dias[len(dias)-1]
			} else if len(dias) == 2 {
				nome = dias[0] + " e " + dias[1]
			}
			v := hm(m, false)
			if m == 0 {
				v = "folga"
			}
			partes = append(partes, nome+" "+v)
		}
		return strings.Join(partes, " · ")
	}
	var partes []string
	for i, m := range j.Ciclo {
		v := hm(m, false)
		if m == 0 {
			v = "folga"
		}
		partes = append(partes, fmt.Sprintf("%dº %s", i+1, v))
	}
	return fmt.Sprintf("escala de %d dias: %s", len(j.Ciclo), strings.Join(partes, " · "))
}

func cpfMascarado(s string) string {
	if len(s) == 11 {
		return "***." + s[3:6] + "." + s[6:9] + "-**"
	}
	return ou(s, "—")
}

// cabecalhoRH desenha logo, empresa e a caixa do título; devolve o y seguinte.
func cabecalhoRH(f *folha, cab uc.Cabecalho, ac cor, titulo, destaque, sub string) {
	p, mg, cw := f.p, f.mg, f.cw()
	x := mg
	if lw := desenharLogo(p, f.logo, x, mg, 80, 44); lw > 0 {
		x += lw + 12
	}
	larguraEmp := cw - 220 - (x - mg)
	yy := mg + 11.0
	for _, l := range quebrar(cab.Emitente.Nome, neg, 8.6, larguraEmp) {
		f.texto(x, yy, neg, 8.6, tinta, l)
		yy += 10
	}
	for _, l := range linhasDaParte(cab.Emitente.Parte) {
		f.texto(x, yy, reg, 6.6, cinza, fit(l, reg, 6.6, larguraEmp))
		yy += 8
	}
	bx := f.w - mg - 206
	p.FillRect(bx, mg, 206, 56, ac)
	f.texto(bx+12, mg+15, neg, 7, mistura(ac, branco, 0.65), titulo)
	f.texto(bx+12, mg+36, neg, 15, branco, fit(destaque, neg, 15, 182))
	f.texto(bx+12, mg+49, reg, 6.8, mistura(ac, branco, 0.75), fit(sub, reg, 6.8, 182))
	f.y = maxF(yy, mg+56) + 12
}

// faixa: título de seção em fundo claro.
func faixa(f *folha, ac cor, s string) {
	f.cabe(40)
	f.p.FillRect(f.mg, f.y, f.cw(), 15, mistura(ac, branco, 0.9))
	f.texto(f.mg+8, f.y+10.5, neg, 7.4, ac, s)
	f.y += 19
}

// campos: grade de rótulo e valor em uma linha.
func campos(f *folha, itens [][2]string, pesos []float64) {
	f.cabe(28)
	soma := 0.0
	for _, p := range pesos {
		soma += p
	}
	x := f.mg
	for i, it := range itens {
		w := f.cw() * pesos[i] / soma
		f.p.StrokeRect(x, f.y, w, 26, 0.5, linha)
		f.p.Text(x+5, f.y+8, neg, 5.6, cinza, fit(strings.ToUpper(it[0]), neg, 5.6, w-10))
		f.p.Text(x+5, f.y+20, reg, 8.2, tinta, fit(ou(it[1], "—"), reg, 8.2, w-10))
		x += w
	}
	f.y += 32
}

func (RH) EspelhoDePonto(cab uc.Cabecalho, e employee.EspelhoImpresso) []byte {
	doc := pdfkit.New()
	const mg = 30.0
	f := novaFolha(doc, mg, 22)
	f.logo = logo(doc, cab.Emitente.Logo)
	ac := marca(cab.Emitente.CorMarca, verdeRH)
	mesTxt := fmt.Sprintf("%02d/%d", int(e.Mes.Month()), e.Mes.Year())
	rodapeSimples(doc, mg, ac, fmt.Sprintf("Espelho de ponto %s · %d %s · %s", mesTxt, e.Codigo, e.Nome, emitidoPor(cab)))
	f.continua = func() float64 {
		f.texto(mg, mg+10, neg, 8.5, ac, fmt.Sprintf("ESPELHO DE PONTO %s · %d %s (continuação)", mesTxt, e.Codigo, e.Nome))
		f.p.StrokeLine(mg, mg+15, f.w-mg, mg+15, 0.8, ac)
		return mg + 24
	}
	situacao := "mês aberto (prévia)"
	if e.Fechado {
		situacao = "mês fechado"
	}
	cabecalhoRH(f, cab, ac, "ESPELHO DE PONTO", "Competência "+mesTxt, situacao)

	jornada := e.Jornada.Nome
	if e.SemJornada {
		jornada = "padrão do cadastro"
	}
	campos(f, [][2]string{{"Empregado", fmt.Sprintf("%d · %s", e.Codigo, e.Nome)}, {"CPF", cpfMascarado(e.CPF)}, {"Admissão", dataP(e.Admissao)}}, []float64{3, 1.2, 1})
	campos(f, [][2]string{{"Jornada", jornada}, {"Horário contratual", descreverJornada(e.Jornada)}, {"Tolerância diária", fmt.Sprintf("%d min", e.Tolerancia)}}, []float64{1.3, 3, 0.9})

	faixa(f, ac, "MARCAÇÕES DO MÊS")
	t := f.tabela(mg, f.cw(), []col{{"Data", 0.8, pdfkit.AlignLeft}, {"Dia", 0.45, pdfkit.AlignCenter}, {"Previsto", 0.65, pdfkit.AlignRight},
		{"Marcações", 2.6, pdfkit.AlignLeft}, {"Trabalhado", 0.75, pdfkit.AlignRight}, {"Saldo", 0.65, pdfkit.AlignRight}, {"Ocorrência", 2.1, pdfkit.AlignLeft}},
		estiloTabela{cabFundo: ac, cabTexto: branco, grade: linha, zebra: &fundo, altLinha: 12.4, tam: 7})
	t.cabecalho()
	for _, d := range e.Dias {
		var bs []string
		for _, b := range d.Batidas {
			s := b.Momento.Format("15:04")
			if b.Origem == "MANUAL" {
				s += "*"
			}
			bs = append(bs, s)
		}
		oc := d.Abono
		switch {
		case d.Falta && !strings.Contains(oc, "Falta"):
			oc = juntar(" · ", "Falta", oc)
		case d.Pendente:
			oc = juntar(" · ", "A tratar", oc)
		}
		if len(d.Ocorrencias) > 0 {
			oc = juntar(" · ", oc, strings.Join(d.Ocorrencias, "; "))
		}
		saldo := ""
		if d.Saldo != 0 {
			saldo = hm(d.Saldo, true)
		}
		prev, trab := "", ""
		if d.Prevista > 0 {
			prev = hm(d.Prevista, false)
		}
		if d.Trabalhada > 0 {
			trab = hm(d.Trabalhada, false)
		}
		c := tinta
		var destaque *cor
		if d.Falta || d.Pendente {
			v := mistura(verm, branco, 0.9)
			destaque = &v
		}
		t.linha([]string{d.Data.Format("02/01"), semanaCurta[d.Data.Weekday()], prev, strings.Join(bs, "  "), trab, saldo, oc}, reg, c, destaque)
	}
	f.y += 4
	f.texto(mg, f.y+6, ita, 6.4, cinza, "* marcação incluída ou ajustada manualmente, com o motivo registrado no sistema. Dias em vermelho: falta ou a tratar.")
	f.y += 16

	if len(e.Ignoradas) > 0 {
		faixa(f, ac, "MARCAÇÕES DESCONSIDERADAS")
		ti := f.tabela(mg, f.cw(), []col{{"Data e hora", 1, pdfkit.AlignLeft}, {"Origem", 0.7, pdfkit.AlignLeft}, {"Motivo", 4, pdfkit.AlignLeft}},
			estiloTabela{cabFundo: ac, cabTexto: branco, grade: linha})
		ti.cabecalho()
		for _, b := range e.Ignoradas {
			ti.linha([]string{b.Momento.Format("02/01 15:04"), b.Origem, ou(b.Motivo, "—")}, reg, tinta, nil)
		}
		f.y += 10
	}

	f.cabe(60)
	faixa(f, ac, "BANCO DE HORAS")
	b := e.Banco
	cartoes(f, mg, f.cw(), [][3]string{
		{"Saldo anterior", hm(b.SaldoAnterior, true), "início do mês"},
		{"Créditos", hm(b.Creditos, true), "horas a mais"},
		{"Débitos", hm(-b.Debitos, true), "horas a menos"},
		{"Pago como extra", hm(b.VencidoPagar, false), "crédito vencido"},
		{"Descontado", hm(b.VencidoDesc, false), "débito vencido"},
		{"Saldo final", hm(b.SaldoFinal, true), fmt.Sprintf("%d falta(s)", b.Faltas)},
	}, []cor{cinza, verde, verm, ambar, verm, ac})
	f.y += 8

	// Assinaturas: a pessoa confere e assina (Portaria 671, art. 79).
	f.cabe(86)
	f.y += f.paragrafo(mg, f.y+8, f.cw(), reg, 7.4, tinta,
		"Declaro que conferi as marcações acima e que elas correspondem à minha jornada no mês. Divergências devem ser apontadas ao RH antes da assinatura.", 10)
	f.y += 34
	meia := (f.cw() - 40) / 2
	for i, rot := range []string{e.Nome + " · empregado", cab.Emitente.Nome + " · empresa"} {
		x := mg + float64(i)*(meia+40)
		f.p.StrokeLine(x, f.y, x+meia, f.y, 0.6, tinta)
		f.p.TextCenter(x+meia/2, f.y+10, reg, 7, cinza, fit(rot, reg, 7, meia))
	}
	f.p.Text(mg, f.y+26, reg, 7, cinza, "Data: ____/____/________")
	return doc.Render()
}

// rotuloTabela traduz a tabela do relatório para quem vai ler.
var rotuloTabela = map[string]string{
	"employees":                   "Cadastro do funcionário",
	"employee_personal_data":      "Dados pessoais",
	"employee_assignment_history": "Histórico de cargo e lotação",
	"employee_dependents":         "Dependentes",
	"employee_absences":           "Ausências",
	"employee_exams":              "Exames ocupacionais (ASO)",
	"employee_trainings":          "Treinamentos",
	"employee_epi_deliveries":     "Entregas de EPI",
	"employee_documents":          "Documentos anexados",
	"time_punches":                "Marcações de ponto",
	"payslips":                    "Holerites",
}

func nomeTabela(s string) string {
	if r, ok := rotuloTabela[s]; ok {
		return r
	}
	return strings.ReplaceAll(s, "_", " ")
}

// rotuloCampo: o nome da coluna para quem vai ler; o que não está aqui sai como veio.
var rotuloCampo = map[string]string{
	"admission_date":       "admissão",
	"anonymization_reason": "motivo da anonimização",
	"anonymized_at":        "anonimizado em",
	"arrival_date":         "chegada ao Brasil",
	"badge_code":           "crachá",
	"bank_account":         "conta",
	"bank_account_type":    "tipo de conta",
	"bank_agency":          "agência",
	"bank_code":            "banco",
	"birth_city":           "cidade natal",
	"birth_country":        "país de nascimento",
	"birth_date":           "nascimento",
	"birth_uf":             "UF de nascimento",
	"changed_at":           "alterado em",
	"city":                 "cidade",
	"cnh_category":         "categoria CNH",
	"cnh_expiry":           "validade CNH",
	"cnh_number":           "CNH",
	"code":                 "código",
	"complement":           "complemento",
	"contract_type":        "contrato",
	"cpf":                  "CPF",
	"ctps_number":          "CTPS",
	"ctps_series":          "série CTPS",
	"ctps_uf":              "UF CTPS",
	"disability_notes":     "deficiência (obs.)",
	"district":             "bairro",
	"education_level":      "escolaridade",
	"emergency_name":       "contato de emergência",
	"emergency_phone":      "telefone de emergência",
	"father_name":          "pai",
	"gender":               "sexo",
	"has_disability":       "pessoa com deficiência",
	"hourly_cost":          "custo-hora",
	"marital_status":       "estado civil",
	"military_certificate": "reservista",
	"mother_name":          "mãe",
	"name":                 "nome",
	"nationality":          "nacionalidade",
	"nationality_country":  "país da nacionalidade",
	"notes":                "observações",
	"participates_budget":  "participa do orçamento",
	"passport":             "passaporte",
	"payroll_registration": "matrícula na folha",
	"personal_email":       "e-mail pessoal",
	"personal_phone":       "telefone pessoal",
	"pis":                  "PIS",
	"pix_key":              "chave PIX",
	"race":                 "raça/cor",
	"rg":                   "RG",
	"rg_issue_date":        "emissão RG",
	"rg_issuer":            "órgão emissor",
	"rg_uf":                "UF RG",
	"rnm":                  "RNM",
	"role":                 "função",
	"salary":               "salário",
	"salary_type":          "tipo de salário",
	"situation":            "situação",
	"social_name":          "nome social",
	"street":               "endereço",
	"street_number":        "número",
	"technical_assistant":  "assistente técnico",
	"termination_date":     "desligamento",
	"termination_notes":    "obs. do desligamento",
	"termination_reason":   "motivo do desligamento",
	"uf":                   "UF",
	"voter_title":          "título de eleitor",
	"weekly_hours":         "horas semanais",
	"work_email":           "e-mail de trabalho",
	"work_phone":           "telefone de trabalho",
	"work_shift":           "turno",
	"zip_code":             "CEP",
}

func nomeCampo(k string) string {
	if r, ok := rotuloCampo[k]; ok {
		return r
	}
	return strings.ReplaceAll(k, "_", " ")
}

// valorCampo escreve o valor de uma coluna; vazio quando não há o que mostrar.
func valorCampo(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "sim"
		}
		return "não"
	case time.Time:
		if x.Hour() == 0 && x.Minute() == 0 {
			return data(x)
		}
		return dataHora(x)
	case string:
		if t, err := time.Parse(time.RFC3339Nano, x); err == nil {
			return valorCampo(t)
		}
		if t, err := time.Parse("2006-01-02", x); err == nil {
			return data(t)
		}
		if r, ok := map[string]string{"ACTIVE": "ativo", "INACTIVE": "inativo", "TERMINATED": "desligado"}[x]; ok {
			return r
		}
		return strings.ReplaceAll(strings.TrimSpace(x), "_", " ")
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// camposTecnicos não dizem nada à pessoa: ids, empresa e trilha de alteração.
func campoTecnico(k string) bool {
	return k == "id" || k == "enterprise_id" || strings.HasSuffix(k, "_id") || strings.HasSuffix(k, "_by") ||
		k == "created_at" || k == "updated_at" || strings.HasPrefix(k, "pin_")
}

func (RH) RelatorioDoTitular(cab uc.Cabecalho, r employee.RelatorioDoTitular) []byte {
	doc := pdfkit.New()
	const mg = 30.0
	f := novaFolha(doc, mg, 22)
	f.logo = logo(doc, cab.Emitente.Logo)
	ac := marca(cab.Emitente.CorMarca, azulCadastro)
	rodapeSimples(doc, mg, ac, fmt.Sprintf("Relatório do titular (LGPD art. 18 e 19) · %d %s · %s", r.Codigo, r.Nome, emitidoPor(cab)))
	f.continua = func() float64 {
		f.texto(mg, mg+10, neg, 8.5, ac, fmt.Sprintf("DADOS PESSOAIS · %d %s (continuação)", r.Codigo, r.Nome))
		f.p.StrokeLine(mg, mg+15, f.w-mg, mg+15, 0.8, ac)
		return mg + 24
	}
	cabecalhoRH(f, cab, ac, "RELATÓRIO DO TITULAR · LGPD", fmt.Sprintf("%d · %s", r.Codigo, r.Nome), "Gerado em "+dataHora(r.GeradoEm.In(time.Local)))

	f.y += f.paragrafo(mg, f.y+8, f.cw(), reg, 7.6, tinta,
		"Este relatório reúne os dados pessoais que a empresa guarda sobre o titular e quem os consultou, conforme os artigos 18 e 19 da Lei 13.709/2018 (LGPD). "+r.Nota, 10) + 8

	faixa(f, ac, "GUARDA DOS DADOS")
	g := r.Guarda
	ate := "enquanto durar o contrato"
	if g.Ate != nil {
		ate = data(*g.Ate)
	}
	situ := "em uso"
	switch {
	case g.AnonimizadoEm != nil:
		situ = "anonimizado em " + data(*g.AnonimizadoEm)
	case g.PodeAnonimizar:
		situ = "prazo cumprido: pode ser anonimizado"
	case g.Desligado:
		situ = "guarda legal após o desligamento"
	}
	campos(f, [][2]string{{"Situação", situ}, {"Guardar até", ate}}, []float64{2.4, 1})
	campos(f, [][2]string{{"Motivo", g.Motivo}}, []float64{1})

	for _, s := range r.Dados {
		titulo := fmt.Sprintf("%s · %d registro(s)", strings.ToUpper(nomeTabela(s.Tabela)), s.Total)
		if s.Cortado {
			titulo += " (mostrando os primeiros)"
		}
		faixa(f, ac, titulo)
		if len(s.Linhas) == 0 {
			f.texto(mg+4, f.y+6, ita, 7.2, cinza, "Registros da operação que citam a pessoa: só a contagem, porque trazem dados de terceiros.")
			f.y += 16
			continue
		}
		for i, ln := range s.Linhas {
			ks := make([]string, 0, len(ln))
			for k := range ln {
				if !campoTecnico(k) && valorCampo(ln[k]) != "" {
					ks = append(ks, k)
				}
			}
			sort.Slice(ks, func(i, j int) bool { return nomeCampo(ks[i]) < nomeCampo(ks[j]) })
			var pares []string
			for _, k := range ks {
				pares = append(pares, nomeCampo(k)+": "+valorCampo(ln[k]))
			}
			txt := strings.Join(pares, "  ·  ")
			if txt == "" {
				txt = "sem dados preenchidos"
			}
			ls := quebrar(txt, reg, 7, f.cw()-14)
			f.cabe(float64(len(ls))*9 + 8)
			if len(s.Linhas) > 1 {
				f.texto(mg, f.y+7, neg, 6.6, ac, fmt.Sprintf("%d.", i+1))
			}
			for j, l := range ls {
				f.texto(mg+14, f.y+7+float64(j)*9, reg, 7, tinta, l)
			}
			f.y += float64(len(ls))*9 + 6
		}
		f.y += 6
	}

	faixa(f, ac, fmt.Sprintf("QUEM CONSULTOU OU ALTEROU OS DADOS · %d acesso(s)", len(r.Acessos)))
	t := f.tabela(mg, f.cw(), []col{{"Data e hora", 1, pdfkit.AlignLeft}, {"Usuário", 1.6, pdfkit.AlignLeft}, {"O que", 2.6, pdfkit.AlignLeft}, {"IP", 0.9, pdfkit.AlignLeft}},
		estiloTabela{cabFundo: ac, cabTexto: branco, grade: linha, zebra: &fundo, tam: 7})
	t.cabecalho()
	if len(r.Acessos) == 0 {
		t.linha([]string{"", "Nenhum acesso registrado."}, ita, cinza, nil)
	}
	for _, a := range r.Acessos {
		oque := a.OQue
		if a.Coletivo {
			oque += " (lista com todos)"
		}
		t.linha([]string{dataHora(a.Em.In(time.Local)), ou(a.Usuario, a.Email), oque, a.IP}, reg, tinta, nil)
	}
	return doc.Render()
}
