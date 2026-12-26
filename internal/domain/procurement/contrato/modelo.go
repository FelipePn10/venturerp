package contrato

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Programado é o contrato com a programação, como o processamento o lê.
type Programado struct {
	ID          int64
	Numero      string
	Fornecedor  int64
	Status      string
	ValidFrom   time.Time
	ValidTo     *time.Time
	Responsavel *uuid.UUID
	Termos      Termos
	// TemTermos: a programação já foi salva (senão vale o padrão: material, sem programação).
	TemTermos    bool
	Almoxarifado *int64
	Itens        []ItemProgramado
}

type ItemProgramado struct {
	ID           int64
	Item         int64
	Mascara      string
	Preco        decimal.Decimal
	PorLiberacao decimal.Decimal
}

// Reajuste aplicado num contrato: índice, janela, percentual e preço de cada item.
type Reajuste struct {
	Contrato int64
	Data     time.Time
	Indice   string
	De, Ate  *time.Time
	Pct      decimal.Decimal
	Itens    []PrecoReajustado
	Proximo  time.Time
	Mensagem string
}

type PrecoReajustado struct {
	ItemID int64
	Item   int64
	De     decimal.Decimal
	Para   decimal.Decimal
}

// LiberacaoGravada é uma competência já processada.
type LiberacaoGravada struct {
	Competencia time.Time
	Data        time.Time
	Tipo        string
	Status      string
	Pedido      *int64
	// SituacaoDoPedido é a situação de hoje do pedido gerado (aguardando
	// autorização, aprovado, recebido...).
	SituacaoDoPedido string
	Titulo           *int64
	Valor            *decimal.Decimal
	Erro             string
	Tentativas       int
}

// Evento é uma linha do histórico do contrato.
type Evento struct {
	Evento     string
	Referencia *time.Time
	Indice     string
	De, Ate    *time.Time
	Pct        *decimal.Decimal
	FimAntigo  *time.Time
	FimNovo    *time.Time
	Mensagem   string
	Em         time.Time
}
