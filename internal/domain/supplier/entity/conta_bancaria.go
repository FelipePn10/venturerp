package entity

import (
	"regexp"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/FelipePn10/panossoerp/internal/pkg/validation"
	"github.com/google/uuid"
)

// TaxRegime é o regime tributário do fornecedor — o mesmo domínio do cliente.
// O optante do Simples (e o MEI) é dispensado da retenção de PIS/COFINS/CSLL
// na fonte (Lei 10.833/2003, art. 30). Vazio = ainda não informado.
type TaxRegime string

const (
	RegimeSimples TaxRegime = "SIMPLES"
	RegimeMEI     TaxRegime = "MEI"
	RegimeNormal  TaxRegime = "NORMAL"
)

func (r TaxRegime) IsValid() bool {
	switch r {
	case "", RegimeSimples, RegimeMEI, RegimeNormal:
		return true
	}
	return false
}

// PaymentMethod é a forma de pagamento padrão do fornecedor: o título da nota
// de entrada que chega sem forma herda esta. Vazio = não informada.
type PaymentMethod string

func (m PaymentMethod) IsValid() bool {
	switch m {
	case "", "BOLETO", "PIX", "TRANSFERENCIA", "DINHEIRO", "CARTAO", "DEBITO_AUTOMATICO":
		return true
	}
	return false
}

// BlockScope diz o que o bloqueio do fornecedor impede.
type BlockScope string

const (
	BloqueiaPedido      BlockScope = "PEDIDO"
	BloqueiaRecebimento BlockScope = "RECEBIMENTO"
	BloqueiaPagamento   BlockScope = "PAGAMENTO"
	BloqueiaTudo        BlockScope = "TUDO"
)

func (s BlockScope) IsValid() bool {
	switch s {
	case BloqueiaPedido, BloqueiaRecebimento, BloqueiaPagamento, BloqueiaTudo:
		return true
	}
	return false
}

// BloqueadoParaRecebimento diz se o bloqueio impede receber material do
// fornecedor (pelo pedido ou pela nota): abrangência RECEBIMENTO ou TUDO;
// vazia é cadastro anterior à abrangência e vale TUDO.
func (s *Supplier) BloqueadoParaRecebimento() bool {
	if !s.Blocked {
		return false
	}
	switch s.BlockScope {
	case BloqueiaPedido, BloqueiaPagamento:
		return false
	}
	return true
}

// BloqueadoParaPedido diz se o bloqueio impede comprar do fornecedor: pedido,
// cotação, geração de pedido por requisição/sugestão e liberação de OS de
// terceiro. Abrangência vazia é cadastro anterior à abrangência: vale TUDO.
func (s *Supplier) BloqueadoParaPedido() bool {
	if !s.Blocked {
		return false
	}
	switch s.BlockScope {
	case BloqueiaRecebimento, BloqueiaPagamento:
		return false
	}
	return true
}

// SupplierBankAccount é uma conta ou chave PIX para pagar o fornecedor. A
// remessa de pagamento ao banco usa a padrão.
type SupplierBankAccount struct {
	ID             int64
	SupplierID     int64
	BankCode       *string
	Agency         *string
	AgencyDigit    *string
	Account        *string
	AccountDigit   *string
	AccountType    *string
	HolderName     *string
	HolderDocument *string
	PixKeyType     *string
	PixKey         *string
	IsDefault      bool
	IsActive       bool
	CreatedAt      time.Time
	CreatedBy      *uuid.UUID
	// Dupla confirmação: quem incluiu ou alterou por último e quem confirmou
	// (outra pessoa). Sem confirmação, a remessa não paga na conta.
	AlteradaPor   *uuid.UUID
	AlteradaEm    *time.Time
	ConfirmadaEm  *time.Time
	ConfirmadaPor *uuid.UUID
}

// AguardandoConfirmacao: incluída ou alterada e ainda não confirmada.
func (c *SupplierBankAccount) AguardandoConfirmacao() bool { return c.ConfirmadaEm == nil }

type SupplierBankAccountInput struct {
	BankCode, Agency, AgencyDigit, Account, AccountDigit, AccountType *string
	HolderName, HolderDocument                                        *string
	PixKeyType, PixKey                                                *string
	IsDefault                                                         bool
}

