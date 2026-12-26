//go:build integration

package procurement_uc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/financial_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/purchase_order_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/contratoprogramado"
	financialRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	procurementRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/purchase_order"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O contrato programado da VCON0200 de ponta a ponta, com datas fixas:
//   - material, todo dia 15: o pedido de compra aprovado sai no dia útil (15/11
//     é domingo e 16/11 está fechado no calendário industrial → 17/11), com o
//     preço e o vínculo do contrato, uma vez só por competência;
//   - serviço, no 5º dia útil: o título a pagar com o vencimento combinado;
//   - vencido com renovação automática: renova pelo prazo e reajusta pelo IPCA
//     acumulado dos 12 meses (valor manual da empresa vence o oficial; o da
//     outra empresa não conta), com histórico;
//   - índice ainda não publicado: espera, sem mexer no preço;
//   - "não renovar": vence e para de liberar;
//   - a empresa B não vê nem processa nada da A.
func TestContratoProgramadoGeraRenovaEReajusta(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM supplier_contract_releases WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_orders WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM supplier_contracts WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM economic_index_values WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM industrial_calendar WHERE enterprise_id=$1`, e.ID)
			pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	forn := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F CONTRATO PROG','12345678000195',$2,$3)`, forn, uid, a.ID)
	material, servico := testutil.UniqueCode(), testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, material, uid)
	testutil.SeedItem(t, pool, a.Ctx, servico, uid)
	testutil.FonteDeSuprimento(t, pool, material, forn)
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)
	// Segunda, 16/11/2026: fábrica fechada (calendário da empresa A).
	testutil.Exec(t, pool, `INSERT INTO industrial_calendar(enterprise_id,year,month,day,is_workday,description,source) VALUES($1,2026,11,16,FALSE,'Ponte','MANUAL')`, a.ID)

	authSvc := &auth.AuthService{}
	proc := &procurement_uc.UseCase{Repo: procurementRepo.New(pool), Auth: authSvc}
	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	preco := procurementRepo.New(pool).(purchase_order_uc.PrecoDeContrato)
	pedidos := &purchase_order_uc.PedidoDoContrato{
		Criar:   &purchase_order_uc.CreatePurchaseOrderUseCase{Repo: repo, Auth: authSvc, Almoxarifados: repo, Contratos: preco},
		Incluir: &purchase_order_uc.AddPurchaseOrderItemUseCase{Repo: repo, Auth: authSvc, Almoxarifados: repo, Contratos: preco},
		Aprovar: &purchase_order_uc.ApprovePurchaseOrderUseCase{Repo: repo, Auth: authSvc},
	}
	titulos := &financial_uc.TituloDoContrato{Criar: &financial_uc.CreateContaPagarUseCase{Repo: financialRepo.NewFinancialRepositoryPG(pool), Auth: authSvc}}
	var hoje time.Time
	cp := &procurement_uc.ContratoProgramadoUseCase{Repo: procurementRepo.NewContratoProgramado(pool), Auth: authSvc, Pedidos: pedidos, Titulos: titulos,
		Sessao: contratoprogramado.SessaoDoResponsavel, Hoje: func(context.Context) (time.Time, error) { return hoje, nil }}
	indices := &procurement_uc.IndicesUseCase{Repo: procurementRepo.NewIndices(pool), Auth: authSvc}

	dez := decimal.NewFromInt
	diaFixo := func(s string) time.Time {
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	texto := func(s string) *string { return &s }
	inteiro := func(i int) *int { return &i }
	contrato := func(numero, de string, ate *string, item int64, qtd, preco int64) int64 {
		out, err := proc.CreateSupplierContract(a.Ctx, request.CreateSupplierContractDTO{SupplierCode: forn, ContractNumber: numero, Status: "ACTIVE",
			ValidFrom: de, Items: []request.SupplierContractItemInputDTO{{ItemCode: item, ContractedQty: dez(qtd), UnitPrice: dez(preco)}}})
		if err != nil {
			t.Fatal(err)
		}
		// O fim da vigência vai direto no banco: o cadastro (com razão) recusa
		// contrato ativo já vencido, e o teste simula o tempo passando.
		if ate != nil {
			testutil.Exec(t, pool, `UPDATE supplier_contracts SET valid_to=$2 WHERE id=$1`, out.ID, *ate)
		}
		return out.ID
	}
	itemDo := func(id int64) int64 {
		c, err := proc.GetSupplierContract(a.Ctx, id)
		if err != nil || len(c.Items) != 1 {
			t.Fatalf("contrato %d: %+v %v", id, c, err)
		}
		return c.Items[0].ID
	}

	// Material: 12 meses, renova sozinho, IPCA a cada 12 meses, todo dia 15, 50 por mês.
	m := contrato("CT-MAT", "2026-01-01", texto("2026-12-31"), material, 1000, 10)
	if _, err := cp.SalvarTermos(a.Ctx, m, request.SupplierContractTermsDTO{ContractKind: "MATERIAL", TermMonths: inteiro(12), AutoRenew: true,
		AdjustmentIndex: "IPCA", AdjustmentEveryMonths: 12, NextAdjustmentDate: texto("2027-01-01"),
		ReleaseEveryMonths: 1, ReleaseRule: "DIA_DO_MES", ReleaseDay: 15, FirstReleaseCompetence: texto("2026-11"), WarehouseID: &almox,
		Items: []request.SupplierContractTermsItemDTO{{ContractItemID: itemDo(m), ReleaseQty: dez(50)}}}); err != nil {
		t.Fatal(err)
	}
	// Serviço: sem fim, 5º dia útil, título vence 10 dias depois.
	s := contrato("CT-SERV", "2026-06-01", nil, servico, 12, 1500)
	if _, err := cp.SalvarTermos(a.Ctx, s, request.SupplierContractTermsDTO{ContractKind: "SERVICO", ReleaseEveryMonths: 1, ReleaseRule: "DIA_UTIL",
		ReleaseDay: 5, FirstReleaseCompetence: texto("2026-12"), PaymentDays: 10,
		Items: []request.SupplierContractTermsItemDTO{{ContractItemID: itemDo(s), ReleaseQty: dez(1)}}}); err != nil {
		t.Fatal(err)
	}
	// Contrato sem fim de vigência: o prazo informado define o fim (é dele que
	// a renovação automática conta).
	semFim := contrato("CT-SEMFIM", "2026-07-01", nil, material, 10, 1)
	if _, err := cp.SalvarTermos(a.Ctx, semFim, request.SupplierContractTermsDTO{ContractKind: "MATERIAL", TermMonths: inteiro(12), AutoRenew: true}); err != nil {
		t.Fatal(err)
	}
	var fim string
	if err := pool.QueryRow(context.Background(), `SELECT valid_to::text FROM supplier_contracts WHERE id=$1`, semFim).Scan(&fim); err != nil || fim != "2027-06-30" {
		t.Fatalf("fim da vigência pelo prazo = %s (%v), quer 2027-06-30", fim, err)
	}
	// INPC sem valores publicados; e "não renovar" no fim de novembro.
	n := contrato("CT-INPC", "2025-12-01", texto("2026-11-30"), material, 1000, 7)
	if _, err := cp.SalvarTermos(a.Ctx, n, request.SupplierContractTermsDTO{ContractKind: "MATERIAL", TermMonths: inteiro(12), AutoRenew: true,
		AdjustmentIndex: "INPC", AdjustmentEveryMonths: 12, NextAdjustmentDate: texto("2026-11-01"),
		ReleaseEveryMonths: 1, ReleaseRule: "DIA_DO_MES", ReleaseDay: 1, FirstReleaseCompetence: texto("2026-12"), WarehouseID: &almox,
		Items: []request.SupplierContractTermsItemDTO{{ContractItemID: itemDo(n), ReleaseQty: dez(5)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cp.NaoRenovar(a.Ctx, n, true); err != nil {
		t.Fatal(err)
	}

	// IPCA de 2026: o oficial diz 0,1 em janeiro, mas a empresa A lançou 0,5 em
	// todos os meses (o manual dela vence). A empresa B lançou 9 — não conta para a A.
	testutil.Exec(t, pool, `INSERT INTO economic_index_values(index_code,enterprise_id,competence,percent,source) VALUES('IPCA',NULL,'2026-01-01',0.1,'BCB')
		ON CONFLICT (index_code, COALESCE(enterprise_id,0), competence) DO NOTHING`)
	for mes := 1; mes <= 12; mes++ {
		comp := time.Date(2026, time.Month(mes), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
		if err := indices.SalvarManual(a.Ctx, "IPCA", comp, decimal.RequireFromString("0.5")); err != nil {
			t.Fatal(err)
		}
	}
	if err := indices.SalvarManual(b.Ctx, "IPCA", "2026-01", dez(9)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Exec(bg, `DELETE FROM economic_index_values WHERE index_code='IPCA' AND enterprise_id IS NULL AND competence='2026-01-01' AND percent=0.1`)
	})

	contar := func(sql string, args ...any) int {
		t.Helper()
		var q int
		if err := pool.QueryRow(bg, sql, args...).Scan(&q); err != nil {
			t.Fatal(err)
		}
		return q
	}
	processar := func(d string) {
		t.Helper()
		hoje = diaFixo(d)
		if _, err := cp.Processar(a.Ctx, 0); err != nil {
			t.Fatalf("processando em %s: %v", d, err)
		}
	}

	// A empresa B não enxerga nem mexe nos contratos da A.
	if _, err := cp.Termos(b.Ctx, m); err == nil {
		t.Fatal("a empresa B leu a programação do contrato da A")
	}
	if _, err := cp.SalvarTermos(b.Ctx, m, request.SupplierContractTermsDTO{ContractKind: "SERVICO"}); err == nil {
		t.Fatal("a empresa B alterou a programação do contrato da A")
	}
	hoje = diaFixo("2026-11-17")
	if _, err := cp.Processar(b.Ctx, 0); err != nil {
		t.Fatal(err)
	}
	if q := contar(`SELECT count(*) FROM supplier_contract_releases WHERE enterprise_code=$1`, a.Code); q != 0 {
		t.Fatalf("o processamento da empresa B gerou %d liberações da A", q)
	}

	// 16/11 (segunda, fábrica fechada): ainda não é dia.
	processar("2026-11-16")
	if q := contar(`SELECT count(*) FROM purchase_orders WHERE enterprise_code=$1`, a.Code); q != 0 {
		t.Fatalf("gerou pedido antes do dia útil: %d", q)
	}
	// 17/11: o pedido de novembro sai, aprovado, com o preço do contrato. Rodar de novo não duplica.
	processar("2026-11-17")
	processar("2026-11-17")
	var po int64
	var status string
	if err := pool.QueryRow(bg, `SELECT po.code, po.status FROM purchase_orders po JOIN purchase_order_items i ON i.purchase_order_code=po.code
		WHERE po.enterprise_code=$1 AND i.contract_code=$2 AND i.requested_qty=50 AND i.unit_price=10 AND i.promised_date='2026-11-17'`, a.Code, m).Scan(&po, &status); err != nil {
		t.Fatalf("pedido de novembro do contrato: %v", err)
	}
	if status != "APPROVED" || contar(`SELECT count(*) FROM purchase_orders WHERE enterprise_code=$1`, a.Code) != 1 {
		t.Fatalf("devia haver um pedido aprovado: %s", status)
	}
	termos, err := cp.Termos(a.Ctx, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(termos.Releases) != 1 || termos.Releases[0].PurchaseOrderCode == nil || *termos.Releases[0].PurchaseOrderCode != po ||
		termos.Releases[0].ReleaseDate != "2026-11-17" || termos.Releases[0].PurchaseOrderStatus != "APPROVED" || termos.NextReleaseDate == nil || *termos.NextReleaseDate != "2026-12-15" {
		t.Fatalf("liberações do contrato: %+v próxima %v", termos.Releases, termos.NextReleaseDate)
	}

	// 07/12 (5º dia útil de dezembro): o título do serviço. O INPC não foi
	// publicado: o contrato espera (uma vez só no histórico). O contrato com
	// "não renovar" venceu em 30/11: não libera dezembro.
	processar("2026-12-07")
	processar("2026-12-07")
	var valor decimal.Decimal
	var venc time.Time
	if err := pool.QueryRow(bg, `SELECT valor_bruto, data_vencimento FROM contas_pagar WHERE enterprise_id=$1 AND fornecedor_id=$2 AND tipo_documento='CONTRATO'`,
		a.ID, forn).Scan(&valor, &venc); err != nil {
		t.Fatalf("título do serviço: %v", err)
	}
	if !valor.Equal(dez(1500)) || venc.Format("2006-01-02") != "2026-12-17" {
		t.Fatalf("título: %s vence %s", valor, venc.Format("2006-01-02"))
	}
	if q := contar(`SELECT count(*) FROM contas_pagar WHERE enterprise_id=$1`, a.ID); q != 1 {
		t.Fatalf("títulos: %d", q)
	}
	if q := contar(`SELECT count(*) FROM supplier_contract_events WHERE contract_id=$1 AND event='AGUARDANDO_INDICE'`, n); q != 1 {
		t.Fatalf("o contrato do INPC devia esperar o índice (uma vez): %d", q)
	}
	if q := contar(`SELECT count(*) FROM supplier_contract_items WHERE contract_id=$1 AND unit_price=7`, n); q != 1 {
		t.Fatal("sem índice publicado o preço não muda")
	}
	if q := contar(`SELECT count(*) FROM supplier_contract_events WHERE contract_id=$1 AND event='VENCIDO'`, n); q != 1 {
		t.Fatalf("o contrato com 'não renovar' devia vencer: %d", q)
	}
	if q := contar(`SELECT count(*) FROM supplier_contract_releases WHERE contract_id=$1`, n); q != 0 {
		t.Fatalf("contrato vencido liberou %d vezes", q)
	}

	// 15/12: o pedido de dezembro. 15/01/2027: o contrato venceu em 31/12 e
	// renova até 31/12/2027; o IPCA acumulado de jan a dez/2026 (0,5% ao mês)
	// é 6,1678%: o preço vai de 10 para 10,6168 e o pedido de janeiro já sai assim.
	processar("2026-12-15")
	processar("2027-01-15")
	if q := contar(`SELECT count(*) FROM supplier_contracts WHERE id=$1 AND valid_to='2027-12-31'`, m); q != 1 {
		t.Fatal("o contrato devia renovar até 31/12/2027")
	}
	// O novo período traz de novo a quantidade contratada (1000 por ano).
	if q := contar(`SELECT count(*) FROM supplier_contract_items WHERE contract_id=$1 AND contracted_qty=2000`, m); q != 1 {
		t.Fatal("a renovação devia repor a quantidade de um período (1000 → 2000)")
	}
	if q := contar(`SELECT count(*) FROM supplier_contract_items WHERE contract_id=$1 AND unit_price=10.6168`, m); q != 1 {
		t.Fatal("o preço devia ser reajustado pelo IPCA acumulado (10,6168)")
	}
	if q := contar(`SELECT count(*) FROM purchase_order_items i JOIN purchase_orders po ON po.code=i.purchase_order_code
		WHERE i.contract_code=$1 AND i.unit_price=10.6168 AND i.promised_date='2027-01-15'`, m); q != 1 {
		t.Fatal("o pedido de janeiro devia sair com o preço reajustado")
	}
	termos, err = cp.Termos(a.Ctx, m)
	if err != nil {
		t.Fatal(err)
	}
	var reajuste, renovacao bool
	for _, e := range termos.Events {
		if e.Event == "REAJUSTE" && e.Percent != nil && e.Percent.Equal(decimal.RequireFromString("6.1678")) && e.IndexCode == "IPCA" &&
			e.WindowFrom == "2026-01-01" && e.WindowTo == "2026-12-01" && strings.Contains(e.Message, "10.6168") {
			reajuste = true
		}
		if e.Event == "RENOVACAO" && e.NewValidTo == "2027-12-31" {
			renovacao = true
		}
	}
	if !reajuste || !renovacao || termos.NextAdjustmentDate == nil || *termos.NextAdjustmentDate != "2028-01-01" {
		t.Fatalf("histórico do contrato: %+v próximo reajuste %v", termos.Events, termos.NextAdjustmentDate)
	}
}

// A liberação que não sai (sem saldo no contrato) fica registrada com o motivo
// e o agendador não fica gerando e cancelando um pedido a cada hora: tenta de
// novo no dia seguinte — ou na hora, pelo botão da tela. Resolvido o saldo, sai.
// A liberação interrompida no meio (o documento saiu, a anotação não) se
// recupera: acha o pedido pela marca e liga, sem gerar outro.
func TestContratoProgramadoFalhaTentaDeNovoERecupera(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM supplier_contract_releases WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_order_items WHERE purchase_order_code IN (SELECT code FROM purchase_orders WHERE enterprise_code=$1)`, e.Code)
			pool.Exec(bg, `DELETE FROM purchase_orders WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM supplier_contracts WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	forn := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F CONTRATO FALHA','12345678000195',$2,$3)`, forn, uid, a.ID)
	material := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, material, uid)
	testutil.FonteDeSuprimento(t, pool, material, forn)
	almox := testutil.NovoAlmoxarifado(t, pool, a.ID)

	authSvc := &auth.AuthService{}
	proc := &procurement_uc.UseCase{Repo: procurementRepo.New(pool), Auth: authSvc}
	repo := purchase_order.NewPurchaseOrderRepositorySQLC(pool)
	preco := procurementRepo.New(pool).(purchase_order_uc.PrecoDeContrato)
	pedidos := &purchase_order_uc.PedidoDoContrato{
		Criar:    &purchase_order_uc.CreatePurchaseOrderUseCase{Repo: repo, Auth: authSvc, Almoxarifados: repo, Contratos: preco},
		Incluir:  &purchase_order_uc.AddPurchaseOrderItemUseCase{Repo: repo, Auth: authSvc, Almoxarifados: repo, Contratos: preco},
		Aprovar:  &purchase_order_uc.ApprovePurchaseOrderUseCase{Repo: repo, Auth: authSvc},
		Cancelar: &purchase_order_uc.CancelPurchaseOrderUseCase{Repo: repo, Auth: authSvc},
	}
	hoje := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	cp := &procurement_uc.ContratoProgramadoUseCase{Repo: procurementRepo.NewContratoProgramado(pool), Auth: authSvc, Pedidos: pedidos,
		Sessao: contratoprogramado.SessaoDoResponsavel, Hoje: func(context.Context) (time.Time, error) { return hoje, nil }}

	out, err := proc.CreateSupplierContract(a.Ctx, request.CreateSupplierContractDTO{SupplierCode: forn, ContractNumber: "CT-FALHA", Status: "ACTIVE",
		ValidFrom: "2026-10-01", Items: []request.SupplierContractItemInputDTO{{ItemCode: material, ContractedQty: decimal.NewFromInt(30), UnitPrice: decimal.NewFromInt(4)}}})
	if err != nil {
		t.Fatal(err)
	}
	c := out.ID
	full, err := proc.GetSupplierContract(a.Ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	comp := "2026-11"
	if _, err := cp.SalvarTermos(a.Ctx, c, request.SupplierContractTermsDTO{ContractKind: "MATERIAL", ReleaseEveryMonths: 1, ReleaseRule: "DIA_DO_MES",
		ReleaseDay: 1, FirstReleaseCompetence: &comp, WarehouseID: &almox,
		Items: []request.SupplierContractTermsItemDTO{{ContractItemID: full.Items[0].ID, ReleaseQty: decimal.NewFromInt(50)}}}); err != nil {
		t.Fatal(err)
	}
	contar := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(bg, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	cancelados := func() int {
		return contar(`SELECT count(*) FROM purchase_orders WHERE enterprise_code=$1 AND supplier_code=$2 AND status='CANCELLED'`, a.Code, forn)
	}

	// 50 por mês num contrato de 30: o pedido não passa na aprovação.
	r, err := cp.Processar(a.Ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Failures) != 1 || !strings.Contains(strings.ToLower(r.Failures[0]), "saldo") {
		t.Fatalf("falhas = %v, quer 1 falando do saldo", r.Failures)
	}
	if cancelados() != 1 {
		t.Fatalf("o pedido que não passou devia ficar cancelado: %d", cancelados())
	}
	termos, _ := cp.Termos(a.Ctx, c)
	if len(termos.Releases) != 1 || termos.Releases[0].Status != "FALHOU" || !strings.Contains(strings.ToLower(termos.Releases[0].Error), "saldo") {
		t.Fatalf("liberação = %+v", termos.Releases)
	}
	// O agendador de novo, no mesmo dia: espera; não gera outro pedido.
	if r, err = cp.Processar(a.Ctx, 0); err != nil || len(r.Failures) != 0 || r.PurchaseOrders != 0 {
		t.Fatalf("segundo ciclo no mesmo dia: %+v %v", r, err)
	}
	if cancelados() != 1 {
		t.Fatalf("o agendador gerou outro pedido no mesmo dia: %d cancelados", cancelados())
	}
	// O botão da tela tenta na hora.
	if r, _ = cp.Processar(a.Ctx, c); len(r.Failures) != 1 || cancelados() != 2 {
		t.Fatalf("pelo botão devia tentar na hora: %+v, %d cancelados", r, cancelados())
	}
	// Saldo resolvido: sai o pedido aprovado.
	testutil.Exec(t, pool, `UPDATE supplier_contract_items SET contracted_qty=500 WHERE contract_id=$1`, c)
	if r, err = cp.Processar(a.Ctx, c); err != nil || r.PurchaseOrders != 1 || len(r.Failures) != 0 {
		t.Fatalf("depois do saldo: %+v %v", r, err)
	}
	termos, _ = cp.Termos(a.Ctx, c)
	if termos.Releases[0].Status != "GERADA" || termos.Releases[0].PurchaseOrderCode == nil || termos.Releases[0].Attempts != 3 {
		t.Fatalf("liberação depois do saldo = %+v", termos.Releases[0])
	}
	pedido := *termos.Releases[0].PurchaseOrderCode

	// Sendo gerada agora (outro processamento): nem o botão gera outro.
	testutil.Exec(t, pool, `UPDATE supplier_contract_releases SET status='GERANDO', purchase_order_code=NULL, updated_at=now() WHERE contract_id=$1`, c)
	testutil.Exec(t, pool, `UPDATE supplier_contract_terms SET next_release_competence='2026-11-01' WHERE contract_id=$1`, c)
	if r, err = cp.Processar(a.Ctx, c); err != nil || r.PurchaseOrders != 0 || len(r.Failures) != 0 {
		t.Fatalf("em geração: %+v %v", r, err)
	}
	// Interrompida: a anotação ficou GERANDO sem o pedido, há uma hora.
	testutil.Exec(t, pool, `UPDATE supplier_contract_releases SET updated_at=now()-interval '1 hour' WHERE contract_id=$1`, c)
	if r, err = cp.Processar(a.Ctx, 0); err != nil || r.PurchaseOrders != 0 || len(r.Failures) != 0 {
		t.Fatalf("recuperação: %+v %v", r, err)
	}
	termos, _ = cp.Termos(a.Ctx, c)
	if termos.Releases[0].Status != "GERADA" || termos.Releases[0].PurchaseOrderCode == nil || *termos.Releases[0].PurchaseOrderCode != pedido {
		t.Fatalf("a liberação interrompida devia ligar o pedido %d: %+v", pedido, termos.Releases[0])
	}
	if n := contar(`SELECT count(*) FROM purchase_orders WHERE enterprise_code=$1 AND supplier_code=$2 AND status='APPROVED'`, a.Code, forn); n != 1 {
		t.Fatalf("pedidos aprovados = %d, quer 1 (não pode duplicar)", n)
	}
}
