//go:build integration

package recuperacao_uc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/recuperacao_uc"
	indic "github.com/FelipePn10/panossoerp/internal/domain/posvenda/indicadores"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	indpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/indicadorespv"
	recpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/recuperacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O fornecedor recusou a reclamação do recebimento. Quatro saídas:
//   - ele tinha razão: a divergência é dispensada e sai do IQF dele;
//   - a empresa assume a perda: a divergência fica aceita e CONTINUA no IQF;
//   - a avaria foi no frete: nasce a reclamação contra a transportadora (do
//     aviso), com o saldo não recuperado; a divergência passa para ela e sai
//     do IQF do fornecedor;
//   - contestar: volta a "reclamada" com novo prazo, até 2 vezes.
//
// Cada tratamento fica no histórico. A empresa B não trata a reclamação da A.
func TestTratamentoDaRecusaDoFornecedor(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{
				`DELETE FROM recuperacao_abatimentos WHERE enterprise_id=$1`,
				`DELETE FROM recuperacao_tratativas WHERE enterprise_id=$1`,
				`DELETE FROM recuperacao_divergencias WHERE recuperacao_id IN (SELECT id FROM recuperacoes_fornecedor WHERE enterprise_id=$1)`,
				`UPDATE recuperacoes_fornecedor SET origem_recuperacao_id=NULL WHERE enterprise_id=$1 AND origem <> 'TRANSPORTE'`,
				`DELETE FROM recuperacoes_fornecedor WHERE enterprise_id=$1 AND origem = 'TRANSPORTE'`,
				`DELETE FROM recuperacoes_fornecedor WHERE enterprise_id=$1`,
				`DELETE FROM contas_receber WHERE enterprise_id=$1`,
				`DELETE FROM receiving_divergences WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM receiving_notices WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM shipping_carriers WHERE enterprise_id=$1`,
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
	forn, fornFrete := testutil.UniqueCode()%1_000_000, testutil.UniqueCode()%1_000_000
	must(`INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F RECUSA','12345678000195',$3,$4),($2,'TRANSP RAPIDA','11222333000181',$3,$4)`, forn, fornFrete, uid, a.ID)
	var carrier int64
	if err := pool.QueryRow(bg, `INSERT INTO shipping_carriers(enterprise_id,supplier_code) VALUES($1,$2) RETURNING id`, a.ID, fornFrete).Scan(&carrier); err != nil {
		t.Fatal(err)
	}
	var pedido int64
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`,
		testutil.UniqueCode()%1_000_000, a.Code, forn, uid).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	var aviso int64
	if err := pool.QueryRow(bg, `INSERT INTO receiving_notices(enterprise_code,supplier_code,purchase_order_code,status,shipping_carrier_id,created_by) VALUES($1,$2,$3,'RELEASED',$4,$5) RETURNING id`,
		a.Code, forn, pedido, carrier, uid).Scan(&aviso); err != nil {
		t.Fatal(err)
	}
	// Reclamação recusada com uma divergência de avaria (conta no IQF), já com
	// 10 recuperados dos 50 reclamados.
	recusada := func() (int64, int64) {
		t.Helper()
		var div, rec int64
		if err := pool.QueryRow(bg, `INSERT INTO receiving_divergences(enterprise_code,notice_id,purchase_order_code,supplier_code,divergence_type,expected_qty,actual_qty,affects_supplier_score,resolution,created_by)
			VALUES($1,$2,$3,$4,'DAMAGE',10,5,TRUE,'PENDING',$5) RETURNING id`, a.Code, aviso, pedido, forn, uid).Scan(&div); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO recuperacoes_fornecedor(enterprise_id,numero,supplier_code,motivo,valor_reclamado,valor_recuperado,situacao,resposta,origem,exigencia,purchase_order_code,created_by)
			VALUES($1,$2,$3,'avaria',50,10,'RECUSADA','não reconhecemos','DOCA','TROCA',$4,$5) RETURNING id`, a.ID, testutil.UniqueCode()%1_000_000, forn, pedido, uid).Scan(&rec); err != nil {
			t.Fatal(err)
		}
		must(`INSERT INTO recuperacao_divergencias(recuperacao_id,divergence_id) VALUES($1,$2)`, rec, div)
		return rec, div
	}
	uc := &recuperacao_uc.UseCase{Repo: recpg.New(pool), Auth: &auth.AuthService{}, Timbre: timbreFixo{}}
	divergencia := func(id int64) (res string, iqf bool) {
		t.Helper()
		if err := pool.QueryRow(bg, `SELECT resolution, affects_supplier_score FROM receiving_divergences WHERE id=$1`, id).Scan(&res, &iqf); err != nil {
			t.Fatal(err)
		}
		return
	}
	amanha := time.Now().AddDate(0, 0, 3).Format("2006-01-02")

	// A empresa B não trata a reclamação da A.
	r1, d1 := recusada()
	if _, err := uc.TratarRecusa(b.Ctx, r1, recuperacao_uc.TratamentoDTO{Tipo: "PERDA_ASSUMIDA", Texto: "x"}); err == nil {
		t.Fatal("a empresa B tratou a recusa da A")
	}

	// 1. O fornecedor tinha razão: dispensada, fora do IQF.
	r, err := uc.TratarRecusa(a.Ctx, r1, recuperacao_uc.TratamentoDTO{Tipo: "FORNECEDOR_COM_RAZAO", Causa: "CONFERENCIA", Texto: "contamos a caixa errada"})
	if err != nil {
		t.Fatal(err)
	}
	if res, iqf := divergencia(d1); res != "WAIVED" || iqf {
		t.Errorf("razão do fornecedor: divergência %s, conta no IQF %v (quer WAIVED, fora do IQF)", res, iqf)
	}
	if r.Desfecho == nil || *r.Desfecho != "FORNECEDOR_COM_RAZAO" || len(r.Tratativas) != 1 || r.Tratativas[0].Causa == nil || *r.Tratativas[0].Causa != "CONFERENCIA" {
		t.Errorf("razão do fornecedor: desfecho %v, histórico %+v", r.Desfecho, r.Tratativas)
	}
	if _, err := uc.TratarRecusa(a.Ctx, r1, recuperacao_uc.TratamentoDTO{Tipo: "PERDA_ASSUMIDA", Texto: "de novo"}); err == nil {
		t.Error("a recusa já tratada aceitou outro tratamento")
	}

	// 2. A empresa assume a perda: aceita e continua no IQF.
	r2, d2 := recusada()
	if r, err = uc.TratarRecusa(a.Ctx, r2, recuperacao_uc.TratamentoDTO{Tipo: "PERDA_ASSUMIDA", Texto: "não vale brigar"}); err != nil {
		t.Fatal(err)
	}
	if res, iqf := divergencia(d2); res != "ACCEPTED" || !iqf {
		t.Errorf("perda assumida: divergência %s, conta no IQF %v (quer ACCEPTED, no IQF)", res, iqf)
	}
	if len(r.Tratativas) != 1 || r.Tratativas[0].Valor == nil || !r.Tratativas[0].Valor.Equal(decimal.NewFromInt(40)) {
		t.Errorf("perda assumida: o histórico guarda o prejuízo de 40 (50 − 10): %+v", r.Tratativas)
	}

	// 3a. Frota própria: a "transportadora" é o próprio fornecedor — recusado.
	var frotaPropria int64
	if err := pool.QueryRow(bg, `INSERT INTO shipping_carriers(enterprise_id,supplier_code) VALUES($1,$2) RETURNING id`, a.ID, forn).Scan(&frotaPropria); err != nil {
		t.Fatal(err)
	}
	rp, _ := recusada()
	if _, err := uc.TratarRecusa(a.Ctx, rp, recuperacao_uc.TratamentoDTO{Tipo: "TRANSPORTADORA", Texto: "frota dele", ShippingCarrierID: &frotaPropria}); err == nil || !strings.Contains(err.Error(), "próprio fornecedor") {
		t.Fatalf("cobrar do próprio fornecedor como transportadora deveria ser recusado: %v", err)
	}
	// 3b. Item errado não é culpa do frete — recusado, nada gravado.
	re, de := recusada()
	must(`UPDATE receiving_divergences SET divergence_type='WRONG_ITEM' WHERE id=$1`, de)
	if _, err := uc.TratarRecusa(a.Ctx, re, recuperacao_uc.TratamentoDTO{Tipo: "TRANSPORTADORA", Texto: "x", ShippingCarrierID: &carrier}); err == nil || !strings.Contains(err.Error(), "avaria e falta") {
		t.Fatalf("item errado cobrado da transportadora deveria ser recusado: %v", err)
	}
	var tratativas int
	_ = pool.QueryRow(bg, `SELECT COUNT(*) FROM recuperacao_tratativas WHERE recuperacao_id IN ($1,$2)`, rp, re).Scan(&tratativas)
	if tratativas != 0 {
		t.Fatalf("tratamento recusado gravou %d tratativa(s)", tratativas)
	}

	// 3. A avaria foi no frete: reclamação contra a transportadora do aviso.
	r3, d3 := recusada()
	antes, err := uc.Obter(a.Ctx, r3)
	if err != nil {
		t.Fatal(err)
	}
	if antes.TransportadoraSugerida == nil || *antes.TransportadoraSugerida != carrier {
		t.Fatalf("a transportadora do aviso não veio sugerida: %v", antes.TransportadoraSugerida)
	}
	if r, err = uc.TratarRecusa(a.Ctx, r3, recuperacao_uc.TratamentoDTO{Tipo: "TRANSPORTADORA", Texto: "amassou no caminhão", ShippingCarrierID: &carrier}); err != nil {
		t.Fatal(err)
	}
	if len(r.Tratativas) != 1 || r.Tratativas[0].ReclamacaoGerada == nil {
		t.Fatalf("transportadora: o histórico não aponta a reclamação gerada: %+v", r.Tratativas)
	}
	frete, err := uc.Obter(a.Ctx, *r.Tratativas[0].ReclamacaoGerada)
	if err != nil {
		t.Fatal(err)
	}
	if frete.Origem != "TRANSPORTE" || frete.SupplierCode != fornFrete || frete.Situacao != "RECLAMADA" || !frete.ValorReclamado.Equal(decimal.NewFromInt(40)) ||
		frete.PedidoCompra != nil || frete.OrigemRecuperacaoID == nil || *frete.OrigemRecuperacaoID != r3 || frete.PrazoResposta == nil {
		t.Errorf("reclamação da transportadora: %+v", frete)
	}
	if len(frete.Divergencias) != 1 || frete.Divergencias[0].ID != d3 {
		t.Errorf("a divergência não passou para a transportadora: %+v", frete.Divergencias)
	}
	if len(r.Divergencias) != 1 {
		t.Errorf("a reclamação do fornecedor perdeu o histórico das divergências: %+v", r.Divergencias)
	}
	if res, iqf := divergencia(d3); res != "PENDING" || iqf {
		t.Errorf("transportadora: divergência %s, conta no IQF %v (quer pendente na reclamação da transportadora, fora do IQF)", res, iqf)
	}
	// Ressarcida pela transportadora: sem pedido dela, vira crédito a receber.
	forma := "DEBITO"
	if _, err := uc.Mudar(a.Ctx, frete.ID, recuperacao_uc.MudancaDTO{Situacao: "RECUPERADA", ValorRecuperado: decimal.NewFromInt(40), Forma: &forma, RecuperadoEm: time.Now().Format("2006-01-02")}); err != nil {
		t.Fatal(err)
	}
	var credito string
	if err := pool.QueryRow(bg, `SELECT COALESCE(SUM(valor_bruto),0)::numeric(12,2)::text FROM contas_receber WHERE enterprise_id=$1 AND fornecedor_id=$2`, a.ID, fornFrete).Scan(&credito); err != nil || credito != "40.00" {
		t.Errorf("crédito a receber da transportadora: %s %v (quer 40.00)", credito, err)
	}

	// O indicador não conta o mesmo prejuízo duas vezes: o reclamado é o da
	// reclamação original (50); o que a transportadora pagou entra no recuperado.
	periodo := indic.Periodo{De: time.Now().AddDate(0, 0, -2), Ate: time.Now().AddDate(0, 0, 2)}
	antesInd, err := indpg.New(pool).Resumo(a.Ctx, periodo)
	if err != nil {
		t.Fatal(err)
	}
	if !antesInd.Reclamado.Equal(decimal.NewFromInt(250)) {
		t.Errorf("indicador: reclamado %s (quer 250 = cinco reclamações de 50, sem somar a da transportadora)", antesInd.Reclamado)
	}

	// 4. Contestar: volta a reclamada com novo prazo; até 2 vezes.
	r4, _ := recusada()
	for i := 1; i <= 2; i++ {
		if r, err = uc.TratarRecusa(a.Ctx, r4, recuperacao_uc.TratamentoDTO{Tipo: "CONTESTACAO", Texto: "as fotos mostram a avaria", Prazo: amanha}); err != nil {
			t.Fatalf("contestação %d: %v", i, err)
		}
		if r.Situacao != "RECLAMADA" || r.Contestacoes != i || r.Resposta != nil || r.EnviadaEm != nil || r.PrazoResposta == nil || r.PrazoResposta.Format("2006-01-02") != amanha {
			t.Fatalf("contestação %d: %+v", i, r)
		}
		resposta := "continuamos sem reconhecer"
		if _, err := uc.Mudar(a.Ctx, r4, recuperacao_uc.MudancaDTO{Situacao: "RECUSADA", Resposta: &resposta}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := uc.TratarRecusa(a.Ctx, r4, recuperacao_uc.TratamentoDTO{Tipo: "CONTESTACAO", Texto: "terceira", Prazo: amanha}); err == nil {
		t.Error("aceitou a terceira contestação")
	}
	if r, err = uc.Obter(a.Ctx, r4); err != nil || len(r.Tratativas) != 2 || r.Tratativas[0].RespostaAnterior == nil || *r.Tratativas[0].RespostaAnterior != "não reconhecemos" {
		t.Errorf("histórico das contestações (com a resposta recusada de antes): %+v %v", r.Tratativas, err)
	}
}
