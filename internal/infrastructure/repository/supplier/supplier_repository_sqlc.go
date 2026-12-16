package supplier

import (
	"context"
	"errors"
	"fmt"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	domainrepo "github.com/FelipePn10/panossoerp/internal/domain/supplier/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/pgutil"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/database/sqlc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type SupplierRepositorySQLC struct {
	q    *sqlc.Queries
	pool *pgxpool.Pool
}

func New(q *sqlc.Queries, pool *pgxpool.Pool) domainrepo.SupplierRepository {
	return &SupplierRepositorySQLC{q: q, pool: pool}
}

// ─── Supplier Types ─────────────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) CreateSupplierType(ctx context.Context, t *entity.SupplierType) (*entity.SupplierType, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.CreateSupplierType(ctx, sqlc.CreateSupplierTypeParams{EnterpriseID: empresa,
		Code:        t.Code,
		Description: t.Description,
		Kind:        string(t.Kind),
	})
	if err != nil {
		return nil, fmt.Errorf("creating supplier type: %w", err)
	}
	return supplierTypeToEntity(row), nil
}

func (r *SupplierRepositorySQLC) UpdateSupplierType(ctx context.Context, t *entity.SupplierType) (*entity.SupplierType, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.UpdateSupplierType(ctx, sqlc.UpdateSupplierTypeParams{EnterpriseID: empresa,
		Code:        t.Code,
		Description: t.Description,
		Kind:        string(t.Kind),
		IsActive:    t.IsActive,
	})
	if err != nil {
		return nil, fmt.Errorf("updating supplier type: %w", err)
	}
	return supplierTypeToEntity(row), nil
}

func (r *SupplierRepositorySQLC) GetSupplierTypeByCode(ctx context.Context, code int64) (*entity.SupplierType, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetSupplierTypeByCode(ctx, sqlc.GetSupplierTypeByCodeParams{Code: code, EnterpriseID: empresa})
	if err != nil {
		return nil, fmt.Errorf("supplier type %d not found: %w", code, err)
	}
	return supplierTypeToEntity(row), nil
}

func (r *SupplierRepositorySQLC) ListSupplierTypes(ctx context.Context, onlyActive bool) ([]*entity.SupplierType, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSupplierTypes(ctx, sqlc.ListSupplierTypesParams{Column1: onlyActive, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.SupplierType, 0, len(rows))
	for _, row := range rows {
		out = append(out, supplierTypeToEntity(row))
	}
	return out, nil
}

func (r *SupplierRepositorySQLC) NextSupplierTypeCode(ctx context.Context) (int64, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	v, err := r.q.NextSupplierTypeCode(ctx, empresa)
	return int64(v), err
}

// ─── Supplier Contact Types ───────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) CreateContactType(ctx context.Context, ct *entity.SupplierContactType) (*entity.SupplierContactType, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.CreateSupplierContactType(ctx, sqlc.CreateSupplierContactTypeParams{EnterpriseID: empresa,
		Code:        ct.Code,
		Description: ct.Description,
	})
	if err != nil {
		return nil, fmt.Errorf("creating contact type: %w", err)
	}
	return contactTypeToEntity(row), nil
}

func (r *SupplierRepositorySQLC) UpdateContactType(ctx context.Context, ct *entity.SupplierContactType) (*entity.SupplierContactType, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.UpdateSupplierContactType(ctx, sqlc.UpdateSupplierContactTypeParams{EnterpriseID: empresa,
		Code:        ct.Code,
		Description: ct.Description,
		IsActive:    ct.IsActive,
	})
	if err != nil {
		return nil, fmt.Errorf("updating contact type: %w", err)
	}
	return contactTypeToEntity(row), nil
}

func (r *SupplierRepositorySQLC) GetContactTypeByCode(ctx context.Context, code int64) (*entity.SupplierContactType, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetSupplierContactTypeByCode(ctx, sqlc.GetSupplierContactTypeByCodeParams{Code: code, EnterpriseID: empresa})
	if err != nil {
		return nil, fmt.Errorf("contact type %d not found: %w", code, err)
	}
	return contactTypeToEntity(row), nil
}

