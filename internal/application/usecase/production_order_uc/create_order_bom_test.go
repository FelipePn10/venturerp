package production_order_uc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	itementity "github.com/FelipePn10/panossoerp/internal/domain/items/entity"
	structentity "github.com/FelipePn10/panossoerp/internal/domain/structure/entity"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// estruturaPorMascara é o dublê que oferece a leitura por máscara, como o
// repositório real. Guarda a máscara pedida para o teste conferir.
type estruturaPorMascara struct {
	filhos        []*structentity.ItemStructure
	mascaraPedida string
}

func (f *estruturaPorMascara) GetAllDirectChildren(context.Context, int64) ([]*structentity.ItemStructure, error) {
	panic("a OF não pode mais ler a estrutura ignorando a máscara")
}

func (f *estruturaPorMascara) GetDirectChildrenForMask(_ context.Context, _ int64, mask string) ([]*structentity.ItemStructure, error) {
	f.mascaraPedida = mask
	return f.filhos, nil
}

type variaveisFixas map[string]decimal.Decimal

func (v variaveisFixas) GetMaskAnswersWithNames(context.Context, int64, string) (map[string]decimal.Decimal, error) {
	return v, nil
}

// TestCriarOFRespeitaMascaraVigenciaEFormula trava as três falhas da lista de
// materiais da OF: ela lia a estrutura sem máscara (item configurado recebia os
// componentes de todas as variantes), não olhava vigência (componente vencido
// entrava) e usava a quantidade fixa em vez da fórmula da configuração.
func TestCriarOFRespeitaMascaraVigenciaEFormula(t *testing.T) {
	// Datas relativas a hoje: a OF com início no passado começa hoje, então
	// datas fixas viravam bomba-relógio (o "ainda não vale" de 01/12/2026
	// passou a valer nesse dia e o teste reprovou sem mudança de código).
	hoje := time.Now().UTC().Truncate(24 * time.Hour)
	d := func(dias int) *time.Time { v := hoje.AddDate(0, 0, dias); return &v }
	formula := "COMPRIMENTO/1000"
	estrutura := &estruturaPorMascara{filhos: []*structentity.ItemStructure{
		{ChildCode: 20, Quantity: decimal.NewFromFloat(1)},                            // vigente
		{ChildCode: 30, Quantity: decimal.NewFromFloat(1), EndDate: d(-30)},           // vencido
		{ChildCode: 40, Quantity: decimal.NewFromFloat(1), StartDate: d(60)},          // ainda não vale
		{ChildCode: 50, Quantity: decimal.NewFromFloat(9), QuantityFormula: &formula}, // paramétrico
	}}
	repo := &fakePORepo{automatic: map[int64]int64{}}
	uc := CreateProductionOrderUseCase{
		Repo: repo, Auth: fakeAuth{canPlanned: true}, Structure: estrutura,
		MaskVars: variaveisFixas{"COMPRIMENTO": decimal.NewFromFloat(2000)},
		Items:    &fakeOrderItems{item: &itementity.Item{Code: 10, BusinessCode: "MOVEL-10"}},
	}
	inicio := d(10).Format("2006-01-02")
	if _, err := uc.Execute(context.Background(), request.CreateProductionOrderDTO{
		ItemCode: "MOVEL-10", Mask: "2000#600", PlannedQty: decimal.RequireFromString("5"), StartDate: &inicio, CreatedBy: uuid.New(),
	}); err != nil {
		t.Fatal(err)
	}

	if estrutura.mascaraPedida != "2000#600" {
		t.Errorf("a estrutura foi lida com a máscara %q, esperado %q", estrutura.mascaraPedida, "2000#600")
	}
	qtd := map[int64]decimal.Decimal{}
	for _, m := range repo.createdMaterials {
		qtd[m.ItemCode] = m.Quantity
	}
	if _, ok := qtd[30]; ok {
		t.Error("componente vencido entrou na lista de materiais")
	}
	if _, ok := qtd[40]; ok {
		t.Error("componente que ainda não entrou em vigor entrou na lista de materiais")
	}
	if !qtd[20].Equal(decimal.NewFromInt(5)) {
		t.Errorf("componente vigente: esperado 5, obtido %s", qtd[20])
	}
	// COMPRIMENTO/1000 = 2 por unidade × 5 unidades = 10 — e não 9 × 5 = 45.
	if !qtd[50].Equal(decimal.NewFromInt(10)) {
		t.Errorf("componente paramétrico: esperado 10 (fórmula), obtido %s", qtd[50])
	}
}

// repoComAlmoxarifados é o fakePORepo que diz quais almoxarifados são da
// empresa, como o repositório real.
type repoComAlmoxarifados struct {
	*fakePORepo
	daEmpresa map[int64]bool
}

