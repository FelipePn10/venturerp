package procurement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/procurement/contrato"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/tenant"
)

// ContratoProgramadoRepository guarda a programação dos contratos de
// fornecedor (supplier_contract_terms), as liberações e o histórico. Tudo
// pela empresa do contrato (enterprise_code); o calendário industrial e os
// valores manuais dos índices são pela empresa (enterprise_id).
type ContratoProgramadoRepository struct{ pool *pgxpool.Pool }

func NewContratoProgramado(pool *pgxpool.Pool) *ContratoProgramadoRepository {
	return &ContratoProgramadoRepository{pool: pool}
}

func (r *ContratoProgramadoRepository) HojeDaEmpresa(ctx context.Context) (time.Time, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return time.Time{}, err
	}
	var d time.Time
	if err := r.pool.QueryRow(ctx, `SELECT contrato_hoje($1)`, emp).Scan(&d); err != nil {
		return time.Time{}, fmt.Errorf("lendo o dia da empresa: %w", err)
	}
	return d, nil
}

func (r *ContratoProgramadoRepository) DiasUteis(ctx context.Context, de, ate time.Time) (func(time.Time) bool, error) {
	id, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT make_date(year, month, day), is_workday FROM industrial_calendar
		WHERE enterprise_id = $1 AND make_date(year, month, day) BETWEEN $2::date AND $3::date`, id, de, ate)
	if err != nil {
		return nil, fmt.Errorf("lendo o calendário industrial: %w", err)
	}
	defer rows.Close()
	cal := map[string]bool{}
	for rows.Next() {
		var d time.Time
		var util bool
		if err := rows.Scan(&d, &util); err != nil {
			return nil, err
		}
		cal[d.Format("2006-01-02")] = util
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return func(d time.Time) bool {
		if v, ok := cal[d.Format("2006-01-02")]; ok {
			return v
		}
		return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday
	}, nil
}

const sqlContratoProgramado = `
SELECT sc.id, sc.contract_number, sc.supplier_code, sc.status, sc.valid_from, sc.valid_to, sc.created_by,
       t.contract_id IS NOT NULL, COALESCE(t.contract_kind, 'MATERIAL'), COALESCE(t.term_months, 0), COALESCE(t.auto_renew, FALSE),
       t.renewal_cancelled_at IS NOT NULL, COALESCE(t.adjustment_index, ''), t.adjustment_fixed_pct,
       COALESCE(t.adjustment_every_months, 12), COALESCE(t.adjustment_allows_reduction, FALSE), t.next_adjustment_date,
       COALESCE(t.release_every_months, 0), COALESCE(t.release_rule, ''), COALESCE(t.release_day, 0), t.next_release_competence,
       COALESCE(t.payment_days, 0), t.warehouse_id
  FROM supplier_contracts sc
  LEFT JOIN supplier_contract_terms t ON t.contract_id = sc.id
 WHERE sc.id = $1 AND sc.enterprise_code = $2`

func (r *ContratoProgramadoRepository) Contrato(ctx context.Context, id int64) (*contrato.Programado, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	var c contrato.Programado
	t := &c.Termos
	err = r.pool.QueryRow(ctx, sqlContratoProgramado, id, emp).Scan(&c.ID, &c.Numero, &c.Fornecedor, &c.Status, &c.ValidFrom, &c.ValidTo, &c.Responsavel,
		&c.TemTermos, &t.Tipo, &t.PrazoMeses, &t.RenovaSozinho, &t.NaoRenovar, &t.Indice, &t.PercentualFixo, &t.MesesEntreReajustes, &t.PermiteReducao,
		&t.ProximoReajuste, &t.FrequenciaMeses, &t.Regra, &t.Dia, &t.ProximaCompetencia, &t.VencimentoDias, &c.Almoxarifado)
	if err != nil {
		return nil, naoEncontrado(fmt.Errorf("lendo o contrato %d: %w", id, err), fmt.Sprintf("contrato %d não encontrado", id))
	}
	if t.Indice == "" {
		t.MesesEntreReajustes = 0
	}
	rows, err := r.pool.Query(ctx, `SELECT id, item_code, mask, unit_price, release_qty FROM supplier_contract_items WHERE contract_id = $1 ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("lendo os itens do contrato %d: %w", id, err)
	}
	defer rows.Close()
	for rows.Next() {
		var it contrato.ItemProgramado
		if err := rows.Scan(&it.ID, &it.Item, &it.Mascara, &it.Preco, &it.PorLiberacao); err != nil {
			return nil, err
		}
		c.Itens = append(c.Itens, it)
	}
	return &c, rows.Err()
}

