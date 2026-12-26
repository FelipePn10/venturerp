package purchase_order_uc

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	poentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"
	stockentity "github.com/FelipePn10/panossoerp/internal/domain/stock/entity"
)

// ReferenciaDivergenciaDaDoca marca a saída do estoque do que a nota lançou e
// a doca não confirmou (falta, avaria, item errado): o código é a conferência.
const ReferenciaDivergenciaDaDoca = "DIVERGENCIA_DOCA"

// ConferenciaGravada é o que a conferência da doca grava além das entradas no
// estoque: o registro da conferência (chave contra envio repetido), as
// divergências (para o IQF), o que chegou em cada linha do aviso, o que a nota
// já tinha lançado e a doca confirmou ou retirou, e as fotos e laudos.
type ConferenciaGravada struct {
	Chave        uuid.UUID
	Pedido       int64
	Fornecedor   *int64
	Aviso        *int64
	Ator         uuid.UUID
	Observacao   *string
	Divergencias []DivergenciaAGravar
	// Chegou é o total que chegou por linha do pedido, avariado incluído.
	Chegou map[int64]decimal.Decimal
	// Confirmar: o que a nota lançou e chegou bom — passa a conferido.
	Confirmar map[int64]decimal.Decimal
	// Retirar: o que a nota lançou e não chegou bom — sai do recebido (e,
	// pelo caso de uso, do estoque).
	Retirar  map[int64]decimal.Decimal
	Arquivos []ArquivoAGravar
}

type DivergenciaAGravar struct {
	Linha      int64
	Item       int64
	Mascara    string
	Tipo       string
	Esperado   decimal.Decimal
	Encontrado decimal.Decimal
	Observacao string
}

// ArquivoAGravar: foto, documento ou laudo (já enviado) da linha conferida.
type ArquivoAGravar struct {
	Linha     int64
	Item      int64
	Mascara   string
	Lote      *string
	ArquivoID uuid.UUID
	Tipo      string
	Legenda   *string
}

// ConferenciaRegistrada: o id da conferência e o das divergências, na ordem.
type ConferenciaRegistrada struct {
	ID           int64
	Divergencias []int64
}

// GravadorDaConferencia grava a conferência na transação do recebimento. O
// aviso tem de ser desta empresa e deste pedido (ou do fornecedor, sem pedido).
type GravadorDaConferencia interface {
	GravarConferencia(ctx context.Context, c ConferenciaGravada) (*ConferenciaRegistrada, error)
}

// SituacaoParaConferir lê, por linha ativa do pedido desta empresa, o saldo a
// chegar e o que a nota lançou sem conferência da doca.
type SituacaoParaConferir interface {
	SituacaoParaConferir(ctx context.Context, pedido int64) (map[int64]poentity.SituacaoDaLinha, error)
	ConferenciaJaGravada(ctx context.Context, chave uuid.UUID) (bool, error)
}

// OrigemDaNota é de onde sai o que a nota lançou e a doca não confirmou: o
// almoxarifado e o custo da entrada da nota, e quantas unidades de estoque
// vale uma unidade do pedido.
type OrigemDaNota struct {
	Almoxarifado  int64
	Mascara       string
	CustoUnitario decimal.Decimal
	Fator         decimal.Decimal
	// ItemDaNota: a linha da nota de entrada que lançou no estoque.
	ItemDaNota int64
	// Rejeicao: o almoxarifado de rejeição da empresa (nil se não houver).
	Rejeicao *int64
}

type OrigemDaNotaRepo interface {
	OrigemDaNota(ctx context.Context, linha int64) (*OrigemDaNota, error)
	// RegistrarRejeicaoDaNota anota na linha da nota o avariado que foi para a
	// rejeição (unidade de estoque), para a devolução sair de lá.
	RegistrarRejeicaoDaNota(ctx context.Context, itemDaNota, almox int64, qtd decimal.Decimal) error
}

