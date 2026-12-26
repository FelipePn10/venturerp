package pagamento

import (
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/pkg/validation"
	"github.com/shopspring/decimal"
)

// Titulo é um título do contas a pagar candidato à remessa, com o que se sabe
// do favorecido. Resolver decide o meio de pagamento ou diz o que falta.
type Titulo struct {
	ContaPagarID int64           `json:"conta_pagar_id"`
	Documento    string          `json:"document"`
	Vencimento   time.Time       `json:"due_date"`
	Saldo        decimal.Decimal `json:"amount"`
	Aprovado     bool            `json:"approved"`
	Origem       string          `json:"origin"` // FOLHA (líquido de funcionário) ou CONTAS_PAGAR
	Favorecido   string          `json:"payee"`
	CPFCNPJ      string          `json:"payee_document,omitempty"`
	Banco        string          `json:"bank,omitempty"`
	Agencia      string          `json:"agency,omitempty"`
	Conta        string          `json:"account,omitempty"`
	ChavePix     string          `json:"pix_key,omitempty"`
	CodigoBarras string          `json:"barcode,omitempty"`
	// FornecedorBloqueado: bloqueio do fornecedor que alcança o pagamento
	// (abrangência TUDO ou PAGAMENTO).
	FornecedorBloqueado bool `json:"supplier_blocked,omitempty"`
	// FormaPagamento do título (BOLETO, PIX, TRANSFERENCIA…), como lançado.
	FormaPagamento string `json:"payment_method,omitempty"`
	// FormaPadraoFornecedor: como o fornecedor declara receber (VSUP0500).
	FormaPadraoFornecedor string `json:"supplier_payment_method,omitempty"`
	// FornecedorTemConta: há conta/PIX ativa no cadastro, mas nenhuma é a principal.
	FornecedorTemConta bool `json:"supplier_has_account,omitempty"`
	// ContaAguardandoConfirmacao: a conta/PIX principal do fornecedor foi
	// incluída ou alterada e outra pessoa ainda não a confirmou (dupla
	// confirmação da VSUP0500). Sem ela, quem altera o cadastro desviaria o
	// pagamento sozinho.
	ContaAguardandoConfirmacao bool            `json:"supplier_account_unconfirmed,omitempty"`
	Meio                       Meio            `json:"method,omitempty"`
	Problema                   string          `json:"problem,omitempty"`
	ValorCodigo                decimal.Decimal `json:"barcode_amount"`
}

// Resolver escolhe o meio: código de barras (boleto/tributo) primeiro; senão a
// conta do favorecido (funcionário ou fornecedor) (crédito em conta no mesmo banco, TED em outro) e, sem
// conta, a chave PIX. Sem nada disso, Problema diz o que falta.
func (t *Titulo) Resolver(bancoEmpresa string) {
	t.Meio, t.Problema = "", ""
	t.ValorCodigo = decimal.Zero
	switch {
	case !t.Aprovado:
		t.Problema = "título não aprovado"
	case t.Origem != "FOLHA" && t.FornecedorBloqueado:
		t.Problema = "fornecedor bloqueado para pagamento (VSUP0500)"
	case validation.CNPJAlfanumerico(t.CPFCNPJ):
		t.Problema = MsgCNPJAlfanumerico
	case t.CodigoBarras != "":
		t.Meio = Boleto
		if t.CodigoBarras[0] == '8' {
			t.Meio = Tributo
		}
		t.ValorCodigo = ValorDoCodigo(t.CodigoBarras)
		if t.ValorCodigo.IsPositive() && !t.ValorCodigo.Equal(t.Saldo) {
			t.Problema = "o valor do código de barras (" + t.ValorCodigo.StringFixed(2) + ") difere do saldo do título"
		}
	case t.Origem != "FOLHA":
		t.resolverFornecedor(bancoEmpresa)
	case len(digitos(t.CPFCNPJ)) != 11:
		t.Problema = "funcionário sem CPF no cadastro"
	case t.temConta():
		t.Meio = MeioPelaConta(bancoEmpresa, t.Banco)
	case strings.TrimSpace(t.ChavePix) != "":
		t.Meio = PIX
	default:
		t.Problema = "funcionário sem conta nem chave PIX no cadastro"
	}
}

