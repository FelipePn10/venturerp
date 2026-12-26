package entity

import (
	"errors"
	"fmt"
	"time"
)

// TransicaoDeContratoPermitida: rascunho → ativo ou cancelado; ativo →
// suspenso, encerrado ou cancelado; suspenso → ativo, encerrado ou cancelado.
// Encerrado e cancelado são finais: o contrato que acabou não volta (outro
// contrato é outro número).
func TransicaoDeContratoPermitida(de, para string) bool {
	switch de {
	case "DRAFT":
		return para == "ACTIVE" || para == "CANCELLED"
	case "ACTIVE":
		return para == "SUSPENDED" || para == "CLOSED" || para == "CANCELLED"
	case "SUSPENDED":
		return para == "ACTIVE" || para == "CLOSED" || para == "CANCELLED"
	}
	return false
}

// SituacaoDoContrato é o nome da situação para a mensagem ao usuário.
func SituacaoDoContrato(s string) string {
	switch s {
	case "DRAFT":
		return "rascunho"
	case "ACTIVE":
		return "ativo"
	case "SUSPENDED":
		return "suspenso"
	case "CLOSED":
		return "encerrado"
	case "CANCELLED":
		return "cancelado"
	}
	return s
}

func soData(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Vigente: hoje está entre o início e o fim da vigência (dias inteiros).
func (c *SupplierContract) Vigente(hoje time.Time) bool {
	h := soData(hoje)
	if h.Before(soData(c.ValidFrom)) {
		return false
	}
	return c.ValidTo == nil || !h.After(soData(*c.ValidTo))
}

// ConferirAtivacao: só ativa contrato com itens e cuja vigência não acabou
// (o que começa no futuro pode ser ativado; o pedido só o usa a partir do
// início).
func (c *SupplierContract) ConferirAtivacao(hoje time.Time) error {
	if len(c.Items) == 0 {
		return errors.New("o contrato está sem itens: inclua os itens antes de ativar")
	}
	if c.ValidTo != nil && soData(hoje).After(soData(*c.ValidTo)) {
		return fmt.Errorf("a vigência do contrato venceu em %s", c.ValidTo.Format("02/01/2006"))
	}
	return nil
}
