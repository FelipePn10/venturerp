//go:build integration

package fiscal_uc_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/customer_material_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/fiscal_uc"
	cmentity "github.com/FelipePn10/panossoerp/internal/domain/customer_material/entity"
	infraauth "github.com/FelipePn10/panossoerp/internal/infrastructure/auth"
	cmrepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/customer_material"
	fiscalpg "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/fiscal"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// Caso Usimac de ponta a ponta, com os repositórios reais: a nota de retorno
// junta material de duas NF-e do cliente; relida do banco, a prévia manda à
// Focus as DUAS chaves no NFref e cita as duas NF uma vez só nos dados adicionais.
func TestIntegration_NotaDeRetornoComDuasNFs(t *testing.T) {
	pool := testutil.Pool(t)
	ctx, emp := empresaTributavel(t, "Usimac teste", "3", 0, false)
	ator := testutil.Actor(t, pool)
	testutil.Exec(t, pool, `UPDATE fiscal_configs SET obs_retorno_sem_servico = 'SUSPENSAO DO ICMS - TEXTO DE TESTE' WHERE enterprise_id = $1`, emp)
	cliente := testutil.UniqueCode()
	testutil.Exec(t, pool, `INSERT INTO customers(code,name,document_number,created_by,enterprise_id) VALUES($1,'Cliente benef','44444444000191',$2,$3)`, cliente, ator, emp)
	t.Cleanup(func() {
		testutil.Exec(t, pool, `DELETE FROM customer_material_remittances WHERE enterprise_id = $1`, emp)
	})

	repoCM := cmrepo.New(pool)
	emissao := time.Now().AddDate(0, 0, -2)
	remessa := func(nf int64, codigo string) *cmentity.Remessa {
		chave := fmt.Sprintf("4126111144477700016155001%09d1000000015", nf%1_000_000_000)
		r, err := repoCM.Registrar(ctx, &cmentity.Remessa{
			CustomerCode: cliente, NFeNumber: nf, NFeSeries: "1", NFeKey: &chave, CFOP: "5901",
			IssueDate: emissao, ReceivedAt: emissao, FiscalReturnDeadline: emissao.AddDate(0, 0, 30),
			TotalValue: decimal.NewFromInt(100), Status: cmentity.StatusAberta, CreatedBy: ator.String(),
			Itens: []*cmentity.ItemRemessa{{LineNumber: 1, CustomerItemCode: codigo, Description: "MP " + codigo,
				NCM: "76061190", UOM: "KG", QtyInvoiced: decimal.NewFromInt(10), QtyReceived: decimal.NewFromInt(10), UnitValue: decimal.NewFromInt(10)}},
		})
		if err != nil {
			t.Fatalf("remessa %d: %v", nf, err)
		}
		return r
	}
	base := testutil.UniqueCode() % 100_000_000
	r1, r2 := remessa(base+1, "MP-A"), remessa(base+2, "MP-B")

	repoFiscal := fiscalpg.NewFiscalRepositoryPG(pool)
	uc := &customer_material_uc.UseCase{Repo: repoCM, Notas: repoFiscal}
	dest := customer_material_uc.DadosDoDestinatario{CNPJ: "44444444000191", RazaoSocial: "Cliente benef", IE: "9012345678",
		UF: "PR", Logradouro: "Rua B", Numero: "2", Bairro: "Centro", Municipio: "Mandaguaçu", CodigoMunicipio: "4114609", CEP: "86975000"}
	res, err := uc.Faturar(ctx, customer_material_uc.PedidoDeFaturamento{
		RemittanceID: r1.ID, RemessasAdicionais: []int64{r2.ID}, SemServico: true, Destinatario: &dest,
		Devolucoes: []customer_material_uc.DevolucaoDeMaterial{
			{RemittanceItemID: r1.Itens[0].ID, Quantidade: "3", Tipo: cmentity.MovimentoSobra},
			{RemittanceItemID: r2.Itens[0].ID, Quantidade: "10", Tipo: cmentity.MovimentoSobra},
		},
	}, ator.String())
	if err != nil {
		t.Fatalf("faturar: %v", err)
	}

	// A pendência aparece nas duas remessas; a segunda, devolvida inteira, encerra.
	for _, r := range []*cmentity.Remessa{r1, r2} {
		lida, err := repoCM.BuscarPorID(ctx, r.ID)
		if err != nil || lida.NotaPendente == nil || lida.NotaPendente.ID != res.FiscalExitID {
			t.Fatalf("remessa %d sem a nota pendente (err=%v)", r.ID, err)
		}
	}

	previa := &fiscal_uc.PreviaNFeUseCase{Repo: repoFiscal, Auth: &infraauth.AuthService{}}
	out, err := previa.Execute(ctx, res.FiscalExitID)
	if err != nil {
		t.Fatalf("prévia: %v", err)
	}
	var payload struct {
		Refs []struct {
			Chave string `json:"chave_nfe"`
		} `json:"notas_referenciadas"`
		InfCpl string `json:"informacoes_adicionais_contribuinte"`
	}
	if err := json.Unmarshal([]byte(out.PayloadEnviado), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Refs) != 2 {
		t.Fatalf("NFref: esperava as 2 chaves, veio %+v", payload.Refs)
	}
	cita := fmt.Sprintf("RETORNO REF NF %d, %d", r1.NFeNumber, r2.NFeNumber)
	if !strings.Contains(payload.InfCpl, cita) || strings.Contains(payload.InfCpl, "REF. NF-e") {
		t.Fatalf("dados adicionais: %q (quer %q, sem repetir a citação)", payload.InfCpl, cita)
	}

	// Descartar a nota devolve o saldo das DUAS remessas.
	if _, err := uc.DescartarNota(ctx, res.FiscalExitID, ator.String(), "teste de descarte"); err != nil {
		t.Fatalf("descartar: %v", err)
	}
	for _, r := range []*cmentity.Remessa{r1, r2} {
		lida, _ := repoCM.BuscarPorID(ctx, r.ID)
		if !lida.Itens[0].BalanceQty.Equal(decimal.NewFromInt(10)) || lida.NotaPendente != nil || lida.Status != cmentity.StatusAberta {
			t.Fatalf("remessa %d depois do descarte: saldo %s, situação %s, pendente %v", r.ID, lida.Itens[0].BalanceQty, lida.Status, lida.NotaPendente)
		}
	}
}
