package supplier

import (
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/supplier/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
	"github.com/jackc/pgx/v5"
)

// Colunas do cadastro acrescentadas depois do último `sqlc generate` (que não
// roda desde a migração 507): gravadas e lidas aqui, em pgx direto.

// marcarAutor informa ao gatilho do histórico (mig 564) quem altera e por quê.
func marcarAutor(ctx context.Context, tx pgx.Tx, motivo string) error {
	if _, err := tx.Exec(ctx, `SELECT set_config('venture.supplier_actor', $1, true)`, tenant.Ator(ctx)); err != nil {
		return fmt.Errorf("registrar o autor da alteração do fornecedor: %w", err)
	}
	if motivo != "" {
		if _, err := tx.Exec(ctx, `SELECT set_config('venture.supplier_reason', $1, true)`, motivo); err != nil {
			return fmt.Errorf("registrar o motivo da alteração do fornecedor: %w", err)
		}
	}
	return nil
}

// comAutor roda fn numa transação marcada com o autor.
func (r *SupplierRepositorySQLC) comAutor(ctx context.Context, motivo string, fn func(tx pgx.Tx) error) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := marcarAutor(ctx, tx, motivo); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// gravarCamposDoCadastro grava regime e forma de pagamento padrão. A situação
// na Receita só muda pela consulta, e o escopo do bloqueio só pelo bloqueio.
func gravarCamposDoCadastro(ctx context.Context, tx pgx.Tx, empresa int64, s *entity.Supplier) error {
	_, err := tx.Exec(ctx, `
		UPDATE suppliers
		   SET tax_regime = NULLIF($3, ''), default_payment_method = NULLIF($4, '')
		 WHERE code = $1 AND enterprise_id = $2`,
		s.Code, empresa, string(s.TaxRegime), string(s.DefaultPaymentMethod))
	if err != nil {
		return fmt.Errorf("gravando regime e forma de pagamento do fornecedor: %w", err)
	}
	return nil
}

// completarCadastro preenche nas entidades as colunas que o sqlc não lê.
func (r *SupplierRepositorySQLC) completarCadastro(ctx context.Context, empresa int64, lista ...*entity.Supplier) error {
	if len(lista) == 0 {
		return nil
	}
	porCodigo := make(map[int64]*entity.Supplier, len(lista))
	codigos := make([]int64, 0, len(lista))
	for _, s := range lista {
		if s != nil {
			porCodigo[s.Code] = s
			codigos = append(codigos, s.Code)
		}
	}
	rows, err := r.pool.Query(ctx, `
		SELECT code, COALESCE(tax_regime, ''), registration_status, registration_checked_at,
		       COALESCE(default_payment_method, ''), block_scope
		  FROM suppliers WHERE enterprise_id = $1 AND code = ANY($2)`, empresa, codigos)
	if err != nil {
		return fmt.Errorf("lendo o cadastro do fornecedor: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var code int64
		var regime, forma, escopo string
		var status *string
		var consulta *time.Time
		if err := rows.Scan(&code, &regime, &status, &consulta, &forma, &escopo); err != nil {
			return err
		}
		if s := porCodigo[code]; s != nil {
			s.TaxRegime = entity.TaxRegime(regime)
			s.RegistrationStatus = status
			s.RegistrationCheckedAt = consulta
			s.DefaultPaymentMethod = entity.PaymentMethod(forma)
			s.BlockScope = entity.BlockScope(escopo)
		}
	}
	return rows.Err()
}

func (r *SupplierRepositorySQLC) BlockSupplier(ctx context.Context, code int64, reason string, scope entity.BlockScope) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	return r.comAutor(ctx, reason, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE suppliers SET blocked = TRUE, block_reason = $3, block_scope = $4, updated_at = NOW()
			 WHERE code = $1 AND enterprise_id = $2`, code, empresa, reason, string(scope))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", code))
		}
		return nil
	})
}

func (r *SupplierRepositorySQLC) UnblockSupplier(ctx context.Context, code int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	return r.comAutor(ctx, "", func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE suppliers SET blocked = FALSE, block_reason = NULL, block_scope = 'TUDO', updated_at = NOW()
			 WHERE code = $1 AND enterprise_id = $2`, code, empresa)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", code))
		}
		return nil
	})
}

