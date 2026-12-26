package entity

import (
	"errors"
	"fmt"

	"github.com/shopspring/decimal"
)

// Conferência do recebimento (VAVR0200): o conferente anota, por linha do
// pedido, o que chegou contra o que devia chegar. A regra decide o que entra
// no estoque e quais divergências vão para o IQF do fornecedor. As quantidades
// estão na unidade de compra da linha.

// LinhaConferida é o que o conferente anotou para uma linha do pedido.
type LinhaConferida struct {
	Linha int64
	// Esperado é o que devia chegar NESTA entrega: o saldo da linha, o aviso do
	// fornecedor ou a parcela combinada. Chegar menos que isso é falta.
	Esperado decimal.Decimal
	// Chegou é tudo o que chegou, avariado incluído.
	Chegou     decimal.Decimal
	Avariado   decimal.Decimal
	ItemErrado bool
}

// LinhaAceita é a quantidade que entra no estoque pela linha.
type LinhaAceita struct {
	Linha      int64
	Quantidade decimal.Decimal
}

// DivergenciaConferida segue os tipos da divergência da doca
// (receiving_divergences): SHORTAGE, EXCESS, DAMAGE, WRONG_ITEM.
type DivergenciaConferida struct {
	Linha      int64
	Tipo       string
	Esperado   decimal.Decimal
	Encontrado decimal.Decimal
	Observacao string
}

func qtd(v decimal.Decimal) string { return v.Round(4).String() }

// SituacaoDaLinha é o que falta chegar na linha do pedido.
type SituacaoDaLinha struct {
	// Saldo: pedido − recebido − cancelado (ainda não entrou no estoque).
	Saldo decimal.Decimal
	// PelaNota: o que a nota de entrada já lançou no estoque e a doca ainda não
	// conferiu (recebido − conferido).
	PelaNota decimal.Decimal
}

// ResultadoDaConferencia diz o que fazer no estoque e o que registrar.
type ResultadoDaConferencia struct {
	// Entrar: entra no estoque pelo pedido.
	Entrar []LinhaAceita
	// Confirmar: a nota já lançou; a doca só confirma (sem movimento).
	Confirmar []LinhaAceita
	// Retirar: a nota lançou e não chegou em bom estado — sai do estoque.
	Retirar      []LinhaAceita
	Divergencias []DivergenciaConferida
}