func (r *ContratoProgramadoRepository) SalvarTermos(ctx context.Context, id int64, t contrato.Termos, almox *int64, porLiberacao map[int64]decimal.Decimal, ator uuid.UUID) error {
	emp, err := empresa(ctx)
	if err != nil {
		return err
	}
	empID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var existe bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM supplier_contracts WHERE id = $1 AND enterprise_code = $2)`, id, emp).Scan(&existe); err != nil {
		return err
	}
	if !existe {
		return errorsuc.NewNotFoundError(fmt.Sprintf("contrato %d não encontrado", id))
	}
	if almox != nil {
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM warehouse WHERE id = $1 AND enterprise_id = $2)`, *almox, empID).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return errorsuc.NewValidationError(fmt.Sprintf("almoxarifado %d não encontrado nesta empresa", *almox))
		}
	}
	nulo := func(v int) *int {
		if v == 0 {
			return nil
		}
		return &v
	}
	texto := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	meses := t.MesesEntreReajustes
	if meses == 0 {
		meses = 12
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO supplier_contract_terms (contract_id, enterprise_code, contract_kind, term_months, auto_renew, adjustment_index,
		       adjustment_fixed_pct, adjustment_every_months, adjustment_allows_reduction, next_adjustment_date, release_every_months,
		       release_rule, release_day, next_release_competence, payment_days, warehouse_id, updated_by, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,now())
		ON CONFLICT (contract_id) DO UPDATE SET contract_kind = EXCLUDED.contract_kind, term_months = EXCLUDED.term_months,
		       auto_renew = EXCLUDED.auto_renew, adjustment_index = EXCLUDED.adjustment_index, adjustment_fixed_pct = EXCLUDED.adjustment_fixed_pct,
		       adjustment_every_months = EXCLUDED.adjustment_every_months, adjustment_allows_reduction = EXCLUDED.adjustment_allows_reduction,
		       next_adjustment_date = EXCLUDED.next_adjustment_date, release_every_months = EXCLUDED.release_every_months,
		       release_rule = EXCLUDED.release_rule, release_day = EXCLUDED.release_day, next_release_competence = EXCLUDED.next_release_competence,
		       payment_days = EXCLUDED.payment_days, warehouse_id = EXCLUDED.warehouse_id, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		id, emp, t.Tipo, nulo(t.PrazoMeses), t.RenovaSozinho, texto(t.Indice), t.PercentualFixo, meses, t.PermiteReducao, t.ProximoReajuste,
		nulo(t.FrequenciaMeses), texto(t.Regra), nulo(t.Dia), t.ProximaCompetencia, t.VencimentoDias, almox, ator)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "supplier_contract_terms_adjustment_index_fkey" {
		return errorsuc.NewValidationError(fmt.Sprintf("índice %q não existe: escolha um da lista", t.Indice))
	}
	if err != nil {
		return fmt.Errorf("gravando a programação do contrato %d: %w", id, err)
	}
	// Contrato sem fim de vigência ganha o fim pelo prazo: é dele que a
	// renovação automática conta.
	if t.PrazoMeses > 0 {
		if _, err := tx.Exec(ctx, `UPDATE supplier_contracts SET valid_to = (valid_from + make_interval(months => $3))::date - 1, updated_at = now()
			WHERE id = $1 AND enterprise_code = $2 AND valid_to IS NULL`, id, emp, t.PrazoMeses); err != nil {
			return fmt.Errorf("gravando o fim da vigência do contrato %d: %w", id, err)
		}
	}
	for item, q := range porLiberacao {
		if _, err := tx.Exec(ctx, `UPDATE supplier_contract_items SET release_qty = $3 WHERE id = $1 AND contract_id = $2`, item, id, q); err != nil {
			return fmt.Errorf("gravando a quantidade por liberação do item %d: %w", item, err)
		}
	}
	return tx.Commit(ctx)
}

func (r *ContratoProgramadoRepository) evento(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, emp, id int64, ev string, ref *time.Time, msg string, ator *uuid.UUID) error {
	_, err := q.Exec(ctx, `INSERT INTO supplier_contract_events (enterprise_code, contract_id, event, reference_date, message, created_by)
		VALUES ($1,$2,$3,$4,$5,$6)`, emp, id, ev, ref, msg, ator)
	return err
}