// ── Contas bancárias / PIX ──────────────────────────────────────────────────

const colunasConta = `c.id, c.supplier_id, c.bank_code, c.agency, c.agency_digit, c.account, c.account_digit,
	c.account_type, c.holder_name, c.holder_document, c.pix_key_type, c.pix_key, c.is_default, c.is_active,
	c.created_at, c.created_by, c.alterada_por, c.alterada_em, c.confirmada_em, c.confirmada_por`

func lerConta(row pgx.Row) (*entity.SupplierBankAccount, error) {
	var c entity.SupplierBankAccount
	if err := row.Scan(&c.ID, &c.SupplierID, &c.BankCode, &c.Agency, &c.AgencyDigit, &c.Account, &c.AccountDigit,
		&c.AccountType, &c.HolderName, &c.HolderDocument, &c.PixKeyType, &c.PixKey, &c.IsDefault, &c.IsActive,
		&c.CreatedAt, &c.CreatedBy, &c.AlteradaPor, &c.AlteradaEm, &c.ConfirmadaEm, &c.ConfirmadaPor); err != nil {
		return nil, err
	}
	return &c, nil
}

// desmarcarPadrao tira a marca de padrão das outras contas do fornecedor.
func desmarcarPadrao(ctx context.Context, tx pgx.Tx, empresa, supplierID, exceto int64) error {
	_, err := tx.Exec(ctx, `UPDATE supplier_bank_accounts SET is_default = FALSE
		 WHERE enterprise_id = $1 AND supplier_id = $2 AND id <> $3 AND is_default`, empresa, supplierID, exceto)
	return err
}

