//go:build integration

package financial_uc_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/security"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/financial_uc"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	financialpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/financial"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

// Regra opcional da empresa (VFIN0200): quem lançou o título à mão não o
// aprova. Desligada, nada muda. Ligada na empresa B, não vale para a A.
func TestIntegration_QuemLancaOTituloManualNaoAprova(t *testing.T) {
	pool := testutil.Pool(t)
	bg := context.Background()
	lancador := testutil.Actor(t, pool)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			_, _ = pool.Exec(bg, `DELETE FROM contas_pagar WHERE enterprise_id=$1`, e.ID)
			_, _ = pool.Exec(bg, `DELETE FROM procurement_parameters WHERE enterprise_code=$1`, e.Code)
		}
	})
	outro := uuid.New()
	testutil.Exec(t, pool, `INSERT INTO users(id,name,email,password) VALUES($1,'Aprovador do financeiro',$2,'x')`, outro, outro.String()+"@teste.local")
	t.Cleanup(func() { _, _ = pool.Exec(bg, `DELETE FROM users WHERE id=$1`, outro) })
	aprovadorA := context.WithValue(a.Ctx, contextkey.UserKey, &security.AuthUser{ID: outro.String(), Role: "ADMIN", EnterpriseID: a.ID, EnterpriseCode: a.Code})

	titulo := func(e testutil.Empresa, doc string) int64 {
		var id int64
		if err := pool.QueryRow(bg, `INSERT INTO contas_pagar(numero_documento,data_emissao,data_vencimento,valor_bruto,status,status_aprovacao,criado_por,enterprise_id,is_active)
			VALUES($1,$2::date,$2::date+5,100,'PENDENTE','PENDENTE',$3,$4,TRUE) RETURNING id`, doc, time.Now(), lancador, e.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	ligar := func(e testutil.Empresa) {
		testutil.Exec(t, pool, `INSERT INTO procurement_parameters(enterprise_code,domain,param_key,param_value,value_type)
			VALUES($1,'PAYABLE','APROVADOR_DIFERENTE_DO_LANCADOR','true','BOOL')`, e.Code)
	}
	uc := &financial_uc.ApproveContaPagarUseCase{Repo: financialpg.NewFinancialRepositoryPG(pool), Auth: &auth.AuthService{}}

	// Desligada (padrão): quem lançou aprova.
	if err := uc.Execute(a.Ctx, titulo(a, "MANUAL 1")); err != nil {
		t.Fatalf("regra desligada recusou: %v", err)
	}
	// Ligada só na B: na A continua valendo o padrão.
	ligar(b)
	if err := uc.Execute(a.Ctx, titulo(a, "MANUAL 2")); err != nil {
		t.Fatalf("regra ligada na outra empresa recusou na A: %v", err)
	}
	// Ligada na A: quem lançou é barrado com o motivo; outra pessoa aprova.
	ligar(a)
	cp := titulo(a, "MANUAL 3")
	err := uc.Execute(a.Ctx, cp)
	if !errors.Is(err, errorsuc.ErrUnauthorized) || !strings.Contains(err.Error(), "lançou") {
		t.Fatalf("quem lançou aprovou o próprio título (ou motivo errado): %v", err)
	}
	if err := uc.Execute(aprovadorA, cp); err != nil {
		t.Fatalf("outra pessoa não aprovou: %v", err)
	}
	// O título que o contrato programado gerou sozinho (na sessão do
	// responsável pelo contrato) não é lançamento à mão.
	forn := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F CONTRATO',$2,$3,$4)`,
		forn, fmt.Sprintf("%014d", forn%100000000000000), lancador, a.ID)
	var contrato int64
	if err := pool.QueryRow(bg, `INSERT INTO supplier_contracts(enterprise_code,supplier_code,contract_number,status,currency,valid_from,created_by)
		VALUES($1,$2,'C-TIT','DRAFT','BRL',$3::date,$4) RETURNING id`, a.Code, forn, time.Now(), lancador).Scan(&contrato); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(bg, `DELETE FROM supplier_contracts WHERE id=$1`, contrato)
		_, _ = pool.Exec(bg, `DELETE FROM suppliers WHERE code=$1`, forn)
	})
	doContrato := titulo(a, "CONTRATO C-TIT")
	testutil.Exec(t, pool, `INSERT INTO supplier_contract_releases(enterprise_code,contract_id,competence,release_date,kind,status,payable_id,amount)
		VALUES($1,$2,date_trunc('month',$3::date)::date,$3::date,'TITULO','GERADA',$4,100)`, a.Code, contrato, time.Now(), doContrato)
	if err := uc.Execute(a.Ctx, doContrato); err != nil {
		t.Fatalf("o título gerado pelo contrato caiu na regra do lançamento à mão: %v", err)
	}
	// Rejeitar o próprio título continua livre: não libera pagamento.
	if err := uc.Reject(a.Ctx, titulo(a, "MANUAL 4"), "lançado em duplicidade"); err != nil {
		t.Fatalf("quem lançou não conseguiu rejeitar: %v", err)
	}
}
