//go:build integration

package procurement_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/procurement/iqf"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Os fatos de cada recebimento saem da nota aprovada, do pedido, das
// divergências e dos lotes de inspeção — e só da empresa da sessão: a empresa B
// não lê, não corrige e não conta RNC do fornecedor da A.
func TestIntegration_IQFRecebimentosPorEmpresa(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	repo := procurement.NewIQF(pool)

	fornecedor, item := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'Fornecedor IQF',$2,$3,$4)`,
		fornecedor, "IQF"+time.Now().Format("150405.000"), uid, a.ID)
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.FonteDeSuprimento(t, pool, item, fornecedor)

	// Pedido com a linha prometida para 10/11; a nota entra em 13/11 (3 dias).
	var pedido, linha int64
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,created_by,supplier_code,delivery_date)
		VALUES($1,$2,$3,$4,'2026-11-20') RETURNING code`, testutil.UniqueCode(), a.Code, uid, fornecedor).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,item_code,promised_date,requested_qty,unit_price,tolerance_pct)
		VALUES($1,$2,'2026-11-10',12,1,0) RETURNING code`, pedido, item).Scan(&linha); err != nil {
		t.Fatal(err)
	}
	var nota int64
	if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,modelo,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,
		status,created_by,enterprise_id,supplier_code) VALUES(777,'1','55','2026-11-12','2026-11-13','11222333000181','Fornecedor IQF','APPROVED',$1,$2,$3)
		RETURNING id`, uid, a.ID, fornecedor).Scan(&nota); err != nil {
		t.Fatal(err)
	}
	var itemNota int64
	if err := pool.QueryRow(bg, `INSERT INTO fiscal_entry_items(fiscal_entry_id,cfop,quantity,unit_price,total_price,purchase_order_code,purchase_order_item_code)
		VALUES($1,'5101',10,1,10,$2,$3) RETURNING id`, nota, pedido, linha).Scan(&itemNota); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO fiscal_entry_items(fiscal_entry_id,cfop,quantity,unit_price,total_price) VALUES($1,'5101',1,1,1)`, nota)
	// O gatilho antigo registra "QUANTIDADE" quando a nota difere do TOTAL da
	// linha (10 de 12): é entrega parcial, não divergência, e o IQF não usa.
	testutil.Exec(t, pool, `INSERT INTO fiscal_entry_divergences(enterprise_id,fiscal_entry_id,fiscal_entry_item_id,divergence_type,description)
		VALUES($1,$2,$3,'QUANTIDADE','veio 10, pedido 12')`, a.ID, nota, itemNota)
	// 2ª entrega da mesma linha: 5 com saldo de 2 (excesso) e preço 1,50 contra 1,00.
	var nota2 int64
	if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,modelo,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,
		status,created_by,enterprise_id,supplier_code,xml_content) VALUES(778,'1','55','2026-11-19','2026-11-20','11222333000181','Fornecedor IQF','APPROVED',$1,$2,$3,'<nfeProc/>')
		RETURNING id`, uid, a.ID, fornecedor).Scan(&nota2); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO fiscal_entry_items(fiscal_entry_id,cfop,quantity,unit_price,total_price,purchase_order_code,purchase_order_item_code)
		VALUES($1,'5101',5,1.5,7.5,$2,$3)`, nota2, pedido, linha)
	// Lote de 10 com 2 rejeitadas.
	var lote int64
	if err := pool.QueryRow(bg, `INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,supplier_code,fiscal_entry_code,status)
		VALUES($1,$2,'RECEBIMENTO',$3,10,$4,$5,'DECIDIDO') RETURNING id`, a.ID, testutil.UniqueCode(), item, fornecedor, nota).Scan(&lote); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO quality_lot_decisions(lot_id,enterprise_id,decisao,qtd_aceita,qtd_rejeitada) VALUES($1,$2,'PARCIAL',8,2)`, lote, a.ID)
	// Limpeza registrada já aqui: se uma checagem falhar, nada fica no banco.
	t.Cleanup(func() {
		pool.Exec(bg, `DELETE FROM supplier_evaluation_settings WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
		pool.Exec(bg, `DELETE FROM quality_capas WHERE enterprise_id=$1`, a.ID)
		pool.Exec(bg, `DELETE FROM quality_inspection_lots WHERE id=$1`, lote)
		pool.Exec(bg, `DELETE FROM fiscal_entries WHERE id = ANY($1)`, []int64{nota, nota2})
		pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code=$1`, pedido)
		pool.Exec(bg, `DELETE FROM purchase_orders WHERE code=$1`, pedido)
		pool.Exec(bg, `DELETE FROM items WHERE code=$1`, item)
		pool.Exec(bg, `DELETE FROM suppliers WHERE code=$1`, fornecedor)
	})
	testutil.Exec(t, pool, `INSERT INTO quality_capas(enterprise_id,numero,metodo,origem,titulo,responsavel,etapa,supplier_code,created_at)
		VALUES($1,$2,'SIMPLES','FORNECEDOR','Peça fora de medida',$4,'D1',$3,'2026-11-14 12:00-03')`, a.ID, testutil.UniqueCode(), fornecedor, uid)

	de, ate := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	fatos, err := repo.Recebimentos(a.Ctx, []int64{fornecedor}, de, ate)
	if err != nil {
		t.Fatal(err)
	}
	if len(fatos) != 2 {
		t.Fatalf("recebimentos: %+v", fatos)
	}
	f := fatos[0]
	// Itens = itens ligados ao pedido (o avulso não é julgado em quantidade).
	if f.FiscalEntryID != nota || f.NumeroNF != 777 || !f.TemPedido || f.Itens != 1 || f.DivergenciasQuantidade != 0 ||
		f.DivergenciasFiscais != 0 || !f.NFeSemXML {
		t.Fatalf("fatos da entrega parcial: %+v", f)
	}
	if f2 := fatos[1]; f2.NumeroNF != 778 || f2.Itens != 1 || f2.DivergenciasQuantidade != 1 || f2.DivergenciasFiscais != 1 || f2.NFeSemXML {
		t.Fatalf("fatos da entrega com excesso e preço acima: %+v", f2)
	}
	if f.Prometida == nil || f.Prometida.Format("2006-01-02") != "2026-11-10" {
		t.Fatalf("data prometida: %v", f.Prometida)
	}
	if !f.QtdInspecionada.Equal(decimal.NewFromInt(10)) || !f.QtdNaoConforme.Equal(decimal.NewFromInt(2)) || f.LotesDecididos != 1 {
		t.Fatalf("inspeção: %+v", f)
	}
	av := iqf.Avaliar(f, iqf.Padrao())
	if av.DiasAtraso != 3 || av.Prazo.Valor == nil || !av.Prazo.Valor.Equal(decimal.NewFromInt(70)) || !av.Qualidade.Valor.Equal(decimal.NewFromInt(80)) {
		t.Fatalf("avaliação: atraso %d prazo %v qualidade %v", av.DiasAtraso, av.Prazo.Valor, av.Qualidade.Valor)
	}
	rnc, err := repo.RNCPorMes(a.Ctx, []int64{fornecedor}, de, ate)
	if err != nil || rnc[fornecedor]["2026-11"] != 1 {
		t.Fatalf("RNC: %v %v", rnc, err)
	}

	// Preço: a 2ª nota cobra 1,50 contra 1,00 do pedido nas 5 que entregou —
	// base 5,00, excedente 2,50 (50% acima). A 1ª, no preço: base 10, sem excedente.
	if f1, f2 := fatos[0], fatos[1]; !f1.PrecoBase.Equal(decimal.NewFromInt(10)) || !f1.PrecoAcima.IsZero() ||
		!f2.PrecoBase.Equal(decimal.NewFromInt(5)) || !f2.PrecoAcima.Equal(decimal.NewFromFloat(2.5)) {
		t.Fatalf("preço: base %s/%s excedente %s/%s", f1.PrecoBase, f2.PrecoBase, f1.PrecoAcima, f2.PrecoAcima)
	}
	// Certificado e valor: o item passa a exigir certificado; a linha da 2ª
	// nota entrou sem lote com certificado. O valor é o total da nota.
	testutil.Exec(t, pool, `UPDATE items SET supplies_requires_certificate = TRUE WHERE code=$1`, item)
	testutil.Exec(t, pool, `UPDATE fiscal_entry_items SET item_code=$2 WHERE fiscal_entry_id=$1`, nota2, item)
	testutil.Exec(t, pool, `UPDATE fiscal_entries SET valor_total=7.5 WHERE id=$1`, nota2)
	fatos, _ = repo.Recebimentos(a.Ctx, []int64{fornecedor}, de, ate)
	if f2 := fatos[1]; f2.SemCertificado != 1 || !f2.Valor.Equal(decimal.NewFromFloat(7.5)) || fatos[0].SemCertificado != 0 {
		t.Fatalf("certificado/valor: %+v", f2)
	}
	if av := iqf.Avaliar(fatos[1], iqf.Padrao()); av.Preco.Valor == nil || !av.Preco.Valor.IsZero() ||
		av.Documentacao.Valor == nil || !av.Documentacao.Valor.Equal(decimal.NewFromInt(50)) {
		t.Fatalf("preço 50%% acima zera; certificado ausente tira 50 da documentação: %v %v", av.Preco.Valor, av.Documentacao.Valor)
	}

	// Correção do avaliador: grava, troca e aparece nos fatos.
	if err := repo.Corrigir(a.Ctx, fmt.Sprintf("NF:%d", nota), iqf.Documentacao, decimal.NewFromInt(90), "XML chegou por e-mail depois", uid); err != nil {
		t.Fatal(err)
	}
	if err := repo.Corrigir(a.Ctx, fmt.Sprintf("NF:%d", nota), iqf.Documentacao, decimal.NewFromInt(100), "XML recebido no portal", uid); err != nil {
		t.Fatal(err)
	}
	fatos, _ = repo.Recebimentos(a.Ctx, []int64{fornecedor}, de, ate)
	if c := fatos[0].Correcoes[iqf.Documentacao]; !c.Nota.Equal(decimal.NewFromInt(100)) || c.Motivo != "XML recebido no portal" {
		t.Fatalf("correção: %+v", fatos[0].Correcoes)
	}

	// Empresa B: não vê, não corrige, não conta RNC.
	if fb, err := repo.Recebimentos(b.Ctx, []int64{fornecedor}, de, ate); err != nil || len(fb) != 0 {
		t.Fatalf("empresa B leu recebimentos da A: %v %v", fb, err)
	}
	if err := repo.Corrigir(b.Ctx, fmt.Sprintf("NF:%d", nota), iqf.Prazo, decimal.NewFromInt(0), "tentativa", uid); !errors.Is(err, iqf.ErrRecebimentoNaoEncontrado) {
		t.Fatalf("empresa B corrigiu nota da A: %v", err)
	}
	if err := repo.RemoverCorrecao(b.Ctx, fmt.Sprintf("NF:%d", nota), iqf.Documentacao, uid); err != nil {
		t.Fatal(err)
	}
	fatos, _ = repo.Recebimentos(a.Ctx, []int64{fornecedor}, de, ate)
	if _, ok := fatos[0].Correcoes[iqf.Documentacao]; !ok {
		t.Fatal("empresa B apagou a correção da A")
	}
	if rb, _ := repo.RNCPorMes(b.Ctx, []int64{fornecedor}, de, ate); len(rb) != 0 {
		t.Fatalf("empresa B contou RNC da A: %v", rb)
	}

	// Detalhe da nota: o que chegou (as duas linhas, a do pedido com o que foi
	// pedido e prometido), a inspeção e a trilha das duas correções, na ordem.
	det, err := repo.Detalhe(a.Ctx, fmt.Sprintf("NF:%d", nota))
	if err != nil {
		t.Fatal(err)
	}
	if det.SupplierCode != fornecedor || det.NumeroNF != 777 || det.Tipo != iqf.TipoNota || len(det.Itens) != 2 ||
		det.Lancamento.Em.IsZero() || det.PedidoCode != 0 || len(det.Inspecoes) != 1 ||
		!det.Inspecoes[0].Rejeitada.Equal(decimal.NewFromInt(2)) || det.Data.Format("2006-01-02") != "2026-11-13" {
		t.Fatalf("detalhe da nota: %+v", det)
	}
	var ligado *iqf.ItemRecebido
	for i := range det.Itens {
		if det.Itens[i].PedidoLinha == linha {
			ligado = &det.Itens[i]
		}
	}
	if ligado == nil || ligado.QtdPedida == nil || !ligado.QtdPedida.Equal(decimal.NewFromInt(12)) ||
		!ligado.Quantidade.Equal(decimal.NewFromInt(10)) || ligado.Prometida == nil ||
		ligado.Prometida.Format("2006-01-02") != "2026-11-10" || ligado.PrecoPedido == nil {
		t.Fatalf("linha ligada ao pedido: %+v", ligado)
	}
	if len(det.Trilha) != 2 || det.Trilha[0].Acao != "CORRECAO" || det.Trilha[0].Nota.IntPart() != 90 ||
		det.Trilha[1].Motivo != "XML recebido no portal" || det.Trilha[1].Usuario == "" {
		t.Fatalf("trilha: %+v", det.Trilha)
	}
	if _, err := repo.Detalhe(b.Ctx, fmt.Sprintf("NF:%d", nota)); !errors.Is(err, iqf.ErrRecebimentoNaoEncontrado) {
		t.Fatalf("empresa B abriu a nota da A: %v", err)
	}
	// Voltar à calculada entra na trilha com a nota que estava corrigida; o
	// checklist também. A trilha não se altera.
	if err := repo.RemoverCorrecao(a.Ctx, fmt.Sprintf("NF:%d", nota), iqf.Documentacao, uid); err != nil {
		t.Fatal(err)
	}
	if err := repo.SalvarChecklist(a.Ctx, fmt.Sprintf("NF:%d", nota), iqf.Checklist{Embalagem: true, Observacao: "sem etiqueta"}, uid); err != nil {
		t.Fatal(err)
	}
	det, _ = repo.Detalhe(a.Ctx, fmt.Sprintf("NF:%d", nota))
	if n := len(det.Trilha); n != 4 || det.Trilha[2].Acao != "CORRECAO_DESFEITA" || det.Trilha[2].Nota.IntPart() != 100 ||
		det.Trilha[3].Acao != "CHECKLIST" || det.Trilha[3].Embalagem == nil || !*det.Trilha[3].Embalagem ||
		*det.Trilha[3].Identificacao || det.Trilha[3].Motivo != "sem etiqueta" {
		t.Fatalf("trilha depois de desfazer e do checklist: %+v", det.Trilha)
	}
	if _, err := pool.Exec(bg, `UPDATE supplier_receipt_evaluation_log SET motivo = 'x' WHERE enterprise_id = $1`, a.ID); err == nil {
		t.Fatal("a trilha da avaliação foi alterada")
	}

	// Critérios: padrão sem configuração; gravados valem só na empresa.
	c, err := repo.Criterios(a.Ctx)
	if err != nil || !c.PesoQualidade.Equal(decimal.NewFromInt(35)) {
		t.Fatalf("critérios padrão: %+v %v", c, err)
	}
	c.ToleranciaDias = 3
	if err := repo.SalvarCriterios(a.Ctx, c, uid); err != nil {
		t.Fatal(err)
	}
	if ca, _ := repo.Criterios(a.Ctx); ca.ToleranciaDias != 3 {
		t.Fatalf("critérios da A: %+v", ca)
	}
	if cb, _ := repo.Criterios(b.Ctx); cb.ToleranciaDias != 0 {
		t.Fatalf("critérios da A vazaram para a B: %+v", cb)
	}

}

