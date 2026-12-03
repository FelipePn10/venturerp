package item_uc

import (
	"context"
	"testing"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/domain/enums/types"
	"github.com/FelipePn10/panossoerp/internal/domain/items/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/items/valueobject"
)

func itemParaRenomear(nome, tecnica string) *entity.Item {
	return &entity.Item{
		Code: 1, Name: nome, Nature: entity.ItemBase, IsBase: true,
		Situation: types.LINHA, Health: types.ACTIVE,
		PDM:         entity.PDM{GroupCode: 1, ModifierCode: 3, DescriptionTechnique: tecnica},
		Warehouse:   entity.Warehouse{UnitOfMeasurement: types.UN},
		Engineering: entity.Engineering{Weight: valueobject.Weight{Gross: 1, Net: 1, Unit: "KG"}, Type: types.FABRICADO, TypeStruct: types.INDUSTRIAL},
		Planning:    entity.Planning{TypeMRP: types.NORMAL_MRP},
		Supplies:    entity.Supplies{TypeOfUse: types.INDUSTRIALIZACAO},
	}
}

// O relato: cadastrou "X", pôs na estrutura, trocou o nome para "Y" e a
// estrutura continuou mostrando "X" — a descrição técnica guardava a cópia do
// nome e a estrutura a mostra antes do nome.
func TestRenomearItemFazADescricaoAcompanharONome(t *testing.T) {
	casos := []struct {
		caso    string
		tecnica string // gravada antes
		dto     func(nome *string) request.UpdateItemDTO
		querTec string
		querDes string
	}{
		{
			caso:    "VENT0200 reenvia a cópia antiga carregada no formulário",
			tecnica: "X",
			dto: func(nome *string) request.UpdateItemDTO {
				x := "X"
				return request.UpdateItemDTO{Name: nome, PDM: &request.UpdatePDMDTO{DescriptionTechnique: &x}}
			},
			querTec: "Y", querDes: "Y",
		},
		{
			caso:    "alteração só do nome (sem PDM no corpo)",
			tecnica: "X",
			dto:     func(nome *string) request.UpdateItemDTO { return request.UpdateItemDTO{Name: nome} },
			querTec: "Y", querDes: "Y",
		},
		{
			caso:    "descrição técnica própria não é apagada",
			tecnica: "PARAF SEXT M8",
			dto:     func(nome *string) request.UpdateItemDTO { return request.UpdateItemDTO{Name: nome} },
			querTec: "PARAF SEXT M8", querDes: "PARAF SEXT M8",
		},
	}
	for _, c := range casos {
		t.Run(c.caso, func(t *testing.T) {
			item := itemParaRenomear("X", c.tecnica)
			y := "Y"
			res, err := novoUpdate(updateRepo{item: item}, usoFixo{}).Execute(context.Background(), 1, c.dto(&y))
			if err != nil {
				t.Fatal(err)
			}
			if item.Name != "Y" || item.PDM.DescriptionTechnique != c.querTec || item.Descricao() != c.querDes {
				t.Fatalf("nome=%q técnica=%q descrição=%q; quer técnica=%q descrição=%q",
					item.Name, item.PDM.DescriptionTechnique, item.Descricao(), c.querTec, c.querDes)
			}
			if res.PDM.DescriptionTechnique != c.querTec {
				t.Fatalf("resposta devolveu técnica %q, quer %q", res.PDM.DescriptionTechnique, c.querTec)
			}
		})
	}
}

// Controle negativo: sem a normalização, o mesmo cenário deixa "X" na
// descrição — prova que o teste acima depende da regra e não passa por acaso.
func TestSemNormalizarADescricaoFicaCongelada(t *testing.T) {
	item := itemParaRenomear("X", "X")
	item.Name = "Y"
	if item.Descricao() != "X" {
		t.Fatalf("pré-condição: sem a regra a descrição seria a cópia antiga, veio %q", item.Descricao())
	}
	item.NormalizarDescricaoTecnica("X", "X")
	if item.Descricao() != "Y" {
		t.Fatalf("com a regra a descrição segue o nome, veio %q", item.Descricao())
	}
}

// A estrutura (VENT0210) e várias consultas leem só a descrição técnica: criar
// sem ela tem de gravar a cópia do nome, nunca vazio (regressão da v1.19.23).
func TestCriarItemSemDescricaoGravaACopiaDoNome(t *testing.T) {
	item := itemForCreateTest()
	item.PDM.DescriptionTechnique = ""
	res, err := NewCreateItemUseCase(&createItemRepository{}, createItemAuth{}).Execute(context.Background(), item)
	if err != nil {
		t.Fatal(err)
	}
	if item.PDM.DescriptionTechnique != item.Name || res.PDM.DescriptionTechnique != item.Name {
		t.Fatalf("a descrição técnica deveria ser a cópia do nome %q: entidade=%q resposta=%q", item.Name, item.PDM.DescriptionTechnique, res.PDM.DescriptionTechnique)
	}
}