func (r *SupplierRepositorySQLC) ListContactTypes(ctx context.Context, onlyActive bool) ([]*entity.SupplierContactType, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSupplierContactTypes(ctx, sqlc.ListSupplierContactTypesParams{Column1: onlyActive, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.SupplierContactType, 0, len(rows))
	for _, row := range rows {
		out = append(out, contactTypeToEntity(row))
	}
	return out, nil
}

func (r *SupplierRepositorySQLC) NextContactTypeCode(ctx context.Context) (int64, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	v, err := r.q.NextSupplierContactTypeCode(ctx, empresa)
	return int64(v), err
}

// ─── Suppliers ────────────────────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) CreateSupplier(ctx context.Context, s *entity.Supplier) (*entity.Supplier, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := marcarAutor(ctx, tx, ""); err != nil {
		return nil, err
	}
	row, err := r.q.WithTx(tx).CreateSupplier(ctx, sqlc.CreateSupplierParams{
		EnterpriseID:                    empresa,
		Code:                            s.Code,
		CorporateCode:                   s.CorporateCode,
		IsActive:                        s.IsActive,
		IsRepresentative:                s.IsRepresentative,
		IsCustomer:                      s.IsCustomer,
		Name:                            s.Name,
		TradeName:                       pgutil.ToPgTextFromPtr(s.TradeName),
		PersonType:                      string(s.PersonType),
		DocumentType:                    string(s.DocumentType),
		DocumentNumber:                  s.DocumentNumber,
		StateRegistration:               pgutil.ToPgTextFromPtr(s.StateRegistration),
		MunicipalRegistration:           pgutil.ToPgTextFromPtr(s.MunicipalRegistration),
		SupplierTypeID:                  s.SupplierTypeID,
		PaymentConditionID:              s.PaymentConditionID,
		CarrierID:                       s.CarrierID,
		RegionID:                        s.RegionID,
		FreightType:                     string(s.FreightType),
		RegisterDate:                    pgutil.ToPgDate(s.RegisterDate),
		ViticolaObligation:              string(s.ViticolaObligation),
		GlnCode:                         pgutil.ToPgTextFromPtr(s.GLNCode),
		AgricultureMinistryRegistration: pgutil.ToPgTextFromPtr(s.AgricultureMinistryRegistration),
		IcmsContributor:                 string(s.ICMSContributor),
		IsMei:                           s.IsMEI,
		TrackingPlatform:                string(s.TrackingPlatform),
		Homologated:                     s.Homologated,
		CreatedBy:                       pgutil.ToPgUUID(s.CreatedBy),
	})
	if err != nil {
		if c := documentoDuplicado(err, s.DocumentNumber); c != nil {
			return nil, c
		}
		return nil, fmt.Errorf("creating supplier: %w", err)
	}
	if err := gravarCamposDoCadastro(ctx, tx, empresa, s); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	out := supplierToEntity(row)
	return out, r.completarCadastro(ctx, empresa, out)
}

func (r *SupplierRepositorySQLC) UpdateSupplier(ctx context.Context, s *entity.Supplier) (*entity.Supplier, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := marcarAutor(ctx, tx, ""); err != nil {
		return nil, err
	}
	row, err := r.q.WithTx(tx).UpdateSupplier(ctx, sqlc.UpdateSupplierParams{
		EnterpriseID:                    empresa,
		Code:                            s.Code,
		CorporateCode:                   s.CorporateCode,
		IsActive:                        s.IsActive,
		IsRepresentative:                s.IsRepresentative,
		IsCustomer:                      s.IsCustomer,
		Name:                            s.Name,
		TradeName:                       pgutil.ToPgTextFromPtr(s.TradeName),
		PersonType:                      string(s.PersonType),
		DocumentType:                    string(s.DocumentType),
		DocumentNumber:                  s.DocumentNumber,
		StateRegistration:               pgutil.ToPgTextFromPtr(s.StateRegistration),
		MunicipalRegistration:           pgutil.ToPgTextFromPtr(s.MunicipalRegistration),
		SupplierTypeID:                  s.SupplierTypeID,
		PaymentConditionID:              s.PaymentConditionID,
		CarrierID:                       s.CarrierID,
		RegionID:                        s.RegionID,
		FreightType:                     string(s.FreightType),
		ViticolaObligation:              string(s.ViticolaObligation),
		GlnCode:                         pgutil.ToPgTextFromPtr(s.GLNCode),
		AgricultureMinistryRegistration: pgutil.ToPgTextFromPtr(s.AgricultureMinistryRegistration),
		IcmsContributor:                 string(s.ICMSContributor),
		IsMei:                           s.IsMEI,
		TrackingPlatform:                string(s.TrackingPlatform),
		Homologated:                     s.Homologated,
	})
	if err != nil {
		if c := documentoDuplicado(err, s.DocumentNumber); c != nil {
			return nil, c
		}
		return nil, fmt.Errorf("updating supplier: %w", err)
	}
	if err := gravarCamposDoCadastro(ctx, tx, empresa, s); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	out := supplierToEntity(row)
	return out, r.completarCadastro(ctx, empresa, out)
}

func (r *SupplierRepositorySQLC) GetSupplierByCode(ctx context.Context, code int64) (*entity.Supplier, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetSupplierByCode(ctx, sqlc.GetSupplierByCodeParams{Code: code, EnterpriseID: empresa})
	if err != nil {
		return nil, fmt.Errorf("supplier %d not found: %w", code, err)
	}
	out := supplierToEntity(row)
	return out, r.completarCadastro(ctx, empresa, out)
}

func (r *SupplierRepositorySQLC) GetSupplierByDocument(ctx context.Context, document string) (*entity.Supplier, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	// CNPJ/CPF compara só os dígitos: com ou sem máscara é o mesmo fornecedor.
	// O ativo vem antes do inativo. (pgx direto: o sqlc generate não roda desde
	// a migração 507.)
	var code int64
	if err := r.pool.QueryRow(ctx, sqlFornecedorPorDocumento, document, empresa).Scan(&code); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil // nenhum cadastro com esse documento
		}
		return nil, err
	}
	return r.GetSupplierByCode(ctx, code)
}