func (r repoComAlmoxarifados) AlmoxarifadoDaEmpresa(_ context.Context, id int64) (bool, error) {
	return r.daEmpresa[id], nil
}

// A OF não nasce com início depois do término nem com o almoxarifado de outra
// empresa (VPRO0900 passou a informar os dois).
func TestCriarOFConfereDatasEAlmoxarifado(t *testing.T) {
	repo := repoComAlmoxarifados{fakePORepo: &fakePORepo{automatic: map[int64]int64{}}, daEmpresa: map[int64]bool{7: true}}
	uc := CreateProductionOrderUseCase{Repo: repo, Auth: fakeAuth{canPlanned: true}, Structure: &estruturaPorMascara{},
		Items: &fakeOrderItems{item: &itementity.Item{Code: 10, BusinessCode: "MOVEL-10"}}}
	ini, fim := "2026-11-20", "2026-11-10"
	base := request.CreateProductionOrderDTO{ItemCode: "MOVEL-10", PlannedQty: decimal.NewFromInt(1), CreatedBy: uuid.New()}

	dto := base
	dto.StartDate, dto.EndDate = &ini, &fim
	if _, err := uc.Execute(context.Background(), dto); err == nil {
		t.Error("início depois do término foi aceito")
	}
	outro, meu := int64(8), int64(7)
	dto = base
	dto.WarehouseID = &outro
	if _, err := uc.Execute(context.Background(), dto); err == nil {
		t.Error("almoxarifado de outra empresa foi aceito")
	}
	dto = base
	dto.StartDate, dto.EndDate, dto.WarehouseID = &fim, &ini, &meu
	if _, err := uc.Execute(context.Background(), dto); err != nil {
		t.Fatalf("OF válida recusada: %v", err)
	}
}

// Bug AB: a OF sem destino informado (a filha firmada pelo MRP) nasce com o
// almoxarifado do cadastro do item — se for desta empresa.
func TestCriarOFSemDestinoUsaOAlmoxarifadoDoItem(t *testing.T) {
	for _, c := range []struct {
		almoxDoItem int
		quer        *int64
	}{{7, func() *int64 { v := int64(7); return &v }()}, {8, nil}, {0, nil}} {
		repo := repoComAlmoxarifados{fakePORepo: &fakePORepo{automatic: map[int64]int64{}}, daEmpresa: map[int64]bool{7: true}}
		item := &itementity.Item{Code: 10, BusinessCode: "MOVEL-10"}
		item.Warehouse.WarehouseCode = c.almoxDoItem
		uc := CreateProductionOrderUseCase{Repo: repo, Auth: fakeAuth{canPlanned: true}, Structure: &estruturaPorMascara{}, Items: &fakeOrderItems{item: item}}
		if _, err := uc.Execute(context.Background(), request.CreateProductionOrderDTO{ItemCode: "MOVEL-10", PlannedQty: decimal.NewFromInt(1), CreatedBy: uuid.New()}); err != nil {
			t.Fatal(err)
		}
		got := repo.fakePORepo.order.WarehouseID
		if (got == nil) != (c.quer == nil) || (got != nil && *got != *c.quer) {
			t.Fatalf("almoxarifado do item %d: OF nasceu com %v, quer %v", c.almoxDoItem, got, c.quer)
		}
	}
}

type versaoFixa struct{ controla, aprovada bool }

func (v versaoFixa) SituacaoParaProducao(context.Context, int64, string) (bool, bool, error) {
	return v.controla, v.aprovada, nil
}

// Item sob controle de versão só gera OF com MBOM aprovada; sem controle, nada muda.
func TestCriarOFExigeVersaoAprovadaDaEstrutura(t *testing.T) {
	inicio := "2026-09-15"
	criar := func(v versaoFixa) error {
		repo := &fakePORepo{automatic: map[int64]int64{}}
		uc := CreateProductionOrderUseCase{
			Repo: repo, Auth: fakeAuth{canPlanned: true},
			Structure:   &estruturaPorMascara{filhos: []*structentity.ItemStructure{{ChildCode: 20, Quantity: decimal.NewFromFloat(1)}}},
			Items:       &fakeOrderItems{item: &itementity.Item{Code: 10, BusinessCode: "MOVEL-10"}},
			BomVersions: v,
		}
		_, err := uc.Execute(context.Background(), request.CreateProductionOrderDTO{ItemCode: "MOVEL-10", PlannedQty: decimal.RequireFromString("5"), StartDate: &inicio, CreatedBy: uuid.New()})
		return err
	}
	if err := criar(versaoFixa{controla: true, aprovada: false}); err == nil {
		t.Fatal("criou OF de item com controle de versão e sem MBOM aprovada")
	}
	if err := criar(versaoFixa{controla: true, aprovada: true}); err != nil {
		t.Fatalf("MBOM aprovada deveria liberar: %v", err)
	}
	if err := criar(versaoFixa{}); err != nil {
		t.Fatalf("item sem controle de versão não pode ser travado: %v", err)
	}
}