var (
	reBanco     = regexp.MustCompile(`^\d{3}$`)
	reTelefone  = regexp.MustCompile(`^\+55\d{10,11}$`)
	reAleatoria = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

func vazio(s *string) bool { return s == nil || strings.TrimSpace(*s) == "" }

func limpo(s *string) *string {
	if vazio(s) {
		return nil
	}
	v := strings.TrimSpace(*s)
	return &v
}

// NewSupplierBankAccount confere a conta ou a chave PIX. Precisa de uma das
// duas: conta (banco de 3 dígitos, agência e número) ou chave PIX conforme o
// tipo.
func NewSupplierBankAccount(in SupplierBankAccountInput) (*SupplierBankAccount, error) {
	c := &SupplierBankAccount{
		BankCode: limpo(in.BankCode), Agency: limpo(in.Agency), AgencyDigit: limpo(in.AgencyDigit),
		Account: limpo(in.Account), AccountDigit: limpo(in.AccountDigit), AccountType: limpo(in.AccountType),
		HolderName: limpo(in.HolderName), HolderDocument: limpo(in.HolderDocument),
		PixKeyType: limpo(in.PixKeyType), PixKey: limpo(in.PixKey),
		IsDefault: in.IsDefault, IsActive: true,
	}
	temConta := c.BankCode != nil || c.Agency != nil || c.Account != nil
	temPix := c.PixKey != nil || c.PixKeyType != nil
	if !temConta && !temPix {
		return nil, domainerr.NewValidation("informe a conta ou a chave PIX do fornecedor")
	}
	if temConta {
		switch {
		case c.BankCode == nil || !reBanco.MatchString(*c.BankCode):
			return nil, domainerr.NewValidation("o código do banco tem 3 dígitos (ex.: 001, 341)")
		case c.Agency == nil:
			return nil, domainerr.NewValidation("informe a agência da conta")
		case c.Account == nil:
			return nil, domainerr.NewValidation("informe o número da conta")
		}
		if c.AccountType != nil {
			switch *c.AccountType {
			case "CORRENTE", "POUPANCA", "PAGAMENTO":
			default:
				return nil, domainerr.NewValidation("tipo de conta inválido: use corrente, poupança ou pagamento")
			}
		}
	}
	if temPix {
		if c.PixKeyType == nil {
			return nil, domainerr.NewValidation("informe o tipo da chave PIX")
		}
		if c.PixKey == nil {
			return nil, domainerr.NewValidation("informe a chave PIX")
		}
		chave := *c.PixKey
		switch *c.PixKeyType {
		case "CNPJ":
			chave = NormalizarDocumento(DocumentCNPJ, chave)
			if !validation.ValidateCNPJ(chave) {
				return nil, domainerr.NewValidation("a chave PIX não é um CNPJ válido")
			}
		case "CPF":
			chave = NormalizarDocumento(DocumentCPF, chave)
			if !validation.ValidateCPF(chave) {
				return nil, domainerr.NewValidation("a chave PIX não é um CPF válido")
			}
		case "EMAIL":
			if !strings.Contains(chave, "@") || strings.ContainsAny(chave, " ") {
				return nil, domainerr.NewValidation("a chave PIX não é um e-mail válido")
			}
			chave = strings.ToLower(chave)
		case "TELEFONE":
			if !reTelefone.MatchString(chave) {
				return nil, domainerr.NewValidation("a chave PIX de telefone vai no formato +55 com DDD (ex.: +5554999998888)")
			}
		case "ALEATORIA":
			if !reAleatoria.MatchString(chave) {
				return nil, domainerr.NewValidation("a chave PIX aleatória tem o formato 123e4567-e89b-12d3-a456-426614174000")
			}
			chave = strings.ToLower(chave)
		default:
			return nil, domainerr.NewValidation("tipo da chave PIX inválido: use CNPJ, CPF, e-mail, telefone ou aleatória")
		}
		c.PixKey = &chave
	}
	// Titular (conta de outra pessoa ou empresa): a remessa paga em nome dele,
	// então nome e CPF/CNPJ vão juntos e o documento tem de ser válido — senão o
	// banco devolve o pagamento por titularidade divergente.
	if (c.HolderName == nil) != (c.HolderDocument == nil) {
		return nil, domainerr.NewValidation("informe o nome e o CPF/CNPJ do titular da conta, ou deixe os dois em branco")
	}
	if c.HolderDocument != nil {
		doc := NormalizarDocumento(DocumentCPF, *c.HolderDocument)
		if !validation.ValidateCNPJOrCPF(doc) {
			return nil, domainerr.NewValidation("o CPF/CNPJ do titular da conta não é válido")
		}
		c.HolderDocument = &doc
	}
	return c, nil
}
