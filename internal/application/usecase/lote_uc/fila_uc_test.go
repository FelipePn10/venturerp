package lote_uc

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// A fila põe na frente o lote que segura produção: parada (a OF já devia ter
// começado e falta o material), depois a que vai precisar, depois o que espera
// há mais tempo. Lote decidido vai para o fim.
func TestFilaDaInspecaoPelaProducao(t *testing.T) {
	hoje := time.Date(2026, 12, 24, 15, 0, 0, 0, time.Local)
	ontem, amanha, semana := hoje.AddDate(0, 0, -1), hoje.AddDate(0, 0, 1), hoje.AddDate(0, 0, 7)
	hojeCedo := time.Date(2026, 12, 24, 0, 0, 0, 0, time.Local)
	dez := decimal.NewFromInt(10)
	if PrioridadeDoLote(dez, &ontem, hoje) != PrioridadeParada || PrioridadeDoLote(dez, &hojeCedo, hoje) != PrioridadeParada {
		t.Error("OF que começou (ou começa hoje) e falta material: produção parada")
	}
	if PrioridadeDoLote(dez, &amanha, hoje) != PrioridadeProducao || PrioridadeDoLote(dez, nil, hoje) != PrioridadeProducao {
		t.Error("falta material para OF futura (ou sem data): a produção precisa")
	}
	if PrioridadeDoLote(decimal.Zero, &ontem, hoje) != PrioridadeNormal {
		t.Error("estoque cobre a OF: normal")
	}
	ls := []LoteNaFila{
		{Numero: 1, Status: "DECIDIDO", AbertoEm: hoje.AddDate(0, 0, -30)},
		{Numero: 2, Status: "ABERTO", Prioridade: PrioridadeNormal, AbertoEm: hoje.AddDate(0, 0, -9)},
		{Numero: 3, Status: "ABERTO", Prioridade: PrioridadeProducao, PrimeiraOF: &semana, AbertoEm: hoje},
		{Numero: 4, Status: "ABERTO", Prioridade: PrioridadeProducao, PrimeiraOF: &amanha, AbertoEm: hoje},
		{Numero: 5, Status: "ABERTO", Prioridade: PrioridadeParada, PrimeiraOF: &ontem, AbertoEm: hoje},
		{Numero: 6, Status: "ABERTO", Prioridade: PrioridadeNormal, AbertoEm: hoje.AddDate(0, 0, -2)},
	}
	OrdenarFila(ls)
	var ordem []int64
	for _, l := range ls {
		ordem = append(ordem, l.Numero)
	}
	quer := []int64{5, 4, 3, 2, 6, 1}
	for i := range quer {
		if ordem[i] != quer[i] {
			t.Fatalf("ordem da fila %v, quer %v", ordem, quer)
		}
	}
}
