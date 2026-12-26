package pagamento

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// boletoValido monta um código de boleto com o DV certo e a linha digitável dele.
func boletoValido(banco, fatorValor, livre string) (cb, linha string) {
	semDV := banco + "9" + fatorValor + livre
	cb = semDV[:4] + string(rune('0'+mod11Boleto(semDV))) + semDV[4:]
	campo := func(s string) string { return s + string(rune('0'+mod10(s))) }
	linha = campo(cb[0:4]+cb[19:24]) + campo(cb[24:34]) + campo(cb[34:44]) + cb[4:5] + cb[5:19]
	return
}

func tributoValido(corpo43 string) (cb, linha string) {
	dv := mod10(corpo43)
	cb = corpo43[:3] + string(rune('0'+dv)) + corpo43[3:]
	for i := 0; i < 44; i += 11 {
		linha += cb[i:i+11] + string(rune('0'+mod10(cb[i:i+11])))
	}
	return
}

func TestCodigoDeBarras(t *testing.T) {
	cb, linha := boletoValido("341", "10000000150075", "1090000000000123456789012")
	if len(linha) != 47 {
		t.Fatalf("linha %d", len(linha))
	}
	got, err := CodigoDeBarras(linha[:5] + "." + linha[5:])
	if err != nil || got != cb {
		t.Fatalf("boleto: %v %s ≠ %s", err, got, cb)
	}
	if !ValorDoCodigo(cb).Equal(decimal.RequireFromString("1500.75")) {
		t.Fatalf("valor do boleto: %s", ValorDoCodigo(cb))
	}
	ruim := linha[:40] + "9" + linha[41:]
	if ruim != linha {
		if _, err := CodigoDeBarras(ruim); err == nil {
			t.Fatal("boleto com valor adulterado passou")
		}
	}
	tcb, tlinha := tributoValido("816" + "00001555882" + "38500000000000000000000000000")
	if got, err := CodigoDeBarras(tlinha); err != nil || got != tcb || got[0] != '8' {
		t.Fatalf("tributo: %v %s ≠ %s", err, got, tcb)
	}
	if !ValorDoCodigo(tcb).Equal(decimal.RequireFromString("15558.82")) {
		t.Fatalf("valor do tributo: %s", ValorDoCodigo(tcb))
	}
	if _, err := CodigoDeBarras("123"); err == nil {
		t.Fatal("linha curta passou")
	}
}

func TestFormaDeIniciacao(t *testing.T) {
	for chave, f := range map[string]string{"ana@x.com": "02", "+5541999998888": "01", "41999998888": "01",
		"111.444.777-35": "03", "12.345.678/0001-95": "03", "123e4567-e89b-12d3-a456-426614174000": "04"} {
		if g := FormaDeIniciacao(chave); g != f {
			t.Errorf("%s: %s, queria %s", chave, g, f)
		}
	}
}

