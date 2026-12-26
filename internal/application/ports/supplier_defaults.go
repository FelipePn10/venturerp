package ports

import (
	"context"
	"fmt"
	"strings"
)

// SupplierPurchasingDefaults carries the supplier-derived defaults consumed by
// the Purchase Order and Fiscal (NF entry) flows. It is the single source of
// truth for "what does this supplier default to" when a document is created.
type SupplierPurchasingDefaults struct {
	SupplierCode       int64  `json:"supplier_code"`
	SupplierName       string `json:"supplier_name"`
	IsActive           bool   `json:"is_active"`
	PaymentConditionID *int64 `json:"payment_condition_id,omitempty"`
	// PaymentConditionCode é o CÓDIGO da condição acima — o que o pedido de
	// compra guarda em payment_term_code. Usar o id como código levava o pedido
	// a outra condição, ou a nenhuma, fora da empresa 1 (QA-027).
	PaymentConditionCode *int64  `json:"payment_condition_code,omitempty"`
	FreightType          string  `json:"freight_type"`
	ICMSContributor      string  `json:"icms_contributor"`
	StateRegistration    *string `json:"state_registration,omitempty"`
	// Per-enterprise binding (pasta Empresas). Zero/nil when the supplier has no
	// link for the requested enterprise.
	FinancialAccount     *string `json:"financial_account,omitempty"`
	DefaultInvoiceTypeID *int64  `json:"default_invoice_type_id,omitempty"`
	PurchasePriceTableID *int64  `json:"purchase_price_table_id,omitempty"`
	// PurchasePriceTableCode é o CÓDIGO da tabela acima, que é o que o pedido
	// guarda e o que a busca de preço usa. O vínculo guarda o id: usar o id
	// como código levava o pedido a outra tabela, ou a nenhuma.
	PurchasePriceTableCode *int64 `json:"purchase_price_table_code,omitempty"`
	AppliesIPI             bool   `json:"applies_ipi"`
	// BloqueadoParaPedido: o fornecedor está bloqueado com abrangência PEDIDO
	// ou TUDO (VSUP0500). MotivoDoBloqueio é o motivo gravado no bloqueio.
	BloqueadoParaPedido bool   `json:"blocked_for_orders"`
	MotivoDoBloqueio    string `json:"block_reason,omitempty"`
	// BloqueadoParaRecebimento: abrangência RECEBIMENTO ou TUDO — a mesma
	// regra que impede aprovar a nota de entrada impede receber pelo pedido.
	BloqueadoParaRecebimento bool `json:"blocked_for_receiving"`
	// Classe do IQF na janela da empresa (VAVF0300) e o efeito dela nas compras:
	// AvisoIQF (classe B), ExigeAutorizacaoIQF (classe C, ou D com o bloqueio
	// desligado ou liberada por homologação) e BloqueadoPeloIQF (classe D com o
	// bloqueio ligado). Vazios quando o IQF não está configurado ou o
	// fornecedor está em avaliação.
	ClasseIQF           string   `json:"iqf_class,omitempty"`
	IQF                 *float64 `json:"iqf,omitempty"`
	AvisoIQF            string   `json:"iqf_warning,omitempty"`
	ExigeAutorizacaoIQF bool     `json:"iqf_requires_authorization,omitempty"`
	BloqueadoPeloIQF    bool     `json:"iqf_blocked,omitempty"`
}

// EfeitoIQF: a classe do IQF de um fornecedor e o que ela provoca nas compras.
type EfeitoIQF struct {
	Classe           string
	IQF              *float64
	Aviso            string
	ExigeAutorizacao bool
	BloqueiaPedido   bool
}

// ClasseIQFProvider calcula a classe do IQF do fornecedor na empresa da sessão.
type ClasseIQFProvider interface {
	EfeitoIQF(ctx context.Context, supplierCode int64) (EfeitoIQF, error)
}

// ImpedimentoParaReceber diz por que não se pode receber material deste
// fornecedor (inativo ou bloqueado para recebimento), ou "" quando pode. O
// bloqueio só de PEDIDO não impede receber o que já foi comprado.
func (d *SupplierPurchasingDefaults) ImpedimentoParaReceber() string {
	switch {
	case d == nil:
		return ""
	case !d.IsActive:
		return fmt.Sprintf("o fornecedor %d (%s) está inativo: reative-o em VSUP0500 para receber o pedido", d.SupplierCode, d.SupplierName)
	case d.BloqueadoParaRecebimento:
		motivo := strings.TrimSpace(d.MotivoDoBloqueio)
		if motivo == "" {
			motivo = "sem motivo informado"
		}
		return fmt.Sprintf("o fornecedor %d (%s) está bloqueado para recebimento (motivo: %s): desbloqueie-o em VSUP0500 para receber o pedido", d.SupplierCode, d.SupplierName, motivo)
	}
	return ""
}

// ImpedimentoParaCompra diz por que não se pode comprar deste fornecedor
// (inativo ou bloqueado para pedido), ou "" quando pode. É a regra única de
// pedido, cotação, geração por requisição/sugestão e OS de terceiro.
func (d *SupplierPurchasingDefaults) ImpedimentoParaCompra() string {
	switch {
	case d == nil:
		return ""
	case !d.IsActive:
		return fmt.Sprintf("o fornecedor %d (%s) está inativo; reative o cadastro ou escolha outro", d.SupplierCode, d.SupplierName)
	case d.BloqueadoParaPedido:
		motivo := strings.TrimSpace(d.MotivoDoBloqueio)
		if motivo == "" {
			motivo = "sem motivo informado"
		}
		return fmt.Sprintf("o fornecedor %d (%s) está bloqueado para compras (motivo: %s); desbloqueie na VSUP0500 ou escolha outro", d.SupplierCode, d.SupplierName, motivo)
	case d.BloqueadoPeloIQF:
		return fmt.Sprintf("o fornecedor %d (%s) está na classe D do IQF: novos pedidos bloqueados; para comprar, registre a homologação com justificativa na VAVF0300 ou escolha outro", d.SupplierCode, d.SupplierName)
	}
	return ""
}

// TabelaDeCompraPorID traduz o id da tabela de preço de compra no código dela,
// na empresa da sessão.
type TabelaDeCompraPorID interface {
	CodigoDaTabela(ctx context.Context, id int64) (code int64, achou bool, err error)
}

// SupplierPurchasingDefaultsProvider is the outbound port implemented by the
// supplier module and consumed by the purchase_order and fiscal use cases.
// Pass nil to disable the integration (behaviour without supplier defaults).
type SupplierPurchasingDefaultsProvider interface {
	// GetPurchasingDefaults resolves the defaults for a supplier within an
	// enterprise. enterpriseCode may be 0 when the caller has no enterprise
	// context (per-enterprise fields are then left empty).
	GetPurchasingDefaults(ctx context.Context, supplierCode, enterpriseCode int64) (*SupplierPurchasingDefaults, error)
	// FindSupplierCodeByDocument returns the supplier code matching a CNPJ/CPF
	// (digits only), and whether a match was found. Used to link an incoming
	// NF-e emitter to a registered supplier.
	FindSupplierCodeByDocument(ctx context.Context, document string) (int64, bool, error)
}
