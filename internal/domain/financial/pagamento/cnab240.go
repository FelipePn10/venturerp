// Package pagamento monta a remessa CNAB 240 de PAGAMENTO (FEBRABAN, "SISPAG"
// no Itaú, "Pagamento a Fornecedores" nos demais) e lê o retorno. A cobrança
// (boletos a receber) fica em infrastructure/cnab e domain/financial/retorno.
//
// Segmentos usados (posições 1-based do FEBRABAN 240, versão 10.x):
//
//	A: crédito em conta (forma 01), TED (41) e PIX (45); B leva o CPF/CNPJ do
//	   favorecido e, no PIX, a chave (15-17 forma de iniciação, 128-226 chave).
//	J: boleto (30 do próprio banco, 31 de outros), sempre com o J-52.
//	O: contas e tributos com código de barras (DARF/DCTFWeb, FGTS Digital, GPS).
//
// Cada banco tem desvios (versão do layout, convênio, câmara do PIX): o arquivo
// precisa ser homologado com o banco antes do primeiro uso real.
package pagamento

import (
	"bufio"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/pkg/validation"
	"github.com/shopspring/decimal"
)

// Meio de pagamento de um título.
type Meio string

const (
	CreditoEmConta Meio = "CREDITO_CONTA" // A, mesmo banco
	TED            Meio = "TED"           // A, outro banco
	PIX            Meio = "PIX"           // A + B com a chave
	Boleto         Meio = "BOLETO"        // J + J-52
	Tributo        Meio = "TRIBUTO"       // O
)

// Config: quem paga (a empresa) e a conta debitada.
type Config struct {
	Banco, NomeBanco, Empresa, CNPJ, Convenio string
	Agencia, AgenciaDV, Conta, ContaDV        string
	NSA                                       int
	Geracao                                   time.Time
}

// Pagamento é um título a pagar.
type Pagamento struct {
	SeuNumero string // o número que o retorno devolve (id do item da remessa)
	Meio      Meio
	Data      time.Time // data do pagamento
	Valor     decimal.Decimal
	Salario   bool // crédito de salário: lote de serviço 30

	// A/B (favorecido)
	Nome, Documento                           string // CPF (11) ou CNPJ (14)
	Banco, Agencia, AgenciaDV, Conta, ContaDV string
	ChavePix                                  string

	// J/O
	CodigoBarras string // 44 dígitos (use CodigoDeBarras para converter a linha digitável)
	Cedente      string
	Vencimento   time.Time
}

// MeioPelaConta escolhe o meio de um crédito em conta pelo banco do favorecido.
func MeioPelaConta(bancoEmpresa, bancoFavorecido string) Meio {
	if digitos(bancoEmpresa) == digitos(bancoFavorecido) {
		return CreditoEmConta
	}
	return TED
}

type chaveLote struct{ servico, forma string }

func (p Pagamento) lote(banco string) chaveLote {
	switch p.Meio {
	case CreditoEmConta, TED, PIX:
		s := "20"
		if p.Salario {
			s = "30"
		}
		return chaveLote{s, map[Meio]string{CreditoEmConta: "01", TED: "41", PIX: "45"}[p.Meio]}
	case Boleto:
		if strings.HasPrefix(p.CodigoBarras, digitos(banco)) {
			return chaveLote{"20", "30"}
		}
		return chaveLote{"20", "31"}
	default:
		return chaveLote{"22", "11"}
	}
}

