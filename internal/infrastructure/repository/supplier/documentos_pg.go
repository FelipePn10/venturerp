package supplier

import (
	"context"
	"errors"
	"fmt"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const colunasDocumento = `d.id, d.supplier_id, d.doc_type, d.description, d.number, d.issued_at, d.valid_until,
	d.arquivo_id, d.is_active, d.created_at, d.created_by,
	(SELECT a.nome FROM arquivos a WHERE a.id = d.arquivo_id AND a.enterprise_id = d.enterprise_id)`

func lerDocumento(row pgx.Row) (*entity.SupplierDocument, error) {
	var d entity.SupplierDocument
	if err := row.Scan(&d.ID, &d.SupplierID, &d.DocType, &d.Description, &d.Number, &d.IssuedAt, &d.ValidUntil,
		&d.ArquivoID, &d.IsActive, &d.CreatedAt, &d.CreatedBy, &d.ArquivoNome); err != nil {
		return nil, err
	}
	return &d, nil
}

// erroDoAnexo traduz a chave estrangeira composta (empresa, arquivo): o anexo
// não existe nesta empresa.
func erroDoAnexo(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" && pg.ConstraintName != "" && pg.TableName == "supplier_documents" {
		return errorsuc.NewValidationError("o arquivo anexado não foi encontrado nesta empresa: envie o arquivo de novo")
	}
	return err
}

func (r *SupplierRepositorySQLC) AddDocument(ctx context.Context, supplierCode int64, d *entity.SupplierDocument) (*entity.SupplierDocument, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	salvo, err := lerDocumento(r.pool.QueryRow(ctx, `
		INSERT INTO supplier_documents AS d
		       (enterprise_id, supplier_id, doc_type, description, number, issued_at, valid_until, arquivo_id, created_by)
		SELECT s.enterprise_id, s.id, $3, $4, $5, $6, $7, $8, $9
		  FROM suppliers s WHERE s.code = $1 AND s.enterprise_id = $2
		RETURNING `+colunasDocumento,
		supplierCode, empresa, d.DocType, d.Description, d.Number, d.IssuedAt, d.ValidUntil, d.ArquivoID, d.CreatedBy))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", supplierCode))
	}
	if err != nil {
		return nil, erroDoAnexo(err)
	}
	return salvo, nil
}

func (r *SupplierRepositorySQLC) UpdateDocument(ctx context.Context, supplierCode int64, d *entity.SupplierDocument) (*entity.SupplierDocument, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	salvo, err := lerDocumento(r.pool.QueryRow(ctx, `
		UPDATE supplier_documents AS d
		   SET doc_type = $4, description = $5, number = $6, issued_at = $7, valid_until = $8, arquivo_id = $9
		  FROM suppliers s
		 WHERE d.id = $1 AND d.enterprise_id = $2 AND d.is_active
		   AND s.id = d.supplier_id AND s.enterprise_id = $2 AND s.code = $3
		RETURNING `+colunasDocumento,
		d.ID, empresa, supplierCode, d.DocType, d.Description, d.Number, d.IssuedAt, d.ValidUntil, d.ArquivoID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("documento %d não encontrado", d.ID))
	}
	if err != nil {
		return nil, erroDoAnexo(err)
	}
	return salvo, nil
}

func (r *SupplierRepositorySQLC) ListDocuments(ctx context.Context, supplierCode int64) ([]*entity.SupplierDocument, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT `+colunasDocumento+`
		  FROM supplier_documents d
		  JOIN suppliers s ON s.id = d.supplier_id AND s.enterprise_id = d.enterprise_id
		 WHERE d.enterprise_id = $1 AND s.code = $2 AND d.is_active
		 ORDER BY d.valid_until NULLS LAST, d.id`, empresa, supplierCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*entity.SupplierDocument{}
	for rows.Next() {
		d, err := lerDocumento(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *SupplierRepositorySQLC) DeactivateDocument(ctx context.Context, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE supplier_documents SET is_active = FALSE
		 WHERE id = $1 AND enterprise_id = $2 AND is_active`, id, empresa)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError(fmt.Sprintf("documento %d não encontrado", id))
	}
	return nil
}

func (r *SupplierRepositorySQLC) DocumentAlertDays(ctx context.Context) (int, error) {
	codigo, err := tenant.Code(ctx)
	if err != nil {
		return 0, err
	}
	return r.diasDeAvisoDaEmpresa(ctx, codigo)
}

func (r *SupplierRepositorySQLC) diasDeAvisoDaEmpresa(ctx context.Context, enterpriseCode int64) (int, error) {
	dias := 30
	err := r.pool.QueryRow(ctx, `SELECT document_alert_days FROM supplier_parameters WHERE enterprise_code = $1`, enterpriseCode).Scan(&dias)
	if errors.Is(err, pgx.ErrNoRows) {
		return 30, nil
	}
	return dias, err
}

func (r *SupplierRepositorySQLC) DocumentFile(ctx context.Context, id int64) (*uuid.UUID, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var f *uuid.UUID
	err = r.pool.QueryRow(ctx, `SELECT arquivo_id FROM supplier_documents
		 WHERE id = $1 AND enterprise_id = $2 AND is_active`, id, empresa).Scan(&f)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("documento %d não encontrado", id))
	}
	return f, err
}
