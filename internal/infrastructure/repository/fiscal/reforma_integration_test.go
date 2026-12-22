//go:build integration

package fiscal_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
	fiscalrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A parametrização da reforma é da empresa: alíquotas, CFOP e cClassTrib das
// linhas de uma não aparecem nem são alteradas pela outra. A precedência na
// nota é item › CFOP › classificação fiscal (vigente na emissão).
func TestReformaTributariaPorEmpresa(t *testing.T) {
	pool := testutil.Pool(t)
	base := context.Background()
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		ids := []int64{a.ID, b.ID}
		pool.Exec(base, `DELETE FROM fiscal_exit_items WHERE fiscal_exit_id IN (SELECT id FROM fiscal_exits WHERE enterprise_id = ANY($1))`, ids)
		pool.Exec(base, `DELETE FROM fiscal_exits WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM fiscal_classifications WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM items WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM ibscbs_cfop_classificacoes WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM ibscbs_aliquotas WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM ibscbs_parametros WHERE enterprise_id = ANY($1)`, ids)
	})
	repo := fiscalrepo.NewReformaPG(pool)
	d := decimal.RequireFromString

	// Tabela oficial carregada pela migração.
	tab, err := repo.BuscarClassificacoes(base, []string{"000001", "410001", "200030", "999999"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tab) != 3 || tab["410001"].ExigeTributacao || !tab["200030"].PercReducaoCBS.Equal(d("60")) || tab["000001"].CST != "000" {
		t.Fatalf("tabela oficial: %+v", tab)
	}

	// Alíquotas: A cadastra 2027, B não enxerga.
	if err := repo.SalvarAliquotas(a.Ctx, 2027, reforma.Aliquotas{IBSUF: d("0.05"), IBSMun: d("0.05"), CBS: d("8.7")}, "teste", actor); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.AliquotasDoAno(a.Ctx, 2027); err != nil || got == nil || !got.CBS.Equal(d("8.7")) {
		t.Fatalf("A deveria ler a própria CBS: %+v %v", got, err)
	}
	if got, err := repo.AliquotasDoAno(b.Ctx, 2027); err != nil || got != nil {
		t.Fatalf("B leu a alíquota da A: %+v %v", got, err)
	}
	if err := repo.ExcluirAliquotas(b.Ctx, 2027); err == nil {
		t.Fatal("B excluiu a alíquota da A")
	}

	// CFOP 5910 (bonificação) → 410001 só na A.
	if err := repo.SalvarCFOP(a.Ctx, "5910", "410001", nil, actor); err != nil {
		t.Fatal(err)
	}
	if lista, _ := repo.ListarCFOP(b.Ctx); len(lista) != 0 {
		t.Fatalf("B viu o CFOP da A: %+v", lista)
	}

	// Item da A com classificação fiscal (cClassTrib 200030) e nota com três
	// linhas: venda (classificação), bonificação (CFOP) e uma com cClassTrib próprio.
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, actor)
	classif := testutil.UniqueCode()
	if _, err := pool.Exec(base, `UPDATE items SET accounting_sale_fiscal_classification_code = $1 WHERE code = $2`, fmt.Sprint(classif), item); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(base, `INSERT INTO fiscal_classifications(code, description, ncm, cod_clas_trib, created_by, enterprise_id, valid_from)
		VALUES ($1, 'Classificação reduzida', '73269000', '200030', $2, $3, DATE '2025-01-01')`, classif, actor, a.ID); err != nil {
		t.Fatal(err)
	}
	var notaID int64
	if err := pool.QueryRow(base, `INSERT INTO fiscal_exits(numero_nf, data_emissao, cfop, natureza_operacao, valor_total, status, created_by, enterprise_id)
		VALUES (1, DATE '2026-11-10', '5101', 'Venda', 300, 'DRAFT', $1, $2) RETURNING id`, actor, a.ID).Scan(&notaID); err != nil {
		t.Fatal(err)
	}
	linha := func(seq int, cfop string) int64 {
		var id int64
		if err := pool.QueryRow(base, `INSERT INTO fiscal_exit_items(fiscal_exit_id, sequence, item_code, ncm, cfop, quantity, unit_price, total_price)
			VALUES ($1, $2, $3, '73269000', $4, 1, 100, 100) RETURNING id`, notaID, seq, item, cfop).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	venda, bonif, propria := linha(1, "5101"), linha(2, "5910"), linha(3, "5101")
	codigo := "000001"
	if err := repo.DefinirClassTribDoItem(b.Ctx, notaID, propria, &codigo); err == nil {
		t.Fatal("B alterou a linha da nota da A")
	}
	if err := repo.DefinirClassTribDoItem(a.Ctx, notaID, propria, &codigo); err != nil {
		t.Fatal(err)
	}
	cand, err := repo.CandidatosDaNota(a.Ctx, notaID)
	if err != nil {
		t.Fatal(err)
	}
	escolha := func(id int64) string {
		c, _ := reforma.EscolherClassTrib(cand[id].DoItem, cand[id].DoCFOP, cand[id].DaClassificacao)
		return c
	}
	if escolha(venda) != "200030" || escolha(bonif) != "410001" || escolha(propria) != "000001" {
		t.Fatalf("precedência: %+v", cand)
	}
	if outra, _ := repo.CandidatosDaNota(b.Ctx, notaID); len(outra) != 0 {
		t.Fatalf("B leu as linhas da nota da A: %+v", outra)
	}

	// Retrato gravado na linha e no total; nota transmitida não muda mais.
	g := reforma.Calcular(reforma.Aliquotas{IBSUF: d("0.1"), CBS: d("0.9")}, tab["200030"].Classificacao, reforma.ComposicaoBase{Produto: d("100")})
	if err := repo.GravarRetrato(a.Ctx, notaID, []reforma.RetratoItem{{ItemID: venda, Origem: reforma.OrigemClassificacao, Grupo: g}}, g.IBS, g.CBS.Valor); err != nil {
		t.Fatal(err)
	}
	var cst, origem string
	var cbs decimal.Decimal
	if err := pool.QueryRow(base, `SELECT ibscbs_cst_enviado, ibscbs_origem, cbs_valor FROM fiscal_exit_items WHERE id = $1`, venda).Scan(&cst, &origem, &cbs); err != nil {
		t.Fatal(err)
	}
	if cst != "200" || origem != reforma.OrigemClassificacao || !cbs.Equal(g.CBS.Valor) {
		t.Fatalf("retrato: %s %s %s", cst, origem, cbs)
	}
	if err := repo.GravarRetrato(b.Ctx, notaID, nil, d("0"), d("0")); err == nil {
		t.Fatal("B gravou o retrato da nota da A")
	}
	// A nota devolvida pela autorização (a que vai para o título e a
	// contabilização) e a listagem trazem o IBS/CBS do retrato: sem eles a
	// contabilização de 2027 tirava da receita um IBS/CBS que não somava.
	notas := fiscalrepo.NewFiscalRepositoryPG(pool)
	chave := fmt.Sprintf("%044d", notaID)
	aut, err := notas.UpdateExitAuthorization(a.Ctx, notaID, chave, "P1", fmt.Sprintf("ref%d", notaID), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !aut.ValorIBS.Equal(g.IBS) || !aut.ValorCBS.Equal(g.CBS.Valor) {
		t.Fatalf("autorização devolveu IBS %s CBS %s, esperado %s %s", aut.ValorIBS, aut.ValorCBS, g.IBS, g.CBS.Valor)
	}
	lista, err := notas.ListExits(a.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	achou := false
	for _, n := range lista {
		if n.ID == notaID {
			achou = n.ValorCBS.Equal(g.CBS.Valor)
		}
	}
	if !achou {
		t.Fatal("a listagem não trouxe a CBS da nota")
	}
	if err := repo.DefinirClassTribDoItem(a.Ctx, notaID, propria, nil); err == nil {
		t.Fatal("linha de nota autorizada não pode mudar de classificação")
	}

	// Linhas sem nota (pedido, orçamento, simulador): CFOP e classificação
	// fiscal da empresa da sessão, na data. B não enxerga os cadastros da A.
	linhas := []reforma.LinhaCandidata{{ItemCode: &item, NCM: "73269000", CFOP: "5101"}, {NCM: "73269000", CFOP: "5910"}, {CFOP: "5102"}}
	dia := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	ca, err := repo.CandidatosDasLinhas(a.Ctx, dia, linhas)
	if err != nil {
		t.Fatal(err)
	}
	if len(ca) != 3 || ca[0].DaClassificacao != "200030" || ca[1].DoCFOP != "410001" || ca[1].DaClassificacao != "200030" || ca[2] != (reforma.Candidatos{}) {
		t.Fatalf("linhas da A: %+v", ca)
	}
	if cb, err := repo.CandidatosDasLinhas(b.Ctx, dia, linhas); err != nil || cb[0] != (reforma.Candidatos{}) || cb[1] != (reforma.Candidatos{}) {
		t.Fatalf("B usou o CFOP/classificação da A: %+v %v", cb, err)
	}
	// Classificação ainda não vigente na data não vale.
	if antes, _ := repo.CandidatosDasLinhas(a.Ctx, time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC), linhas[:1]); antes[0].DaClassificacao != "" {
		t.Fatalf("classificação fora da vigência: %+v", antes)
	}

	// Cobrança do IBS/CBS (2027): por empresa; sem cadastro, POR_FORA.
	// Simples Nacional (NT 2026.005): alíquotas efetivas, atividade e opção.
	ibsSN, cbsSN := d("0.4210"), d("1.9300")
	simples := reforma.ParametrosSimples{AliqIBS: &ibsSN, AliqCBS: &cbsSN, Atividade: "02", RegimeRegular: true}
	if err := repo.SalvarParametros(a.Ctx, reforma.Parametros{Modo: reforma.ModoAutomatico, Cobranca: reforma.CobrancaEmbutida, Simples: simples}, actor); err != nil {
		t.Fatal(err)
	}
	if p, err := repo.Parametros(a.Ctx); err != nil || p.Cobranca != reforma.CobrancaEmbutida || p.Simples.AliqIBS == nil || !p.Simples.AliqIBS.Equal(ibsSN) ||
		!p.Simples.AliqCBS.Equal(cbsSN) || p.Simples.Atividade != "02" || !p.Simples.RegimeRegular {
		t.Fatalf("A: %+v %v", p, err)
	}
	if p, err := repo.Parametros(b.Ctx); err != nil || p.Cobranca != reforma.CobrancaPorFora || p.Modo != reforma.ModoAutomatico ||
		p.Simples.AliqIBS != nil || p.Simples.RegimeRegular {
		t.Fatalf("B herdou a cobrança ou o Simples da A: %+v %v", p, err)
	}

	// A nota lida pela empresa traz o IBS/CBS do retrato (ValorCobrado de 2027).
	fis := fiscalrepo.NewFiscalRepositoryPG(pool)
	nota, err := fis.GetExitByID(a.Ctx, notaID)
	if err != nil || !nota.ValorCBS.Equal(g.CBS.Valor) || !nota.ValorIBS.Equal(g.IBS) {
		t.Fatalf("IBS/CBS da nota: %+v %v", nota, err)
	}
	if _, err := fis.GetExitByID(b.Ctx, notaID); err == nil {
		t.Fatal("B leu a nota da A")
	}
}

// A marca de IPI mantido (Zona Franca) é do NCM, que é nacional.
func TestNCMComIPIMantidoNaZonaFranca(t *testing.T) {
	pool := testutil.Pool(t)
	base := context.Background()
	a, _ := testutil.DuasEmpresas(t, pool, nil)
	ncm := fmt.Sprintf("9%07d", testutil.UniqueCode()%10000000)
	t.Cleanup(func() { pool.Exec(base, `DELETE FROM ncm_tax_table WHERE ncm = $1`, ncm) })
	fis := fiscalrepo.NewFiscalRepositoryPG(pool)
	d := decimal.RequireFromString
	if _, err := fis.UpsertNcmTax(a.Ctx, &entity.NcmTaxTable{Ncm: ncm, AliqIPI: d("0.1"), AliqPis: d("0.0165"), AliqCofins: d("0.076"),
		CstPis: "01", CstCofins: "01", CstIPI: "50", IPIMantidoZFM: true}); err != nil {
		t.Fatal(err)
	}
	n, err := fis.GetNcmTax(a.Ctx, ncm)
	if err != nil || !n.IPIMantidoZFM {
		t.Fatalf("NCM: %+v %v", n, err)
	}
	lista, err := fis.ListNcmTaxes(a.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range lista {
		if x.Ncm == ncm && !x.IPIMantidoZFM {
			t.Fatal("a lista perdeu a marca da Zona Franca")
		}
	}
}

// Prontidão de 2027: o CFOP especial usado pela A sem cClassTrib aparece na A e
// não na B; as contas e os parâmetros são de cada empresa.
func TestProntidaoIsoladaPorEmpresa(t *testing.T) {
	pool := testutil.Pool(t)
	base := context.Background()
	actor := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		ids := []int64{a.ID, b.ID}
		pool.Exec(base, `DELETE FROM fiscal_exit_items WHERE fiscal_exit_id IN (SELECT id FROM fiscal_exits WHERE enterprise_id = ANY($1))`, ids)
		pool.Exec(base, `DELETE FROM fiscal_exits WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM ibscbs_cfop_classificacoes WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM ibscbs_parametros WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM nfse WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM accounting_posting_params WHERE enterprise_id = ANY($1)`, ids)
		pool.Exec(base, `DELETE FROM accounting_accounts WHERE plan_id IN (SELECT id FROM accounting_plans WHERE enterprise_id = ANY($1))`, ids)
		pool.Exec(base, `DELETE FROM accounting_plans WHERE enterprise_id = ANY($1)`, ids)
	})
	repo := fiscalrepo.NewReformaPG(pool)
	hoje := time.Now()
	nota := func(emp testutil.Empresa, cfop string) {
		t.Helper()
		var id int64
		if err := pool.QueryRow(base, `INSERT INTO fiscal_exits(numero_nf,data_emissao,cfop,natureza_operacao,created_by,enterprise_id,status)
			VALUES($1,$2::date,$3,'Teste',$4,$5,'AUTHORIZED') RETURNING id`, testutil.UniqueCode()%1_000_000, hoje, cfop, actor, emp.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		testutil.Exec(t, pool, `INSERT INTO fiscal_exit_items(fiscal_exit_id,sequence,cfop,quantity,unit_price,total_price) VALUES($1,1,$2,1,10,10)`, id, cfop)
	}
	nota(a, "5910")
	nota(a, "5101")
	desde := hoje.AddDate(-1, 0, 0)
	// IPI de 2026 num NCM sem a marca da Zona Franca (o NCM não precisa estar na tabela).
	ncm := fmt.Sprintf("99%06d", testutil.UniqueCode()%1_000_000)
	testutil.Exec(t, pool, `UPDATE fiscal_exit_items SET ncm = $1, valor_ipi = 5 WHERE cfop = '5101'
		AND fiscal_exit_id IN (SELECT id FROM fiscal_exits WHERE enterprise_id = $2)`, ncm, a.ID)
	// NFS-e da A sem NBS.
	testutil.Exec(t, pool, `INSERT INTO nfse(data_emissao,item_lista_servico,discriminacao,codigo_municipio,valor_servicos,enterprise_id,created_by)
		VALUES($1::date,'14.05','Serviço','4106902',100,$2,$3)`, hoje, a.ID, actor)
	// A contabiliza as saídas, sem as contas de IBS/CBS; a entrada não é contabilizada.
	var plano, forn int64
	if err := pool.QueryRow(base, `INSERT INTO accounting_plans(plan_number,description,valid_from,status,enterprise_id) VALUES($1,'Prontidão','2020-01-01','A',$2) RETURNING id`,
		testutil.UniqueCode()%1_000_000+800_000, a.ID).Scan(&plano); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(base, `INSERT INTO accounting_accounts(plan_id,account_number,description,nature_code,valid_from,is_analytic) VALUES($1,'2.1.1','Fornecedores','C','2020-01-01',TRUE) RETURNING id`,
		plano).Scan(&forn); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO accounting_posting_params(enterprise_id,plan_id,fornecedores_account_id,contabilizar_saidas,contabilizar_entrada) VALUES($1,$2,$3,TRUE,FALSE)`, a.ID, plano, forn)

	fa, err := repo.FatosDaProntidao(a.Ctx, desde)
	if err != nil {
		t.Fatal(err)
	}
	if len(fa.CFOPsSemClassTrib) != 1 || fa.CFOPsSemClassTrib[0] != "5910" || fa.ParametrosGravados {
		t.Fatalf("A: %+v", fa)
	}
	if fa.NFSeSemNBS != 1 || len(fa.NCMsComIPI) != 1 || fa.NCMsComIPI[0] != ncm {
		t.Fatalf("A: NFS-e sem NBS e NCM com IPI: %+v", fa)
	}
	// Só as contas que a contabilização usa: saídas sim (vendas e a recolher), entrada não (a recuperar).
	if len(fa.ContasFaltando) != 4 || strings.Contains(strings.Join(fa.ContasFaltando, ","), "recuperar") {
		t.Fatalf("A: contas cobradas %v", fa.ContasFaltando)
	}
	fb, err := repo.FatosDaProntidao(b.Ctx, desde)
	if err != nil {
		t.Fatal(err)
	}
	if len(fb.CFOPsSemClassTrib) != 0 || fb.NFSeSemNBS != 0 || len(fb.NCMsComIPI) != 0 || len(fb.ContasFaltando) != 0 {
		t.Fatalf("B viu dados da A (ou cobrou contas de quem não contabiliza): %+v", fb)
	}

	// Com o cClassTrib do 5910 cadastrado pela A, a pendência some; o modo
	// gravado pela A não aparece para a B.
	if err := repo.SalvarCFOP(a.Ctx, "5910", "410001", nil, actor); err != nil {
		t.Fatal(err)
	}
	motivo := "teste"
	ibsSN, cbsSN := decimal.RequireFromString("0.42"), decimal.RequireFromString("1.93")
	if err := repo.SalvarParametros(a.Ctx, reforma.Parametros{Modo: reforma.ModoSomenteAtual, Cobranca: reforma.CobrancaPorFora, Motivo: &motivo,
		Simples: reforma.ParametrosSimples{AliqIBS: &ibsSN, AliqCBS: &cbsSN}}, actor); err != nil {
		t.Fatal(err)
	}
	if fa, _ = repo.FatosDaProntidao(a.Ctx, desde); len(fa.CFOPsSemClassTrib) != 0 || !fa.ParametrosGravados || fa.Modo != reforma.ModoSomenteAtual || !fa.SimplesPronto {
		t.Fatalf("A depois do cadastro: %+v", fa)
	}
	if fb, _ = repo.FatosDaProntidao(b.Ctx, desde); fb.ParametrosGravados || fb.Modo != reforma.ModoAutomatico || fb.SimplesPronto {
		t.Fatalf("B herdou os parâmetros da A: %+v", fb)
	}
}