// Validar confere o que o banco recusaria antes de gerar o arquivo.
func (p Pagamento) Validar() error {
	if !p.Valor.IsPositive() {
		return fmt.Errorf("valor do pagamento precisa ser positivo")
	}
	if p.Data.IsZero() {
		return fmt.Errorf("informe a data do pagamento")
	}
	switch p.Meio {
	case CreditoEmConta, TED, PIX:
		if validation.CNPJAlfanumerico(p.Documento) {
			return fmt.Errorf("%s", MsgCNPJAlfanumerico)
		}
		if d := digitos(p.Documento); len(d) != 11 && len(d) != 14 {
			return fmt.Errorf("favorecido sem CPF/CNPJ")
		}
		if strings.TrimSpace(p.Nome) == "" {
			return fmt.Errorf("favorecido sem nome")
		}
		if p.Meio == PIX {
			if strings.TrimSpace(p.ChavePix) == "" {
				return fmt.Errorf("PIX sem chave")
			}
		} else if digitos(p.Banco) == "" || digitos(p.Agencia) == "" || digitos(p.Conta) == "" {
			return fmt.Errorf("favorecido sem banco, agência ou conta")
		}
	case Boleto, Tributo:
		if len(p.CodigoBarras) != 44 {
			return fmt.Errorf("código de barras com %d dígitos: precisa de 44", len(p.CodigoBarras))
		}
		if (p.Meio == Tributo) != (p.CodigoBarras[0] == '8') {
			return fmt.Errorf("código de barras não é de %s", map[Meio]string{Boleto: "boleto", Tributo: "conta/tributo"}[p.Meio])
		}
	default:
		return fmt.Errorf("meio de pagamento desconhecido: %s", p.Meio)
	}
	return nil
}

// Gerar monta o arquivo (linhas de 240 com CRLF). Um lote por serviço e forma.
func Gerar(cfg Config, pags []Pagamento) (string, error) {
	if len(pags) == 0 {
		return "", fmt.Errorf("nenhum pagamento na remessa")
	}
	if validation.CNPJAlfanumerico(cfg.CNPJ) {
		return "", fmt.Errorf("o CNPJ da empresa tem letras (CNPJ alfanumérico) e o arquivo CNAB do banco ainda não aceita: pague pelo internet banking até o banco publicar o leiaute novo")
	}
	if len(digitos(cfg.CNPJ)) != 14 {
		return "", fmt.Errorf("a empresa precisa de CNPJ")
	}
	if digitos(cfg.Banco) == "" || digitos(cfg.Agencia) == "" || digitos(cfg.Conta) == "" {
		return "", fmt.Errorf("conta bancária sem banco, agência ou conta")
	}
	if cfg.NSA < 1 {
		return "", fmt.Errorf("número da remessa inválido")
	}
	for _, p := range pags {
		if err := p.Validar(); err != nil {
			return "", fmt.Errorf("%s: %w", p.SeuNumero, err)
		}
	}
	lotes := map[chaveLote][]Pagamento{}
	var ordem []chaveLote
	for _, p := range pags {
		k := p.lote(cfg.Banco)
		if _, ok := lotes[k]; !ok {
			ordem = append(ordem, k)
		}
		lotes[k] = append(lotes[k], p)
	}
	sort.SliceStable(ordem, func(i, j int) bool { return ordem[i].servico+ordem[i].forma < ordem[j].servico+ordem[j].forma })

	var b strings.Builder
	linhas := 0
	put := func(s string) {
		if len(s) != 240 {
			panic(fmt.Sprintf("registro com %d posições", len(s))) // erro de programação, não de dado
		}
		b.WriteString(s)
		b.WriteString("\r\n")
		linhas++
	}
	put(headerArquivo(cfg))
	for i, k := range ordem {
		n := i + 1
		put(headerLote(cfg, n, k))
		reg, total := 0, decimal.Zero
		for _, p := range lotes[k] {
			for _, d := range detalhes(cfg, n, p) {
				reg++
				put(d[:8] + num(strconv.Itoa(reg), 5) + d[13:])
			}
			total = total.Add(p.Valor)
		}
		put(trailerLote(cfg, n, reg+2, total))
	}
	put(trailerArquivo(cfg, len(ordem), linhas+1))
	return b.String(), nil
}

func controle(cfg Config, lote int, tipo byte) string {
	return num(cfg.Banco, 3) + num(strconv.Itoa(lote), 4) + string(tipo)
}

