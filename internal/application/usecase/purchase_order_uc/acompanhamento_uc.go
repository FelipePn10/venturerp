package purchase_order_uc

import (
	"context"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/purchase_order/repository"
	"github.com/shopspring/decimal"
)

// AcompanhamentoDoPedido é o que aconteceu com o pedido depois do envio, fora
// da nota: a chegada (aviso de recebimento), as divergências e a decisão de
// cada uma, a inspeção e a reclamação ao fornecedor. É o "histórico do pedido"
// que o comprador consulta sem sair do pedido.
type AcompanhamentoDoPedido struct {
	Avisos       []AvisoDoPedido       `json:"avisos"`
	Divergencias []DivergenciaDoPedido `json:"divergencias"`
	Lotes        []LoteDoPedido        `json:"lotes"`
	Reclamacoes  []ReclamacaoDoPedido  `json:"reclamacoes"`
}

type AvisoDoPedido struct {
	ID         int64      `json:"id"`
	Numero     int64      `json:"numero"`
	Situacao   string     `json:"situacao"`
	Origem     string     `json:"origem"`
	NotaFiscal string     `json:"nota_fiscal,omitempty"`
	Local      string     `json:"local,omitempty"`
	AgendadoEm *time.Time `json:"agendado_em,omitempty"`
	ChegouEm   *time.Time `json:"chegou_em,omitempty"`
}

type DivergenciaDoPedido struct {
	ID           int64           `json:"id"`
	AvisoID      *int64          `json:"aviso_id,omitempty"`
	LineCode     *int64          `json:"line_code,omitempty"`
	Item         string          `json:"item,omitempty"`
	Tipo         string          `json:"tipo"`
	Esperada     decimal.Decimal `json:"esperada"`
	Real         decimal.Decimal `json:"real"`
	Resolucao    string          `json:"resolucao"`
	ContaNoIQF   bool            `json:"conta_no_iqf"`
	RegistradaEm time.Time       `json:"registrada_em"`
	ResolvidaEm  *time.Time      `json:"resolvida_em,omitempty"`
	// Reclamação ao fornecedor que levou a divergência (número e situação).
	Reclamacao         *int64 `json:"reclamacao,omitempty"`
	SituacaoReclamacao string `json:"situacao_reclamacao,omitempty"`
}

type LoteDoPedido struct {
	ID         int64           `json:"id"`
	Numero     int64           `json:"numero"`
	LineCode   *int64          `json:"line_code,omitempty"`
	Item       string          `json:"item,omitempty"`
	Quantidade decimal.Decimal `json:"quantidade"`
	Situacao   string          `json:"situacao"`
	Decisao    string          `json:"decisao,omitempty"`
	Aceita     decimal.Decimal `json:"aceita"`
	Rejeitada  decimal.Decimal `json:"rejeitada"`
	Tratamento string          `json:"tratamento,omitempty"`
	CriadoEm   time.Time       `json:"criado_em"`
	DecididoEm *time.Time      `json:"decidido_em,omitempty"`
}

type ReclamacaoDoPedido struct {
	ID              int64           `json:"id"`
	Numero          int64           `json:"numero"`
	Situacao        string          `json:"situacao"`
	Origem          string          `json:"origem"`
	Motivo          string          `json:"motivo"`
	ValorReclamado  decimal.Decimal `json:"valor_reclamado"`
	ValorRecuperado decimal.Decimal `json:"valor_recuperado"`
	Forma           string          `json:"forma,omitempty"`
	PrazoResposta   *time.Time      `json:"prazo_resposta,omitempty"`
}

// FonteDoAcompanhamento lê o acompanhamento (ConsultasPG).
type FonteDoAcompanhamento interface {
	AcompanhamentoDoPedido(ctx context.Context, orderCode int64) (*AcompanhamentoDoPedido, error)
}

type AcompanhamentoDoPedidoUseCase struct {
	Repo  repository.PurchaseOrderRepository
	Fonte FonteDoAcompanhamento
	Auth  ports.AuthService
}

func (uc *AcompanhamentoDoPedidoUseCase) Execute(ctx context.Context, code int64) (*AcompanhamentoDoPedido, error) {
	if !uc.Auth.CanGetPurchaseOrder(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	// Pedido de outra empresa: o GetByCode já não encontra.
	if _, err := uc.Repo.GetByCode(ctx, code); err != nil {
		return nil, err
	}
	return uc.Fonte.AcompanhamentoDoPedido(ctx, code)
}
