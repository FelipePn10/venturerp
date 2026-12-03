package service

import (
	"testing"

	"github.com/FelipePn10/panossoerp/internal/domain/mrp_calculation/entity"
)

// Item que não aceita fração sai inteiro (antes: 0,042 chapa), também na
// reposição, que agora respeita lote mínimo e múltiplo.
func TestQuantidadeDaOrdemRespeitaFracaoELote(t *testing.T) {
	casos := []struct {
		nome                  string
		semFracao             bool
		minimo, multiplo, qtd float64
		esperado              float64
	}{
		{"fração aceita fica como está", false, 0, 0, 0.042, 0.042},
		{"sem fração sobe para 1", true, 0, 0, 0.042, 1},
		{"sem fração arredonda para cima", true, 0, 0, 2.0001, 3},
		{"inteiro exato não infla", true, 0, 0, 4, 4},
		{"lote mínimo na reposição", false, 50, 0, 12, 50},
		{"lote múltiplo na reposição", false, 0, 12, 37, 48},
		{"múltiplo fracionário + sem fração", true, 0, 0.5, 1.2, 2},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			item := &cachedItemMRP{semFracao: c.semFracao, minimumLot: dq(c.minimo), multipleLot: dq(c.multiplo)}
			if got := item.quantidadeDaOrdem(dq(c.qtd)); !got.Equal(dq(c.esperado)) {
				t.Fatalf("%v → %v, esperado %v", c.qtd, got, c.esperado)
			}
		})
	}
	if got := (&cachedItemMRP{semFracao: true}).multiploDaOrdem(); !got.Equal(dq(1)) {
		t.Fatalf("sem fração e sem múltiplo, o lote máximo parte em inteiros: %v", got)
	}
	// Lote máximo 2,5 com item inteiro: as partes saem inteiras (2 + 2 + 1).
	partes := entity.DividirPorLoteMaximo(dq(5), dq(2.5), (&cachedItemMRP{semFracao: true}).multiploDaOrdem())
	for _, p := range partes {
		if !p.Equal(p.Truncate(0)) {
			t.Fatalf("parte fracionada %v em %v", p, partes)
		}
	}
}

func TestReposicaoDeFabricadoPedeProducao(t *testing.T) {
	if tipoDaReposicao(0) != "FABRICACAO" || tipoDaReposicao(1) != "COMPRA" {
		t.Fatalf("fabricado %s, comprado %s", tipoDaReposicao(0), tipoDaReposicao(1))
	}
}

// A segurança entra como demanda; descontá-la também do saldo contava duas
// vezes (saldo 250, segurança 200 sugeria 150).
func TestSegurancaNaoSaiDoDisponivel(t *testing.T) {
	s := &entity.StockSnapshot{Quantity: dq(250), SafetyStock: dq(200)}
	if got := s.DisponivelParaNecessidade(); !got.Equal(dq(250)) {
		t.Fatalf("disponível %v, quer 250", got)
	}
}
