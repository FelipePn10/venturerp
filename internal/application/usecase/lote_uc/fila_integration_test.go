//go:build integration

package lote_uc_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/lote_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	amostragempg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/amostragem"
	lotepg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/lote"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A fila da inspeção mostra o lote como o inspetor precisa: nome do item,
// fornecedor, pedido, há quanto tempo espera e a produção que depende dele
// (OF que já devia ter começado sem material = produção parada). O contexto do
// lote traz o plano de amostragem, o histórico do item com o fornecedor e, na
// rejeição, a divergência a reclamar e a NC. A empresa B não vê nada da A.
func TestFilaEContextoDaInspecao(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{
				`DELETE FROM receiving_divergences WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM non_conformances WHERE lot_id IN (SELECT id FROM quality_inspection_lots WHERE enterprise_id=$1)`,
				`DELETE FROM production_order_materials WHERE enterprise_id=$1`,
				`DELETE FROM production_orders WHERE enterprise_id=$1`,
			} {
				pool.Exec(bg, q, e.ID)
			}
			if tx, err := pool.Begin(bg); err == nil {
				_, _ = tx.Exec(bg, `ALTER TABLE quality_lot_decisions DISABLE TRIGGER trg_quality_lot_decisions_imutaveis`)
				_, _ = tx.Exec(bg, `DELETE FROM quality_inspection_lots WHERE enterprise_id=$1`, e.ID)
				_, _ = tx.Exec(bg, `ALTER TABLE quality_lot_decisions ENABLE TRIGGER trg_quality_lot_decisions_imutaveis`)
				_ = tx.Commit(bg)
			}
			for _, q := range []string{
				`DELETE FROM quality_sampling_states WHERE enterprise_id=$1`,
				`DELETE FROM quality_sampling_procedures WHERE enterprise_id=$1`,
				`DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1))`,
				`DELETE FROM purchase_orders WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM suppliers WHERE enterprise_id=$1`,
			} {
				pool.Exec(bg, q, e.ID)
			}
		}
	})
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(bg, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	id := func(q string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(bg, q, args...).Scan(&v); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return v
	}
	forn := testutil.UniqueCode() % 1_000_000
	must(`INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F FILA','12345678000195',$2,$3)`, forn, uid, a.ID)
	parado, futuro, livre, produto := testutil.UniqueCode(), testutil.UniqueCode(), testutil.UniqueCode(), testutil.UniqueCode()
	for _, it := range []int64{parado, futuro, livre, produto} {
		testutil.SeedItem(t, pool, a.Ctx, it, uid)
	}
	must(`UPDATE items SET name='Chapa da fila' WHERE code=$1`, parado)
	testutil.FonteDeSuprimento(t, pool, parado, forn)
	numPedido := testutil.UniqueCode() % 1_000_000
	pedido := id(`INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`, numPedido, a.Code, forn, uid)
	linha := id(`INSERT INTO purchase_order_items(purchase_order_code,sequence,item_code,requested_qty,internal_qty,received_qty,unit_price,total_price,status)
		VALUES($1,1,$2,100,100,100,5,500,'RECEIVED') RETURNING code`, pedido, parado)
	proc := id(`INSERT INTO quality_sampling_procedures(enterprise_id,codigo,descricao,tipo,nivel,nqa,updated_by) VALUES($1,$2,'NBR 5426 geral','NORMA','II','1.0',$3) RETURNING id`, a.ID, "P"+itoa(testutil.UniqueCode()%1_000_000), uid)
	hoje := time.Now()
	criado := func(dias int) time.Time { return hoje.AddDate(0, 0, -dias) }
	lote := func(item int64, comPedido bool, aberto time.Time) int64 {
		var po, l, pr *int64
		if comPedido {
			po, l = &pedido, &linha
		}
		if !aberto.Before(criado(30)) {
			pr = &proc // o lote antigo do histórico não mexe no estado da amostragem
		}
		return id(`INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,supplier_code,purchase_order_code,purchase_order_item_code,lote,sampling_procedure_id,chave_amostragem,plano,created_at)
			VALUES($1,$2,'RECEBIMENTO',$3,100,$4,$5,$6,'L-1',$7,$8,'{"letra":"F","severidade":"NORMAL","nqa":"1.0","n":20,"ac":0,"re":1}',$9) RETURNING id`,
			a.ID, testutil.UniqueCode()%1_000_000, item, forn, po, l, pr, "F:"+itoa(forn), aberto)
	}
	lParado := lote(parado, true, criado(1))
	lFuturo := lote(futuro, false, criado(0))
	lLivre := lote(livre, false, criado(5))
	// Estado da amostragem do item × fornecedor.
	must(`INSERT INTO quality_sampling_states(enterprise_id,procedure_id,item_code,chave,severidade,pontuacao,aceitos_seguidos,lotes_desde_inspecao) VALUES($1,$2,$3,$4,'APERTADA',3,2,0)`,
		a.ID, proc, parado, "F:"+itoa(forn))
	// OF liberada ontem precisando de 40 do item parado; OF de daqui a 5 dias precisando do futuro.
	var almox int64
	of := func(dias int, item int64, qtd int64) int64 {
		o := id(`INSERT INTO production_orders(order_number,item_code,planned_qty,status,created_by,enterprise_id,start_date) VALUES($1,$2,1,'RELEASED',$3,$4,$5::date) RETURNING id`,
			testutil.UniqueCode()%1_000_000, produto, uid, a.ID, hoje.AddDate(0, 0, dias))
		must(`INSERT INTO production_order_materials(production_order_id,enterprise_id,material_kind,item_code,quantity,attended_quantity,warehouse_id,created_by) VALUES($1,$2,'DEMAND',$3,$4,0,$5,$6)`, o, a.ID, item, qtd, almox, uid)
		return o
	}
	almox = testutil.NovoAlmoxarifado(t, pool, a.ID)
	ofParada := of(-1, parado, 40)
	of(5, futuro, 10)

	uc := &lote_uc.UseCase{Repo: lotepg.New(pool), Fontes: lotepg.NewFontes(pool), Auth: &auth.AuthService{}, Fonte: lotepg.NewConsultas(pool), Amostragem: amostragempg.New(pool)}
	fila, err := uc.Fila(a.Ctx, lote_uc.FiltroDaFila{Status: "ABERTO"})
	if err != nil {
		t.Fatal(err)
	}
	if len(fila) != 3 || fila[0].ID != lParado || fila[1].ID != lFuturo || fila[2].ID != lLivre {
		t.Fatalf("ordem da fila: %+v (quer parado, futuro, livre)", fila)
	}
	p := fila[0]
	if p.Prioridade != lote_uc.PrioridadeParada || p.OFsEsperando != 1 || !p.Falta.Equal(decimal.NewFromInt(40)) || p.FornecedorNome != "F FILA" ||
		p.PedidoNumero == nil || *p.PedidoNumero != numPedido || p.ItemNome == "" || p.AmostraN == nil || *p.AmostraN != 20 || p.HorasEsperando < 20 {
		t.Errorf("lote parado na fila: %+v", p)
	}
	if fila[1].Prioridade != lote_uc.PrioridadeProducao || fila[2].Prioridade != lote_uc.PrioridadeNormal {
		t.Errorf("prioridades: %s %s", fila[1].Prioridade, fila[2].Prioridade)
	}
	if outra, err := uc.Fila(b.Ctx, lote_uc.FiltroDaFila{}); err != nil || len(outra) != 0 {
		t.Fatalf("a empresa B viu a fila da A: %d %v", len(outra), err)
	}
	if fs, _ := uc.Fila(a.Ctx, lote_uc.FiltroDaFila{SupplierCode: forn + 1}); len(fs) != 0 {
		t.Error("o filtro por fornecedor não filtrou")
	}

	// Histórico: um lote anterior do item com o fornecedor, aceito.
	anterior := lote(parado, true, criado(40))
	if _, err := uc.Decidir(a.Ctx, anterior, lote_uc.DecisaoDTO{Aceita: decimal.NewFromInt(100)}); err != nil {
		t.Fatal(err)
	}
	cx, err := uc.Contexto(a.Ctx, lParado)
	if err != nil {
		t.Fatal(err)
	}
	if cx.Procedimento == nil || cx.Procedimento.NQA != "1.0" || cx.Procedimento.Nivel != "II" {
		t.Errorf("procedimento: %+v", cx.Procedimento)
	}
	if cx.Estado == nil || cx.Estado.Severidade != "APERTADA" || cx.Estado.AceitosSeguidos != 2 {
		t.Errorf("estado da amostragem: %+v", cx.Estado)
	}
	if len(cx.Historico) != 1 || cx.Historico[0].ID != anterior || cx.Historico[0].Decisao != "ACEITO" || cx.Resumo.Lotes != 1 || cx.Resumo.Aceitos != 1 {
		t.Errorf("histórico: %+v %+v", cx.Historico, cx.Resumo)
	}
	if len(cx.OFs) != 1 || cx.OFs[0].ID != ofParada || !cx.OFs[0].Pendente.Equal(decimal.NewFromInt(40)) {
		t.Errorf("OFs que esperam: %+v", cx.OFs)
	}
	if _, err := uc.Contexto(b.Ctx, lParado); err == nil {
		t.Error("a empresa B leu o contexto do lote da A")
	}

	// Rejeitado: a divergência a reclamar e a NC aparecem no contexto.
	motivo := "trinca"
	if _, err := uc.Decidir(a.Ctx, lParado, lote_uc.DecisaoDTO{Aceita: decimal.NewFromInt(60), Rejeitada: decimal.NewFromInt(40), Motivo: &motivo}); err != nil {
		t.Fatal(err)
	}
	cx, err = uc.Contexto(a.Ctx, lParado)
	if err != nil {
		t.Fatal(err)
	}
	if cx.Divergencia == nil || cx.Divergencia.Situacao != "PENDING" || cx.Divergencia.ReclamacaoID != nil || len(cx.NCs) != 1 {
		t.Errorf("rejeição no contexto: divergência %+v, NCs %v", cx.Divergencia, cx.NCs)
	}
	if len(cx.OFs) != 1 {
		t.Errorf("decidido o lote, a OF continua listada como dependente: %+v", cx.OFs)
	}
}

func itoa(n int64) string { return decimal.NewFromInt(n).String() }
