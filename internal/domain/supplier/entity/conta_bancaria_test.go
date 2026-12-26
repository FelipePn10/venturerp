package entity

import (
	"strings"
	"testing"
)

func strp(s string) *string { return &s }

func TestNewSupplierBankAccount(t *testing.T) {
	casos := []struct {
		nome    string
		in      SupplierBankAccountInput
		erroTem string // vazio = deve aceitar
	}{
		{"só PIX e-mail", SupplierBankAccountInput{PixKeyType: strp("EMAIL"), PixKey: strp("financeiro@aco.com.br")}, ""},
		{"titular só com nome", SupplierBankAccountInput{PixKeyType: strp("EMAIL"), PixKey: strp("f@a.com"), HolderName: strp("Factoring X")}, "titular"},
		{"titular só com documento", SupplierBankAccountInput{PixKeyType: strp("EMAIL"), PixKey: strp("f@a.com"), HolderDocument: strp("11444777000161")}, "titular"},
		{"titular com CNPJ de dígito errado", SupplierBankAccountInput{PixKeyType: strp("EMAIL"), PixKey: strp("f@a.com"), HolderName: strp("Factoring X"), HolderDocument: strp("11.444.777/0001-62")}, "titular"},
		{"titular completo", SupplierBankAccountInput{PixKeyType: strp("EMAIL"), PixKey: strp("f@a.com"), HolderName: strp("Factoring X"), HolderDocument: strp("11.444.777/0001-61")}, ""},
		{"titular pessoa física", SupplierBankAccountInput{PixKeyType: strp("EMAIL"), PixKey: strp("f@a.com"), HolderName: strp("João"), HolderDocument: strp("529.982.247-25")}, ""},
		{"PIX e-mail sem arroba", SupplierBankAccountInput{PixKeyType: strp("EMAIL"), PixKey: strp("financeiro.aco.com.br")}, "e-mail"},
		{"PIX CNPJ com dígito errado", SupplierBankAccountInput{PixKeyType: strp("CNPJ"), PixKey: strp("52.454.668/0001-03")}, "CNPJ"},
		{"PIX CNPJ válido com máscara", SupplierBankAccountInput{PixKeyType: strp("CNPJ"), PixKey: strp("52.454.668/0001-02")}, ""},
		{"PIX CPF inválido", SupplierBankAccountInput{PixKeyType: strp("CPF"), PixKey: strp("111.111.111-11")}, "CPF"},
		{"PIX telefone", SupplierBankAccountInput{PixKeyType: strp("TELEFONE"), PixKey: strp("+5554999998888")}, ""},
		{"PIX telefone sem +55", SupplierBankAccountInput{PixKeyType: strp("TELEFONE"), PixKey: strp("54999998888")}, "telefone"},
		{"PIX aleatória", SupplierBankAccountInput{PixKeyType: strp("ALEATORIA"), PixKey: strp("123e4567-e89b-12d3-a456-426614174000")}, ""},
		{"PIX aleatória inválida", SupplierBankAccountInput{PixKeyType: strp("ALEATORIA"), PixKey: strp("abc")}, "aleatória"},
		{"PIX sem tipo", SupplierBankAccountInput{PixKey: strp("x@y.com")}, "tipo da chave"},
		{"conta completa", SupplierBankAccountInput{BankCode: strp("001"), Agency: strp("1234"), Account: strp("56789"), AccountType: strp("CORRENTE")}, ""},
		{"conta sem agência", SupplierBankAccountInput{BankCode: strp("001"), Account: strp("56789")}, "agência"},
		{"banco com 2 dígitos", SupplierBankAccountInput{BankCode: strp("01"), Agency: strp("1234"), Account: strp("56789")}, "banco"},
		{"nem conta nem PIX", SupplierBankAccountInput{}, "conta ou a chave PIX"},
		{"tipo de conta inválido", SupplierBankAccountInput{BankCode: strp("001"), Agency: strp("1"), Account: strp("2"), AccountType: strp("SALARIO")}, "tipo de conta"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			conta, err := NewSupplierBankAccount(c.in)
			if c.erroTem == "" {
				if err != nil || conta == nil {
					t.Fatalf("deveria aceitar: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.erroTem) {
				t.Fatalf("erro = %v, quer conter %q", err, c.erroTem)
			}
		})
	}
}

// A chave PIX de CNPJ/CPF é gravada só com os dígitos (é o formato do banco).
func TestNewSupplierBankAccountNormalizaChave(t *testing.T) {
	conta, err := NewSupplierBankAccount(SupplierBankAccountInput{PixKeyType: strp("CNPJ"), PixKey: strp("52.454.668/0001-02")})
	if err != nil {
		t.Fatal(err)
	}
	if *conta.PixKey != "52454668000102" {
		t.Fatalf("chave gravada %q", *conta.PixKey)
	}
}

func TestDominiosDoCadastro(t *testing.T) {
	for _, v := range []string{"SIMPLES", "MEI", "NORMAL", ""} {
		if !TaxRegime(v).IsValid() {
			t.Errorf("regime %q deveria valer", v)
		}
	}
	if TaxRegime("LUCRO_REAL").IsValid() {
		t.Error("regime LUCRO_REAL não existe (é NORMAL)")
	}
	for _, v := range []string{"BOLETO", "PIX", "TRANSFERENCIA", "DINHEIRO", "CARTAO", "DEBITO_AUTOMATICO", ""} {
		if !PaymentMethod(v).IsValid() {
			t.Errorf("forma %q deveria valer", v)
		}
	}
	if PaymentMethod("CHEQUE").IsValid() {
		t.Error("forma CHEQUE não é aceita")
	}
	for _, v := range []string{"PEDIDO", "RECEBIMENTO", "PAGAMENTO", "TUDO"} {
		if !BlockScope(v).IsValid() {
			t.Errorf("escopo %q deveria valer", v)
		}
	}
	if BlockScope("").IsValid() || BlockScope("COTACAO").IsValid() {
		t.Error("escopo vazio/COTACAO não vale")
	}
}

func TestTitularGravadoSoComDigitos(t *testing.T) {
	c, err := NewSupplierBankAccount(SupplierBankAccountInput{PixKeyType: strp("EMAIL"), PixKey: strp("f@a.com"),
		HolderName: strp("Factoring X"), HolderDocument: strp("11.444.777/0001-61")})
	if err != nil || c.HolderDocument == nil || *c.HolderDocument != "11444777000161" {
		t.Fatalf("titular = %v (%v)", c, err)
	}
}

// O bloqueio só impede o que a abrangência diz: bloqueado para PAGAMENTO
// continua recebendo pedido; TUDO impede tudo.
func TestBloqueioImpedePedido(t *testing.T) {
	for _, caso := range []struct {
		bloqueado bool
		escopo    BlockScope
		impede    bool
	}{
		{false, BloqueiaTudo, false},
		{true, BloqueiaTudo, true},
		{true, BloqueiaPedido, true},
		{true, BloqueiaRecebimento, false},
		{true, BloqueiaPagamento, false},
		{true, "", true}, // cadastro antigo sem abrangência = TUDO
	} {
		s := Supplier{Blocked: caso.bloqueado, BlockScope: caso.escopo}
		if got := s.BloqueadoParaPedido(); got != caso.impede {
			t.Errorf("bloqueado=%v escopo=%q: BloqueadoParaPedido=%v, esperava %v", caso.bloqueado, caso.escopo, got, caso.impede)
		}
	}
}