func (t *Titulo) temConta() bool {
	return digitos(t.Banco) != "" && digitos(t.Agencia) != "" && digitos(t.Conta) != ""
}

// resolverFornecedor: título de fornecedor sem boleto é pago na conta ou na
// chave PIX padrão do cadastro do fornecedor (VSUP0500).
func (t *Titulo) resolverFornecedor(bancoEmpresa string) {
	temPix := strings.TrimSpace(t.ChavePix) != ""
	switch d := len(digitos(t.CPFCNPJ)); {
	case strings.EqualFold(strings.TrimSpace(t.FormaPagamento), "BOLETO") && !recebePelaConta(t.FormaPadraoFornecedor):
		// Lançado para boleto, de fornecedor que não declara receber por PIX ou
		// transferência: o boleto pode ter sido cedido (factoring) — pagar na conta
		// dele deixaria a dívida com quem detém o boleto. (A nota importada lança
		// toda duplicata como BOLETO; quem declara PIX/transferência é pago nela.)
		t.Problema = "título a pagar por boleto: informe a linha digitável"
	case !t.temConta() && !temPix && t.FornecedorTemConta:
		t.Problema = "informe a linha digitável do boleto ou da guia, ou marque uma conta/PIX do fornecedor como principal (VSUP0500, aba Financeiro)"
	case !t.temConta() && !temPix:
		t.Problema = "informe a linha digitável do boleto ou da guia, ou cadastre a conta/PIX do fornecedor"
	case d != 11 && d != 14:
		t.Problema = "fornecedor sem CNPJ/CPF no cadastro"
	case t.ContaAguardandoConfirmacao:
		t.Problema = MsgContaAguardandoConfirmacao
	case t.temConta():
		t.Meio = MeioPelaConta(bancoEmpresa, t.Banco)
	default:
		t.Meio = PIX
	}
}

// MsgContaAguardandoConfirmacao: a conta bancária/PIX principal foi incluída
// ou alterada e espera a confirmação de outra pessoa.
const MsgContaAguardandoConfirmacao = "a conta bancária/PIX do fornecedor foi incluída ou alterada e aguarda a confirmação de outra pessoa (VSUP0500, aba Financeiro)"

// MsgCNPJAlfanumerico: o CNAB 240 publicado pelos bancos ainda é numérico (a
// FEBRABAN só tem a v11.0 preliminar com CNPJ alfanumérico — IN RFB 2.229/2024).
// O título fica fora do arquivo, com o caminho para pagar.
const MsgCNPJAlfanumerico = "o CNPJ do favorecido tem letras (CNPJ alfanumérico) e o arquivo de pagamento do banco ainda não aceita: pague fora da remessa (PIX ou internet banking)"

// Pagamento monta o registro da remessa (seu número = id do item).
func (t Titulo) Pagamento(seuNumero string, data time.Time) Pagamento {
	p := Pagamento{SeuNumero: seuNumero, Meio: t.Meio, Data: data, Valor: t.Saldo, Salario: t.Origem == "FOLHA",
		Nome: t.Favorecido, Documento: t.CPFCNPJ, ChavePix: t.ChavePix, CodigoBarras: t.CodigoBarras,
		Cedente: t.Favorecido, Vencimento: t.Vencimento}
	if t.Meio == CreditoEmConta || t.Meio == TED {
		p.Banco = t.Banco
		p.Agencia, p.AgenciaDV = SepararDV(t.Agencia)
		p.Conta, p.ContaDV = SepararDV(t.Conta)
	}
	return p
}

// SepararDV: "12345-6" → ("12345", "6"); sem traço, sem DV.
func SepararDV(s string) (string, string) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexAny(s, "-"); i > 0 {
		return digitos(s[:i]), strings.ToUpper(strings.TrimSpace(s[i+1:]))
	}
	return digitos(s), ""
}

// recebePelaConta: o fornecedor declara receber por PIX ou transferência.
func recebePelaConta(forma string) bool {
	f := strings.ToUpper(strings.TrimSpace(forma))
	return f == "PIX" || f == "TRANSFERENCIA"
}
