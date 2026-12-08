package supplier_uc

import (
	"context"
	"fmt"
	"strings"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
)

// GetPurchasingDefaults implements ports.SupplierPurchasingDefaultsProvider.
// It resolves the supplier-derived defaults used when creating a purchase order
// or an entry NF. The enterprise is always resolved from the authenticated tenant.
func (uc *SupplierUseCase) GetPurchasingDefaults(ctx context.Context, supplierCode, enterpriseCode int64) (*ports.SupplierPurchasingDefaults, error) {
	if uc.auth == nil {
		return nil, fmt.Errorf("serviço de autenticação não configurado")
	}
	authEnterprise, err := uc.auth.EnterpriseCode(ctx)
	if err != nil {
		return nil, err
	}
	enterpriseCode = authEnterprise
	s, err := uc.repo.GetSupplierByCode(ctx, supplierCode)
	if err != nil {
		return nil, err
	}

	out := &ports.SupplierPurchasingDefaults{
		SupplierCode:       s.Code,
		SupplierName:       s.Name,
		IsActive:           s.IsActive,
		PaymentConditionID: s.PaymentConditionID,
		FreightType:        string(s.FreightType),
		ICMSContributor:    string(s.ICMSContributor),
		StateRegistration:  s.StateRegistration,
	}

	// Fallback for payment condition: lowest-ranking "vencimento" carrying one.
	if out.PaymentConditionID == nil {
		dueDates, err := uc.repo.ListDueDates(ctx, s.ID)
		if err != nil {
			return nil, fmt.Errorf("lendo os vencimentos do fornecedor: %w", err)
		}
		best := int32(1 << 30)
		for _, d := range dueDates {
			if d.PaymentConditionID != nil && d.Ranking <= best {
				best = d.Ranking
				out.PaymentConditionID = d.PaymentConditionID
			}
		}
	}

	if out.PaymentConditionID != nil {
		if t, ok := uc.repo.(condicaoPorID); ok {
			code, achou, err := t.CodigoDaCondicao(ctx, *out.PaymentConditionID)
			if err != nil {
				return nil, err
			}
			if achou {
				out.PaymentConditionCode = &code
			}
		}
	}

	// Per-enterprise binding (pasta Empresas).
	if enterpriseCode != 0 {
		links, err := uc.repo.ListEnterprises(ctx, s.ID)
		if err != nil {
			return nil, fmt.Errorf("lendo o vínculo do fornecedor com a empresa: %w", err)
		}
		for _, l := range links {
			if l.EnterpriseCode == enterpriseCode && l.IsActive {
				out.FinancialAccount = l.FinancialAccount
				out.DefaultInvoiceTypeID = l.DefaultInvoiceTypeID
				out.PurchasePriceTableID = l.PurchasePriceTableID
				out.AppliesIPI = l.AppliesIPI
				if l.PurchasePriceTableID != nil && uc.TabelasDeCompra != nil {
					code, achou, err := uc.TabelasDeCompra.CodigoDaTabela(ctx, *l.PurchasePriceTableID)
					if err != nil {
						return nil, fmt.Errorf("lendo a tabela de preço de compra do fornecedor: %w", err)
					}
					if achou {
						out.PurchasePriceTableCode = &code
					}
				}
				break
			}
		}
	}

	return out, nil
}

// FindSupplierCodeByDocument implements ports.SupplierPurchasingDefaultsProvider.
// It normalises the document to digits and looks up a supplier. A missing match
// is reported as (0, false, nil) — callers treat it as best-effort.
func (uc *SupplierUseCase) FindSupplierCodeByDocument(ctx context.Context, document string) (int64, bool, error) {
	digits := onlyDigits(document)
	if digits == "" {
		return 0, false, nil
	}
	s, err := uc.repo.GetSupplierByDocument(ctx, digits)
	if err != nil || s == nil {
		return 0, false, nil
	}
	return s.Code, true, nil
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// condicaoPorID traduz o id da condição de pagamento no código, na empresa da sessão.
type condicaoPorID interface {
	CodigoDaCondicao(ctx context.Context, id int64) (code int64, achou bool, err error)
}