// ConferirRecebimento aplica a conferência sobre o que falta chegar em cada
// linha (o lançado pela nota sem conferência e o saldo do pedido):
//   - o "esperado" não passa do que falta chegar — senão a falta seria inventada;
//   - linha sem nada a receber não se confere;
//   - item errado: nada entra; divergência de item errado;
//   - avariado: não entra; divergência de avaria;
//   - o bom (chegou − avariado) confirma primeiro o que a nota lançou, depois
//     entra até o saldo; o que passa volta ao fornecedor como excesso;
//   - o que a nota lançou, era esperado e não chegou bom sai do estoque;
//   - chegou menos que o esperado nesta entrega: falta.
//
// Chegar mais que o esperado sem passar do saldo não é divergência: a entrega
// adiantou parte do pedido.
func ConferirRecebimento(linhas []LinhaConferida, situacao map[int64]SituacaoDaLinha) (ResultadoDaConferencia, error) {
	var r ResultadoDaConferencia
	if len(linhas) == 0 {
		return r, errors.New("confira ao menos uma linha do pedido")
	}
	vistas := map[int64]bool{}
	for _, l := range linhas {
		sit, ok := situacao[l.Linha]
		if !ok {
			return r, fmt.Errorf("a linha %d não é deste pedido ou já está encerrada", l.Linha)
		}
		if vistas[l.Linha] {
			return r, fmt.Errorf("a linha %d foi conferida duas vezes", l.Linha)
		}
		vistas[l.Linha] = true
		if l.Esperado.IsNegative() || l.Chegou.IsNegative() || l.Avariado.IsNegative() {
			return r, fmt.Errorf("linha %d: as quantidades não podem ser negativas", l.Linha)
		}
		saldo, nota := decimal.Max(sit.Saldo, decimal.Zero), decimal.Max(sit.PelaNota, decimal.Zero)
		falta := saldo.Add(nota)
		if !falta.IsPositive() {
			return r, fmt.Errorf("a linha %d já foi recebida e conferida: não há nada a conferir nela", l.Linha)
		}
		if l.Esperado.GreaterThan(falta) {
			return r, fmt.Errorf("linha %d: o esperado (%s) passa do que falta chegar (%s)", l.Linha, qtd(l.Esperado), qtd(falta))
		}
		if l.Avariado.GreaterThan(l.Chegou) {
			return r, fmt.Errorf("linha %d: o avariado (%s) passa do que chegou (%s)", l.Linha, qtd(l.Avariado), qtd(l.Chegou))
		}
		// O que a nota lançou e era esperado nesta entrega.
		daNota := decimal.Min(nota, l.Esperado)
		bom := decimal.Zero
		if l.ItemErrado {
			r.Divergencias = append(r.Divergencias, DivergenciaConferida{Linha: l.Linha, Tipo: "WRONG_ITEM", Esperado: l.Esperado, Encontrado: l.Chegou,
				Observacao: fmt.Sprintf("chegou item diferente do pedido (%s); nada entrou no estoque", qtd(l.Chegou))})
		} else {
			if l.Avariado.IsPositive() {
				r.Divergencias = append(r.Divergencias, DivergenciaConferida{Linha: l.Linha, Tipo: "DAMAGE", Esperado: l.Chegou, Encontrado: l.Avariado,
					Observacao: fmt.Sprintf("%s avariada(s) de %s que chegaram; não entraram no estoque", qtd(l.Avariado), qtd(l.Chegou))})
			}
			bom = l.Chegou.Sub(l.Avariado)
		}
		confirma := decimal.Min(bom, nota)
		entra := decimal.Min(bom.Sub(confirma), saldo)
		if sobra := bom.Sub(confirma).Sub(entra); sobra.IsPositive() {
			r.Divergencias = append(r.Divergencias, DivergenciaConferida{Linha: l.Linha, Tipo: "EXCESS", Esperado: falta, Encontrado: bom,
				Observacao: fmt.Sprintf("chegaram %s em bom estado e faltava chegar %s; o excedente (%s) volta ao fornecedor", qtd(bom), qtd(falta), qtd(sobra))})
		}
		if !l.ItemErrado && l.Chegou.LessThan(l.Esperado) {
			r.Divergencias = append(r.Divergencias, DivergenciaConferida{Linha: l.Linha, Tipo: "SHORTAGE", Esperado: l.Esperado, Encontrado: l.Chegou,
				Observacao: fmt.Sprintf("esperava %s nesta entrega e chegaram %s", qtd(l.Esperado), qtd(l.Chegou))})
		}
		if confirma.IsPositive() {
			r.Confirmar = append(r.Confirmar, LinhaAceita{Linha: l.Linha, Quantidade: confirma})
		}
		if entra.IsPositive() {
			r.Entrar = append(r.Entrar, LinhaAceita{Linha: l.Linha, Quantidade: entra})
		}
		if retira := daNota.Sub(confirma); retira.IsPositive() {
			r.Retirar = append(r.Retirar, LinhaAceita{Linha: l.Linha, Quantidade: retira})
			for i := range r.Divergencias {
				if d := &r.Divergencias[i]; d.Linha == l.Linha && d.Tipo != "EXCESS" {
					d.Observacao += fmt.Sprintf("; a nota já tinha lançado no estoque — saem %s", qtd(retira))
					break
				}
			}
		}
	}
	if len(r.Entrar) == 0 && len(r.Confirmar) == 0 && len(r.Divergencias) == 0 {
		return r, errors.New("nada foi conferido: informe o que chegou em ao menos uma linha")
	}
	return r, nil
}