func contaEmpresa(cfg Config) string {
	return num(cfg.Agencia, 5) + alfa(cfg.AgenciaDV, 1) + num(cfg.Conta, 12) + alfa(cfg.ContaDV, 1) + " "
}

func headerArquivo(cfg Config) string {
	g := cfg.Geracao
	return controle(cfg, 0, '0') + alfa("", 9) + "2" + num(cfg.CNPJ, 14) + alfa(cfg.Convenio, 20) + contaEmpresa(cfg) +
		alfa(cfg.Empresa, 30) + alfa(cfg.NomeBanco, 30) + alfa("", 10) + "1" + g.Format("02012006") + g.Format("150405") +
		num(strconv.Itoa(cfg.NSA), 6) + "089" + "00000" + alfa("", 20) + alfa("", 20) + alfa("", 29)
}

func headerLote(cfg Config, lote int, k chaveLote) string {
	versao := "045"
	if k.servico == "22" {
		versao = "012"
	}
	return controle(cfg, lote, '1') + "C" + k.servico + k.forma + versao + " " + "2" + num(cfg.CNPJ, 14) + alfa(cfg.Convenio, 20) +
		contaEmpresa(cfg) + alfa(cfg.Empresa, 30) + alfa("", 40) + alfa("", 30) + num("", 5) + alfa("", 15) + alfa("", 20) +
		num("", 5) + alfa("", 3) + alfa("", 2) + "01" + alfa("", 6) + alfa("", 10)
}

// detalhes devolve os registros do pagamento com o nº do registro zerado (9-13):
// Remessa numera em sequência dentro do lote.
func detalhes(cfg Config, lote int, p Pagamento) []string {
	c := controle(cfg, lote, '3') + "00000"
	data := p.Data.Format("02012006")
	switch p.Meio {
	case Boleto:
		j := c + "J" + "0" + "00" + p.CodigoBarras + alfa(p.Cedente, 30) + dataOuZero(p.Vencimento) + valor(p.Valor, 15) +
			valor(decimal.Zero, 15) + valor(decimal.Zero, 15) + data + valor(p.Valor, 15) + num("", 15) +
			alfa(p.SeuNumero, 20) + alfa("", 20) + "09" + alfa("", 6) + alfa("", 10)
		tipoBenef, docBenef := inscricao(p.Documento)
		j52 := c + "J" + " " + "00" + "52" + "2" + num(cfg.CNPJ, 15) + alfa(cfg.Empresa, 40) +
			tipoBenef + num(docBenef, 15) + alfa(p.Cedente, 40) + "0" + num("", 15) + alfa("", 40) + alfa("", 53)
		return []string{j, j52}
	case Tributo:
		return []string{c + "O" + "0" + "00" + p.CodigoBarras + alfa(p.Cedente, 30) + dataOuZero(p.Vencimento) + data +
			valor(p.Valor, 15) + alfa(p.SeuNumero, 20) + alfa("", 20) + alfa("", 68) + alfa("", 10)}
	}
	camara := map[Meio]string{CreditoEmConta: "000", TED: "018", PIX: "009"}[p.Meio]
	banco, ag, agDV, conta, contaDV := p.Banco, p.Agencia, p.AgenciaDV, p.Conta, p.ContaDV
	if p.Meio == PIX {
		banco, ag, agDV, conta, contaDV = "", "", "", "", ""
	}
	finalidade := alfa("", 5)
	if p.Meio == TED {
		finalidade = "00010" // crédito em conta
		if p.Salario {
			finalidade = "00004" // pagamento de salários
		}
	}
	a := c + "A" + "0" + "00" + camara + num(banco, 3) + num(ag, 5) + alfa(agDV, 1) + num(conta, 12) + alfa(contaDV, 1) + " " +
		alfa(p.Nome, 30) + alfa(p.SeuNumero, 20) + data + "BRL" + num("", 15) + valor(p.Valor, 15) + alfa("", 20) +
		num("", 8) + num("", 15) + alfa("", 40) + alfa("", 2) + finalidade + alfa("", 2) + alfa("", 3) + "0" + alfa("", 10)
	tipo, doc := inscricao(p.Documento)
	var bb string
	if p.Meio == PIX {
		bb = c + "B" + alfa(FormaDeIniciacao(p.ChavePix), 3) + tipo + num(doc, 14) + alfa("", 35) + alfa("", 60) + chavePix(p.ChavePix, 99) + alfa("", 6) + alfa("", 8)
	} else {
		bb = c + "B" + alfa("", 3) + tipo + num(doc, 14) + alfa("", 30) + num("", 5) + alfa("", 15) + alfa("", 15) + alfa("", 20) +
			num("", 5) + alfa("", 3) + alfa("", 2) + data + valor(p.Valor, 15) + valor(decimal.Zero, 15) + valor(decimal.Zero, 15) +
			valor(decimal.Zero, 15) + valor(decimal.Zero, 15) + alfa("", 15) + "0" + num("", 6) + alfa("", 8)
	}
	return []string{a, bb}
}

