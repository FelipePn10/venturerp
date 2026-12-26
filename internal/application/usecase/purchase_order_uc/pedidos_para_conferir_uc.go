package purchase_order_uc

import (
	"context"
	"sort"
	"time"

	"github.com/shopspring/decimal"

	poentity "github.com/FelipePn10/panossoerp/internal/domain/purchase_order/entity"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
)

// PedidoParaConferir é o pedido que a doca (VAVR0200) pode conferir: aprovado,
// com material a chegar ou com o que a nota de entrada lançou e ninguém
// conferiu (AguardandoConferencia).
type PedidoParaConferir struct {
	Code                  int64      `json:"code"`
	OrderNumber           int64      `json:"order_number"`
	SupplierCode          int64      `json:"supplier_code"`
	SupplierName          string     `json:"supplier_name"`
	Status                string     `json:"status"`
	EmissionDate          *time.Time `json:"emission_date,omitempty"`
	DeliveryDate          *time.Time `json:"delivery_date,omitempty"`
	AguardandoConferencia bool       `json:"awaiting_conference"`
	// ChegouEm: a portaria marcou a chegada no aviso do pedido.
	ChegouEm *time.Time `json:"arrived_at,omitempty"`
	// NFeNumero: NF-e do fornecedor vinda da SEFAZ, emitida depois do pedido e
	// ainda não lançada — o material foi faturado e está a caminho.
	NFeNumero *int64 `json:"supplier_nfe_number,omitempty"`
	// Atrasado: a data prometida já passou (hoje no fuso da empresa).
	Atrasado bool `json:"late"`
	// Chegada resume o que se sabe da chegada, na ordem em que a doca atende:
	// PORTARIA, NOTA_LANCADA, NFE_EMITIDA, ATRASADO, PREVISTO.
	Chegada string `json:"arrival"`
}

// Sinais de chegada, do mais certo ao só previsto.
const (
	ChegadaPortaria    = "PORTARIA"
	ChegadaNotaLancada = "NOTA_LANCADA"
	ChegadaNFeEmitida  = "NFE_EMITIDA"
	ChegadaAtrasado    = "ATRASADO"
	ChegadaPrevisto    = "PREVISTO"
)

var ordemDaChegada = map[string]int{ChegadaPortaria: 0, ChegadaNotaLancada: 1, ChegadaNFeEmitida: 2, ChegadaAtrasado: 3, ChegadaPrevisto: 4}

func sinalDeChegada(p PedidoParaConferir) string {
	switch {
	case p.ChegouEm != nil:
		return ChegadaPortaria
	case p.AguardandoConferencia:
		return ChegadaNotaLancada
	case p.NFeNumero != nil:
		return ChegadaNFeEmitida
	case p.Atrasado:
		return ChegadaAtrasado
	default:
		return ChegadaPrevisto
	}
}

// AlmoxarifadoSugerido de onde veio o almoxarifado sugerido para a linha.
const (
	AlmoxDoPedido          = "PEDIDO"
	AlmoxDoItemRecebimento = "ITEM_RECEBIMENTO"
	AlmoxDoItemEstoque     = "ITEM_ESTOQUE"
)

// SugestaoDeAlmoxarifado: o almoxarifado desta empresa em que a linha entra
// se a doca não escolher outro.
type SugestaoDeAlmoxarifado struct {
	ID     *int64
	Origem string
	Nome   string
}

type PedidosParaConferirRepo interface {
	PedidosParaConferir(ctx context.Context, fornecedor *int64) ([]PedidoParaConferir, error)
	SituacaoParaConferir(ctx context.Context, pedido int64) (map[int64]poentity.SituacaoDaLinha, error)
	AlmoxarifadosSugeridos(ctx context.Context, pedido int64) (map[int64]SugestaoDeAlmoxarifado, error)
}

// LinhaParaConferir: o que a doca ainda tem a conferir na linha — o saldo a
// chegar e o que a nota de entrada lançou sem conferência.
type LinhaParaConferir struct {
	PurchaseOrderItemCode int64           `json:"purchase_order_item_code"`
	Saldo                 decimal.Decimal `json:"open_qty"`
	PelaNota              decimal.Decimal `json:"awaiting_conference_qty"`
	// Almoxarifado sugerido: o da linha do pedido; sem ele, o de recebimento
	// do cadastro do item; sem ele, o de estoque do item. A doca pode trocar.
	AlmoxarifadoSugerido *int64 `json:"suggested_warehouse_id,omitempty"`
	OrigemDoAlmoxarifado string `json:"suggested_warehouse_source,omitempty"`
	NomeDoAlmoxarifado   string `json:"suggested_warehouse_name,omitempty"`
}

// Linhas devolve a situação de cada linha ativa do pedido desta empresa.
func (uc *PedidosParaConferirUseCase) Linhas(ctx context.Context, pedido int64) ([]LinhaParaConferir, error) {
	if !uc.Auth.CanListPurchaseOrders(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	m, err := uc.Repo.SituacaoParaConferir(ctx, pedido)
	if err != nil {
		return nil, err
	}
	sug, err := uc.Repo.AlmoxarifadosSugeridos(ctx, pedido)
	if err != nil {
		return nil, err
	}
	out := make([]LinhaParaConferir, 0, len(m))
	for code, s := range m {
		l := LinhaParaConferir{PurchaseOrderItemCode: code, Saldo: s.Saldo, PelaNota: s.PelaNota}
		if a, ok := sug[code]; ok && a.ID != nil {
			l.AlmoxarifadoSugerido, l.OrigemDoAlmoxarifado, l.NomeDoAlmoxarifado = a.ID, a.Origem, a.Nome
		}
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PurchaseOrderItemCode < out[j].PurchaseOrderItemCode })
	return out, nil
}

type PedidosParaConferirUseCase struct {
	Repo PedidosParaConferirRepo
	Auth interface {
		CanListPurchaseOrders(ctx context.Context) bool
	}
}

func (uc *PedidosParaConferirUseCase) Execute(ctx context.Context, fornecedor *int64) ([]PedidoParaConferir, error) {
	if !uc.Auth.CanListPurchaseOrders(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	lista, err := uc.Repo.PedidosParaConferir(ctx, fornecedor)
	if err != nil {
		return nil, err
	}
	for i := range lista {
		lista[i].Chegada = sinalDeChegada(lista[i])
	}
	// A ordem do repositório (data prometida) vale dentro de cada sinal.
	sort.SliceStable(lista, func(i, j int) bool { return ordemDaChegada[lista[i].Chegada] < ordemDaChegada[lista[j].Chegada] })
	return lista, nil
}
