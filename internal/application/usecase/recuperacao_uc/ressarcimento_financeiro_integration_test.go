//go:build integration

package recuperacao_uc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/recuperacao_uc"
	fiscalrepo "github.com/FelipePn10/panossoerp/internal/domain/fiscal/repository"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	recpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/recuperacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// O ressarcimento em dinheiro (nota de crédito ou débito em título) não fica só
// no indicador: abate o título em aberto do pedido da reclamação, do último
// vencimento para o primeiro; o que não cabe (títulos já pagos) vira crédito a
// receber do fornecedor. Reposição e desconto em compra futura não mexem no
// financeiro. A empresa B não ressarce a reclamação da A nem mexe nos títulos dela.
func TestRessarcimentoAbateOTituloDoPedido(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			for _, q := range []string{
				`DELETE FROM recuperacao_abatimentos WHERE enterprise_id=$1`,
				`DELETE FROM recuperacoes_fornecedor WHERE enterprise_id=$1`,
				`DELETE FROM contas_receber WHERE enterprise_id=$1`,
				`DELETE FROM contas_pagar WHERE enterprise_id=$1`,
				`DELETE FROM fiscal_entries WHERE enterprise_id=$1`,
				`DELETE FROM purchase_orders WHERE enterprise_code=(SELECT code FROM enterprise WHERE id=$1)`,
				`DELETE FROM suppliers WHERE enterprise_id=$1`,
			} {
				pool.Exec(bg, q, e.ID)
			}
		}
	})
	forn := testutil.UniqueCode() % 1_000_000
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F RESSARC','12345678000195',$2,$3)`, forn, uid, a.ID)
	var pedido int64
	if err := pool.QueryRow(bg, `INSERT INTO purchase_orders(order_number,enterprise_code,status,supplier_code,created_by) VALUES($1,$2,'APPROVED',$3,$4) RETURNING code`,
		forn, a.Code, forn, uid).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	hoje := time.Now()
	titulo := func(doc string, venc time.Time, valor int64, status string) int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO contas_pagar(numero_documento,fornecedor_id,purchase_order_id,data_emissao,data_vencimento,valor_bruto,status,criado_por,enterprise_id,is_active)
			VALUES($1,$2,$3,$4::date,$5::date,$6,$7,$8,$9,TRUE) RETURNING id`, doc, forn, pedido, hoje, venc, valor, status, uid, a.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	t1 := titulo("NF-1/1", hoje.AddDate(0, 0, 30), 100, "PENDENTE")
	t2 := titulo("NF-1/2", hoje.AddDate(0, 0, 60), 100, "PENDENTE")
	reclamacao := func(numero, valor int64) int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO recuperacoes_fornecedor(enterprise_id,numero,supplier_code,motivo,valor_reclamado,origem,purchase_order_code,created_by)
			VALUES($1,$2,$3,'avaria',$4,'DOCA',$5,$6) RETURNING id`, a.ID, numero, forn, valor, pedido, uid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	rec := &recuperacao_uc.UseCase{Repo: recpg.New(pool), Auth: &auth.AuthService{}, Timbre: timbreFixo{}}
	ressarcir := func(ctx context.Context, id int64, valor int64, forma string) error {
		_, err := rec.Mudar(ctx, id, recuperacao_uc.MudancaDTO{Situacao: "RECUPERADA", ValorRecuperado: decimal.NewFromInt(valor), Forma: &forma,
			RecuperadoEm: hoje.Format("2006-01-02")})
		return err
	}
	desconto := func(id int64) string {
		var s string
		if err := pool.QueryRow(bg, `SELECT COALESCE(desconto,0)::numeric(12,2)::text||'/'||status FROM contas_pagar WHERE id=$1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	// A empresa B não ressarce a reclamação da A.
	r1 := reclamacao(testutil.UniqueCode()%1_000_000, 130)
	if err := ressarcir(b.Ctx, r1, 130, "DEBITO"); err == nil {
		t.Fatal("a empresa B ressarciu a reclamação da A")
	}
	if desconto(t1) != "0.00/PENDENTE" || desconto(t2) != "0.00/PENDENTE" {
		t.Fatalf("a tentativa da B mexeu nos títulos: %s %s", desconto(t1), desconto(t2))
	}

	// 1. Débito de 130: zera o título de 60 dias (PAGO) e abate 30 no de 30 dias.
	if err := ressarcir(a.Ctx, r1, 130, "DEBITO"); err != nil {
		t.Fatal(err)
	}
	if desconto(t2) != "100.00/PAGO" || desconto(t1) != "30.00/PENDENTE" {
		t.Fatalf("depois do débito: título 60d %s (quer 100.00/PAGO), 30d %s (quer 30.00/PENDENTE)", desconto(t2), desconto(t1))
	}

	// 2. Nota de crédito de 90 com 70 em aberto: abate 70, 20 viram crédito a receber do fornecedor.
	r2 := reclamacao(testutil.UniqueCode()%1_000_000, 90)
	if err := ressarcir(a.Ctx, r2, 90, "NOTA_CREDITO"); err != nil {
		t.Fatal(err)
	}
	if desconto(t1) != "100.00/PAGO" {
		t.Fatalf("título 30d depois da nota de crédito: %s", desconto(t1))
	}
	var credito string
	if err := pool.QueryRow(bg, `SELECT COALESCE(SUM(valor_bruto),0)::numeric(12,2)::text FROM contas_receber WHERE enterprise_id=$1 AND fornecedor_id=$2 AND status='PENDENTE'`,
		a.ID, forn).Scan(&credito); err != nil || credito != "20.00" {
		t.Fatalf("crédito a receber do fornecedor: %s %v (quer 20.00)", credito, err)
	}
	var abatimentos int
	if err := pool.QueryRow(bg, `SELECT count(*) FROM recuperacao_abatimentos WHERE enterprise_id=$1 AND recuperacao_id IN ($2,$3)`, a.ID, r1, r2).Scan(&abatimentos); err != nil || abatimentos != 4 {
		t.Fatalf("trilha dos abatimentos: %d %v (quer 4: dois títulos, um título, um crédito)", abatimentos, err)
	}

	// A reclamação mostra para onde foi o dinheiro.
	if r, err := rec.Obter(a.Ctx, r2); err != nil || len(r.Abatimentos) != 2 || r.Abatimentos[0].Tipo != "TITULO" || r.Abatimentos[1].Tipo != "CREDITO" ||
		!r.Abatimentos[1].Valor.Equal(decimal.NewFromInt(20)) {
		t.Fatalf("trilha na reclamação: %+v %v", r, err)
	}

	// 3. Desconto em compra futura não mexe no financeiro.
	t3 := titulo("NF-2/1", hoje.AddDate(0, 0, 30), 100, "PENDENTE")
	r3 := reclamacao(testutil.UniqueCode()%1_000_000, 10)
	if err := ressarcir(a.Ctx, r3, 10, "DESCONTO"); err != nil {
		t.Fatal(err)
	}
	if desconto(t3) != "0.00/PENDENTE" {
		t.Fatalf("o desconto em compra futura abateu o título: %s", desconto(t3))
	}

	// 4. A nota cujo título foi abatido pela reclamação não é cancelada (o abatimento se perderia).
	var nota int64
	if err := pool.QueryRow(bg, `INSERT INTO fiscal_entries(numero_nf,serie,data_emissao,data_entrada,cnpj_emitente,razao_social_emitente,valor_produtos,valor_total,status,stock_status,created_by,enterprise_id)
		VALUES(1,'1',$1::date,$1::date,'12345678000195','F RESSARC',200,200,'APPROVED','NAO_APLICA',$2,$3) RETURNING id`, hoje, uid, a.ID).Scan(&nota); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `UPDATE contas_pagar SET fiscal_entry_id=$1 WHERE id IN ($2,$3)`, nota, t1, t2)
	testutil.Exec(t, pool, `UPDATE contas_pagar SET status='PENDENTE' WHERE id=$1`, t1)
	fiscal := fiscalpg.NewFiscalRepositoryPG(pool).(interface {
		CancelarEntrada(context.Context, fiscalrepo.CancelamentoEntrada) (*fiscalrepo.ResultadoCancelamento, error)
	})
	if _, err := fiscal.CancelarEntrada(a.Ctx, fiscalrepo.CancelamentoEntrada{EntryID: nota, UserID: uid, Motivo: "teste"}); err == nil || !strings.Contains(err.Error(), "reclamação") {
		t.Fatalf("cancelou a nota com título abatido pela reclamação: %v", err)
	}
}
