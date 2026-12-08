package structure_uc

import (
	"context"
	"fmt"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	mrpentity "github.com/FelipePn10/panossoerp/internal/domain/mrp_calculation/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/structure/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/structure/formula"
	"github.com/FelipePn10/panossoerp/internal/domain/structure_query/repository"
	"github.com/shopspring/decimal"
)

// ConsultStructureUseCase implementa VENG0401 — Consulta de Estrutura de Produto.
type ConsultStructureUseCase struct {
	Repo  repository.StructureQueryRepository
	Items any
	// Perdas lê o parâmetro 20 (fórmula de perda): sem ele a consulta usa a
	// fórmula padrão, a mesma do custo e da OP.
	Perdas interface {
		LoadTypedPlanningParams(ctx context.Context) (*mrpentity.TypedPlanningParams, error)
	}
}

func NewConsultStructureUseCase(repo repository.StructureQueryRepository, items ...any) *ConsultStructureUseCase {
	uc := &ConsultStructureUseCase{Repo: repo}
	if len(items) > 0 {
		uc.Items = items[0]
	}
	return uc
}

func (uc *ConsultStructureUseCase) Execute(
	ctx context.Context,
	dto request.ConsultStructureDTO,
) (*response.ConsultStructureResponse, error) {

	itemCode, err := resolveItemCode(ctx, uc.Items, dto.ItemCode)
	if err != nil {
		return nil, err
	}

	formulaPerda := entity.FormulaPerdaPadrao
	if uc.Perdas != nil {
		p, err := uc.Perdas.LoadTypedPlanningParams(ctx)
		if err != nil {
			return nil, fmt.Errorf("lendo a fórmula de perdas da estrutura: %w", err)
		}
		if p != nil && p.FormulaPerdasEstrutura != 0 {
			formulaPerda = p.FormulaPerdasEstrutura
		}
	}

	var rows []response.ConsultStructureRowResponse
	if err := uc.descend(ctx, dto, itemCode, dto.Mask, 1, formulaPerda, map[int64]bool{itemCode: true}, &rows); err != nil {
		return nil, err
	}

	return &response.ConsultStructureResponse{
		RootItemCode: itemCode,
		Mask:         dto.Mask,
		Rows:         rows,
	}, nil
}

// descend percorre a BOM recursivamente.
//
// parentCode — código do item cujos filhos serão consultados agora
// parentMask — máscara corrente do pai (passada ao SQL para filtro e à lógica de herança)
// level      — nível de profundidade atual (1 = filhos diretos da raiz)
func (uc *ConsultStructureUseCase) descend(
	ctx context.Context,
	dto request.ConsultStructureDTO,
	parentCode int64,
	parentMask string,
	level int,
	formulaPerda int,
	caminho map[int64]bool,
	out *[]response.ConsultStructureRowResponse,
) error {
	if dto.Levels > 0 && level > dto.Levels {
		return nil
	}

	children, err := uc.Repo.ConsultChildren(ctx, parentCode, parentMask, dto.EffectivenessDate)
	if err != nil {
		return fmt.Errorf("consultando filhos de %d (nível %d): %w", parentCode, level, err)
	}

	for _, child := range children {
		row, childMask, err := uc.buildRow(ctx, child.ItemStructure, child.WarehouseCode, child.TypeStruct, parentMask, level, formulaPerda)
		if err != nil {
			return err
		}
		*out = append(*out, row)

		// Estrutura circular: mostra a linha, mas não desce de novo pelo mesmo item.
		if caminho[child.ChildCode] {
			continue
		}
		caminho[child.ChildCode] = true
		err = uc.descend(ctx, dto, child.ChildCode, childMask, level+1, formulaPerda, caminho, out)
		delete(caminho, child.ChildCode)
		if err != nil {
			return err
		}
	}
	return nil
}

// buildRow constrói uma linha da grade resolvendo a máscara do filho e
// avaliando a fórmula de perda quando possível.
func (uc *ConsultStructureUseCase) buildRow(
	ctx context.Context,
	s *entity.ItemStructure,
	warehouseCode int64,
	structureType int16,
	parentMask string,
	level int,
	formulaPerda int,
) (row response.ConsultStructureRowResponse, childMask string, err error) {

	// Resolve a máscara efetiva do filho para a próxima descida.
	// Se o componente herda a configuração do pai, propaga a máscara do pai.
	// Caso contrário, busca a última máscara registrada para o item filho.
	if s.Inherit && parentMask != "" {
		childMask = parentMask
	} else {
		childMask, err = uc.Repo.GetLatestMaskForItem(ctx, s.ChildCode)
		if err != nil {
			return row, "", fmt.Errorf("buscando máscara do item %d: %w", s.ChildCode, err)
		}
	}

	// As variáveis da configuração (as "perguntas" respondidas) alimentam tanto a
	// fórmula de quantidade quanto a de perda.
	vars := map[string]decimal.Decimal{}
	// Basta uma das máscaras: componente sem máscara própria ainda usa as
	// perguntas do pai — antes a guarda exigia a do filho e o pai nunca era lido.
	if (s.HasQuantityFormula() || (s.LossFormula != nil && *s.LossFormula != "")) && (childMask != "" || parentMask != "") {
		if childMask != "" {
			var errMascara error
			vars, errMascara = uc.Repo.GetMaskAnswersWithNames(ctx, s.ChildCode, childMask)
			if errMascara != nil {
				return row, "", fmt.Errorf("lendo as respostas da máscara do componente: %w", errMascara)
			}
		}
		if len(vars) == 0 && parentMask != "" {
			// Fórmula escrita com as variáveis do pai (caso mais comum em
			// FENG0210: COMPRIMENTO/PROFUNDIDADE são perguntas do produto pai).
			var errMascaraPai error
			vars, errMascaraPai = uc.Repo.GetMaskAnswersWithNames(ctx, s.ParentCode, parentMask)
			if errMascaraPai != nil {
				return row, "", fmt.Errorf("lendo as respostas da máscara do item pai: %w", errMascaraPai)
			}
		}
	}

	quantity, formulaApplied := s.ResolvedQuantity(vars)
	// Mesma fórmula de perda do custo, da OP e do MRP (parâmetro 20).
	corrected := entity.QuantidadeComPerdaDecimal(quantity, s.LossPercentage, formulaPerda)

	if s.LossFormula != nil && *s.LossFormula != "" {
		if result, ok := formula.EvaluateSafe(*s.LossFormula, vars); ok {
			corrected = result
		}
	}

	var maskPtr *string
	if childMask != "" {
		m := childMask
		maskPtr = &m
	}

	row = response.ConsultStructureRowResponse{
		Level:             level,
		ParentCode:        s.ParentCode,
		ItemCode:          s.ChildCode,
		Description:       s.ChildDescription,
		Sequence:          s.Sequence,
		StartDate:         s.StartDate,
		EndDate:           s.EndDate,
		Quantity:          quantity.InexactFloat64(),
		NominalQuantity:   s.Quantity.InexactFloat64(),
		QuantityFormula:   s.QuantityFormula,
		FormulaApplied:    formulaApplied,
		WarehouseCode:     warehouseCode,
		LossFormula:       s.LossFormula,
		LossPercentage:    s.LossPercentage.InexactFloat64(),
		CorrectedQuantity: corrected.InexactFloat64(),
		StructureType:     structureType,
		Mask:              maskPtr,
	}
	return row, childMask, nil
}
