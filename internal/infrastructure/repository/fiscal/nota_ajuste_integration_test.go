//go:build integration

package fiscal_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	dom "github.com/FelipePn10/panossoerp/internal/domain/devolucaovenda"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	devpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/devolucaovenda"
	fiscalrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Nota de crédito da reforma: gravada com o cClassTrib da venda, somada por
// linha para o teto, abate o título da venda uma vez só — e nada disso cruza
// de uma empresa para a outra.
func TestNotaDeCreditoPorEmpresa(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		ids := []int64{a.ID, b.ID}
		pool.Exec(ctx, `DELETE FROM fiscal_return_settlements WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(ctx, `DELETE FROM contas_receber WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(ctx, `DELETE FROM fiscal_exit_items WHERE fiscal_exit_id IN (SELECT id FROM fiscal_exits WHERE enterprise_id = ANY($1))`, ids)
		pool.Exec(ctx, `UPDATE fiscal_exits SET nota_ajustada_id = NULL, tipo_nota_ajuste = NULL, finalidade = 1 WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(ctx, `DELETE FROM fiscal_exits WHERE enterprise_id = ANY($1)`, ids)
	})
	repo := fiscalrepo.NewNotaAjustePG(pool)
	d := decimal.RequireFromString
	emissao := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)

	var vendaID, linhaID int64
	if err := pool.QueryRow(ctx, `INSERT INTO fiscal_exits(numero_nf, data_emissao, cfop, natureza_operacao, valor_total, status, created_by, enterprise_id, chave_acesso)
		VALUES ($1, $2::date, '5101', 'Venda', 1000, 'AUTHORIZED', $3, $4, '41270100000000000000550010000000011000000011') RETURNING id`,
		testutil.UniqueCode()%1_000_000, emissao, ator, a.ID).Scan(&vendaID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO fiscal_exit_items(fiscal_exit_id, sequence, cfop, quantity, unit_price, total_price) VALUES ($1, 1, '5101', 10, 100, 1000) RETURNING id`,
		vendaID).Scan(&linhaID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO contas_receber(numero_documento, fiscal_exit_id, data_emissao, data_vencimento, valor_bruto, valor_recebido, status, is_active, criado_por, enterprise_id)
		VALUES ('NF-1', $1, $2::date, $2::date, 1000, 0, 'PENDENTE', TRUE, $3, $4)`, vendaID, emissao, ator, a.ID)

	nota := func(empresa testutil.Empresa, valor string) (*entity.FiscalExit, []*entity.FiscalExitItem) {
		tipo, codigo, venda, ct, origem := 0, "04", vendaID, "000001", linhaID
		n := &entity.FiscalExit{DataEmissao: emissao, Cfop: "1949", NaturezaOperacao: "Nota de crédito", Finalidade: 5, TipoDocumento: &tipo,
			TipoNotaAjuste: &codigo, NotaAjustadaID: &venda, Status: entity.ExitStatusDraft, CreatedBy: ator, ValorProdutos: d(valor), ValorTotal: d(valor)}
		return n, []*entity.FiscalExitItem{{Sequence: 1, Cfop: "1949", Quantity: d("10"), UnitPrice: d(valor).Div(d("10")), TotalPrice: d(valor),
			OrigemMercadoria: "0", FiscalExitItemOrigemID: &origem, ClassTribIBSCBS: &ct}}
	}

	// B não pendura nota na venda da A (a venda não existe para B; o gatilho da 554 ainda barra com 23503).
	nb, ib := nota(b, "10")
	if _, err := repo.GravarNotaDeAjuste(b.Ctx, nb, ib); err == nil || !strings.Contains(err.Error(), "não encontrada") {
		t.Fatalf("B gravou nota de crédito sobre a venda da A: %v", err)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_exits(numero_nf, data_emissao, cfop, natureza_operacao, status, created_by, enterprise_id, finalidade, tipo_nota_ajuste, nota_ajustada_id)
		VALUES (1, $1::date, '1949', 'x', 'DRAFT', $2, $3, 5, '04', $4)`, emissao, ator, b.ID, vendaID); err == nil || !strings.Contains(err.Error(), "23503") {
		t.Fatalf("gatilho: B referenciou a venda da A direto no banco: %v", err)
	}

	na, ia := nota(a, "100")
	criada, err := repo.GravarNotaDeAjuste(a.Ctx, na, ia)
	if err != nil {
		t.Fatal(err)
	}
	var classTrib string
	if err := pool.QueryRow(ctx, `SELECT ibscbs_cclass_trib FROM fiscal_exit_items WHERE fiscal_exit_id = $1`, criada.ID).Scan(&classTrib); err != nil || classTrib != "000001" {
		t.Fatalf("cClassTrib da linha: %q %v", classTrib, err)
	}
	if aj, err := repo.AjustadoPorLinha(a.Ctx, vendaID, 5); err != nil || !aj[linhaID].Equal(d("100")) {
		t.Fatalf("A: ajustado por linha %v %v", aj, err)
	}
	if aj, err := repo.AjustadoPorLinha(b.Ctx, vendaID, 5); err != nil || len(aj) != 0 {
		t.Fatalf("B viu o ajuste da A: %v %v", aj, err)
	}

	// Autorizada com IBS 0,10 e CBS 10,40: o cliente deixa de pagar 110,50.
	testutil.Exec(t, pool, `UPDATE fiscal_exits SET status = 'AUTHORIZED', valor_ibs = 0.10, valor_cbs = 10.40 WHERE id = $1`, criada.ID)
	if _, err := repo.AbaterNotaDeCredito(b.Ctx, criada.ID, emissao, ator); err == nil {
		t.Fatal("B abateu com a nota de crédito da A")
	}
	if tem, _ := repo.TemAbatimento(b.Ctx, criada.ID); tem {
		t.Fatal("B viu o abatimento da A")
	}
	ab, err := repo.AbaterNotaDeCredito(a.Ctx, criada.ID, emissao, ator)
	if err != nil || ab.JaFeito || !ab.Abatido.Equal(d("110.5")) || !ab.CreditoCliente.IsZero() {
		t.Fatalf("abatimento: %+v %v", ab, err)
	}
	var desconto decimal.Decimal
	if err := pool.QueryRow(ctx, `SELECT desconto FROM contas_receber WHERE fiscal_exit_id = $1`, vendaID).Scan(&desconto); err != nil || !desconto.Equal(d("110.5")) {
		t.Fatalf("desconto no título: %s %v", desconto, err)
	}
	if ab, err := repo.AbaterNotaDeCredito(a.Ctx, criada.ID, emissao, ator); err != nil || !ab.JaFeito {
		t.Fatalf("repetir não abate de novo: %+v %v", ab, err)
	}
	if tem, err := repo.TemAbatimento(a.Ctx, criada.ID); err != nil || !tem {
		t.Fatalf("A: tem abatimento %v %v", tem, err)
	}
	if err := pool.QueryRow(ctx, `SELECT desconto FROM contas_receber WHERE fiscal_exit_id = $1`, vendaID).Scan(&desconto); err != nil || !desconto.Equal(d("110.5")) {
		t.Fatalf("o desconto dobrou: %s %v", desconto, err)
	}
	// Revisão do PR #339: a autorização devolve a nota com o tipo do ajuste e a
	// venda — sem eles o crédito de multa e juros (01) caía no abatimento.
	autorizada, err := fiscalrepo.NewFiscalRepositoryPG(pool).UpdateExitAuthorization(a.Ctx, criada.ID, "41270100000000000000550010000000021000000021", "1", "ref", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if autorizada.TipoNotaAjuste == nil || *autorizada.TipoNotaAjuste != "04" || autorizada.NotaAjustadaID == nil || *autorizada.NotaAjustadaID != vendaID {
		t.Fatalf("autorização sem o tipo do ajuste ou a venda: tipo=%v venda=%v", autorizada.TipoNotaAjuste, autorizada.NotaAjustadaID)
	}
}

// O teto da nota de crédito é conferido na gravação, com a venda travada:
// desconta o que já foi devolvido (proporcional à quantidade) e duas notas
// pedidas ao mesmo tempo não passam juntas do valor da linha.
func TestNotaDeCreditoTetoComDevolucaoEConcorrencia(t *testing.T) {
	pool := testutil.Pool(t)
	ctx := context.Background()
	ator := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		ids := []int64{a.ID, b.ID}
		pool.Exec(ctx, `DELETE FROM devolucoes_venda_itens WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(ctx, `DELETE FROM devolucoes_venda WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(ctx, `DELETE FROM fiscal_exit_items WHERE fiscal_exit_id IN (SELECT id FROM fiscal_exits WHERE enterprise_id = ANY($1))`, ids)
		pool.Exec(ctx, `UPDATE fiscal_exits SET nota_ajustada_id = NULL, tipo_nota_ajuste = NULL, finalidade = 1 WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(ctx, `DELETE FROM fiscal_exits WHERE enterprise_id = ANY($1)`, ids)
	})
	repo := fiscalrepo.NewNotaAjustePG(pool)
	d := decimal.RequireFromString
	emissao := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	var vendaID, linhaID int64
	if err := pool.QueryRow(ctx, `INSERT INTO fiscal_exits(numero_nf, data_emissao, cfop, natureza_operacao, valor_total, status, created_by, enterprise_id, chave_acesso)
		VALUES ($1, $2::date, '5101', 'Venda', 1000, 'AUTHORIZED', $3, $4, '41270100000000000000550010000000021000000021') RETURNING id`,
		testutil.UniqueCode()%1_000_000, emissao, ator, a.ID).Scan(&vendaID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO fiscal_exit_items(fiscal_exit_id, sequence, cfop, quantity, unit_price, total_price) VALUES ($1, 1, '5101', 10, 100, 1000) RETURNING id`,
		vendaID).Scan(&linhaID); err != nil {
		t.Fatal(err)
	}
	nota := func(valor string) (*entity.FiscalExit, []*entity.FiscalExitItem) {
		tipo, codigo, venda, origem := 0, "04", vendaID, linhaID
		n := &entity.FiscalExit{DataEmissao: emissao, Cfop: "1949", NaturezaOperacao: "Nota de crédito", Finalidade: 5, TipoDocumento: &tipo,
			TipoNotaAjuste: &codigo, NotaAjustadaID: &venda, Status: entity.ExitStatusDraft, CreatedBy: ator, ValorProdutos: d(valor), ValorTotal: d(valor)}
		return n, []*entity.FiscalExitItem{{Sequence: 1, Cfop: "1949", Quantity: d("10"), UnitPrice: d(valor).Div(d("10")), TotalPrice: d(valor),
			OrigemMercadoria: "0", FiscalExitItemOrigemID: &origem}}
	}

	// Duas notas de 400 ao mesmo tempo sobre a linha de 1.000: cabem as duas.
	// Depois, com 4 de 10 unidades devolvidas (resta 600 − 800 = nada), uma de 1 não cabe.
	var wg sync.WaitGroup
	erros := make([]error, 3)
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			n, it := nota("400")
			_, erros[i] = repo.GravarNotaDeAjuste(a.Ctx, n, it)
		}(i)
	}
	wg.Wait()
	passaram := 0
	for _, e := range erros {
		if e == nil {
			passaram++
		} else if !strings.Contains(e.Error(), "resta") {
			t.Fatalf("erro inesperado: %v", e)
		}
	}
	if passaram != 2 {
		t.Fatalf("três notas de 400 simultâneas na linha de 1.000: passaram %d, quer 2", passaram)
	}

	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	var devID int64
	if err := pool.QueryRow(ctx, `INSERT INTO devolucoes_venda(enterprise_id, numero, fiscal_exit_id, modo, situacao, motivo, warehouse_id, created_by)
		VALUES ($1, $2, $3, 'NF_CLIENTE', 'RASCUNHO', 'DEFEITO', $4, $5) RETURNING id`, a.ID, testutil.UniqueCode()%1_000_000, vendaID, almox, ator).Scan(&devID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO devolucoes_venda_itens(enterprise_id, devolucao_id, fiscal_exit_item_id, quantidade, valor_produtos, valor_total) VALUES ($1, $2, $3, 1, 100, 100)`,
		a.ID, devID, linhaID)
	if dev, err := repo.DevolvidoPorLinha(a.Ctx, vendaID); err != nil || !dev[linhaID].Equal(d("100")) {
		t.Fatalf("devolvido da linha (1 de 10 de R$ 1.000): %v %v", dev, err)
	}
	if dev, err := repo.DevolvidoPorLinha(b.Ctx, vendaID); err != nil || len(dev) != 0 {
		t.Fatalf("B não lê a devolução da A: %v %v", dev, err)
	}
	// 1 de 10 devolvida: a linha vale 900, já creditados 800 → cabem 100, não 150.
	if n, it := nota("150"); true {
		if _, err := repo.GravarNotaDeAjuste(a.Ctx, n, it); err == nil || !strings.Contains(err.Error(), "100,00") {
			t.Fatalf("crédito acima do que resta depois da devolução: %v", err)
		}
	}
	if n, it := nota("100"); true {
		if _, err := repo.GravarNotaDeAjuste(a.Ctx, n, it); err != nil {
			t.Fatalf("crédito do que resta: %v", err)
		}
	}
	// Crédito 01 (multa e juros) não tem teto e não consome o saldo da linha.
	if n, it := nota("500"); true {
		um := "01"
		n.TipoNotaAjuste = &um
		if _, err := repo.GravarNotaDeAjuste(a.Ctx, n, it); err != nil {
			t.Fatalf("crédito de multa e juros com a linha toda creditada: %v", err)
		}
	}
	if n, it := nota("0.01"); true {
		if _, err := repo.GravarNotaDeAjuste(a.Ctx, n, it); err == nil || !strings.Contains(err.Error(), "0,00") {
			t.Fatalf("o crédito 01 não abre saldo para redução de valores: %v", err)
		}
	}
	// O inverso: devolver a linha que já teve crédito abateria o título duas
	// vezes (crédito + devolução pelo preço cheio) — a devolução é recusada.
	chaveCliente := "41270100000000000000550010000000031000000031"
	err := devpg.New(pool).Criar(a.Ctx, &dom.Devolucao{FiscalExitID: vendaID, Modo: "NF_CLIENTE", Motivo: "DEFEITO", WarehouseID: almox, NFClienteChave: &chaveCliente,
		Itens: []dom.Item{{FiscalExitItemID: linhaID, Quantidade: d("1"), ValorProdutos: d("100"), Total: d("100"), Series: []int64{}}}}, &ator)
	if err == nil || !strings.Contains(err.Error(), "nota de crédito") {
		t.Fatalf("devolução de linha já creditada: %v", err)
	}
}