// O material que chega pelo pedido antes da nota é avaliado no recebimento
// físico (prazo, quantidade e o lote de inspeção dele); a nota que só o cobre
// avalia a documentação. A divergência da doca marcada "afeta IQF" entra como
// evento próprio; a dispensada e a "outra" não. Tudo só na empresa da sessão.
func TestIntegration_IQFRecebimentoFisicoEDivergenciaDaDoca(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, nil)
	repo := procurement.NewIQF(pool)

	fornecedor, item := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'Fornecedor físico',$2,$3,$4)`,
		fornecedor, "FIS"+time.Now().Format("150405.000"), uid, a.ID)
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	testutil.FonteDeSuprimento(t, pool, item, fornecedor)
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)

	var pedido, linha int64
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,created_by,supplier_code)
		VALUES($1,$2,$3,$4) RETURNING code`, testutil.UniqueCode(), a.Code, uid, fornecedor).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO purchase_order_items(purchase_order_code,item_code,promised_date,requested_qty,unit_price,tolerance_pct)
		VALUES($1,$2,'2026-11-10',10,5,0) RETURNING code`, pedido, item).Scan(&linha); err != nil {
		t.Fatal(err)
	}
	var mov, lote, nota int64
	var divergencias []int64
	t.Cleanup(func() {
		pool.Exec(bg, `DELETE FROM supplier_receipt_evaluation_overrides WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
		pool.Exec(bg, `DELETE FROM receiving_divergences WHERE id = ANY($1)`, divergencias)
		pool.Exec(bg, `DELETE FROM quality_inspection_lots WHERE id=$1`, lote)
		pool.Exec(bg, `DELETE FROM fiscal_entries WHERE id=$1`, nota)
		pool.Exec(bg, `DELETE FROM stock_movements WHERE id=$1`, mov)
		pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code=$1`, pedido)
		pool.Exec(bg, `DELETE FROM purchase_orders WHERE code=$1`, pedido)
		pool.Exec(bg, `DELETE FROM items WHERE code=$1`, item)
		pool.Exec(bg, `DELETE FROM suppliers WHERE code=$1`, fornecedor)
	})

	// Recebimento físico em 12/11 (2 dias de atraso) de 12 contra 10 pedidas.
	if err := pool.QueryRow(bg, `INSERT INTO stock_movements(item_code,warehouse_id,movement_type,quantity,unit_price,total_price,
		reference_type,reference_code,created_by,enterprise_id,movement_date,created_at)
		VALUES($1,$2,'IN',12,5,60,'PURCHASE_ORDER',$3,$4,$5,'2026-11-12','2026-11-12 10:00-03') RETURNING id`,
		item, almox, pedido, uid, a.ID).Scan(&mov); err != nil {
		t.Fatal(err)
	}
	// Lote do recebimento físico (sem nota): 3 de 12 rejeitadas.
	if err := pool.QueryRow(bg, `INSERT INTO quality_inspection_lots(enterprise_id,numero,origem,item_code,quantidade,supplier_code,
		purchase_order_code,purchase_order_item_code,status,created_at)
		VALUES($1,$2,'RECEBIMENTO',$3,12,$4,$5,$6,'DECIDIDO','2026-11-12 10:00:05-03') RETURNING id`,
		a.ID, testutil.UniqueCode(), item, fornecedor, pedido, linha).Scan(&lote); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO quality_lot_decisions(lot_id,enterprise_id,decisao,qtd_aceita,qtd_rejeitada) VALUES($1,$2,'PARCIAL',9,3)`, lote, a.ID)
	// A nota chega em 20/11 e só cobre o que já tinha chegado (sem movimento próprio).
	if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,modelo,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,
		status,created_by,enterprise_id,supplier_code,xml_content) VALUES(555,'1','55','2026-11-19','2026-11-20','11222333000181','Fornecedor físico','APPROVED',$1,$2,$3,'<nfeProc/>')
		RETURNING id`, uid, a.ID, fornecedor).Scan(&nota); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO fiscal_entry_items(fiscal_entry_id,cfop,item_code,quantity,unit_price,total_price,purchase_order_code,purchase_order_item_code,qtd_recebida_antes)
		VALUES($1,'5101',$2,12,5,60,$3,$4,12)`, nota, item, pedido, linha)
	// Simples faturamento de entrega futura em 05/11: não entrega material.
	var futura int64
	if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,modelo,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,
		status,created_by,enterprise_id,supplier_code,xml_content) VALUES(554,'1','55','2026-11-05','2026-11-05','11222333000181','Fornecedor físico','APPROVED',$1,$2,$3,'<nfeProc/>')
		RETURNING id`, uid, a.ID, fornecedor).Scan(&futura); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(bg, `DELETE FROM fiscal_entries WHERE id=$1`, futura) })
	testutil.Exec(t, pool, `INSERT INTO fiscal_entry_items(fiscal_entry_id,cfop,item_code,quantity,unit_price,total_price,purchase_order_code,purchase_order_item_code)
		VALUES($1,'5922',$2,10,5,50,$3,$4)`, futura, item, pedido, linha)
	// Divergências da doca: avaria que afeta (conta), dispensada e "outra" (não contam).
	for _, d := range []struct{ tipo, resolucao string }{{"DAMAGE", "PENDING"}, {"SHORTAGE", "WAIVED"}, {"OTHER", "PENDING"}} {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO receiving_divergences(enterprise_code,purchase_order_code,supplier_code,item_code,divergence_type,resolution,affects_supplier_score,created_at)
			VALUES($1,$2,$3,$4,$5,$6,TRUE,'2026-11-15 12:00-03') RETURNING id`, a.Code, pedido, fornecedor, item, d.tipo, d.resolucao).Scan(&id); err != nil {
			t.Fatal(err)
		}
		divergencias = append(divergencias, id)
	}

	de, ate := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	fatos, err := repo.Recebimentos(a.Ctx, []int64{fornecedor}, de, ate)
	if err != nil {
		t.Fatal(err)
	}
	if len(fatos) != 4 {
		t.Fatalf("eventos: %+v", fatos)
	}
	if f := fatos[0]; f.NumeroNF != 554 || !f.RecebidoPeloPedido || f.Itens != 0 {
		t.Fatalf("simples faturamento de entrega futura: %+v", f)
	}
	fatos = fatos[1:]
	fisico, doca, nf := fatos[0], fatos[1], fatos[2]
	if fisico.Tipo != iqf.TipoRecebimento || fisico.PedidoCode != pedido || fisico.Itens != 1 || fisico.DivergenciasQuantidade != 1 ||
		fisico.Prometida == nil || fisico.DataEntrada.Format("2006-01-02") != "2026-11-12" || fisico.LotesDecididos != 1 {
		t.Fatalf("recebimento físico: %+v", fisico)
	}
	if doca.Tipo != iqf.TipoDivergencia || doca.Divergencia != "DAMAGE" || doca.Chave != fmt.Sprintf("DV:%d", divergencias[0]) {
		t.Fatalf("divergência da doca: %+v", doca)
	}
	if nf.Tipo != iqf.TipoNota || !nf.RecebidoPeloPedido || nf.Itens != 0 || nf.NFeSemXML || nf.Chave != fmt.Sprintf("NF:%d", nota) {
		t.Fatalf("nota que cobre o físico: %+v", nf)
	}
	c := iqf.Padrao()
	af := iqf.Avaliar(fisico, c)
	if !af.Prazo.Valor.Equal(decimal.NewFromInt(80)) || !af.Quantidade.Valor.Equal(decimal.Zero) ||
		!af.Qualidade.Valor.Equal(decimal.NewFromInt(75)) || af.Documentacao.Valor != nil {
		t.Fatalf("avaliação do físico: prazo %v qtd %v qual %v doc %v", af.Prazo.Valor, af.Quantidade.Valor, af.Qualidade.Valor, af.Documentacao.Valor)
	}
	an := iqf.Avaliar(nf, c)
	if an.Prazo.Valor != nil || an.Quantidade.Valor != nil || an.Qualidade.Valor != nil || !an.Documentacao.Valor.Equal(decimal.NewFromInt(100)) {
		t.Fatalf("avaliação da nota: %+v", an)
	}

	// Correção no recebimento físico e na divergência; a empresa B não corrige.
	if err := repo.Corrigir(a.Ctx, fisico.Chave, iqf.Quantidade, decimal.NewFromInt(100), "excesso combinado com o comprador", uid); err != nil {
		t.Fatal(err)
	}
	if err := repo.Corrigir(a.Ctx, doca.Chave, iqf.Qualidade, decimal.NewFromInt(50), "avaria só na embalagem", uid); err != nil {
		t.Fatal(err)
	}
	if err := repo.Corrigir(b.Ctx, fisico.Chave, iqf.Prazo, decimal.Zero, "tentativa", uid); !errors.Is(err, iqf.ErrRecebimentoNaoEncontrado) {
		t.Fatalf("empresa B corrigiu o recebimento da A: %v", err)
	}
	if err := repo.Corrigir(a.Ctx, "PC:1:2", iqf.Prazo, decimal.Zero, "inexistente", uid); !errors.Is(err, iqf.ErrRecebimentoNaoEncontrado) {
		t.Fatalf("correção de recebimento inexistente: %v", err)
	}
	fatos, _ = repo.Recebimentos(a.Ctx, []int64{fornecedor}, de, ate)
	fatos = fatos[1:]
	if fatos[0].Correcoes[iqf.Quantidade].Motivo != "excesso combinado com o comprador" || fatos[1].Correcoes[iqf.Qualidade].Nota.IntPart() != 50 {
		t.Fatalf("correções: %+v / %+v", fatos[0].Correcoes, fatos[1].Correcoes)
	}
	if fb, err := repo.Recebimentos(b.Ctx, []int64{fornecedor}, de, ate); err != nil || len(fb) != 0 {
		t.Fatalf("empresa B leu os eventos da A: %v %v", fb, err)
	}

	// Detalhe do recebimento pelo pedido (o que chegou, o lote de inspeção dele)
	// e da divergência (o aviso e o tipo); a empresa B não abre nenhum.
	df, err := repo.Detalhe(a.Ctx, fisico.Chave)
	if err != nil {
		t.Fatal(err)
	}
	if df.Tipo != iqf.TipoRecebimento || df.PedidoCode != pedido || len(df.Itens) != 1 || !df.Itens[0].Quantidade.Equal(decimal.NewFromInt(12)) ||
		df.Itens[0].QtdPedida == nil || !df.Itens[0].QtdPedida.Equal(decimal.NewFromInt(10)) || df.Itens[0].Almoxarifado != almox ||
		len(df.Inspecoes) != 1 || !df.Inspecoes[0].Rejeitada.Equal(decimal.NewFromInt(3)) || len(df.Trilha) != 1 ||
		df.Data.Format("2006-01-02") != "2026-11-12" {
		t.Fatalf("detalhe do recebimento pelo pedido: %+v", df)
	}
	dd, err := repo.Detalhe(a.Ctx, doca.Chave)
	if err != nil {
		t.Fatal(err)
	}
	if dd.Tipo != iqf.TipoDivergencia || dd.Divergencia == nil || dd.Divergencia.Tipo != "DAMAGE" || dd.PedidoCode != pedido ||
		dd.SupplierCode != fornecedor || len(dd.Trilha) != 1 || dd.Trilha[0].Motivo != "avaria só na embalagem" {
		t.Fatalf("detalhe da divergência: %+v", dd)
	}
	for _, k := range []string{fisico.Chave, doca.Chave, fmt.Sprintf("DV:%d", divergencias[2])} {
		if _, err := repo.Detalhe(b.Ctx, k); !errors.Is(err, iqf.ErrRecebimentoNaoEncontrado) {
			t.Fatalf("empresa B abriu %s da A: %v", k, err)
		}
	}

	// Checklist no recebimento físico (chave PC:): grava, troca e volta nos
	// fatos; a empresa B não responde; divergência da doca não tem checklist.
	t.Cleanup(func() {
		pool.Exec(bg, `DELETE FROM supplier_receipt_checklists WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	if err := repo.SalvarChecklist(a.Ctx, fisico.Chave, iqf.Checklist{Embalagem: true, Identificacao: true}, uid); err != nil {
		t.Fatal(err)
	}
	if err := repo.SalvarChecklist(a.Ctx, fisico.Chave, iqf.Checklist{Embalagem: true, Identificacao: true, Agendamento: true, Observacao: "ok"}, uid); err != nil {
		t.Fatal(err)
	}
	if err := repo.SalvarChecklist(b.Ctx, fisico.Chave, iqf.Checklist{}, uid); !errors.Is(err, iqf.ErrRecebimentoNaoEncontrado) {
		t.Fatalf("empresa B respondeu o checklist da A: %v", err)
	}
	if err := repo.SalvarChecklist(a.Ctx, doca.Chave, iqf.Checklist{}, uid); !errors.Is(err, iqf.ErrRecebimentoNaoEncontrado) {
		t.Fatalf("checklist em divergência da doca: %v", err)
	}
	fatos, _ = repo.Recebimentos(a.Ctx, []int64{fornecedor}, de, ate)
	var ck *iqf.Checklist
	for _, f := range fatos {
		if f.Chave == fisico.Chave {
			ck = f.Checklist
		}
	}
	if ck == nil || !ck.Agendamento || ck.Observacao != "ok" {
		t.Fatalf("checklist do recebimento físico: %+v", ck)
	}
}
