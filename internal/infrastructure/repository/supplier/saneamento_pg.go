package supplier

import (
	"context"

	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// ListSaneamento lê, de cada fornecedor ativo da empresa, o que a pendência do
// cadastro confere (endereço, e-mail, conta, IE, Receita, documentos).
func (r *SupplierRepositorySQLC) ListSaneamento(ctx context.Context, code int64) ([]entity.SaneamentoFornecedor, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT s.id, s.code, s.name, s.document_type, s.document_number, s.state_registration, s.icms_contributor,
		       COALESCE(t.kind, 'NORMAL'),
		       EXISTS (SELECT 1 FROM supplier_addresses a WHERE a.supplier_id = s.id),
		       EXISTS (SELECT 1 FROM supplier_emails e WHERE e.supplier_id = s.id AND e.is_active AND btrim(e.email) <> '')
		         OR EXISTS (SELECT 1 FROM supplier_contacts c JOIN supplier_contact_emails ce ON ce.contact_id = c.id
		                     WHERE c.supplier_id = s.id AND c.is_active AND btrim(ce.value) <> ''),
		       COALESCE(s.default_payment_method, ''),
		       EXISTS (SELECT 1 FROM supplier_bank_accounts b WHERE b.supplier_id = s.id AND b.enterprise_id = s.enterprise_id AND b.is_active),
		       s.registration_status, s.registration_checked_at, s.blocked
		  FROM suppliers s
		  LEFT JOIN supplier_types t ON t.id = s.supplier_type_id AND t.enterprise_id = s.enterprise_id
		 WHERE s.enterprise_id = $1 AND s.is_active AND ($2::bigint = 0 OR s.code = $2)
		 ORDER BY s.code`, empresa, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entity.SaneamentoFornecedor{}
	porID := map[int64]int{}
	for rows.Next() {
		var f entity.SaneamentoFornecedor
		var id int64
		var tipoDoc, icms, kind, forma string
		if err := rows.Scan(&id, &f.Code, &f.Name, &tipoDoc, &f.DocumentNumber, &f.StateRegistration, &icms, &kind,
			&f.TemEndereco, &f.TemEmail, &forma, &f.TemContaPagamento, &f.RegistrationStatus, &f.RegistrationCheckedAt, &f.Blocked); err != nil {
			return nil, err
		}
		f.DocumentType, f.ICMSContributor, f.TypeKind = entity.DocumentType(tipoDoc), entity.ICMSContributor(icms), entity.SupplierKind(kind)
		f.DefaultPaymentMethod = entity.PaymentMethod(forma)
		porID[id] = len(out)
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	docs, err := r.pool.Query(ctx, `
		SELECT d.supplier_id, d.id, d.doc_type, d.valid_until
		  FROM supplier_documents d
		 WHERE d.enterprise_id = $1 AND d.is_active AND d.valid_until IS NOT NULL
		   AND ($2::bigint = 0 OR d.supplier_id IN (SELECT id FROM suppliers WHERE enterprise_id = $1 AND code = $2))`, empresa, code)
	if err != nil {
		return nil, err
	}
	defer docs.Close()
	for docs.Next() {
		var supplierID int64
		var d entity.DocumentoValidade
		if err := docs.Scan(&supplierID, &d.ID, &d.Tipo, &d.ValidUntil); err != nil {
			return nil, err
		}
		if i, ok := porID[supplierID]; ok {
			out[i].Documentos = append(out[i].Documentos, d)
		}
	}
	return out, docs.Err()
}