// ConferirRecebimentoUseCase é a conferência da doca (VAVR0200): o que está
// bom entra no estoque pelo recebimento do pedido; o que a nota de entrada já
// lançou é confirmado (sem entrar de novo) ou sai do estoque; falta, excesso,
// avaria e item errado viram divergências do IQF — tudo numa transação.
type ConferirRecebimentoUseCase struct {
	Receber *ReceivePurchaseOrderUseCase
}

func (uc *ConferirRecebimentoUseCase) Execute(ctx context.Context, dto request.ConferenciaDoRecebimentoDTO) (*response.ConferenciaDoRecebimentoResponse, error) {
	rec := uc.Receber
	if !rec.Auth.CanUpdatePurchaseOrder(ctx) || !rec.Auth.CanCreateStockMovement(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	ator, err := rec.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	if dto.PurchaseOrderCode <= 0 {
		return nil, errorsuc.NewValidationError("escolha o pedido de compra")
	}
	sit, ok := rec.Repo.(SituacaoParaConferir)
	if !ok {
		return nil, fmt.Errorf("situação da conferência indisponível")
	}
	chave := uuid.New()
	if dto.Key != nil && strings.TrimSpace(*dto.Key) != "" {
		if chave, err = uuid.Parse(strings.TrimSpace(*dto.Key)); err != nil {
			return nil, errorsuc.NewValidationError("chave da conferência inválida")
		}
		// O envio repetido (clique duplo, rede que reenvia) cai aqui antes de
		// a regra recusar o esperado — que, depois do primeiro, já não cabe.
		ja, err := sit.ConferenciaJaGravada(ctx, chave)
		if err != nil {
			return nil, err
		}
		if ja {
			return nil, errConferenciaRepetida()
		}
	}
	pedido, err := rec.Repo.GetByCode(ctx, dto.PurchaseOrderCode)
	if err != nil {
		return nil, err
	}
	if err := pedido.AceitaRecebimento(); err != nil {
		return nil, errorsuc.NewValidationError(err.Error())
	}
	linhas, err := rec.Repo.ListItems(ctx, dto.PurchaseOrderCode)
	if err != nil {
		return nil, err
	}
	situacao, err := sit.SituacaoParaConferir(ctx, dto.PurchaseOrderCode)
	if err != nil {
		return nil, err
	}
	porCodigo := map[int64]*poentity.PurchaseOrderItem{}
	for _, l := range linhas {
		if _, ok := situacao[l.Code]; ok && l.ConsideradaNosTotais() {
			porCodigo[l.Code] = l
		}
	}
	for codigo := range situacao {
		if porCodigo[codigo] == nil {
			delete(situacao, codigo)
		}
	}

	conferidas := make([]poentity.LinhaConferida, 0, len(dto.Lines))
	porLinha := map[int64]request.ConferenciaDaLinhaDTO{}
	chegou := map[int64]decimal.Decimal{}
	var arquivos []ArquivoAGravar
	for _, l := range dto.Lines {
		conferidas = append(conferidas, poentity.LinhaConferida{Linha: l.PurchaseOrderItemCode, Esperado: l.ExpectedQty,
			Chegou: l.ArrivedQty, Avariado: l.DamagedQty, ItemErrado: l.WrongItem})
		porLinha[l.PurchaseOrderItemCode] = l
		chegou[l.PurchaseOrderItemCode] = l.ArrivedQty
		for _, a := range l.Files {
			id, err := uuid.Parse(strings.TrimSpace(a.ArquivoID))
			if err != nil {
				return nil, errorsuc.NewValidationError(fmt.Sprintf("linha %d: arquivo inválido", l.PurchaseOrderItemCode))
			}
			tipo := strings.ToUpper(strings.TrimSpace(a.Tipo))
			if tipo == "" {
				tipo = "FOTO"
			}
			if tipo != "FOTO" && tipo != "LAUDO" && tipo != "DOCUMENTO" {
				return nil, errorsuc.NewValidationError(fmt.Sprintf("linha %d: o arquivo é foto, laudo ou documento", l.PurchaseOrderItemCode))
			}
			arquivos = append(arquivos, ArquivoAGravar{Linha: l.PurchaseOrderItemCode, ArquivoID: id, Tipo: tipo, Legenda: a.Legenda, Lote: l.Lot})
		}
	}
	r, err := poentity.ConferirRecebimento(conferidas, situacao)
	if err != nil {
		return nil, errorsuc.NewValidationError(err.Error())
	}
	for i := range arquivos {
		l := porCodigo[arquivos[i].Linha]
		arquivos[i].Item, arquivos[i].Mascara = l.ItemCode, l.Mask
	}

	gravar := ConferenciaGravada{Chave: chave, Pedido: pedido.Code, Fornecedor: pedido.SupplierCode, Aviso: dto.NoticeID, Ator: ator,
		Observacao: dto.Notes, Chegou: chegou, Confirmar: map[int64]decimal.Decimal{}, Retirar: map[int64]decimal.Decimal{}, Arquivos: arquivos}
	out := &response.ConferenciaDoRecebimentoResponse{Divergencias: make([]response.DivergenciaDaConferencia, 0, len(r.Divergencias))}
	for _, d := range r.Divergencias {
		l := porCodigo[d.Linha]
		obs := d.Observacao
		if extra := porLinha[d.Linha].Notes; extra != nil && *extra != "" {
			obs += " — " + *extra
		}
		gravar.Divergencias = append(gravar.Divergencias, DivergenciaAGravar{Linha: d.Linha, Item: l.ItemCode, Mascara: l.Mask, Tipo: d.Tipo,
			Esperado: d.Esperado, Encontrado: d.Encontrado, Observacao: obs})
		out.Divergencias = append(out.Divergencias, response.DivergenciaDaConferencia{PurchaseOrderItemCode: d.Linha, ItemCode: l.ItemCode,
			Type: d.Tipo, ExpectedQty: d.Esperado, ActualQty: d.Encontrado, Notes: obs})
	}
	for _, c := range r.Confirmar {
		gravar.Confirmar[c.Linha] = gravar.Confirmar[c.Linha].Add(c.Quantidade)
		out.Confirmadas = append(out.Confirmadas, response.QuantidadeDaLinha{PurchaseOrderItemCode: c.Linha, ItemCode: porCodigo[c.Linha].ItemCode, Quantity: c.Quantidade})
	}
	for _, c := range r.Retirar {
		gravar.Retirar[c.Linha] = gravar.Retirar[c.Linha].Add(c.Quantidade)
		out.Retiradas = append(out.Retiradas, response.QuantidadeDaLinha{PurchaseOrderItemCode: c.Linha, ItemCode: porCodigo[c.Linha].ItemCode, Quantity: c.Quantidade})
	}

	junto := func(ctx context.Context, rp RecebimentoRepos) error {
		g, ok := rp.Pedidos.(GravadorDaConferencia)
		if !ok {
			return fmt.Errorf("gravação da conferência indisponível")
		}
		reg, err := g.GravarConferencia(ctx, gravar)
		if err != nil {
			return err
		}
		out.ConferenciaID = reg.ID
		for i := range out.Divergencias {
			if i < len(reg.Divergencias) {
				out.Divergencias[i].ID = reg.Divergencias[i]
			}
		}
		if len(r.Retirar) == 0 {
			return nil
		}
		origem, ok := rp.Pedidos.(OrigemDaNotaRepo)
		if !ok {
			return fmt.Errorf("origem da entrada da nota indisponível")
		}
		ref := ReferenciaDivergenciaDaDoca
		for _, s := range r.Retirar {
			l := porCodigo[s.Linha]
			o, err := origem.OrigemDaNota(ctx, s.Linha)
			if err != nil {
				return err
			}
			qtd := s.Quantidade.Mul(o.Fator).Round(6)
			nota := fmt.Sprintf("Conferência do recebimento %d, pedido %d: a nota lançou e não chegou bom", reg.ID, pedido.Code)
			mov := &stockentity.StockMovement{ItemCode: l.ItemCode, Mask: o.Mascara, WarehouseID: o.Almoxarifado,
				MovementType: stockentity.MovementTypeOut, Quantity: qtd, UnitPrice: o.CustoUnitario,
				TotalPrice: o.CustoUnitario.Mul(qtd).Round(2), ReferenceType: &ref, ReferenceCode: &reg.ID, Notes: &nota, CreatedBy: ator}
			if _, err := rp.Estoque.CreateMovement(ctx, mov); err != nil {
				return fmt.Errorf("tirando do estoque o que a nota lançou na linha %d: %w", s.Linha, err)
			}
			// O avariado está fisicamente na empresa e já faturado: vai para a
			// rejeição esperar a devolução (o que não chegou só sai do estoque).
			dto := porLinha[s.Linha]
			if dto.WrongItem || !dto.DamagedQty.IsPositive() {
				continue
			}
			avariado := decimal.Min(s.Quantidade, dto.DamagedQty).Mul(o.Fator).Round(6)
			if o.Rejeicao == nil {
				return errorsuc.NewValidationError(fmt.Sprintf(
					"a nota já faturou as %s avariada(s) da linha %d: cadastre um almoxarifado de rejeição (localização Rejeição) para recebê-las antes de conferir",
					avariado.String(), s.Linha))
			}
			notaRej := fmt.Sprintf("Conferência do recebimento %d, pedido %d: avariado faturado pela nota, aguarda devolução", reg.ID, pedido.Code)
			rej := &stockentity.StockMovement{ItemCode: l.ItemCode, Mask: o.Mascara, WarehouseID: *o.Rejeicao,
				MovementType: stockentity.MovementTypeIn, Quantity: avariado, UnitPrice: o.CustoUnitario,
				TotalPrice: o.CustoUnitario.Mul(avariado).Round(2), ReferenceType: &ref, ReferenceCode: &reg.ID, Notes: &notaRej, CreatedBy: ator}
			if _, err := rp.Estoque.CreateMovement(ctx, rej); err != nil {
				return fmt.Errorf("levando para a rejeição o avariado da linha %d: %w", s.Linha, err)
			}
			if err := origem.RegistrarRejeicaoDaNota(ctx, o.ItemDaNota, *o.Rejeicao, avariado); err != nil {
				return err
			}
		}
		return nil
	}

	if len(r.Entrar) == 0 {
		// Nada entra no estoque: confirmações, retiradas, divergências (e o aviso).
		if err := rec.emTransacao()(ctx, func(rp RecebimentoRepos) error { return junto(ctx, rp) }); err != nil {
			return nil, err
		}
		return out, nil
	}
	receber := request.ReceivePurchaseOrderDTO{PurchaseOrderCode: pedido.Code, Notes: dto.Notes}
	for _, a := range r.Entrar {
		l := porLinha[a.Linha]
		receber.Items = append(receber.Items, request.ReceivePurchaseOrderItemDTO{PurchaseOrderItemCode: a.Linha, Quantity: a.Quantidade,
			WarehouseID: l.WarehouseID, Lot: l.Lot, ExpirationDate: l.ExpirationDate, HeatNumber: l.HeatNumber, Certificate: l.Certificate,
			ChecklistConfirmed: l.ChecklistConfirmed, Notes: l.Notes})
	}
	out.Recebimento, err = rec.executar(ctx, receber, junto)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func errConferenciaRepetida() error {
	return errorsuc.NewConflictError("esta conferência já foi gravada: atualize a tela para ver o que ficou registrado")
}

// ErrConferenciaRepetida é devolvida pelo repositório quando a chave já existe.
func ErrConferenciaRepetida() error { return errConferenciaRepetida() }