// fatoresDuble faz o papel do recálculo: acerta a quantidade gravada na linha
// (como o banco faria) e devolve as linhas sem conversão.
type fatoresDuble struct {
	estrutura *estruturaPorMascara
	pai       int64
	sem       []string
}

func (f *fatoresDuble) RecalcularDoPai(_ context.Context, pai int64, _ string) (int, []string, error) {
	f.pai = pai
	for _, c := range f.estrutura.filhos {
		c.QuantityStockUOM = decimal.RequireFromString("0.104") // 104 mm → 0,104 m
	}
	return len(f.estrutura.filhos), f.sem, nil
}

// OF manual antes do primeiro MRP: a linha ainda guarda "104" do tempo em que
// o tubo era estocado em mm. A OF recalcula a estrutura antes de copiar e
// leva 0,104 m por peça — não 104 m. Linha sem conversão barra a OF.
func TestOFManualCopiaAEstruturaNaUnidadeAtual(t *testing.T) {
	estrutura := &estruturaPorMascara{filhos: []*structentity.ItemStructure{
		{ChildCode: 20, Quantity: decimal.NewFromInt(104), QuantityStockUOM: decimal.NewFromInt(104)},
	}}
	fatores := &fatoresDuble{estrutura: estrutura}
	repo := &fakePORepo{automatic: map[int64]int64{}}
	uc := CreateProductionOrderUseCase{Repo: repo, Auth: fakeAuth{canPlanned: true}, Structure: estrutura, Fatores: fatores,
		Items: &fakeOrderItems{item: &itementity.Item{Code: 10, BusinessCode: "RN-10"}}}
	if _, err := uc.Execute(context.Background(), request.CreateProductionOrderDTO{ItemCode: "RN-10", PlannedQty: decimal.NewFromInt(10), CreatedBy: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	if fatores.pai != 10 {
		t.Fatalf("recalculou a estrutura do item %d, esperado 10", fatores.pai)
	}
	if len(repo.createdMaterials) != 1 || !repo.createdMaterials[0].Quantity.Equal(decimal.RequireFromString("1.04")) {
		t.Fatalf("10 peças × 0,104 m = 1,04 m; veio %+v", repo.createdMaterials)
	}

	fatores.sem = []string{"estrutura do item RN-10: o componente TUBO é estocado em M e a linha está em KG, sem conversão"}
	repo = &fakePORepo{automatic: map[int64]int64{}}
	uc.Repo = repo
	_, err := uc.Execute(context.Background(), request.CreateProductionOrderDTO{ItemCode: "RN-10", PlannedQty: decimal.NewFromInt(10), CreatedBy: uuid.New()})
	if err == nil || !strings.Contains(err.Error(), "sem conversão") {
		t.Fatalf("linha sem conversão deveria barrar a OF: %v", err)
	}
	if len(repo.createdMaterials) != 0 {
		t.Fatal("a OF foi gravada mesmo com a estrutura sem conversão")
	}
}

type repoComPai struct {
	repoComAlmoxarifados
	destino *int64
}

func (r repoComPai) DestinoDaOFFilha(context.Context, int64, int64) (*int64, error) {
	return r.destino, nil
}

// A OF filha entrega onde a OF pai baixa a peça — vale mais que o cadastro do item.
func TestCriarOFFilhaEntregaOndeAPaiBaixa(t *testing.T) {
	pai, planejada := int64(9), int64(55)
	for _, c := range []struct {
		destino *int64
		quer    int64
	}{{&pai, 9}, {nil, 7}} {
		repo := repoComPai{repoComAlmoxarifados{fakePORepo: &fakePORepo{automatic: map[int64]int64{}}, daEmpresa: map[int64]bool{7: true, 9: true}}, c.destino}
		item := &itementity.Item{Code: 10, BusinessCode: "MOVEL-10"}
		item.Warehouse.WarehouseCode = 7
		uc := CreateProductionOrderUseCase{Repo: repo, Auth: fakeAuth{canPlanned: true}, Structure: &estruturaPorMascara{}, Items: &fakeOrderItems{item: item}}
		if _, err := uc.Execute(context.Background(), request.CreateProductionOrderDTO{ItemCode: "MOVEL-10", PlannedQty: decimal.NewFromInt(1), PlannedOrderID: &planejada, CreatedBy: uuid.New()}); err != nil {
			t.Fatal(err)
		}
		if got := repo.fakePORepo.order.WarehouseID; got == nil || *got != c.quer {
			t.Fatalf("destino = %v, quer %d", got, c.quer)
		}
	}
}
