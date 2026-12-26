package financial

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/pagamento"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// PagamentosBanco guarda as remessas de pagamento CNAB 240 (migração 542).
type PagamentosBanco struct{ pool *pgxpool.Pool }

func NewPagamentosBanco(pool *pgxpool.Pool) *PagamentosBanco { return &PagamentosBanco{pool: pool} }

type consulta interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Título em aberto, ainda fora de remessa, com o favorecido: o líquido da folha
// traz o funcionário (CPF, conta, PIX); os demais, o fornecedor e a conta
// bancária/PIX PRINCIPAL dele (mig 562), em nome do titular da conta quando
// ele não é o próprio fornecedor; o bloqueio que alcança o pagamento e a forma
// de pagamento do título vão junto para o Resolver. contas_pagar.fornecedor_id é o CÓDIGO do
// fornecedor (suppliers.code), não o id.
const sqlTitulos = `
SELECT cp.id, COALESCE(cp.numero_documento, ''), cp.data_vencimento,
       cp.valor_bruto - COALESCE(cp.valor_pago, 0) - COALESCE(cp.desconto, 0) - COALESCE(cp.valor_adiantamento_abatido, 0),
       UPPER(COALESCE(cp.status_aprovacao, '')) = 'APROVADO',
       CASE WHEN pl.id IS NOT NULL THEN 'FOLHA' ELSE 'CONTAS_PAGAR' END,
       COALESCE(NULLIF(e.social_name, ''), e.name, NULLIF(sb.holder_name, ''), s.name, cp.numero_documento, ''),
       COALESCE(pd.cpf, NULLIF(regexp_replace(upper(COALESCE(sb.holder_document, '')), '[^0-9A-Z]', '', 'g'), ''), NULLIF(s.document_digits, ''), cp.fornecedor_cnpj, ''),
       COALESCE(pd.bank_code, sb.bank_code, ''), COALESCE(pd.bank_agency, sb.agency, ''),
       COALESCE(pd.bank_account, sb.account, ''), COALESCE(pd.pix_key, sb.pix_key, ''),
       COALESCE(cp.codigo_barras, ''),
       COALESCE(s.blocked AND s.block_scope IN ('TUDO', 'PAGAMENTO'), FALSE),
       COALESCE(cp.forma_pagamento, ''),
       COALESCE(s.default_payment_method, ''),
       EXISTS (SELECT 1 FROM supplier_bank_accounts b2
                WHERE b2.supplier_id = s.id AND b2.enterprise_id = s.enterprise_id AND b2.is_active),
       COALESCE(sb.aguardando, FALSE)
  FROM contas_pagar cp
  LEFT JOIN payroll_lines pl ON pl.conta_pagar_id = cp.id AND pl.enterprise_id = cp.enterprise_id AND pl.kind = 'LIQUIDO'
  LEFT JOIN employees e ON e.id = pl.employee_id AND e.enterprise_id = cp.enterprise_id
  LEFT JOIN employee_personal_data pd ON pd.employee_id = e.id AND pd.enterprise_id = e.enterprise_id
  LEFT JOIN suppliers s ON pl.id IS NULL AND s.code = cp.fornecedor_id AND s.enterprise_id = cp.enterprise_id
  LEFT JOIN LATERAL (
        SELECT b.bank_code, b.agency || COALESCE('-' || b.agency_digit, '') AS agency,
               b.account || COALESCE('-' || b.account_digit, '') AS account, b.pix_key,
               b.holder_name, b.holder_document, b.confirmada_em IS NULL AS aguardando
          FROM supplier_bank_accounts b
         WHERE b.supplier_id = s.id AND b.enterprise_id = s.enterprise_id AND b.is_active AND b.is_default) sb ON TRUE
 WHERE cp.enterprise_id = $1 AND cp.is_active AND UPPER(cp.status) IN ('PENDENTE', 'APROVADO', 'VENCIDO')
   AND NOT EXISTS (SELECT 1 FROM payment_remittance_items i
                    WHERE i.conta_pagar_id = cp.id AND i.status IN ('ENVIADO', 'AGENDADO', 'PAGO'))`