func trailerLote(cfg Config, lote, registros int, total decimal.Decimal) string {
	return controle(cfg, lote, '5') + alfa("", 9) + num(strconv.Itoa(registros), 6) + valor(total, 18) + num("", 18) + num("", 6) +
		alfa("", 165) + alfa("", 10)
}

func trailerArquivo(cfg Config, lotes, registros int) string {
	return num(cfg.Banco, 3) + "9999" + "9" + alfa("", 9) + num(strconv.Itoa(lotes), 6) + num(strconv.Itoa(registros), 6) +
		num("", 6) + alfa("", 205)
}

// FormaDeIniciacao do PIX pela chave: 01 telefone, 02 e-mail, 03 CPF/CNPJ, 04 aleatória.
func FormaDeIniciacao(chave string) string {
	k := strings.TrimSpace(chave)
	d := digitos(k)
	switch {
	case strings.Contains(k, "@"):
		return "02"
	case len(k) == 36 && strings.Count(k, "-") == 4:
		return "04"
	case strings.HasPrefix(k, "+"):
		return "01"
	case (len(d) == 11 && cpfValido(d)) || len(d) == 14:
		return "03"
	default:
		return "01"
	}
}

func cpfValido(c string) bool {
	if len(c) != 11 || strings.Count(c, c[:1]) == 11 {
		return false
	}
	for _, n := range []int{9, 10} {
		s := 0
		for i := 0; i < n; i++ {
			s += int(c[i]-'0') * (n + 1 - i)
		}
		dv := s * 10 % 11 % 10
		if dv != int(c[n]-'0') {
			return false
		}
	}
	return true
}

func inscricao(doc string) (string, string) {
	d := digitos(doc)
	if len(d) == 11 {
		return "1", d
	}
	if len(d) == 14 {
		return "2", d
	}
	return "0", ""
}

// ─── Retorno ────────────────────────────────────────────────────────────────

// Situação de um pagamento no retorno.
const (
	Pago      = "PAGO"
	Agendado  = "AGENDADO"
	Rejeitado = "REJEITADO"
)

// Ocorrencia é um pagamento devolvido pelo banco.
type Ocorrencia struct {
	SeuNumero, Segmento, Situacao string
	Codigos                       []string
	Data                          time.Time
	Valor                         decimal.Decimal
	Linha                         int
}

// Motivo descreve os códigos de ocorrência.
func (o Ocorrencia) Motivo() string {
	var ms []string
	for _, c := range o.Codigos {
		if m, ok := motivos[c]; ok {
			ms = append(ms, c+" "+m)
		} else {
			ms = append(ms, c)
		}
	}
	return strings.Join(ms, "; ")
}