func TestRemessaERetorno(t *testing.T) {
	dia := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	d := decimal.RequireFromString
	boleto, _ := boletoValido("237", "10000000150075", "1090000000000123456789012")
	darf, _ := tributoValido("858" + "00001555882" + "38500000000000000000000000000")
	cfg := Config{Banco: "341", NomeBanco: "Itaú", Empresa: "Indústria Ação Ltda", CNPJ: "12.345.678/0001-95", Convenio: "ABC",
		Agencia: "1234", Conta: "56789", ContaDV: "0", NSA: 7, Geracao: dia}
	pags := []Pagamento{
		{SeuNumero: "11", Meio: CreditoEmConta, Data: dia, Valor: d("3000.10"), Salario: true, Nome: "José Ação", Documento: "11144477735", Banco: "341", Agencia: "0450", Conta: "12345", ContaDV: "6"},
		{SeuNumero: "12", Meio: TED, Data: dia, Valor: d("1000"), Salario: true, Nome: "Ana", Documento: "11144477735", Banco: "237", Agencia: "2201", Conta: "7788", ContaDV: "9"},
		{SeuNumero: "13", Meio: PIX, Data: dia, Valor: d("500.5"), Salario: true, Nome: "Beto", Documento: "11144477735", ChavePix: "beto@x.com"},
		{SeuNumero: "14", Meio: Boleto, Data: dia, Valor: d("1500.75"), CodigoBarras: boleto, Cedente: "Aço Forte", Documento: "12345678000195"},
		{SeuNumero: "15", Meio: Tributo, Data: dia, Valor: d("15558.82"), CodigoBarras: darf, Cedente: "DARF DCTFWeb"},
	}
	arq, err := Gerar(cfg, pags)
	if err != nil {
		t.Fatal(err)
	}
	ls := strings.Split(strings.TrimSuffix(arq, "\r\n"), "\r\n")
	for i, l := range ls {
		if len(l) != 240 {
			t.Fatalf("linha %d com %d", i+1, len(l))
		}
	}
	lotes := 0
	for _, l := range ls {
		if l[7] == '1' {
			lotes++
		}
	}
	// header + 5 lotes (salário 01/41/45, boleto 31, tributo 11) × (header+trailer) + 9 detalhes + trailer
	if want := 1 + 5*2 + 9 + 1; len(ls) != want || lotes != 5 {
		t.Fatalf("%d linhas, %d lotes (queria %d e 5)", len(ls), lotes, want)
	}
	h := ls[0]
	if h[17:18] != "2" || h[18:32] != "12345678000195" || h[142:143] != "1" || h[143:151] != "05012027" || h[157:163] != "000007" {
		t.Fatalf("header do arquivo: %q", h)
	}
	if t9 := ls[len(ls)-1]; t9[3:7] != "9999" || t9[17:23] != "000005" || t9[23:29] != "000021" {
		t.Fatalf("trailer do arquivo: %q", t9)
	}
	var a, j, o, hl string
	for _, l := range ls {
		switch {
		case l[7] == '1' && l[11:13] == "01":
			hl = l
		case l[7] == '3' && l[13] == 'A' && a == "":
			a = l
		case l[7] == '3' && l[13] == 'J' && l[17:19] != "52":
			j = l
		case l[7] == '3' && l[13] == 'O':
			o = l
		}
	}
	if hl[8:9] != "C" || hl[9:11] != "30" {
		t.Fatalf("lote de salário: %q", hl[:20])
	}
	if a[17:20] != "000" || a[20:23] != "341" || a[43:73] != alfa("JOSE ACAO", 30) || a[73:93] != alfa("11", 20) ||
		a[93:101] != "05012027" || a[101:104] != "BRL" || a[119:134] != "000000000300010" {
		t.Fatalf("segmento A: %q", a)
	}
	if j[17:61] != boleto || j[144:152] != "05012027" || j[152:167] != "000000000150075" || strings.TrimSpace(j[182:202]) != "14" {
		t.Fatalf("segmento J: %q", j)
	}
	if o[17:61] != darf || o[99:107] != "05012027" || o[107:122] != "000000001555882" || strings.TrimSpace(o[122:142]) != "15" {
		t.Fatalf("segmento O: %q", o)
	}
	// trailer do lote de salário em conta: 4 registros (header, A, B, trailer), soma 3000,10.
	for i, l := range ls {
		if l[7] == '5' && ls[i-1][13] == 'B' && strings.Contains(ls[i-2][73:93], "11") {
			if l[17:23] != "000004" || l[23:41] != "000000000000300010" {
				t.Fatalf("trailer do lote: %q", l[:41])
			}
		}
	}

	// Retorno: o banco devolve o mesmo arquivo com as ocorrências e a data real.
	ret := make([]string, len(ls))
	for i, l := range ls {
		if l[7] == '3' {
			switch {
			case l[13] == 'A' && strings.TrimSpace(l[73:93]) == "11":
				l = l[:154] + "06012027" + "000000000300010" + l[177:230] + alfa("00", 10)
			case l[13] == 'A' && strings.TrimSpace(l[73:93]) == "12":
				l = l[:230] + alfa("BD", 10)
			case l[13] == 'A':
				l = l[:230] + alfa("PAAR", 10)
			case l[13] == 'J' && l[17:19] != "52", l[13] == 'O':
				l = l[:230] + alfa("00", 10)
			}
		}
		ret[i] = l
	}
	oc, err := LerRetorno(strings.Join(ret, "\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(oc) != 5 {
		t.Fatalf("%d ocorrências", len(oc))
	}
	por := map[string]Ocorrencia{}
	for _, x := range oc {
		por[x.SeuNumero] = x
	}
	if x := por["11"]; x.Situacao != Pago || !x.Data.Equal(time.Date(2027, 1, 6, 0, 0, 0, 0, time.UTC)) || !x.Valor.Equal(d("3000.10")) {
		t.Fatalf("crédito em conta: %+v", x)
	}
	if por["12"].Situacao != Agendado || por["13"].Situacao != Rejeitado || !strings.Contains(por["13"].Motivo(), "chave não cadastrada") {
		t.Fatalf("TED/PIX: %+v %+v", por["12"], por["13"])
	}
	if x := por["14"]; x.Situacao != Pago || !x.Valor.Equal(d("1500.75")) || !x.Data.Equal(dia) {
		t.Fatalf("boleto: %+v", x)
	}
	if x := por["15"]; x.Situacao != Pago || !x.Valor.Equal(d("15558.82")) {
		t.Fatalf("tributo: %+v", x)
	}
}

func TestRemessaRecusa(t *testing.T) {
	dia := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	cfg := Config{Banco: "341", CNPJ: "12345678000195", Agencia: "1", Conta: "2", NSA: 1, Geracao: dia}
	casos := map[string]Pagamento{
		"sem CPF":                          {SeuNumero: "1", Meio: TED, Data: dia, Valor: decimal.NewFromInt(1), Nome: "X", Banco: "1", Agencia: "1", Conta: "1"},
		"sem conta":                        {SeuNumero: "1", Meio: TED, Data: dia, Valor: decimal.NewFromInt(1), Nome: "X", Documento: "11144477735"},
		"sem chave":                        {SeuNumero: "1", Meio: PIX, Data: dia, Valor: decimal.NewFromInt(1), Nome: "X", Documento: "11144477735"},
		"boleto como tributo":              {SeuNumero: "1", Meio: Tributo, Data: dia, Valor: decimal.NewFromInt(1), CodigoBarras: strings.Repeat("3", 44)},
		"valor zero":                       {SeuNumero: "1", Meio: Tributo, Data: dia, CodigoBarras: "8" + strings.Repeat("3", 43)},
		"favorecido com CNPJ alfanumérico": {SeuNumero: "1", Meio: PIX, Data: dia, Valor: decimal.NewFromInt(1), Nome: "X", Documento: "12ABC34501DE35", ChavePix: "a@b.com"},
	}
	for nome, p := range casos {
		if _, err := Gerar(cfg, []Pagamento{p}); err == nil {
			t.Errorf("%s: passou", nome)
		}
	}
	if _, err := Gerar(Config{Banco: "341", Agencia: "1", Conta: "2", NSA: 1}, nil); err == nil {
		t.Error("remessa vazia passou")
	}
}

// QA-103: chave aleatória (EVP) vai como cadastrada no DICT (minúsculas) e o
// retorno com nome acentuado (UTF-8) não desloca as posições.
func TestPixEVPMinusculaERetornoAcentuado(t *testing.T) {
	dia := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	cfg := Config{Banco: "341", NomeBanco: "Itaú", Empresa: "Indústria", CNPJ: "12345678000195", Convenio: "ABC",
		Agencia: "1234", Conta: "56789", ContaDV: "0", NSA: 1, Geracao: dia}
	evp := "a1b2c3d4-e5f6-4a7b-8c9d-0e1f2a3b4c5d"
	arq, err := Gerar(cfg, []Pagamento{{SeuNumero: "21", Meio: PIX, Data: dia, Valor: decimal.NewFromInt(10), Salario: true, Nome: "Beto", Documento: "11144477735", ChavePix: evp}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(arq, evp) {
		t.Fatal("a chave aleatória saiu alterada (o DICT diferencia maiúsculas)")
	}
	var a string
	for _, l := range strings.Split(arq, "\r\n") {
		if len(l) == 240 && l[7] == '3' && l[13] == 'A' {
			a = l
		}
	}
	// O banco devolve o nome com acento: 2 bytes por letra em UTF-8.
	l := a[:43] + "JOÃO DA CONCEIÇÃO" + strings.Repeat(" ", 13) + a[73:154] + "05012027" + "000000000001000" + a[177:230] + alfa("00", 10)
	oc, err := LerRetorno(l)
	if err != nil {
		t.Fatal(err)
	}
	if len(oc) != 1 || oc[0].SeuNumero != "21" || oc[0].Situacao != Pago || !oc[0].Valor.Equal(decimal.NewFromInt(10)) {
		t.Fatalf("retorno com acento: %+v", oc)
	}
}

// A empresa com CNPJ alfanumérico não gera o arquivo: o leiaute do banco ainda
// é numérico. O erro diz o porquê (antes saía "a empresa precisa de CNPJ").
func TestRemessaEmpresaComCNPJAlfanumerico(t *testing.T) {
	dia := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	cfg := Config{Banco: "341", CNPJ: "12.ABC.345/01DE-35", Agencia: "1", Conta: "2", NSA: 1, Geracao: dia}
	_, err := Gerar(cfg, []Pagamento{{SeuNumero: "1", Meio: Tributo, Data: dia, Valor: decimal.NewFromInt(1), CodigoBarras: "8" + strings.Repeat("3", 43)}})
	if err == nil || !strings.Contains(err.Error(), "letras") {
		t.Fatalf("erro = %v", err)
	}
}