func lerTitulos(ctx context.Context, q consulta, sql string, args ...any) ([]pagamento.Titulo, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []pagamento.Titulo{}
	for rows.Next() {
		var t pagamento.Titulo
		if err := rows.Scan(&t.ContaPagarID, &t.Documento, &t.Vencimento, &t.Saldo, &t.Aprovado, &t.Origem, &t.Favorecido,
			&t.CPFCNPJ, &t.Banco, &t.Agencia, &t.Conta, &t.ChavePix, &t.CodigoBarras, &t.FornecedorBloqueado, &t.FormaPagamento, &t.FormaPadraoFornecedor, &t.FornecedorTemConta,
			&t.ContaAguardandoConfirmacao); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// contaDaEmpresa: banco/agência/conta da conta bancária da empresa.
func contaDaEmpresa(ctx context.Context, q consulta, empresa, conta int64, trava bool) (banco, agencia, numero, dv string, err error) {
	sql := `SELECT banco, agencia, conta, COALESCE(digito, '') FROM contas_bancarias WHERE enterprise_id = $1 AND id = $2 AND is_active`
	if trava {
		sql += ` FOR UPDATE`
	}
	err = q.QueryRow(ctx, sql, empresa, conta).Scan(&banco, &agencia, &numero, &dv)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errorsuc.NewNotFoundError("conta bancária não encontrada")
	}
	return
}

// Titulos em aberto e fora de remessa, vencendo até ate (zero = todos), já
// com o meio de pagamento resolvido para a conta bancária escolhida.
func (r *PagamentosBanco) Titulos(ctx context.Context, conta int64, ate time.Time) ([]pagamento.Titulo, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	banco, _, _, _, err := contaDaEmpresa(ctx, r.pool, empresa, conta, false)
	if err != nil {
		return nil, err
	}
	sql := sqlTitulos + ` AND ($2::date IS NULL OR cp.data_vencimento <= $2) ORDER BY cp.data_vencimento, cp.id`
	var limite *time.Time
	if !ate.IsZero() {
		limite = &ate
	}
	ts, err := lerTitulos(ctx, r.pool, sql, empresa, limite)
	for i := range ts {
		ts[i].Resolver(banco)
	}
	return ts, err
}

// SalvarCodigoBarras grava o código (44 dígitos) num título em aberto da empresa.
func (r *PagamentosBanco) SalvarCodigoBarras(ctx context.Context, id int64, cb string) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	var v *string
	if cb != "" {
		v = &cb
	}
	var enviado bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_remittance_items
		 WHERE enterprise_id = $1 AND conta_pagar_id = $2 AND status IN ('ENVIADO', 'AGENDADO'))`, empresa, id).Scan(&enviado); err != nil {
		return err
	}
	if enviado {
		return errorsuc.NewConflictError("o título está numa remessa enviada ao banco: cancele a remessa antes de trocar o código de barras")
	}
	// O código de barras diz para quem o banco paga: trocado no título já
	// aprovado, ele volta para a aprovação (o aprovador não viu este boleto).
	tag, err := r.pool.Exec(ctx, `UPDATE contas_pagar SET codigo_barras = $3::varchar, updated_at = NOW(),
		       status = CASE WHEN UPPER(status_aprovacao) = 'APROVADO' AND codigo_barras IS DISTINCT FROM $3::varchar AND UPPER(status) = 'APROVADO'
		                     THEN 'PENDENTE' ELSE status END,
		       aprovado_por = CASE WHEN UPPER(status_aprovacao) = 'APROVADO' AND codigo_barras IS DISTINCT FROM $3::varchar THEN NULL ELSE aprovado_por END,
		       data_aprovacao = CASE WHEN UPPER(status_aprovacao) = 'APROVADO' AND codigo_barras IS DISTINCT FROM $3::varchar THEN NULL ELSE data_aprovacao END,
		       status_aprovacao = CASE WHEN UPPER(status_aprovacao) = 'APROVADO' AND codigo_barras IS DISTINCT FROM $3::varchar THEN 'PENDENTE' ELSE status_aprovacao END
		 WHERE enterprise_id = $1 AND id = $2 AND is_active AND UPPER(status) IN ('PENDENTE', 'APROVADO', 'VENCIDO')
		   AND NOT EXISTS (SELECT 1 FROM payment_remittance_items i WHERE i.conta_pagar_id = contas_pagar.id AND i.status IN ('ENVIADO', 'AGENDADO'))`, empresa, id, v)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("título em aberto não encontrado")
	}
	return nil
}

// GerarRemessa grava a remessa e devolve o arquivo. Tudo numa transação: os
// títulos ficam travados e um título não entra em duas remessas.
func (r *PagamentosBanco) GerarRemessa(ctx context.Context, conta int64, convenio, agenciaDV string, data time.Time, ids []int64, by uuid.UUID) (*pagamento.Remessa, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	banco, agencia, numero, dv, err := contaDaEmpresa(ctx, tx, empresa, conta, true)
	if err != nil {
		return nil, err
	}
	var cnpj, razao string
	if err := tx.QueryRow(ctx, `SELECT cnpj_empresa, razao_social FROM fiscal_configs WHERE enterprise_id = $1`, empresa).Scan(&cnpj, &razao); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errorsuc.NewValidationError("a empresa ainda não tem CNPJ: preencha a Configuração Fiscal (VFIS0100)")
		}
		return nil, err
	}
	ts, err := lerTitulos(ctx, tx, sqlTitulos+` AND cp.id = ANY($2) ORDER BY cp.data_vencimento, cp.id FOR UPDATE OF cp`, empresa, ids)
	if err != nil {
		return nil, err
	}
	if len(ts) != len(ids) {
		return nil, errorsuc.NewConflictError("algum título já está em outra remessa, foi pago ou não é desta empresa: atualize a lista")
	}
	var problemas []string
	total := decimal.Zero
	for i := range ts {
		ts[i].Resolver(banco)
		if ts[i].Problema != "" {
			problemas = append(problemas, fmt.Sprintf("%s: %s", ts[i].Documento, ts[i].Problema))
		}
		total = total.Add(ts[i].Saldo)
	}
	if len(problemas) > 0 {
		return nil, errorsuc.NewValidationError("não dá para pagar pelo banco — " + strings.Join(problemas, "; "))
	}
	rem := &pagamento.Remessa{ContaBancariaID: conta, Data: data, Status: "GERADA", Total: total}
	if err := tx.QueryRow(ctx, `INSERT INTO payment_remittances
			(enterprise_id, conta_bancaria_id, nsa, convenio, agencia_dv, payment_date, total, content, created_by)
		VALUES ($1, $2, (SELECT COALESCE(MAX(nsa), 0) + 1 FROM payment_remittances WHERE enterprise_id = $1 AND conta_bancaria_id = $2),
		        $3, $4, $5, $6, '', $7)
		RETURNING id, nsa, created_at`, empresa, conta, convenio, agenciaDV, data, total, by).Scan(&rem.ID, &rem.NSA, &rem.CriadaEm); err != nil {
		return nil, err
	}
	pags := make([]pagamento.Pagamento, 0, len(ts))
	for _, t := range ts {
		it := pagamento.Item{ContaPagarID: t.ContaPagarID, Documento: t.Documento, Meio: t.Meio, Favorecido: t.Favorecido, Valor: t.Saldo, Status: "ENVIADO"}
		if err := tx.QueryRow(ctx, `INSERT INTO payment_remittance_items (enterprise_id, remittance_id, conta_pagar_id, method, payee, amount)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, empresa, rem.ID, t.ContaPagarID, t.Meio, truncarTexto(t.Favorecido, 120), t.Saldo).Scan(&it.ID); err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				return nil, errorsuc.NewConflictError("o título " + t.Documento + " entrou em outra remessa agora: atualize a lista")
			}
			return nil, err
		}
		rem.Itens = append(rem.Itens, it)
		pags = append(pags, t.Pagamento(strconv.FormatInt(it.ID, 10), data))
	}
	arq, err := pagamento.Gerar(pagamento.Config{Banco: banco, NomeBanco: pagamento.NomeDoBanco(banco), Empresa: razao, CNPJ: cnpj, Convenio: convenio,
		Agencia: agencia, AgenciaDV: agenciaDV, Conta: numero, ContaDV: dv, NSA: rem.NSA, Geracao: rem.CriadaEm}, pags)
	if err != nil {
		return nil, errorsuc.NewValidationError(err.Error())
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_remittances SET content = $2 WHERE id = $1`, rem.ID, arq); err != nil {
		return nil, err
	}
	// O convênio e o dígito usados ficam como padrão da conta para a próxima
	// (remessa sem convênio não apaga o que já estava lembrado).
	if _, err := tx.Exec(ctx, `INSERT INTO bank_account_cnab_settings (enterprise_id, conta_bancaria_id, convenio, agencia_dv, updated_by)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (enterprise_id, conta_bancaria_id) DO UPDATE SET convenio = EXCLUDED.convenio, agencia_dv = EXCLUDED.agencia_dv,
		       updated_by = EXCLUDED.updated_by, updated_at = NOW()
		 WHERE EXCLUDED.convenio <> ''`, empresa, conta, convenio, agenciaDV, by); err != nil {
		return nil, err
	}
	rem.Conteudo = arq
	rem.Itens = nil
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.Remessa(ctx, rem.ID, true)
}

func truncarTexto(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

const sqlRemessa = `SELECT r.id, r.conta_bancaria_id, COALESCE(cb.descricao, ''), r.nsa, r.payment_date, r.status, r.total, r.created_at,
       COUNT(i.id) FILTER (WHERE i.status = 'PAGO'), COUNT(i.id) FILTER (WHERE i.status = 'REJEITADO'), COUNT(i.id)
  FROM payment_remittances r
  JOIN contas_bancarias cb ON cb.id = r.conta_bancaria_id AND cb.enterprise_id = r.enterprise_id
  LEFT JOIN payment_remittance_items i ON i.remittance_id = r.id AND i.enterprise_id = r.enterprise_id
 WHERE r.enterprise_id = $1`

func lerRemessa(row pgx.Row) (*pagamento.Remessa, error) {
	var x pagamento.Remessa
	err := row.Scan(&x.ID, &x.ContaBancariaID, &x.Conta, &x.NSA, &x.Data, &x.Status, &x.Total, &x.CriadaEm, &x.Pagos, &x.Rejeitados, &x.Quantidade)
	return &x, err
}

// Remessas do ano.
func (r *PagamentosBanco) Remessas(ctx context.Context, ano int) ([]pagamento.Remessa, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, sqlRemessa+` AND EXTRACT(YEAR FROM r.payment_date) = $2 GROUP BY r.id, cb.descricao ORDER BY r.id DESC`, empresa, ano)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []pagamento.Remessa{}
	for rows.Next() {
		x, err := lerRemessa(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *x)
	}
	return out, rows.Err()
}

// Remessa com os itens; com o arquivo quando arquivo = true.
func (r *PagamentosBanco) Remessa(ctx context.Context, id int64, arquivo bool) (*pagamento.Remessa, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	x, err := lerRemessa(r.pool.QueryRow(ctx, sqlRemessa+` AND r.id = $2 GROUP BY r.id, cb.descricao`, empresa, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errorsuc.NewNotFoundError("remessa não encontrada")
	}
	if err != nil {
		return nil, err
	}
	if arquivo {
		if err := r.pool.QueryRow(ctx, `SELECT content FROM payment_remittances WHERE enterprise_id = $1 AND id = $2`, empresa, id).Scan(&x.Conteudo); err != nil {
			return nil, err
		}
	}
	rows, err := r.pool.Query(ctx, `SELECT i.id, i.conta_pagar_id, COALESCE(cp.numero_documento, ''), i.method, i.payee, i.amount, i.status,
	       COALESCE(i.occurrence, ''), i.paid_at, i.paid_amount
	  FROM payment_remittance_items i JOIN contas_pagar cp ON cp.id = i.conta_pagar_id AND cp.enterprise_id = i.enterprise_id
	 WHERE i.enterprise_id = $1 AND i.remittance_id = $2 ORDER BY i.id`, empresa, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	x.Itens = []pagamento.Item{}
	for rows.Next() {
		var it pagamento.Item
		if err := rows.Scan(&it.ID, &it.ContaPagarID, &it.Documento, &it.Meio, &it.Favorecido, &it.Valor, &it.Status,
			&it.Ocorrencia, &it.PagoEm, &it.ValorPago); err != nil {
			return nil, err
		}
		x.Itens = append(x.Itens, it)
	}
	return x, rows.Err()
}

// CancelarRemessa libera os títulos de uma remessa que o banco não processou.
func (r *PagamentosBanco) CancelarRemessa(ctx context.Context, id int64, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM payment_remittances WHERE enterprise_id = $1 AND id = $2 FOR UPDATE`, empresa, id).Scan(&status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errorsuc.NewNotFoundError("remessa não encontrada")
		}
		return err
	}
	if status != "GERADA" {
		return errorsuc.NewValidationError("a remessa já está cancelada")
	}
	var noBanco int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM payment_remittance_items WHERE enterprise_id = $1 AND remittance_id = $2 AND status IN ('AGENDADO', 'PAGO')`,
		empresa, id).Scan(&noBanco); err != nil {
		return err
	}
	if noBanco > 0 {
		return errorsuc.NewValidationError(fmt.Sprintf("%d pagamento(s) desta remessa já foram agendados ou pagos pelo banco: cancele no banco, não aqui", noBanco))
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_remittance_items SET status = 'CANCELADO', updated_at = NOW()
		 WHERE enterprise_id = $1 AND remittance_id = $2 AND status = 'ENVIADO'`, empresa, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_remittances SET status = 'CANCELADA', canceled_by = $3, canceled_at = NOW()
		 WHERE enterprise_id = $1 AND id = $2`, empresa, id, by); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ItemDoRetorno acha o item pelo "seu número" (id do item), só da empresa.
func (r *PagamentosBanco) ItemDoRetorno(ctx context.Context, id int64) (*pagamento.ItemRetorno, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var x pagamento.ItemRetorno
	err = r.pool.QueryRow(ctx, `SELECT i.id, i.conta_pagar_id, i.status, r.conta_bancaria_id, r.status, UPPER(cp.status), COALESCE(cp.numero_documento, ''), i.payee
	  FROM payment_remittance_items i
	  JOIN payment_remittances r ON r.id = i.remittance_id AND r.enterprise_id = i.enterprise_id
	  JOIN contas_pagar cp ON cp.id = i.conta_pagar_id AND cp.enterprise_id = i.enterprise_id
	 WHERE i.enterprise_id = $1 AND i.id = $2`, empresa, id).
		Scan(&x.ID, &x.ContaPagarID, &x.Status, &x.ContaBancariaID, &x.StatusRemessa, &x.StatusTitulo, &x.Documento, &x.Favorecido)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &x, err
}

// MarcarItem grava o que o banco disse do pagamento.
func (r *PagamentosBanco) MarcarItem(ctx context.Context, id int64, status, ocorrencia string, pagoEm *time.Time, valor *decimal.Decimal) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `UPDATE payment_remittance_items SET status = $3, occurrence = NULLIF($4, ''), paid_at = $5, paid_amount = $6, updated_at = NOW()
		 WHERE enterprise_id = $1 AND id = $2`, empresa, id, status, truncarTexto(ocorrencia, 200), pagoEm, valor)
	return err
}

// ConfigCNAB da conta: o gravado ou, sem configuração, o padrão com o convênio
// e o dígito da última remessa de pagamento da conta.
func (r *PagamentosBanco) ConfigCNAB(ctx context.Context, conta int64) (*pagamento.ConfigCNAB, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	if _, _, _, _, err := contaDaEmpresa(ctx, r.pool, empresa, conta, false); err != nil {
		return nil, err
	}
	c := pagamento.ConfigCNAB{ContaBancariaID: conta}
	err = r.pool.QueryRow(ctx, `SELECT convenio, agencia_dv, carteira, especie, ultimo_nsa_cobranca
		  FROM bank_account_cnab_settings WHERE enterprise_id = $1 AND conta_bancaria_id = $2`, empresa, conta).
		Scan(&c.Convenio, &c.AgenciaDV, &c.Carteira, &c.Especie, &c.UltimoNSACobranca)
	if errors.Is(err, pgx.ErrNoRows) {
		err = r.pool.QueryRow(ctx, `SELECT COALESCE((SELECT convenio FROM payment_remittances WHERE enterprise_id = $1 AND conta_bancaria_id = $2 ORDER BY nsa DESC LIMIT 1), ''),
			       COALESCE((SELECT agencia_dv FROM payment_remittances WHERE enterprise_id = $1 AND conta_bancaria_id = $2 ORDER BY nsa DESC LIMIT 1), '')`,
			empresa, conta).Scan(&c.Convenio, &c.AgenciaDV)
	}
	if err != nil {
		return nil, err
	}
	if err := c.Normalizar(); err != nil {
		return nil, err
	}
	return &c, nil
}

// SalvarConfigCNAB grava a configuração da conta (a conta tem de ser da empresa).
func (r *PagamentosBanco) SalvarConfigCNAB(ctx context.Context, c *pagamento.ConfigCNAB, by uuid.UUID) error {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `INSERT INTO bank_account_cnab_settings
			(enterprise_id, conta_bancaria_id, convenio, agencia_dv, carteira, especie, ultimo_nsa_cobranca, updated_by)
		SELECT $1, id, $3, $4, $5, $6, $7, $8 FROM contas_bancarias WHERE enterprise_id = $1 AND id = $2
		ON CONFLICT (enterprise_id, conta_bancaria_id) DO UPDATE SET convenio = EXCLUDED.convenio, agencia_dv = EXCLUDED.agencia_dv,
		       carteira = EXCLUDED.carteira, especie = EXCLUDED.especie,
		       -- não volta: outra pessoa pode ter reservado um número depois (ReservarNSACobranca)
		       ultimo_nsa_cobranca = GREATEST(bank_account_cnab_settings.ultimo_nsa_cobranca, EXCLUDED.ultimo_nsa_cobranca),
		       updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		empresa, c.ContaBancariaID, c.Convenio, c.AgenciaDV, c.Carteira, c.Especie, c.UltimoNSACobranca, by)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errorsuc.NewNotFoundError("conta bancária não encontrada")
	}
	return nil
}