var motivos = map[string]string{
	"00": "pagamento efetuado", "BD": "pagamento agendado",
	"AE": "tipo/número de inscrição inválido", "AF": "convênio inválido", "AG": "agência/conta/DV da empresa inválido",
	"AK": "câmara de compensação inválida", "AL": "banco do favorecido inválido", "AM": "agência do favorecido inválida",
	"AN": "conta/DV do favorecido inválido", "AO": "nome do favorecido não informado", "AP": "data do pagamento inválida",
	"AR": "valor inválido", "AV": "data de vencimento inválida", "BG": "agência/conta impedida legalmente",
	"BH": "empresa não pagou salário", "CA": "código de barras: código do banco inválido", "CB": "código de barras: moeda inválida",
	"CC": "código de barras: DV geral inválido", "CD": "código de barras: valor inválido", "HA": "lote não aceito",
	"PA": "PIX: chave não cadastrada no DICT", "PJ": "PIX: chave inválida", "TA": "lote não aceito: totais divergentes",
	"ZI": "beneficiário divergente",
}

// LerRetorno devolve os pagamentos (segmentos A, J e O) do retorno do banco.
func LerRetorno(conteudo string) ([]Ocorrencia, error) {
	var out []Ocorrencia
	sc := bufio.NewScanner(strings.NewReader(conteudo))
	sc.Buffer(make([]byte, 0, 1024), 1<<20)
	n := 0
	for sc.Scan() {
		n++
		l := strings.TrimRight(sc.Text(), "\r\n")
		if strings.TrimSpace(l) == "" {
			continue
		}
		// Posição é caractere, não byte: o nome acentuado em UTF-8 vira um
		// caractere só e as colunas seguintes não andam.
		rs := []rune(l)
		if len(rs) < 240 {
			return nil, fmt.Errorf("linha %d tem %d posições: o CNAB 240 tem 240", n, len(rs))
		}
		for i, c := range rs {
			if c > 126 {
				rs[i] = '?'
			}
		}
		l = string(rs)
		if l[7] != '3' {
			continue
		}
		var seu, dt, vl, dtAlt, vlAlt string
		switch seg := l[13]; {
		case seg == 'A':
			seu, dt, vl, dtAlt, vlAlt = l[73:93], l[154:162], l[162:177], l[93:101], l[119:134]
		case seg == 'J' && l[17:19] != "52":
			seu, dt, vl = l[182:202], l[144:152], l[152:167]
		case seg == 'O':
			seu, dt, vl = l[122:142], l[99:107], l[107:122]
		default:
			continue
		}
		o := Ocorrencia{SeuNumero: strings.TrimSpace(seu), Segmento: string(l[13]), Linha: n}
		for i := 230; i < 240; i += 2 {
			if c := strings.TrimSpace(l[i : i+2]); c != "" {
				o.Codigos = append(o.Codigos, c)
			}
		}
		if strings.Trim(dt, "0 ") == "" {
			dt = dtAlt
		}
		if strings.Trim(vl, "0 ") == "" {
			vl = vlAlt
		}
		if d, err := time.Parse("02012006", dt); err == nil {
			o.Data = d
		}
		if v, err := strconv.ParseInt(strings.TrimSpace(vl), 10, 64); err == nil {
			o.Valor = decimal.New(v, -2)
		}
		switch {
		case contem(o.Codigos, "00"):
			o.Situacao = Pago
		case contem(o.Codigos, "BD") && len(o.Codigos) == 1:
			o.Situacao = Agendado
		default:
			o.Situacao = Rejeitado
		}
		if o.Situacao == Pago && (o.Data.IsZero() || !o.Valor.IsPositive()) {
			return nil, fmt.Errorf("linha %d: pagamento efetuado sem data ou valor", n)
		}
		out = append(out, o)
	}
	return out, sc.Err()
}

