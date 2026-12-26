package recuperacao

import (
	"fmt"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// OrigemTransporte: reclamação contra a transportadora, aberta a partir de uma
// reclamação do recebimento que o fornecedor recusou (avaria no frete).
const OrigemTransporte = "TRANSPORTE"

// Tratamentos da reclamação recusada.
const (
	Contestacao        = "CONTESTACAO"
	FornecedorComRazao = "FORNECEDOR_COM_RAZAO"
	PerdaAssumida      = "PERDA_ASSUMIDA"
	Transportadora     = "TRANSPORTADORA"
)

// MaxContestacoes: depois de duas contestações recusadas, a empresa decide o
// desfecho (razão do fornecedor, perda ou transportadora).
const MaxContestacoes = 2

// MaxPrazoContestacao: o novo prazo de resposta vai até 60 dias corridos.
const MaxPrazoContestacao = 60

// DoFrete: os tipos de divergência pelos quais a transportadora responde.
var DoFrete = map[string]bool{"DAMAGE": true, "SHORTAGE": true}

// Causas: por que o fornecedor tinha razão — o erro foi nosso.
var Causas = map[string]string{
	"CONFERENCIA": "erro na conferência do recebimento",
	"TRANSPORTE":  "avaria no transporte, sem culpa do fornecedor",
	"PEDIDO":      "pedido de compra errado",
	"CADASTRO":    "cadastro do item errado",
	"OUTRO":       "outro motivo",
}

// Tratamento é o que a empresa decide sobre a recusa do fornecedor.
type Tratamento struct {
	Tipo             string
	Causa            string
	Texto            string
	Prazo            *time.Time
	TransportadoraID *int64
	Por              *uuid.UUID
}

// Tratativa é um tratamento registrado (histórico da reclamação).
type Tratativa struct {
	ID               int64            `json:"id"`
	Tipo             string           `json:"tipo"`
	Causa            *string          `json:"causa,omitempty"`
	Texto            string           `json:"texto"`
	RespostaAnterior *string          `json:"resposta_anterior,omitempty"`
	Prazo            *time.Time       `json:"prazo,omitempty"`
	Valor            *decimal.Decimal `json:"valor,omitempty"`
	ReclamacaoGerada *int64           `json:"reclamacao_gerada,omitempty"`
	Em               time.Time        `json:"em"`
}

// TiraDoIQF: o fornecedor não teve culpa — a divergência sai do IQF dele.
func (t Tratamento) TiraDoIQF() bool {
	return t.Tipo == FornecedorComRazao || t.Tipo == Transportadora
}

// Conferir o tratamento contra a reclamação (recusada e ainda sem desfecho).
func (t Tratamento) Conferir(r Reclamacao, hoje time.Time) error {
	if r.Situacao != Recusada {
		return domainerr.NewValidation(fmt.Sprintf("só a reclamação recusada pelo fornecedor é tratada: esta está %s", Rotulo(r.Situacao)))
	}
	if r.Desfecho != nil {
		return domainerr.NewValidation(fmt.Sprintf("esta recusa já foi tratada (%s)", RotuloDesfecho(*r.Desfecho)))
	}
	if strings.TrimSpace(t.Texto) == "" {
		return domainerr.NewValidation("escreva a justificativa do tratamento")
	}
	switch t.Tipo {
	case FornecedorComRazao:
		if _, ok := Causas[t.Causa]; !ok {
			return domainerr.NewValidation("informe a causa: conferência, transporte, pedido, cadastro ou outro")
		}
	case PerdaAssumida:
	case Contestacao:
		if r.Contestacoes >= MaxContestacoes {
			return domainerr.NewValidation(fmt.Sprintf("a reclamação já foi contestada %d vezes: decida o desfecho (razão do fornecedor, perda ou transportadora)", MaxContestacoes))
		}
		dia := time.Date(hoje.Year(), hoje.Month(), hoje.Day(), 0, 0, 0, 0, hoje.Location())
		if t.Prazo == nil || t.Prazo.Before(dia) {
			return domainerr.NewValidation("informe o novo prazo de resposta do fornecedor (hoje ou depois)")
		}
		if t.Prazo.After(dia.AddDate(0, 0, MaxPrazoContestacao)) {
			return domainerr.NewValidation(fmt.Sprintf("o novo prazo de resposta vai até %d dias a partir de hoje", MaxPrazoContestacao))
		}
	case Transportadora:
		if r.Origem != OrigemDoca {
			return domainerr.NewValidation("a transportadora só é cobrada pela avaria registrada no recebimento")
		}
		if t.TransportadoraID == nil || *t.TransportadoraID <= 0 {
			return domainerr.NewValidation("escolha a transportadora que fez o frete")
		}
		if len(r.Divergencias) == 0 {
			return domainerr.NewValidation("a transportadora responde por avaria e falta no frete: esta reclamação não tem nenhuma")
		}
		for _, d := range r.Divergencias {
			if !DoFrete[d.Tipo] {
				return domainerr.NewValidation("a transportadora responde por avaria e falta no frete; item errado, excesso, preço, documento e qualidade são do fornecedor: conteste ou decida o desfecho com ele")
			}
		}
	default:
		return domainerr.NewValidation("tratamento inválido: contestar, fornecedor com razão, assumir a perda ou cobrar a transportadora")
	}
	return nil
}

// ConferirTransportadora: o fornecedor que entrega com frota própria não é
// "transportadora" — cobrá-lo de novo pela mesma avaria é contestar a recusa.
func ConferirTransportadora(r Reclamacao, fornecedorDoFrete int64) error {
	if fornecedorDoFrete == r.SupplierCode {
		return domainerr.NewValidation("a transportadora escolhida é o próprio fornecedor (frota própria): para cobrá-lo de novo, use contestar")
	}
	return nil
}

func RotuloDesfecho(d string) string {
	switch d {
	case FornecedorComRazao:
		return "o fornecedor tinha razão"
	case PerdaAssumida:
		return "perda assumida pela empresa"
	case Transportadora:
		return "cobrada da transportadora"
	}
	return strings.ToLower(d)
}
