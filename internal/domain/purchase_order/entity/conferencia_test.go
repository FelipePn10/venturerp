package entity

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func d(v string) decimal.Decimal { return decimal.RequireFromString(v) }

// so monta a situação de linhas sem nada lançado pela nota.
func so(saldos map[int64]string) map[int64]SituacaoDaLinha {
	out := map[int64]SituacaoDaLinha{}
	for k, v := range saldos {
		out[k] = SituacaoDaLinha{Saldo: d(v)}
	}
	return out
}

func TestConferirRecebimento(t *testing.T) {
	saldo := so(map[int64]string{1: "10", 2: "5", 3: "8", 4: "4"})
	r, err := ConferirRecebimento([]LinhaConferida{
		// Chegaram 12 de 10 esperados, 1 avariado: entram 10 (o saldo), 1 de
		// excesso volta, a avaria é registrada.
		{Linha: 1, Esperado: d("10"), Chegou: d("12"), Avariado: d("1")},
		// Item errado: nada entra.
		{Linha: 2, Esperado: d("5"), Chegou: d("5"), ItemErrado: true},
		// Chegaram 6 de 8 esperados: entram 6, falta de 2.
		{Linha: 3, Esperado: d("8"), Chegou: d("6")},
		// Entrega parcial combinada (esperado 2 de saldo 4) e chegaram 3: não é
		// falta nem excesso — está dentro do pedido.
		{Linha: 4, Esperado: d("2"), Chegou: d("3")},
	}, saldo)
	if err != nil {
		t.Fatal(err)
	}
	aceitar, divs := r.Entrar, r.Divergencias
	if len(r.Confirmar) != 0 || len(r.Retirar) != 0 {
		t.Fatalf("sem nota não há o que confirmar nem retirar: %+v", r)
	}
	quer := map[int64]string{1: "10", 3: "6", 4: "3"}
	if len(aceitar) != len(quer) {
		t.Fatalf("aceitar: %+v", aceitar)
	}
	for _, a := range aceitar {
		if !a.Quantidade.Equal(d(quer[a.Linha])) {
			t.Fatalf("linha %d: aceitou %s, queria %s", a.Linha, a.Quantidade, quer[a.Linha])
		}
	}
	tipos := []string{}
	for _, v := range divs {
		tipos = append(tipos, v.Tipo)
	}
	if got := strings.Join(tipos, ","); got != "DAMAGE,EXCESS,WRONG_ITEM,SHORTAGE" {
		t.Fatalf("divergências: %s (%+v)", got, divs)
	}
	if !divs[0].Encontrado.Equal(d("1")) || !divs[1].Esperado.Equal(d("10")) || !divs[1].Encontrado.Equal(d("11")) ||
		!divs[3].Esperado.Equal(d("8")) || !divs[3].Encontrado.Equal(d("6")) {
		t.Fatalf("quantidades das divergências: %+v", divs)
	}
}

func TestConferirRecebimentoRecusaOQueNaoFazSentido(t *testing.T) {
	saldo := so(map[int64]string{1: "10", 2: "0"})
	casos := map[string][]LinhaConferida{
		// "Esperado" acima do que falta chegar inventa uma falta contra o fornecedor.
		"esperado acima do saldo": {{Linha: 1, Esperado: d("11"), Chegou: d("11")}},
		// Linha sem nada a receber (recebida por completo) não se confere.
		"linha já recebida":      {{Linha: 2, Esperado: d("0"), Chegou: d("3")}},
		"nada conferido":         {},
		"linha fora do pedido":   {{Linha: 9, Esperado: d("1"), Chegou: d("1")}},
		"avariado maior":         {{Linha: 1, Esperado: d("1"), Chegou: d("1"), Avariado: d("2")}},
		"quantidade negativa":    {{Linha: 1, Esperado: d("1"), Chegou: d("-1")}},
		"linha repetida":         {{Linha: 1, Esperado: d("1"), Chegou: d("1")}, {Linha: 1, Esperado: d("1"), Chegou: d("1")}},
		"nada chegou em nenhuma": {{Linha: 1, Esperado: d("0"), Chegou: d("0")}},
	}
	for nome, linhas := range casos {
		if _, err := ConferirRecebimento(linhas, saldo); err == nil {
			t.Errorf("%s: devia recusar", nome)
		}
	}
	// Nada chegou de uma linha esperada: falta total, sem entrada.
	r, err := ConferirRecebimento([]LinhaConferida{{Linha: 1, Esperado: d("10"), Chegou: d("0")}}, saldo)
	if err != nil || len(r.Entrar) != 0 || len(r.Divergencias) != 1 || r.Divergencias[0].Tipo != "SHORTAGE" {
		t.Fatalf("falta total: %+v %v", r, err)
	}
}

// A nota de entrada foi aprovada antes da doca conferir: o estoque já recebeu
// o que a nota diz. A conferência confirma o que chegou bom e retira do
// estoque o que a nota lançou e não chegou (ou chegou avariado ou errado).
func TestConferirDepoisDaNota(t *testing.T) {
	sit := map[int64]SituacaoDaLinha{
		1: {PelaNota: d("100")},                // nota de 100, pedido todo faturado
		2: {PelaNota: d("40"), Saldo: d("60")}, // nota de 40, faltam 60 do pedido
		3: {PelaNota: d("10")},
		4: {PelaNota: d("10")},
	}
	r, err := ConferirRecebimento([]LinhaConferida{
		// Chegaram 90, 5 avariados: confirma 85; a nota lançou 100 → saem 15.
		{Linha: 1, Esperado: d("100"), Chegou: d("90"), Avariado: d("5")},
		// Esperava 40 (a nota) e chegaram 50 bons: confirma 40 e entram 10 do saldo.
		{Linha: 2, Esperado: d("40"), Chegou: d("50")},
		// Veio outro material: os 10 da nota saem do estoque.
		{Linha: 3, Esperado: d("10"), Chegou: d("10"), ItemErrado: true},
		// Chegou certinho: só confirma.
		{Linha: 4, Esperado: d("10"), Chegou: d("10")},
	}, sit)
	if err != nil {
		t.Fatal(err)
	}
	q := func(ls []LinhaAceita) map[int64]string {
		m := map[int64]string{}
		for _, l := range ls {
			m[l.Linha] = l.Quantidade.String()
		}
		return m
	}
	if got := q(r.Confirmar); got[1] != "85" || got[2] != "40" || got[4] != "10" || len(got) != 3 {
		t.Fatalf("confirmar: %v", got)
	}
	if got := q(r.Entrar); got[2] != "10" || len(got) != 1 {
		t.Fatalf("entrar: %v", got)
	}
	if got := q(r.Retirar); got[1] != "15" || got[3] != "10" || len(got) != 2 {
		t.Fatalf("retirar: %v", got)
	}
	tipos := []string{}
	for _, v := range r.Divergencias {
		tipos = append(tipos, v.Tipo)
	}
	if got := strings.Join(tipos, ","); got != "DAMAGE,SHORTAGE,WRONG_ITEM" {
		t.Fatalf("divergências: %s", got)
	}
	// O esperado pode chegar ao que a nota lançou mais o saldo, não além.
	if _, err := ConferirRecebimento([]LinhaConferida{{Linha: 2, Esperado: d("101"), Chegou: d("1")}}, sit); err == nil {
		t.Fatal("esperado acima da nota + saldo devia ser recusado")
	}
}
