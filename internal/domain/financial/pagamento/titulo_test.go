package pagamento

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestResolver(t *testing.T) {
	cb, _ := boletoValido("237", "10000000150075", "1090000000000123456789012")
	base := Titulo{Aprovado: true, Origem: "FOLHA", CPFCNPJ: "11144477735", Saldo: decimal.RequireFromString("1500.75")}
	casos := []struct {
		nome  string
		mudar func(*Titulo)
		meio  Meio
		falta string
	}{
		{"mesmo banco", func(x *Titulo) { x.Banco, x.Agencia, x.Conta = "341", "0450", "12345-6" }, CreditoEmConta, ""},
		{"outro banco", func(x *Titulo) { x.Banco, x.Agencia, x.Conta = "237", "2201", "7788-9" }, TED, ""},
		{"só PIX", func(x *Titulo) { x.ChavePix = "a@b.com" }, PIX, ""},
		{"sem nada", func(*Titulo) {}, "", "sem conta nem chave"},
		{"sem CPF", func(x *Titulo) { x.CPFCNPJ = ""; x.ChavePix = "a@b.com" }, "", "sem CPF"},
		{"não aprovado", func(x *Titulo) { x.Aprovado = false; x.ChavePix = "a@b.com" }, "", "não aprovado"},
		{"fornecedor sem código", func(x *Titulo) { x.Origem = "CONTAS_PAGAR" }, "", "linha digitável"},
		{"fornecedor com conta mas nenhuma principal", func(x *Titulo) { x.Origem, x.FornecedorTemConta = "CONTAS_PAGAR", true }, "", "principal"},
		{"fornecedor com conta", func(x *Titulo) {
			x.Origem, x.CPFCNPJ, x.Banco, x.Agencia, x.Conta = "CONTAS_PAGAR", "52454668000102", "237", "2201", "7788-9"
		}, TED, ""},
		{"fornecedor com PIX", func(x *Titulo) { x.Origem, x.CPFCNPJ, x.ChavePix = "CONTAS_PAGAR", "52454668000102", "pagar@aco.com" }, PIX, ""},
		// Dupla confirmação (VSUP0500): a conta incluída ou alterada não recebe
		// pagamento até outra pessoa confirmá-la — o boleto não usa a conta.
		{"fornecedor com conta aguardando confirmação", func(x *Titulo) {
			x.Origem, x.CPFCNPJ, x.Banco, x.Agencia, x.Conta = "CONTAS_PAGAR", "52454668000102", "237", "2201", "7788-9"
			x.ContaAguardandoConfirmacao = true
		}, "", "aguarda a confirmação"},
		{"fornecedor com PIX aguardando confirmação", func(x *Titulo) {
			x.Origem, x.CPFCNPJ, x.ChavePix, x.ContaAguardandoConfirmacao = "CONTAS_PAGAR", "52454668000102", "pagar@aco.com", true
		}, "", "aguarda a confirmação"},
		{"boleto com conta aguardando confirmação", func(x *Titulo) {
			x.Origem, x.CodigoBarras, x.ContaAguardandoConfirmacao = "CONTAS_PAGAR", cb, true
		}, Boleto, ""},
		// CNPJ alfanumérico (IN RFB 2.229/2024): o CNAB 240 dos bancos ainda é
		// numérico (FEBRABAN v11.0 só preliminar) — fora da remessa, com aviso.
		{"fornecedor com CNPJ alfanumérico", func(x *Titulo) {
			x.Origem, x.CPFCNPJ, x.ChavePix = "CONTAS_PAGAR", "12.ABC.345/01DE-35", "pagar@aco.com"
		}, "", "letras"},
		{"boleto de fornecedor com CNPJ alfanumérico", func(x *Titulo) { x.Origem, x.CPFCNPJ, x.CodigoBarras = "CONTAS_PAGAR", "12ABC34501DE35", cb }, "", "letras"},
		{"fornecedor com PIX sem documento", func(x *Titulo) { x.Origem, x.CPFCNPJ, x.ChavePix = "CONTAS_PAGAR", "", "pagar@aco.com" }, "", "sem CNPJ/CPF"},
		{"fornecedor com boleto e PIX", func(x *Titulo) { x.Origem, x.CodigoBarras, x.ChavePix = "CONTAS_PAGAR", cb, "pagar@aco.com" }, Boleto, ""},
		{"boleto", func(x *Titulo) { x.Origem = "CONTAS_PAGAR"; x.CodigoBarras = cb }, Boleto, ""},
		{"fornecedor bloqueado para pagamento", func(x *Titulo) {
			x.Origem, x.CPFCNPJ, x.ChavePix, x.FornecedorBloqueado = "CONTAS_PAGAR", "52454668000102", "pagar@aco.com", true
		}, "", "bloqueado"},
		{"fornecedor bloqueado com boleto", func(x *Titulo) { x.Origem, x.CodigoBarras, x.FornecedorBloqueado = "CONTAS_PAGAR", cb, true }, "", "bloqueado"},
		{"forma boleto sem linha digitável", func(x *Titulo) {
			x.Origem, x.CPFCNPJ, x.ChavePix, x.FormaPagamento = "CONTAS_PAGAR", "52454668000102", "pagar@aco.com", "BOLETO"
		}, "", "linha digitável"},
		{"forma boleto (padrão da nota) de fornecedor que recebe por PIX", func(x *Titulo) {
			x.Origem, x.CPFCNPJ, x.ChavePix, x.FormaPagamento, x.FormaPadraoFornecedor = "CONTAS_PAGAR", "52454668000102", "pagar@aco.com", "BOLETO", "PIX"
		}, PIX, ""},
		{"forma boleto de fornecedor que recebe por transferência", func(x *Titulo) {
			x.Origem, x.CPFCNPJ, x.Banco, x.Agencia, x.Conta, x.FormaPagamento, x.FormaPadraoFornecedor = "CONTAS_PAGAR", "52454668000102", "237", "2201", "7788-9", "BOLETO", "TRANSFERENCIA"
		}, TED, ""},
		{"boleto com outro valor", func(x *Titulo) { x.CodigoBarras = cb; x.Saldo = decimal.NewFromInt(10) }, Boleto, "difere"},
	}
	for _, c := range casos {
		x := base
		c.mudar(&x)
		x.Resolver("341")
		if x.Meio != c.meio || (c.falta == "") != (x.Problema == "") || !strings.Contains(x.Problema, c.falta) {
			t.Errorf("%s: meio %q problema %q", c.nome, x.Meio, x.Problema)
		}
	}
	x := base
	x.Banco, x.Agencia, x.Conta = "341", "0450", "12345-6"
	x.Resolver("341")
	p := x.Pagamento("9", x.Vencimento)
	if p.Conta != "12345" || p.ContaDV != "6" || p.Agencia != "0450" || p.AgenciaDV != "" || !p.Salario {
		t.Fatalf("pagamento: %+v", p)
	}
}