func (r *ContratoProgramadoRepository) MarcarNaoRenovar(ctx context.Context, id int64, nao bool, ator uuid.UUID) error {
	emp, err := empresa(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `INSERT INTO supplier_contract_terms (contract_id, enterprise_code)
		SELECT id, enterprise_code FROM supplier_contracts WHERE id = $1 AND enterprise_code = $2
		ON CONFLICT (contract_id) DO NOTHING`, id, emp)
	if err != nil {
		return err
	}
	_ = tag
	tag, err = tx.Exec(ctx, `UPDATE supplier_contract_terms SET renewal_cancelled_at = CASE WHEN $3 THEN now() END,
		renewal_cancelled_by = CASE WHEN $3 THEN $4::uuid END, updated_at = now()
		WHERE contract_id = $1 AND enterprise_code = $2 AND (renewal_cancelled_at IS NOT NULL) <> $3`, id, emp, nao, ator)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM supplier_contracts WHERE id = $1 AND enterprise_code = $2)`, id, emp).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return errorsuc.NewNotFoundError(fmt.Sprintf("contrato %d não encontrado", id))
		}
		return tx.Commit(ctx) // já estava assim
	}
	ev, msg := "NAO_RENOVAR", "avisado que o contrato não será renovado: vence no fim da vigência e para de liberar"
	if !nao {
		ev, msg = "RENOVAR_DE_NOVO", "a renovação automática voltou a valer"
	}
	if err := r.evento(ctx, tx, emp, id, ev, nil, msg, &ator); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *ContratoProgramadoRepository) Programados(ctx context.Context, apenas int64) ([]*contrato.Programado, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT sc.id FROM supplier_contracts sc JOIN supplier_contract_terms t ON t.contract_id = sc.id
		WHERE sc.enterprise_code = $1 AND sc.status = 'ACTIVE' AND ($2 = 0 OR sc.id = $2) ORDER BY sc.id`, emp, apenas)
	if err != nil {
		return nil, fmt.Errorf("listando os contratos programados: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := make([]*contrato.Programado, 0, len(ids))
	for _, id := range ids {
		c, err := r.Contrato(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (r *ContratoProgramadoRepository) Renovar(ctx context.Context, id int64, de, para time.Time, prazoMeses int) error {
	emp, err := empresa(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE supplier_contracts SET valid_to = $3, updated_at = now() WHERE id = $1 AND enterprise_code = $2 AND valid_to = $4`, id, emp, para, de)
	if err != nil {
		return fmt.Errorf("renovando o contrato %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return tx.Commit(ctx) // outro processamento já renovou
	}
	// O novo período traz de novo a quantidade de um período em cada linha.
	if _, err := tx.Exec(ctx, `UPDATE supplier_contract_items SET period_qty = COALESCE(period_qty, contracted_qty),
		contracted_qty = contracted_qty + COALESCE(period_qty, contracted_qty) WHERE contract_id = $1`, id); err != nil {
		return fmt.Errorf("repondo a quantidade do contrato %d: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO supplier_contract_events (enterprise_code, contract_id, event, reference_date, old_valid_to, new_valid_to, message)
		VALUES ($1,$2,'RENOVACAO',$3,$3,$4,$5)`, emp, id, de, para,
		fmt.Sprintf("renovado sozinho por mais %d meses: vigência até %s; a quantidade de um período foi somada ao contratado de cada item", prazoMeses, para.Format("02/01/2006"))); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// eventoUnico grava o evento só se o contrato ainda não tem o mesmo evento na mesma data.
func (r *ContratoProgramadoRepository) eventoUnico(ctx context.Context, id int64, ev string, ref time.Time, indice *string, msg string) error {
	emp, err := empresa(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO supplier_contract_events (enterprise_code, contract_id, event, reference_date, index_code, message)
		SELECT $1, $2, $3, $4, $5, $6
		 WHERE EXISTS (SELECT 1 FROM supplier_contracts WHERE id = $2 AND enterprise_code = $1)
		   AND NOT EXISTS (SELECT 1 FROM supplier_contract_events WHERE contract_id = $2 AND event = $3 AND reference_date = $4)`,
		emp, id, ev, ref, indice, msg)
	return err
}

func (r *ContratoProgramadoRepository) Vencido(ctx context.Context, id int64, fim time.Time) error {
	return r.eventoUnico(ctx, id, "VENCIDO", fim, nil, fmt.Sprintf("vigência terminou em %s sem renovação: o contrato não libera mais", fim.Format("02/01/2006")))
}

func (r *ContratoProgramadoRepository) AguardandoIndice(ctx context.Context, id int64, data time.Time, indice string, mensagem string) error {
	return r.eventoUnico(ctx, id, "AGUARDANDO_INDICE", data, &indice, mensagem)
}

// ValoresDoIndice: o valor da empresa (manual) vence o oficial.
func (r *ContratoProgramadoRepository) ValoresDoIndice(ctx context.Context, indice string, de, ate time.Time) (map[string]decimal.Decimal, error) {
	id, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT DISTINCT ON (competence) competence, percent FROM economic_index_values
		WHERE index_code = $1 AND (enterprise_id = $2 OR enterprise_id IS NULL) AND competence BETWEEN $3::date AND $4::date
		ORDER BY competence, enterprise_id NULLS LAST`, indice, id, de, ate)
	if err != nil {
		return nil, fmt.Errorf("lendo o índice %s: %w", indice, err)
	}
	defer rows.Close()
	out := map[string]decimal.Decimal{}
	for rows.Next() {
		var c time.Time
		var p decimal.Decimal
		if err := rows.Scan(&c, &p); err != nil {
			return nil, err
		}
		out[c.Format("2006-01-02")] = p
	}
	return out, rows.Err()
}

func (r *ContratoProgramadoRepository) AplicarReajuste(ctx context.Context, rj contrato.Reajuste) error {
	emp, err := empresa(ctx)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Trava a programação: dois processamentos ao mesmo tempo não reajustam duas vezes.
	var proximo *time.Time
	if err := tx.QueryRow(ctx, `SELECT next_adjustment_date FROM supplier_contract_terms WHERE contract_id = $1 AND enterprise_code = $2 FOR UPDATE`,
		rj.Contrato, emp).Scan(&proximo); err != nil {
		return naoEncontrado(err, fmt.Sprintf("contrato %d não encontrado", rj.Contrato))
	}
	if proximo == nil || !proximo.Equal(rj.Data) {
		return tx.Commit(ctx) // já reajustado
	}
	type preco struct {
		Item int64  `json:"item"`
		De   string `json:"de"`
		Para string `json:"para"`
	}
	precos := []preco{}
	for _, it := range rj.Itens {
		if _, err := tx.Exec(ctx, `UPDATE supplier_contract_items SET unit_price = $3 WHERE id = $1 AND contract_id = $2`, it.ItemID, rj.Contrato, it.Para); err != nil {
			return fmt.Errorf("reajustando o item %d: %w", it.Item, err)
		}
		precos = append(precos, preco{Item: it.Item, De: it.De.String(), Para: it.Para.String()})
	}
	js, _ := json.Marshal(precos)
	if _, err := tx.Exec(ctx, `UPDATE supplier_contract_terms SET next_adjustment_date = $3, updated_at = now() WHERE contract_id = $1 AND enterprise_code = $2`,
		rj.Contrato, emp, rj.Proximo); err != nil {
		return err
	}
	var indice *string
	if rj.Indice != contrato.IndiceFixo {
		indice = &rj.Indice
	}
	if _, err := tx.Exec(ctx, `INSERT INTO supplier_contract_events (enterprise_code, contract_id, event, reference_date, index_code, window_from, window_to, percent, prices, message)
		VALUES ($1,$2,'REAJUSTE',$3,$4,$5,$6,$7,$8,$9)`, emp, rj.Contrato, rj.Data, indice, rj.De, rj.Ate, rj.Pct, js, rj.Mensagem); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *ContratoProgramadoRepository) ReservarLiberacao(ctx context.Context, id int64, competencia, data time.Time, tipo string, forcar bool) (int64, procurement_uc.Reserva, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return 0, 0, err
	}
	var lib int64
	err = r.pool.QueryRow(ctx, `INSERT INTO supplier_contract_releases (enterprise_code, contract_id, competence, release_date, kind, status)
		SELECT $1, $2, $3, $4, $5, 'GERANDO' WHERE EXISTS (SELECT 1 FROM supplier_contracts WHERE id = $2 AND enterprise_code = $1)
		ON CONFLICT (contract_id, competence) DO UPDATE SET status = 'GERANDO', attempts = supplier_contract_releases.attempts + 1,
		       error = NULL, release_date = EXCLUDED.release_date, updated_at = now()
		 WHERE supplier_contract_releases.status = 'FALHOU'
		   AND ($6 OR supplier_contract_releases.updated_at < now() - interval '1 day')
		RETURNING id`, emp, id, competencia, data, tipo, forcar).Scan(&lib)
	if err == nil {
		return lib, procurement_uc.Gerar, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, fmt.Errorf("reservando a liberação de %s: %w", competencia.Format("01/2006"), err)
	}
	var status string
	if err := r.pool.QueryRow(ctx, `SELECT id, status FROM supplier_contract_releases WHERE contract_id = $1 AND competence = $2 AND enterprise_code = $3`,
		id, competencia, emp).Scan(&lib, &status); err != nil {
		return 0, 0, naoEncontrado(err, fmt.Sprintf("contrato %d não encontrado", id))
	}
	switch status {
	case "GERADA":
		return lib, procurement_uc.Pronta, nil
	case "FALHOU":
		return lib, procurement_uc.Esperar, nil
	}
	// Ficou GERANDO: ou outro processamento está gerando agora, ou parou entre
	// gerar o documento e anotá-lo. Passada meia hora — nunca antes, nem pelo
	// botão, para não duplicar o que está saindo —, procura o documento pela
	// marca que ele leva; achou, liga; não achou, gera de novo.
	if r, ok, err := r.recuperar(ctx, emp, lib); err != nil || ok {
		return lib, r, err
	}
	return lib, procurement_uc.Esperar, nil
}

func (r *ContratoProgramadoRepository) recuperar(ctx context.Context, emp, lib int64) (procurement_uc.Reserva, bool, error) {
	empID, err := tenant.ID(ctx)
	if err != nil {
		return 0, false, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback(ctx)
	var (
		kind, numero string
		comp         time.Time
		fornecedor   int64
	)
	err = tx.QueryRow(ctx, `SELECT l.kind, sc.contract_number, l.competence, sc.supplier_code
		  FROM supplier_contract_releases l JOIN supplier_contracts sc ON sc.id = l.contract_id
		 WHERE l.id = $1 AND l.enterprise_code = $2 AND l.status = 'GERANDO' AND l.updated_at < now() - interval '30 minutes'
		   FOR UPDATE OF l SKIP LOCKED`, lib, emp).Scan(&kind, &numero, &comp, &fornecedor)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil // ainda pode estar gerando
	}
	if err != nil {
		return 0, false, err
	}
	var doc *int64
	var valor *decimal.Decimal
	if kind == "PEDIDO" {
		marca := "Gerado pelo contrato " + numero + ", competência " + comp.Format("01/2006") + "."
		err = tx.QueryRow(ctx, `SELECT code, total_net FROM purchase_orders WHERE enterprise_code = $1 AND supplier_code = $2 AND notes = $3 AND status <> 'CANCELLED'
			ORDER BY code DESC LIMIT 1`, emp, fornecedor, marca).Scan(&doc, &valor)
	} else {
		err = tx.QueryRow(ctx, `SELECT id, valor_bruto FROM contas_pagar WHERE enterprise_id = $1 AND fornecedor_id = $2 AND tipo_documento = 'CONTRATO'
			AND numero_documento = $3 AND status <> 'CANCELADO' ORDER BY id DESC LIMIT 1`, empID, fornecedor, numero+"-"+comp.Format("200601")).Scan(&doc, &valor)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, fmt.Errorf("procurando o documento da liberação interrompida: %w", err)
	}
	if doc != nil {
		col := "purchase_order_code"
		if kind != "PEDIDO" {
			col = "payable_id"
		}
		if _, err := tx.Exec(ctx, `UPDATE supplier_contract_releases SET status = 'GERADA', `+col+` = $2, amount = $3, updated_at = now() WHERE id = $1`, lib, *doc, valor); err != nil {
			return 0, false, err
		}
		return procurement_uc.Pronta, true, tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `UPDATE supplier_contract_releases SET attempts = attempts + 1, updated_at = now() WHERE id = $1`, lib); err != nil {
		return 0, false, err
	}
	return procurement_uc.Gerar, true, tx.Commit(ctx)
}

func (r *ContratoProgramadoRepository) ConcluirLiberacao(ctx context.Context, lib int64, pedido, titulo *int64, valor decimal.Decimal) error {
	emp, err := empresa(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `UPDATE supplier_contract_releases SET status = 'GERADA', purchase_order_code = $3, payable_id = $4, amount = $5,
		error = NULL, updated_at = now() WHERE id = $1 AND enterprise_code = $2`, lib, emp, pedido, titulo, valor)
	return err
}

func (r *ContratoProgramadoRepository) FalhaNaLiberacao(ctx context.Context, lib int64, mensagem string) error {
	emp, err := empresa(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `UPDATE supplier_contract_releases SET status = 'FALHOU', error = $3, updated_at = now() WHERE id = $1 AND enterprise_code = $2`, lib, emp, mensagem)
	return err
}

func (r *ContratoProgramadoRepository) AvancarCompetencia(ctx context.Context, id int64, proxima time.Time) error {
	emp, err := empresa(ctx)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `UPDATE supplier_contract_terms SET next_release_competence = $3, updated_at = now()
		WHERE contract_id = $1 AND enterprise_code = $2 AND (next_release_competence IS NULL OR next_release_competence < $3)`, id, emp, proxima)
	return err
}

func (r *ContratoProgramadoRepository) Liberacoes(ctx context.Context, id int64) ([]contrato.LiberacaoGravada, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT l.competence, l.release_date, l.kind, l.status, l.purchase_order_code, l.payable_id, l.amount, COALESCE(l.error, ''), l.attempts,
		       COALESCE(po.status, '')
		  FROM supplier_contract_releases l
		  LEFT JOIN purchase_orders po ON po.code = l.purchase_order_code AND po.enterprise_code = l.enterprise_code
		 WHERE l.contract_id = $1 AND l.enterprise_code = $2 ORDER BY l.competence DESC`, id, emp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contrato.LiberacaoGravada
	for rows.Next() {
		var l contrato.LiberacaoGravada
		if err := rows.Scan(&l.Competencia, &l.Data, &l.Tipo, &l.Status, &l.Pedido, &l.Titulo, &l.Valor, &l.Erro, &l.Tentativas, &l.SituacaoDoPedido); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *ContratoProgramadoRepository) Eventos(ctx context.Context, id int64) ([]contrato.Evento, error) {
	emp, err := empresa(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT event, reference_date, COALESCE(index_code, ''), window_from, window_to, percent, old_valid_to, new_valid_to, message, created_at
		FROM supplier_contract_events WHERE contract_id = $1 AND enterprise_code = $2 ORDER BY created_at DESC, id DESC`, id, emp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contrato.Evento
	for rows.Next() {
		var e contrato.Evento
		if err := rows.Scan(&e.Evento, &e.Referencia, &e.Indice, &e.De, &e.Ate, &e.Pct, &e.FimAntigo, &e.FimNovo, &e.Mensagem, &e.Em); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PlanoDoFornecedor é a conta financeira do fornecedor nesta empresa
// (vínculo; sem ele, a padrão dos parâmetros de fornecedor), como plano de contas.
func (r *ContratoProgramadoRepository) PlanoDoFornecedor(ctx context.Context, fornecedor int64) (*int64, error) {
	id, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var plano *int64
	err = r.pool.QueryRow(ctx, `
		WITH emp AS (SELECT code FROM enterprise WHERE id = $1),
		conta AS (
		  SELECT COALESCE(
		    (SELECT NULLIF(btrim(se.financial_account), '') FROM supplier_enterprises se JOIN suppliers s ON s.id = se.supplier_id
		      WHERE s.code = $2 AND s.enterprise_id = $1 AND se.is_active AND se.enterprise_code = (SELECT code FROM emp) LIMIT 1),
		    (SELECT NULLIF(btrim(sp.default_financial_account), '') FROM supplier_parameters sp WHERE sp.enterprise_code = (SELECT code FROM emp))) AS c)
		SELECT pc.id FROM plano_contas pc, conta WHERE pc.enterprise_id = $1 AND pc.codigo = conta.c AND pc.is_active LIMIT 1`, id, fornecedor).Scan(&plano)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lendo a conta financeira do fornecedor %d: %w", fornecedor, err)
	}
	return plano, nil
}
