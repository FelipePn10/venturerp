//go:build integration

package procurement_uc_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	procurementRepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// permissoes: o perfil do usuário da sessão, para o caso de uso.
type permissoes map[acesso.Modulo]acesso.Acao

func (p permissoes) PodeNoModulo(_ context.Context, m acesso.Modulo, a acesso.Acao) (bool, error) {
	return p[m] == a, nil
}

// Liberação do contrato: o preço contratado vira pedido aprovado sozinho
// (dentro da alçada), então o contrato só entra em vigor por quem tem aprovar
// em Suprimentos. Em rascunho, quem compra grava; ativo, só quem aprova.
func TestContratoSoNasceAtivoPorQuemAprova(t *testing.T) {
	_, pool := testutil.Queries(t)
	bg := context.Background()
	uid := testutil.Actor(t, pool)
	a, _ := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		for _, e := range []testutil.Empresa{a, b} {
			pool.Exec(bg, `DELETE FROM supplier_contracts WHERE enterprise_code=$1`, e.Code)
			pool.Exec(bg, `DELETE FROM suppliers WHERE enterprise_id=$1`, e.ID)
		}
	})
	forn := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F LIBERACAO','12345678000195',$2,$3)`, forn, uid, a.ID)
	item := testutil.UniqueCode()
	testutil.SeedItem(t, pool, a.Ctx, item, uid)
	novo := func(uc *procurement_uc.UseCase, numero, situacao string) (int64, error) {
		out, err := uc.CreateSupplierContract(a.Ctx, request.CreateSupplierContractDTO{SupplierCode: forn, ContractNumber: numero, Status: situacao,
			ValidFrom: time.Now().Format("2006-01-02"), Items: []request.SupplierContractItemInputDTO{{ItemCode: item, ContractedQty: decimal.NewFromInt(10), UnitPrice: decimal.NewFromInt(5)}}})
		if err != nil {
			return 0, err
		}
		return out.ID, nil
	}
	comprador := &procurement_uc.UseCase{Repo: procurementRepo.New(pool), Auth: &auth.AuthService{}, Areas: permissoes{acesso.Suprimentos: acesso.IncluirAlterar}}
	aprovador := &procurement_uc.UseCase{Repo: procurementRepo.New(pool), Auth: &auth.AuthService{}, Areas: permissoes{acesso.Suprimentos: acesso.Aprovar}}

	if _, err := novo(comprador, "CT-LIB-1", "ACTIVE"); err == nil || !strings.Contains(err.Error(), "aprovar") {
		t.Fatalf("quem só compra criou o contrato já ativo: %v", err)
	}
	if _, err := novo(comprador, "CT-LIB-2", "DRAFT"); err != nil {
		t.Fatalf("quem compra grava o contrato em rascunho: %v", err)
	}
	if _, err := novo(aprovador, "CT-LIB-3", "ACTIVE"); err != nil {
		t.Fatalf("quem aprova cria o contrato já ativo: %v", err)
	}
}
