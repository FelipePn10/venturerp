package entity

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func dia(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }

func TestEntregaDeEPI(t *testing.T) {
	ca, troca := dia("2026-06-30"), 90
	item := EpiItem{ID: 3, ItemCode: 77, CANumber: "12345", CAValidUntil: &ca, ReplaceDays: &troca, Active: true}
	d := EpiDelivery{Quantity: decimal.NewFromInt(1), WarehouseID: 1, DeliveredOn: dia("2026-03-01")}
	if err := PrepareDelivery(item, &d); err != nil {
		t.Fatal(err)
	}
	if d.CANumber != "12345" || d.ReplaceBy == nil || !d.ReplaceBy.Equal(dia("2026-05-30")) {
		t.Fatalf("CA/troca: %+v", d)
	}
	if d.Status(dia("2026-05-30")) != EpiInUse || d.Status(dia("2026-05-31")) != EpiOverdue {
		t.Fatal("troca vencida no dia seguinte ao prazo")
	}
	vencido := EpiDelivery{Quantity: decimal.NewFromInt(1), WarehouseID: 1, DeliveredOn: dia("2026-07-01")}
	if PrepareDelivery(item, &vencido) == nil {
		t.Fatal("entregou EPI com CA vencido")
	}
	if ValidateReturn(d, dia("2026-02-01"), "TROCA") == nil || ValidateReturn(d, dia("2026-04-01"), "X") == nil {
		t.Fatal("devolução antes da entrega ou com motivo inválido aceita")
	}
	if (&EpiItem{ItemCode: 1, CANumber: "CA-1"}).Normalize() == nil {
		t.Fatal("CA com letras aceito")
	}
}

func TestSituacaoNaMatriz(t *testing.T) {
	hoje := dia("2026-12-11")
	em := func(s string) *time.Time { x := dia(s); return &x }
	casos := []struct {
		tem  bool
		ate  *time.Time
		quer string
	}{
		{false, nil, CompetencyMissing}, {true, nil, CompetencyValid},
		{true, em("2026-12-10"), CompetencyExpired}, {true, em("2027-01-10"), CompetencyExpiring}, {true, em("2027-01-11"), CompetencyValid},
	}
	for _, c := range casos {
		if got := CompetencyStatus(c.tem, c.ate, hoje); got != c.quer {
			t.Fatalf("%v %v: %s, esperado %s", c.tem, c.ate, got, c.quer)
		}
	}
	m := 12
	r := TrainingRecord{CompletedOn: dia("2026-01-15")}
	if err := r.Prepare(TrainingCourse{Active: true, ValidityMonths: &m}); err != nil || !r.ValidUntil.Equal(dia("2027-01-15")) {
		t.Fatalf("validade pelo curso: %v %v", r.ValidUntil, err)
	}
}