func (r *SupplierRepositorySQLC) AddBankAccount(ctx context.Context, supplierCode int64, c *entity.SupplierBankAccount) (*entity.SupplierBankAccount, error) {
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
	if c.IsDefault {
		var supplierID int64
		if err := tx.QueryRow(ctx, `SELECT id FROM suppliers WHERE code = $1 AND enterprise_id = $2`, supplierCode, empresa).Scan(&supplierID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", supplierCode))
			}
			return nil, err
		}
		if err := desmarcarPadrao(ctx, tx, empresa, supplierID, 0); err != nil {
			return nil, err
		}
	}
	// O fornecedor tem de ser da empresa: sem ele, nada é gravado.
	criada, err := lerConta(tx.QueryRow(ctx, `
		INSERT INTO supplier_bank_accounts AS c
		       (enterprise_id, supplier_id, bank_code, agency, agency_digit, account, account_digit, account_type,
		        holder_name, holder_document, pix_key_type, pix_key, is_default, created_by)
		SELECT s.enterprise_id, s.id, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14
		  FROM suppliers s WHERE s.code = $1 AND s.enterprise_id = $2
		RETURNING `+colunasConta,
		supplierCode, empresa, c.BankCode, c.Agency, c.AgencyDigit, c.Account, c.AccountDigit, c.AccountType,
		c.HolderName, c.HolderDocument, c.PixKeyType, c.PixKey, c.IsDefault, c.CreatedBy))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", supplierCode))
	}
	if err != nil {
		return nil, fmt.Errorf("gravando a conta do fornecedor: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return criada, nil
}

func (r *SupplierRepositorySQLC) UpdateBankAccount(ctx context.Context, supplierCode int64, c *entity.SupplierBankAccount) (*entity.SupplierBankAccount, error) {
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
	// Promover a principal: a anterior sai ANTES — o índice único da principal é
	// conferido linha a linha e recusaria duas ao mesmo tempo.
	if c.IsDefault {
		var supplierID int64
		err := tx.QueryRow(ctx, `SELECT c.supplier_id FROM supplier_bank_accounts c
			  JOIN suppliers s ON s.id = c.supplier_id AND s.enterprise_id = c.enterprise_id
			 WHERE c.id = $1 AND c.enterprise_id = $2 AND c.is_active AND s.code = $3`, c.ID, empresa, supplierCode).Scan(&supplierID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errorsuc.NewNotFoundError(fmt.Sprintf("conta bancária %d não encontrada", c.ID))
		}
		if err != nil {
			return nil, err
		}
		if err := desmarcarPadrao(ctx, tx, empresa, supplierID, c.ID); err != nil {
			return nil, err
		}
	}
	// A conta tem de ser do fornecedor informado E da empresa do contexto.
	salva, err := lerConta(tx.QueryRow(ctx, `
		UPDATE supplier_bank_accounts AS c
		   SET bank_code = $4, agency = $5, agency_digit = $6, account = $7, account_digit = $8, account_type = $9,
		       holder_name = $10, holder_document = $11, pix_key_type = $12, pix_key = $13, is_default = $14
		  FROM suppliers s
		 WHERE c.id = $1 AND c.enterprise_id = $2 AND c.is_active
		   AND s.id = c.supplier_id AND s.enterprise_id = $2 AND s.code = $3
		RETURNING `+colunasConta,
		c.ID, empresa, supplierCode, c.BankCode, c.Agency, c.AgencyDigit, c.Account, c.AccountDigit, c.AccountType,
		c.HolderName, c.HolderDocument, c.PixKeyType, c.PixKey, c.IsDefault))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("conta bancária %d não encontrada", c.ID))
	}
	if err != nil {
		return nil, fmt.Errorf("alterando a conta do fornecedor: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return salva, nil
}

func (r *SupplierRepositorySQLC) ListBankAccounts(ctx context.Context, supplierCode int64) ([]*entity.SupplierBankAccount, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT `+colunasConta+`
		  FROM supplier_bank_accounts c
		  JOIN suppliers s ON s.id = c.supplier_id AND s.enterprise_id = c.enterprise_id
		 WHERE c.enterprise_id = $1 AND s.code = $2 AND c.is_active
		 ORDER BY c.is_default DESC, c.id`, empresa, supplierCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*entity.SupplierBankAccount{}
	for rows.Next() {
		c, err := lerConta(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *SupplierRepositorySQLC) DeactivateBankAccount(ctx context.Context, id int64) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	return r.comAutor(ctx, "", func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE supplier_bank_accounts SET is_active = FALSE, is_default = FALSE
			 WHERE id = $1 AND enterprise_id = $2 AND is_active`, id, empresa)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errorsuc.NewNotFoundError(fmt.Sprintf("conta bancária %d não encontrada", id))
		}
		return nil
	})
}