func contem(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// ─── Código de barras ───────────────────────────────────────────────────────

// CodigoDeBarras converte a linha digitável (47 do boleto, 48 de conta/tributo)
// ou o próprio código (44) para os 44 dígitos, conferindo o dígito geral.
func CodigoDeBarras(linha string) (string, error) {
	d := digitos(linha)
	var cb string
	switch len(d) {
	case 44:
		cb = d
	case 47:
		cb = d[0:4] + d[32:33] + d[33:47] + d[4:9] + d[10:20] + d[21:31]
	case 48:
		cb = d[0:11] + d[12:23] + d[24:35] + d[36:47]
	default:
		return "", fmt.Errorf("a linha digitável tem %d dígitos: boleto tem 47, conta/tributo 48", len(d))
	}
	if cb[0] == '8' {
		corpo := cb[:3] + cb[4:]
		var dv int
		if cb[2] == '6' || cb[2] == '7' {
			dv = mod10(corpo)
		} else {
			dv = mod11Arrecadacao(corpo)
		}
		if int(cb[3]-'0') != dv {
			return "", fmt.Errorf("dígito verificador do código de barras não confere: confira a linha digitável")
		}
		return cb, nil
	}
	if int(cb[4]-'0') != mod11Boleto(cb[:4]+cb[5:]) {
		return "", fmt.Errorf("dígito verificador do código de barras não confere: confira a linha digitável")
	}
	return cb, nil
}

// ValorDoCodigo é o valor impresso no código (zero quando o código não traz valor).
func ValorDoCodigo(cb string) decimal.Decimal {
	var s string
	switch {
	case len(cb) != 44:
		return decimal.Zero
	case cb[0] == '8' && (cb[2] == '6' || cb[2] == '8'):
		s = cb[4:15]
	case cb[0] != '8':
		s = cb[9:19]
	}
	v, _ := strconv.ParseInt(s, 10, 64)
	return decimal.New(v, -2)
}

func mod10(s string) int {
	soma, peso := 0, 2
	for i := len(s) - 1; i >= 0; i-- {
		p := int(s[i]-'0') * peso
		soma += p/10 + p%10
		peso = 3 - peso
	}
	return (10 - soma%10) % 10
}

func somaMod11(s string) int {
	soma, peso := 0, 2
	for i := len(s) - 1; i >= 0; i-- {
		soma += int(s[i]-'0') * peso
		if peso++; peso > 9 {
			peso = 2
		}
	}
	return soma % 11
}

func mod11Boleto(s string) int {
	dv := 11 - somaMod11(s)
	if dv == 0 || dv == 10 || dv == 11 {
		return 1
	}
	return dv
}

func mod11Arrecadacao(s string) int {
	switch r := somaMod11(s); r {
	case 0, 1:
		return 0
	case 10:
		return 1
	default:
		return 11 - r
	}
}

// ─── Formatação ─────────────────────────────────────────────────────────────

func digitos(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func num(s string, n int) string {
	d := digitos(s)
	if len(d) > n {
		d = d[len(d)-n:]
	}
	return strings.Repeat("0", n-len(d)) + d
}

var semAcento = strings.NewReplacer("Á", "A", "À", "A", "Â", "A", "Ã", "A", "É", "E", "Ê", "E", "Í", "I", "Ó", "O", "Ô", "O", "Õ", "O",
	"Ú", "U", "Ü", "U", "Ç", "C", "Ñ", "N")

// chavePix: a chave vai como está no DICT — a aleatória (EVP) e o e-mail
// diferenciam maiúsculas; só sai o que não é ASCII imprimível.
func chavePix(s string, n int) string {
	t := []rune(strings.TrimSpace(s))
	for i, r := range t {
		if r > 126 || r < 32 {
			t[i] = ' '
		}
	}
	if len(t) > n {
		t = t[:n]
	}
	return string(t) + strings.Repeat(" ", n-len(t))
}

func alfa(s string, n int) string {
	t := []rune(semAcento.Replace(strings.ToUpper(strings.TrimSpace(s))))
	for i, r := range t {
		if r > 126 || r < 32 {
			t[i] = ' '
		}
	}
	if len(t) > n {
		t = t[:n]
	}
	return string(t) + strings.Repeat(" ", n-len(t))
}

func valor(v decimal.Decimal, n int) string {
	return num(v.Round(2).Shift(2).StringFixed(0), n)
}

func dataOuZero(t time.Time) string {
	if t.IsZero() {
		return "00000000"
	}
	return t.Format("02012006")
}
