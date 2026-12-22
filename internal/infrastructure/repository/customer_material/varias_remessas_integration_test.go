//go:build integration

package customer_material_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/security"
	"github.com/FelipePn10/panossoerp/internal/domain/customer_material/entity"
	domrepo "github.com/FelipePn10/panossoerp/internal/domain/customer_material/repository"
	fiscalrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
	contextkey "github.com/FelipePn10/panossoerp/internal/interfaces/http/context"
)

// Nota de retorno que junta material de duas NF-e do cliente (caso Usimac): a
// pendência aparece nas DUAS remessas, a nota referencia as DUAS chaves, e
// nada disso vaza para outra empresa.
func TestNotaQueJuntaDuasRemessas(t *testing.T) {
	a := montar(t)
	r1 := a.remessa(t, "10")
	r2 := a.remessa(t, "8")
	chave := func(n int64) string { return fmt.Sprintf("4126111144477700016155001%09d1000000015", n%1_000_000_000) }
	for _, r := range []*entity.Remessa{r1, r2} {
		testutil.Exec(t, a.pool, `UPDATE customer_material_remittances SET nfe_key = $2 WHERE id = $1`, r.ID, chave(r.NFeNumber))
	}

	var nota int64
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO fiscal_exits(numero_nf,serie,data_emissao,cfop,natureza_operacao,status,created_by,enterprise_id,customer_material_remittance_id,source_type)
		VALUES(78,'1',$1::date,'5124','TESTE','DRAFT',$2::uuid,$3,$4,'BENEFICIAMENTO') RETURNING id`,
		time.Now(), a.userID, a.enterpriseID, r1.ID).Scan(&nota); err != nil {
		t.Fatalf("criando a nota: %v", err)
	}
	t.Cleanup(func() { testutil.Exec(t, a.pool, `DELETE FROM fiscal_exits WHERE id = $1`, nota) })

	if _, err := a.repo.RegistrarMovimentosDaNota(a.ctx, nota, []domrepo.MovimentoDaNota{
		{RemittanceItemID: r1.Itens[0].ID, MovementType: entity.MovimentoRetorno, Quantity: "4", CFOP: "5902"},
		{RemittanceItemID: r2.Itens[0].ID, MovementType: entity.MovimentoRetorno, Quantity: "8", CFOP: "5902"},
	}, a.userID); err != nil {
		t.Fatalf("baixa das duas remessas: %v", err)
	}

	for _, r := range []*entity.Remessa{r1, r2} {
		if p := a.recarregar(t, r.ID).NotaPendente; p == nil || p.ID != nota {
			t.Fatalf("remessa %d sem a nota pendente %d: %+v", r.ID, nota, p)
		}
	}
	// A nota é da r1: para a r2 ela é "de outra remessa" — é o que impede a r2
	// de abrir nota própria enquanto esta não for autorizada.
	if p := a.recarregar(t, r1.ID).NotaPendente; p.DeOutraRemessa {
		t.Fatal("na remessa principal a nota é dela mesma")
	}
	if p := a.recarregar(t, r2.ID).NotaPendente; !p.DeOutraRemessa {
		t.Fatal("na remessa adicional a nota deveria vir como de outra remessa")
	}
	if got := a.recarregar(t, r2.ID).Status; got != entity.StatusEncerrada {
		t.Fatalf("remessa 2 devolvida inteira deveria encerrar, ficou %s", got)
	}

	repoFiscal := fiscalrepo.NewFiscalRepositoryPG(a.pool).(interface {
		ChavesDasRemessasDaNota(context.Context, int64) ([]string, error)
	})
	chaves, err := repoFiscal.ChavesDasRemessasDaNota(a.ctx, nota)
	if err != nil || len(chaves) != 2 {
		t.Fatalf("chaves da nota: %v (err=%v)", chaves, err)
	}

	outra := context.WithValue(context.Background(), contextkey.UserKey, &security.AuthUser{
		ID: a.userID, Role: "ADMIN", EnterpriseID: a.enterpriseID + 90_000, EnterpriseCode: a.enterpriseID + 90_000,
	})
	if chaves, err := repoFiscal.ChavesDasRemessasDaNota(outra, nota); err != nil || len(chaves) != 0 {
		t.Fatalf("outra empresa leu as chaves: %v (err=%v)", chaves, err)
	}

	// Autorizada, a pendência some das duas.
	testutil.Exec(t, a.pool, `UPDATE fiscal_exits SET status = 'AUTHORIZED' WHERE id = $1`, nota)
	for _, r := range []*entity.Remessa{r1, r2} {
		if p := a.recarregar(t, r.ID).NotaPendente; p != nil {
			t.Fatalf("remessa %d ainda mostra pendência depois da autorização", r.ID)
		}
	}
}

// QA-116: duas notas abertas não baixam a mesma remessa — a segunda é recusada
// dentro da transação da baixa (a leitura prévia no caso de uso não basta: as
// duas leriam "sem pendência" ao mesmo tempo).
func TestSegundaNotaAbertaNaMesmaRemessaRecusada(t *testing.T) {
	a := montar(t)
	r1 := a.remessa(t, "10")
	r2 := a.remessa(t, "8")
	r3 := a.remessa(t, "5")
	nota := func(numero int, principal int64) int64 {
		var id int64
		if err := a.pool.QueryRow(a.ctx, `INSERT INTO fiscal_exits(numero_nf,serie,data_emissao,cfop,natureza_operacao,status,created_by,enterprise_id,customer_material_remittance_id,source_type)
			VALUES($5,'1',$1::date,'5124','TESTE','DRAFT',$2::uuid,$3,$4,'BENEFICIAMENTO') RETURNING id`,
			time.Now(), a.userID, a.enterpriseID, principal, numero).Scan(&id); err != nil {
			t.Fatalf("criando a nota: %v", err)
		}
		t.Cleanup(func() { testutil.Exec(t, a.pool, `DELETE FROM fiscal_exits WHERE id = $1`, id) })
		return id
	}
	n1, n2 := nota(81, r1.ID), nota(82, r3.ID)
	if _, err := a.repo.RegistrarMovimentosDaNota(a.ctx, n1, []domrepo.MovimentoDaNota{
		{RemittanceItemID: r1.Itens[0].ID, MovementType: entity.MovimentoRetorno, Quantity: "1", CFOP: "5902"},
		{RemittanceItemID: r2.Itens[0].ID, MovementType: entity.MovimentoRetorno, Quantity: "1", CFOP: "5902"},
	}, a.userID); err != nil {
		t.Fatalf("primeira nota: %v", err)
	}
	if _, err := a.repo.RegistrarMovimentosDaNota(a.ctx, n2, []domrepo.MovimentoDaNota{
		{RemittanceItemID: r3.Itens[0].ID, MovementType: entity.MovimentoRetorno, Quantity: "1", CFOP: "5902"},
		{RemittanceItemID: r2.Itens[0].ID, MovementType: entity.MovimentoRetorno, Quantity: "1", CFOP: "5902"},
	}, a.userID); err == nil || !strings.Contains(err.Error(), "ainda não autorizada") {
		t.Fatalf("segunda nota aberta na mesma remessa: %v", err)
	}
}