// ConfirmBankAccount: outra pessoa da empresa confere a conta incluída ou
// alterada (dupla confirmação). O gatilho da migração 584 também recusa a
// confirmação de quem alterou, por qualquer caminho.
func (r *SupplierRepositorySQLC) ConfirmBankAccount(ctx context.Context, id int64) (*entity.SupplierBankAccount, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	ator, err := uuid.Parse(tenant.Ator(ctx))
	if err != nil {
		return nil, errorsuc.ErrUnauthorized
	}
	var c *entity.SupplierBankAccount
	err = r.comAutor(ctx, "confirmação da conta bancária", func(tx pgx.Tx) error {
		atual, err := lerConta(tx.QueryRow(ctx, `SELECT `+colunasConta+` FROM supplier_bank_accounts c
			 WHERE c.id = $1 AND c.enterprise_id = $2 AND c.is_active FOR UPDATE`, id, empresa))
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewNotFoundError(fmt.Sprintf("conta bancária %d não encontrada", id))
		}
		if err != nil {
			return err
		}
		if !atual.AguardandoConfirmacao() {
			return errorsuc.NewConflictError("esta conta bancária já está confirmada")
		}
		// Quem mexeu nos dados de pagamento desde a última confirmação, e não só
		// o último, não confirma (a trava do banco também recusa; aqui sai com o
		// motivo, em vez do erro genérico da restrição).
		var mexeu bool
		if err := tx.QueryRow(ctx, `SELECT $2 = ANY(alterada_por_todos) FROM supplier_bank_accounts WHERE id = $1`, id, ator).Scan(&mexeu); err != nil {
			return err
		}
		if mexeu || (atual.AlteradaPor != nil && *atual.AlteradaPor == ator) {
			return errorsuc.NewValidationError("você incluiu ou alterou esta conta bancária: a confirmação tem de ser de outra pessoa")
		}
		c, err = lerConta(tx.QueryRow(ctx, `UPDATE supplier_bank_accounts AS c SET confirmada_em = NOW(), confirmada_por = $3
			 WHERE c.id = $1 AND c.enterprise_id = $2 RETURNING `+colunasConta, id, empresa, ator))
		return err
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (r *SupplierRepositorySQLC) GetDefaultBankAccount(ctx context.Context, supplierCode int64) (*entity.SupplierBankAccount, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	c, err := lerConta(r.pool.QueryRow(ctx, `
		SELECT `+colunasConta+`
		  FROM supplier_bank_accounts c
		  JOIN suppliers s ON s.id = c.supplier_id AND s.enterprise_id = c.enterprise_id
		 WHERE c.enterprise_id = $1 AND s.code = $2 AND c.is_active AND c.is_default`, empresa, supplierCode))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return c, err
}

// FormaDePagamentoPadrao devolve a forma de pagamento padrão do fornecedor da
// empresa do contexto ("" quando não informada ou o fornecedor não é da empresa).
func (r *SupplierRepositorySQLC) FormaDePagamentoPadrao(ctx context.Context, supplierCode int64) (string, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return "", err
	}
	var forma string
	err = r.pool.QueryRow(ctx, `SELECT COALESCE(default_payment_method, '') FROM suppliers
		 WHERE code = $1 AND enterprise_id = $2`, supplierCode, empresa).Scan(&forma)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return forma, err
}

// ── Histórico ───────────────────────────────────────────────────────────────

func (r *SupplierRepositorySQLC) ListHistory(ctx context.Context, supplierCode int64, limit int) ([]*entity.SupplierHistoryEntry, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT h.id, h.evento, h.campo, h.antes, h.depois, h.motivo, h.por, u.name, h.ocorrido_em
		  FROM supplier_history h
		  LEFT JOIN users u ON u.id = h.por
		 WHERE h.enterprise_id = $1 AND h.supplier_code = $2
		   -- O código pode ter sido reaproveitado depois de uma exclusão: vale só o
		   -- histórico a partir da última criação desse código.
		   AND h.id >= COALESCE((SELECT MAX(c.id) FROM supplier_history c
		                          WHERE c.enterprise_id = $1 AND c.supplier_code = $2 AND c.evento = 'CRIACAO'), 0)
		 ORDER BY h.ocorrido_em DESC, h.id DESC
		 LIMIT $3`, empresa, supplierCode, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*entity.SupplierHistoryEntry{}
	for rows.Next() {
		var h entity.SupplierHistoryEntry
		if err := rows.Scan(&h.ID, &h.Evento, &h.Campo, &h.Antes, &h.Depois, &h.Motivo, &h.Por, &h.PorNome, &h.OcorridoEm); err != nil {
			return nil, err
		}
		out = append(out, &h)
	}
	return out, rows.Err()
}

// GravarConsultaReceita grava situação, data da consulta e regime (o MEI
// acompanha o regime), com o motivo "consulta à Receita" no histórico.
func (r *SupplierRepositorySQLC) GravarConsultaReceita(ctx context.Context, code int64, status string, regime entity.TaxRegime) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	return r.comAutor(ctx, "consulta à Receita", func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE suppliers
			   SET registration_status = NULLIF($3, ''), registration_checked_at = NOW(),
			       -- regime vazio = a Receita não informou: fica o gravado
			       tax_regime = COALESCE(NULLIF($4, ''), tax_regime),
			       is_mei = CASE WHEN $4 = '' THEN is_mei ELSE $4 = 'MEI' END, updated_at = NOW()
			 WHERE code = $1 AND enterprise_id = $2`, code, empresa, status, string(regime))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado", code))
		}
		return nil
	})
}
