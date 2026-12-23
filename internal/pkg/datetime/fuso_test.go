package datetime

import (
	"context"
	"testing"
	"time"
)

type comFuso struct{ loc *time.Location }

func (c comFuso) FusoDaEmpresa(context.Context) (*time.Location, error) { return c.loc, nil }

// QA-114: 31/12 23:30 em Brasília é 01/01 02:30 UTC — o dia da empresa ainda é 31/12.
func TestHojeNaEmpresa(t *testing.T) {
	agora := time.Date(2027, 1, 1, 2, 30, 0, 0, time.UTC)
	if d := HojeNaEmpresa(context.Background(), struct{}{}, agora); d.Format("2006-01-02") != "2026-12-31" || d.Location() != time.UTC {
		t.Fatalf("sem fuso cadastrado vale America/Sao_Paulo: %v", d)
	}
	manaus, _ := time.LoadLocation("America/Manaus")
	if d := HojeNaEmpresa(context.Background(), comFuso{manaus}, time.Date(2027, 1, 1, 3, 30, 0, 0, time.UTC)); d.Format("2006-01-02") != "2026-12-31" {
		t.Fatalf("fuso da empresa (Manaus, UTC-4): %v", d)
	}
}