// ReservarNSACobranca separa o número da próxima remessa de cobrança da conta
// numa só instrução (duas pessoas gerando ao mesmo tempo recebem números
// diferentes): o seguinte ao último usado, ou o pedido se for maior.
func (r *PagamentosBanco) ReservarNSACobranca(ctx context.Context, conta int64, minimo int, by uuid.UUID) (int, error) {
	empresa, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var nsa int
	err = r.pool.QueryRow(ctx, `INSERT INTO bank_account_cnab_settings (enterprise_id, conta_bancaria_id, ultimo_nsa_cobranca, updated_by)
		SELECT $1, id, GREATEST(1, $3), $4 FROM contas_bancarias WHERE enterprise_id = $1 AND id = $2
		ON CONFLICT (enterprise_id, conta_bancaria_id) DO UPDATE
		   SET ultimo_nsa_cobranca = GREATEST(bank_account_cnab_settings.ultimo_nsa_cobranca + 1, $3), updated_by = $4, updated_at = NOW()
		RETURNING ultimo_nsa_cobranca`, empresa, conta, minimo, by).Scan(&nsa)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errorsuc.NewNotFoundError("conta bancária não encontrada")
	}
	return nsa, err
}

// FusoDaEmpresa: o "hoje" da remessa é o da empresa, não o do servidor.
func (r *PagamentosBanco) FusoDaEmpresa(ctx context.Context) (*time.Location, error) {
	return tenant.Fuso(ctx, r.pool)
}