const sqlFornecedorPorDocumento = `
SELECT code FROM suppliers
 WHERE enterprise_id = $2
   AND (document_number = $1
        OR (document_type IN ('CNPJ', 'CPF')
            AND regexp_replace(upper($1), '[^0-9A-Z]', '', 'g') <> ''
            AND document_digits = regexp_replace(upper($1), '[^0-9A-Z]', '', 'g')))
 ORDER BY is_active DESC, code
 LIMIT 1`

func (r *SupplierRepositorySQLC) ListSuppliers(ctx context.Context, onlyActive bool) ([]*entity.Supplier, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSuppliers(ctx, sqlc.ListSuppliersParams{Column1: onlyActive, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.Supplier, 0, len(rows))
	for _, row := range rows {
		out = append(out, supplierToEntity(row))
	}
	return out, r.completarCadastro(ctx, empresa, out...)
}

func (r *SupplierRepositorySQLC) ListEstablishments(ctx context.Context, corporateCode int64) ([]*entity.Supplier, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSupplierEstablishments(ctx, sqlc.ListSupplierEstablishmentsParams{CorporateCode: &corporateCode, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.Supplier, 0, len(rows))
	for _, row := range rows {
		out = append(out, supplierToEntity(row))
	}
	return out, r.completarCadastro(ctx, empresa, out...)
}

func (r *SupplierRepositorySQLC) NextSupplierCode(ctx context.Context) (int64, error) {
	v, err := r.q.NextSupplierCode(ctx)
	return int64(v), err
}

func (r *SupplierRepositorySQLC) PropagateStateRegistration(ctx context.Context, document string, ie *string, exceptCode int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	// Mesmo documento com ou sem máscara (cadastro legado), só nesta empresa,
	// e com autor e motivo no histórico de cada cadastro alterado. (pgx direto:
	// o sqlc generate não roda desde a migração 507.)
	return r.comAutor(ctx, fmt.Sprintf("inscrição estadual propagada do fornecedor %d (mesmo CNPJ/CPF)", exceptCode), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE suppliers
			   SET state_registration = $2, updated_at = NOW()
			 WHERE enterprise_id = $4 AND code <> $3
			   AND state_registration IS DISTINCT FROM $2
			   AND (document_number = $1
			        OR (document_type IN ('CNPJ', 'CPF')
			            AND regexp_replace(upper($1), '[^0-9A-Z]', '', 'g') <> ''
			            AND document_digits = regexp_replace(upper($1), '[^0-9A-Z]', '', 'g')))`,
			document, ie, exceptCode, empresa)
		return err
	})
}

func (r *SupplierRepositorySQLC) UpdateSefazSnapshot(ctx context.Context, code int64, status, user string) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	now := pgutil.ToPgDate(time.Now())
	linhas, err := r.q.UpdateSupplierSefaz(ctx, sqlc.UpdateSupplierSefazParams{
		Code:                 code,
		LastSefazQuery:       now,
		BillingReceiptStatus: pgutil.ToPgTextFromString(status),
		LastSefazUpdate:      now,
		SefazUpdateUser:      pgutil.ToPgTextFromString(user),
		EnterpriseID:         empresa,
	})
	if err != nil {
		return err
	}
	if linhas == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", code))
	}
	return nil
}

func (r *SupplierRepositorySQLC) DeleteSupplier(ctx context.Context, code int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	linhas, err := r.q.DeleteSupplier(ctx, sqlc.DeleteSupplierParams{Code: code, EnterpriseID: empresa})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			if pgErr.TableName == "shipping_carriers" {
				return errorsuc.NewValidationError("não é possível excluir o fornecedor: ele está cadastrado como transportadora (VSUP0140) — exclua a transportadora primeiro; se ela já foi usada em documentos, inative a transportadora e depois o fornecedor")
			}
			return errorsuc.NewValidationError("não é possível excluir o fornecedor: há pedidos de compra ou processos de importação vinculados — inative-o ou desvincule-o primeiro")
		}
		return fmt.Errorf("deleting supplier: %w", err)
	}
	if linhas == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", code))
	}
	return nil
}

// ─── Addresses ──────────────────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) AddAddress(ctx context.Context, a *entity.SupplierAddress) (*entity.SupplierAddress, error) {
	row, err := r.q.CreateSupplierAddress(ctx, sqlc.CreateSupplierAddressParams{
		SupplierID:   a.SupplierID,
		AddressType:  string(a.AddressType),
		ZipCode:      pgutil.ToPgTextFromPtr(a.ZipCode),
		Street:       pgutil.ToPgTextFromPtr(a.Street),
		Number:       pgutil.ToPgTextFromPtr(a.Number),
		Complement:   pgutil.ToPgTextFromPtr(a.Complement),
		Neighborhood: pgutil.ToPgTextFromPtr(a.Neighborhood),
		City:         pgutil.ToPgTextFromPtr(a.City),
		Uf:           pgutil.ToPgTextFromPtr(a.UF),
		Country:      a.Country,
		IsDefault:    a.IsDefault,
	})
	if err != nil {
		return nil, fmt.Errorf("adding address: %w", err)
	}
	return addressToEntity(row), nil
}

func (r *SupplierRepositorySQLC) UpdateAddress(ctx context.Context, a *entity.SupplierAddress) (*entity.SupplierAddress, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.UpdateSupplierAddress(ctx, sqlc.UpdateSupplierAddressParams{
		EnterpriseID: empresa,
		ID:           a.ID,
		AddressType:  string(a.AddressType),
		ZipCode:      pgutil.ToPgTextFromPtr(a.ZipCode),
		Street:       pgutil.ToPgTextFromPtr(a.Street),
		Number:       pgutil.ToPgTextFromPtr(a.Number),
		Complement:   pgutil.ToPgTextFromPtr(a.Complement),
		Neighborhood: pgutil.ToPgTextFromPtr(a.Neighborhood),
		City:         pgutil.ToPgTextFromPtr(a.City),
		Uf:           pgutil.ToPgTextFromPtr(a.UF),
		Country:      a.Country,
		IsDefault:    a.IsDefault,
	})
	if err != nil {
		return nil, fmt.Errorf("updating address: %w", err)
	}
	return addressToEntity(row), nil
}

func (r *SupplierRepositorySQLC) ListAddresses(ctx context.Context, supplierID int64) ([]*entity.SupplierAddress, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSupplierAddresses(ctx, sqlc.ListSupplierAddressesParams{SupplierID: supplierID, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.SupplierAddress, 0, len(rows))
	for _, row := range rows {
		out = append(out, addressToEntity(row))
	}
	return out, nil
}

func (r *SupplierRepositorySQLC) DeleteAddress(ctx context.Context, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	linhas, err := r.q.DeleteSupplierAddress(ctx, sqlc.DeleteSupplierAddressParams{ID: id, EnterpriseID: empresa})
	if err != nil {
		return err
	}
	if linhas == 0 {
		return errorsuc.NewNotFoundError("endereço não encontrado")
	}
	return nil
}

// ─── Phones ───────────────────────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) AddPhone(ctx context.Context, p *entity.SupplierPhone) (*entity.SupplierPhone, error) {
	row, err := r.q.CreateSupplierPhone(ctx, sqlc.CreateSupplierPhoneParams{
		SupplierID: p.SupplierID,
		Number:     p.Number,
		Ranking:    p.Ranking,
	})
	if err != nil {
		return nil, fmt.Errorf("adding phone: %w", err)
	}
	return phoneToEntity(row), nil
}

func (r *SupplierRepositorySQLC) ListPhones(ctx context.Context, supplierID int64) ([]*entity.SupplierPhone, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSupplierPhones(ctx, sqlc.ListSupplierPhonesParams{SupplierID: supplierID, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.SupplierPhone, 0, len(rows))
	for _, row := range rows {
		out = append(out, phoneToEntity(row))
	}
	return out, nil
}

func (r *SupplierRepositorySQLC) DeletePhone(ctx context.Context, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	linhas, err := r.q.DeleteSupplierPhone(ctx, sqlc.DeleteSupplierPhoneParams{ID: id, EnterpriseID: empresa})
	if err != nil {
		return err
	}
	if linhas == 0 {
		return errorsuc.NewNotFoundError("telefone não encontrado")
	}
	return nil
}

// ─── Emails ─────────────────────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) AddEmail(ctx context.Context, e *entity.SupplierEmail) (*entity.SupplierEmail, error) {
	row, err := r.q.CreateSupplierEmail(ctx, sqlc.CreateSupplierEmailParams{
		SupplierID: e.SupplierID,
		Email:      e.Email,
		Ranking:    e.Ranking,
	})
	if err != nil {
		return nil, fmt.Errorf("adding email: %w", err)
	}
	return emailToEntity(row), nil
}

func (r *SupplierRepositorySQLC) ListEmails(ctx context.Context, supplierID int64) ([]*entity.SupplierEmail, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSupplierEmails(ctx, sqlc.ListSupplierEmailsParams{SupplierID: supplierID, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.SupplierEmail, 0, len(rows))
	for _, row := range rows {
		out = append(out, emailToEntity(row))
	}
	return out, nil
}

func (r *SupplierRepositorySQLC) DeleteEmail(ctx context.Context, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	linhas, err := r.q.DeleteSupplierEmail(ctx, sqlc.DeleteSupplierEmailParams{ID: id, EnterpriseID: empresa})
	if err != nil {
		return err
	}
	if linhas == 0 {
		return errorsuc.NewNotFoundError("e-mail não encontrado")
	}
	return nil
}

// ─── Due Dates ─────────────────────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) AddDueDate(ctx context.Context, d *entity.SupplierDueDate) (*entity.SupplierDueDate, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.CreateSupplierDueDate(ctx, sqlc.CreateSupplierDueDateParams{
		EnterpriseID:       empresa,
		SupplierID:         d.SupplierID,
		Description:        d.Description,
		Ranking:            d.Ranking,
		BaseDate:           string(d.BaseDate),
		PaymentConditionID: d.PaymentConditionID,
		PaymentType:        string(d.PaymentType),
		SubsequentMonth:    d.SubsequentMonth,
		Rounding:           string(d.Rounding),
		ReceiptStartTime:   pgutil.ToPgTextFromPtr(d.ReceiptStartTime),
		ReceiptEndTime:     pgutil.ToPgTextFromPtr(d.ReceiptEndTime),
		AvgUnloadMinutes:   d.AvgUnloadMinutes,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("fornecedor ou condição de pagamento não encontrado")
	}
	if err != nil {
		return nil, fmt.Errorf("adding due date: %w", err)
	}
	return dueDateToEntity(row), nil
}

func (r *SupplierRepositorySQLC) ListDueDates(ctx context.Context, supplierID int64) ([]*entity.SupplierDueDate, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSupplierDueDates(ctx, sqlc.ListSupplierDueDatesParams{SupplierID: supplierID, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.SupplierDueDate, 0, len(rows))
	for _, row := range rows {
		out = append(out, dueDateToEntity(row))
	}
	return out, nil
}

func (r *SupplierRepositorySQLC) DeleteDueDate(ctx context.Context, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	linhas, err := r.q.DeleteSupplierDueDate(ctx, sqlc.DeleteSupplierDueDateParams{ID: id, EnterpriseID: empresa})
	if err != nil {
		return err
	}
	if linhas == 0 {
		return errorsuc.NewNotFoundError("vencimento não encontrado")
	}
	return nil
}

// ─── Contacts ─────────────────────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) AddContact(ctx context.Context, c *entity.SupplierContact) (*entity.SupplierContact, error) {
	row, err := r.q.CreateSupplierContact(ctx, sqlc.CreateSupplierContactParams{
		SupplierID:       c.SupplierID,
		ContactTypeID:    c.ContactTypeID,
		Name:             c.Name,
		Position:         pgutil.ToPgTextFromPtr(c.Position),
		Department:       pgutil.ToPgTextFromPtr(c.Department),
		Ranking:          c.Ranking,
		Observation:      pgutil.ToPgTextFromPtr(c.Observation),
		PurchaseOrderTag: pgutil.ToPgTextFromPtr(c.PurchaseOrderTag),
	})
	if err != nil {
		return nil, fmt.Errorf("adding contact: %w", err)
	}
	return contactToEntity(row), nil
}

func (r *SupplierRepositorySQLC) ListContacts(ctx context.Context, supplierID int64) ([]*entity.SupplierContact, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSupplierContacts(ctx, sqlc.ListSupplierContactsParams{SupplierID: supplierID, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.SupplierContact, 0, len(rows))
	for _, row := range rows {
		out = append(out, contactToEntity(row))
	}
	return out, nil
}

func (r *SupplierRepositorySQLC) DeleteContact(ctx context.Context, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	linhas, err := r.q.DeleteSupplierContact(ctx, sqlc.DeleteSupplierContactParams{ID: id, EnterpriseID: empresa})
	if err != nil {
		return err
	}
	if linhas == 0 {
		return errorsuc.NewNotFoundError("contato não encontrado")
	}
	return nil
}

func (r *SupplierRepositorySQLC) AddContactPhone(ctx context.Context, p *entity.SupplierContactPhone) (*entity.SupplierContactPhone, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.CreateSupplierContactPhone(ctx, sqlc.CreateSupplierContactPhoneParams{
		ContactID:    p.ContactID,
		Value:        p.Value,
		Ranking:      p.Ranking,
		EnterpriseID: empresa,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("contato não encontrado")
	}
	if err != nil {
		return nil, fmt.Errorf("adding contact phone: %w", err)
	}
	return &entity.SupplierContactPhone{ID: row.ID, ContactID: row.ContactID, Value: row.Value, Ranking: row.Ranking}, nil
}

func (r *SupplierRepositorySQLC) AddContactEmail(ctx context.Context, e *entity.SupplierContactEmail) (*entity.SupplierContactEmail, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.CreateSupplierContactEmail(ctx, sqlc.CreateSupplierContactEmailParams{
		ContactID:    e.ContactID,
		Value:        e.Value,
		Ranking:      e.Ranking,
		EnterpriseID: empresa,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("contato não encontrado")
	}
	if err != nil {
		return nil, fmt.Errorf("adding contact email: %w", err)
	}
	return &entity.SupplierContactEmail{ID: row.ID, ContactID: row.ContactID, Value: row.Value, Ranking: row.Ranking}, nil
}

func (r *SupplierRepositorySQLC) ListContactPhones(ctx context.Context, contactID int64) ([]*entity.SupplierContactPhone, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSupplierContactPhones(ctx, sqlc.ListSupplierContactPhonesParams{ContactID: contactID, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.SupplierContactPhone, 0, len(rows))
	for _, row := range rows {
		out = append(out, &entity.SupplierContactPhone{ID: row.ID, ContactID: row.ContactID, Value: row.Value, Ranking: row.Ranking})
	}
	return out, nil
}

func (r *SupplierRepositorySQLC) ListContactEmails(ctx context.Context, contactID int64) ([]*entity.SupplierContactEmail, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListSupplierContactEmails(ctx, sqlc.ListSupplierContactEmailsParams{ContactID: contactID, EnterpriseID: empresa})
	if err != nil {
		return nil, err
	}
	out := make([]*entity.SupplierContactEmail, 0, len(rows))
	for _, row := range rows {
		out = append(out, &entity.SupplierContactEmail{ID: row.ID, ContactID: row.ContactID, Value: row.Value, Ranking: row.Ranking})
	}
	return out, nil
}

// ─── Enterprise links ──────────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) AddEnterprise(ctx context.Context, e *entity.SupplierEnterprise) (*entity.SupplierEnterprise, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	if e.EnterpriseCode != empresa {
		return nil, errorsuc.NewValidationError("o vínculo só pode ser feito para a empresa autenticada")
	}
	row, err := r.q.CreateSupplierEnterprise(ctx, sqlc.CreateSupplierEnterpriseParams{
		SupplierID:           e.SupplierID,
		EnterpriseCode:       e.EnterpriseCode,
		FinancialAccount:     pgutil.ToPgTextFromPtr(e.FinancialAccount),
		AppliesIpi:           e.AppliesIPI,
		DefaultInvoiceTypeID: e.DefaultInvoiceTypeID,
		PurchasePriceTableID: e.PurchasePriceTableID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("fornecedor ou tabela de preço de compra não encontrado na empresa")
	}
	if err != nil {
		return nil, fmt.Errorf("adding enterprise link: %w", err)
	}
	return enterpriseToEntity(row), nil
}

func (r *SupplierRepositorySQLC) UpdateEnterprise(ctx context.Context, e *entity.SupplierEnterprise) (*entity.SupplierEnterprise, error) {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.UpdateSupplierEnterprise(ctx, sqlc.UpdateSupplierEnterpriseParams{
		EnterpriseCode:       empresa,
		ID:                   e.ID,
		FinancialAccount:     pgutil.ToPgTextFromPtr(e.FinancialAccount),
		AppliesIpi:           e.AppliesIPI,
		DefaultInvoiceTypeID: e.DefaultInvoiceTypeID,
		PurchasePriceTableID: e.PurchasePriceTableID,
		IsActive:             e.IsActive,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("vínculo %d ou tabela de preço de compra não encontrado na empresa", e.ID))
	}
	if err != nil {
		return nil, fmt.Errorf("updating enterprise link: %w", err)
	}
	return enterpriseToEntity(row), nil
}

func (r *SupplierRepositorySQLC) ListEnterprises(ctx context.Context, supplierID int64) ([]*entity.SupplierEnterprise, error) {
	rows, err := r.q.ListSupplierEnterprises(ctx, supplierID)
	if err != nil {
		return nil, err
	}
	out := make([]*entity.SupplierEnterprise, 0, len(rows))
	for _, row := range rows {
		out = append(out, enterpriseToEntity(row))
	}
	return out, nil
}

func (r *SupplierRepositorySQLC) DeleteEnterprise(ctx context.Context, id int64) error {
	empresa, err := tenant.Code(ctx)
	if err != nil {
		return err
	}
	linhas, err := r.q.DeleteSupplierEnterprise(ctx, sqlc.DeleteSupplierEnterpriseParams{ID: id, EnterpriseCode: empresa})
	if err != nil {
		return err
	}
	if linhas == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("vínculo %d não encontrado", id))
	}
	return nil
}

// ─── Parameters ─────────────────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) GetParameters(ctx context.Context, enterpriseCode int64) (*entity.SupplierParameters, error) {
	row, err := r.q.GetSupplierParameters(ctx, enterpriseCode)
	if errors.Is(err, pgx.ErrNoRows) {
		// Empresa que ainda não salvou parâmetros vê os padrões. Responder "não
		// encontrado" fazia a tela abrir com erro antes de a pessoa fazer qualquer coisa.
		return &entity.SupplierParameters{EnterpriseCode: enterpriseCode, DefaultDueBaseDate: entity.BaseDateEmissao, DocumentAlertDays: 30}, nil
	}
	if err != nil {
		return nil, err
	}
	out := parametersToEntity(row)
	out.DocumentAlertDays, err = r.diasDeAvisoDaEmpresa(ctx, enterpriseCode)
	return out, err
}

func (r *SupplierRepositorySQLC) UpsertParameters(ctx context.Context, p *entity.SupplierParameters) (*entity.SupplierParameters, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	row, err := r.q.WithTx(tx).UpsertSupplierParameters(ctx, sqlc.UpsertSupplierParametersParams{
		EnterpriseCode:            p.EnterpriseCode,
		DefaultFinancialAccount:   pgutil.ToPgTextFromPtr(p.DefaultFinancialAccount),
		UniqueItemCodePerSupplier: p.UniqueItemCodePerSupplier,
		RequiresFinancialAccount:  p.RequiresFinancialAccount,
		PurchaseSupplierTypeID:    p.PurchaseSupplierTypeID,
		CopyObsToPurchaseOrder:    p.CopyObsToPurchaseOrder,
		CopyObsToEntryInvoice:     p.CopyObsToEntryInvoice,
		HomologationDefault:       p.HomologationDefault,
		UseStockUom:               p.UseStockUOM,
		GenericSupplierCode:       p.GenericSupplierCode,
		DefaultDueBaseDate:        string(p.DefaultDueBaseDate),
	})
	if err != nil {
		return nil, fmt.Errorf("upserting parameters: %w", err)
	}
	if p.DocumentAlertDays >= 0 {
		if _, err := tx.Exec(ctx, `UPDATE supplier_parameters SET document_alert_days = $2 WHERE enterprise_code = $1`,
			p.EnterpriseCode, p.DocumentAlertDays); err != nil {
			return nil, fmt.Errorf("gravando a antecedência do aviso de documento: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	out := parametersToEntity(row)
	out.DocumentAlertDays, err = r.diasDeAvisoDaEmpresa(ctx, p.EnterpriseCode)
	return out, err
}

// ─── Mappers ──────────────────────────────────────────────────────────────────

func supplierTypeToEntity(row sqlc.SupplierType) *entity.SupplierType {
	return &entity.SupplierType{
		ID:          row.ID,
		Code:        row.Code,
		Description: row.Description,
		Kind:        entity.SupplierKind(row.Kind),
		IsActive:    row.IsActive,
		CreatedAt:   pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

func contactTypeToEntity(row sqlc.SupplierContactType) *entity.SupplierContactType {
	return &entity.SupplierContactType{
		ID:          row.ID,
		Code:        row.Code,
		Description: row.Description,
		IsActive:    row.IsActive,
		CreatedAt:   pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

func supplierToEntity(row sqlc.Supplier) *entity.Supplier {
	return &entity.Supplier{
		ID:                              row.ID,
		Code:                            row.Code,
		CorporateCode:                   row.CorporateCode,
		IsActive:                        row.IsActive,
		IsRepresentative:                row.IsRepresentative,
		IsCustomer:                      row.IsCustomer,
		Name:                            row.Name,
		TradeName:                       pgutil.FromPgTextPtr(row.TradeName),
		PersonType:                      entity.PersonType(row.PersonType),
		DocumentType:                    entity.DocumentType(row.DocumentType),
		DocumentNumber:                  row.DocumentNumber,
		StateRegistration:               pgutil.FromPgTextPtr(row.StateRegistration),
		MunicipalRegistration:           pgutil.FromPgTextPtr(row.MunicipalRegistration),
		SupplierTypeID:                  row.SupplierTypeID,
		PaymentConditionID:              row.PaymentConditionID,
		CarrierID:                       row.CarrierID,
		RegionID:                        row.RegionID,
		FreightType:                     entity.FreightType(row.FreightType),
		RegisterDate:                    pgutil.FromPgDate(row.RegisterDate),
		ViticolaObligation:              entity.ViticolaObligation(row.ViticolaObligation),
		GLNCode:                         pgutil.FromPgTextPtr(row.GlnCode),
		AgricultureMinistryRegistration: pgutil.FromPgTextPtr(row.AgricultureMinistryRegistration),
		ICMSContributor:                 entity.ICMSContributor(row.IcmsContributor),
		IsMEI:                           row.IsMei,
		TrackingPlatform:                entity.TrackingPlatform(row.TrackingPlatform),
		Homologated:                     row.Homologated,
		LastSefazQuery:                  pgutil.FromPgDateToPtr(row.LastSefazQuery),
		BillingReceiptStatus:            pgutil.FromPgTextPtr(row.BillingReceiptStatus),
		LastSefazUpdate:                 pgutil.FromPgDateToPtr(row.LastSefazUpdate),
		SefazUpdateUser:                 pgutil.FromPgTextPtr(row.SefazUpdateUser),
		Blocked:                         row.Blocked,
		BlockReason:                     pgutil.FromPgTextPtr(row.BlockReason),
		CreatedAt:                       pgutil.FromPgTimestamptz(row.CreatedAt),
		CreatedBy:                       pgutil.FromPgUUID(row.CreatedBy),
		UpdatedAt:                       pgutil.FromPgTimestamptz(row.UpdatedAt),
	}
}

func addressToEntity(row sqlc.SupplierAddress) *entity.SupplierAddress {
	return &entity.SupplierAddress{
		ID:           row.ID,
		SupplierID:   row.SupplierID,
		AddressType:  entity.AddressType(row.AddressType),
		ZipCode:      pgutil.FromPgTextPtr(row.ZipCode),
		Street:       pgutil.FromPgTextPtr(row.Street),
		Number:       pgutil.FromPgTextPtr(row.Number),
		Complement:   pgutil.FromPgTextPtr(row.Complement),
		Neighborhood: pgutil.FromPgTextPtr(row.Neighborhood),
		City:         pgutil.FromPgTextPtr(row.City),
		UF:           pgutil.FromPgTextPtr(row.Uf),
		Country:      row.Country,
		IsDefault:    row.IsDefault,
		CreatedAt:    pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

func phoneToEntity(row sqlc.SupplierPhone) *entity.SupplierPhone {
	return &entity.SupplierPhone{
		ID:         row.ID,
		SupplierID: row.SupplierID,
		Number:     row.Number,
		Ranking:    row.Ranking,
		IsActive:   row.IsActive,
		CreatedAt:  pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

func emailToEntity(row sqlc.SupplierEmail) *entity.SupplierEmail {
	return &entity.SupplierEmail{
		ID:         row.ID,
		SupplierID: row.SupplierID,
		Email:      row.Email,
		Ranking:    row.Ranking,
		IsActive:   row.IsActive,
		CreatedAt:  pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

func dueDateToEntity(row sqlc.SupplierDueDate) *entity.SupplierDueDate {
	return &entity.SupplierDueDate{
		ID:                 row.ID,
		SupplierID:         row.SupplierID,
		Description:        row.Description,
		Ranking:            row.Ranking,
		BaseDate:           entity.BaseDate(row.BaseDate),
		PaymentConditionID: row.PaymentConditionID,
		PaymentType:        entity.DuePaymentType(row.PaymentType),
		SubsequentMonth:    row.SubsequentMonth,
		Rounding:           entity.DueRounding(row.Rounding),
		ReceiptStartTime:   pgutil.FromPgTextPtr(row.ReceiptStartTime),
		ReceiptEndTime:     pgutil.FromPgTextPtr(row.ReceiptEndTime),
		AvgUnloadMinutes:   row.AvgUnloadMinutes,
		CreatedAt:          pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

func contactToEntity(row sqlc.SupplierContact) *entity.SupplierContact {
	return &entity.SupplierContact{
		ID:               row.ID,
		SupplierID:       row.SupplierID,
		ContactTypeID:    row.ContactTypeID,
		Name:             row.Name,
		Position:         pgutil.FromPgTextPtr(row.Position),
		Department:       pgutil.FromPgTextPtr(row.Department),
		Ranking:          row.Ranking,
		Observation:      pgutil.FromPgTextPtr(row.Observation),
		PurchaseOrderTag: pgutil.FromPgTextPtr(row.PurchaseOrderTag),
		IsActive:         row.IsActive,
		CreatedAt:        pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

func enterpriseToEntity(row sqlc.SupplierEnterprise) *entity.SupplierEnterprise {
	return &entity.SupplierEnterprise{
		ID:                   row.ID,
		SupplierID:           row.SupplierID,
		EnterpriseCode:       row.EnterpriseCode,
		FinancialAccount:     pgutil.FromPgTextPtr(row.FinancialAccount),
		AppliesIPI:           row.AppliesIpi,
		DefaultInvoiceTypeID: row.DefaultInvoiceTypeID,
		PurchasePriceTableID: row.PurchasePriceTableID,
		IsActive:             row.IsActive,
		CreatedAt:            pgutil.FromPgTimestamptz(row.CreatedAt),
	}
}

func parametersToEntity(row sqlc.SupplierParameter) *entity.SupplierParameters {
	return &entity.SupplierParameters{
		ID:                        row.ID,
		EnterpriseCode:            row.EnterpriseCode,
		DefaultFinancialAccount:   pgutil.FromPgTextPtr(row.DefaultFinancialAccount),
		UniqueItemCodePerSupplier: row.UniqueItemCodePerSupplier,
		RequiresFinancialAccount:  row.RequiresFinancialAccount,
		PurchaseSupplierTypeID:    row.PurchaseSupplierTypeID,
		CopyObsToPurchaseOrder:    row.CopyObsToPurchaseOrder,
		CopyObsToEntryInvoice:     row.CopyObsToEntryInvoice,
		HomologationDefault:       row.HomologationDefault,
		UseStockUOM:               row.UseStockUom,
		GenericSupplierCode:       row.GenericSupplierCode,
		DefaultDueBaseDate:        entity.BaseDate(row.DefaultDueBaseDate),
		CreatedAt:                 pgutil.FromPgTimestamptz(row.CreatedAt),
		UpdatedAt:                 pgutil.FromPgTimestamptz(row.UpdatedAt),
	}
}

// CodigoDaCondicao traduz o id da condição de pagamento (o que o fornecedor
// guarda) no código (o que o pedido de compra guarda), na empresa da sessão.
func (r *SupplierRepositorySQLC) CodigoDaCondicao(ctx context.Context, id int64) (int64, bool, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, false, err
	}
	var code int64
	err = r.pool.QueryRow(ctx, `SELECT code FROM payment_conditions WHERE id = $1 AND enterprise_id = $2`, id, empresa).Scan(&code)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("lendo a condição de pagamento %d: %w", id, err)
	}
	return code, true, nil
}

// documentoDuplicado: o índice único do CNPJ/CPF ativo segurou um cadastro
// simultâneo (os dois passaram pela conferência do caso de uso ao mesmo tempo).
// Vira o conflito do cadastro, não o erro cru do banco.
func documentoDuplicado(err error, documento string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "ux_suppliers_documento_ativo" {
		return errorsuc.NewConflictError(fmt.Sprintf("já existe um fornecedor ativo cadastrado para o documento %s nesta empresa", documento))
	}
	return nil
}
