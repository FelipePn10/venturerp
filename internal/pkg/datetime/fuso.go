package datetime

import (
	"context"
	"time"
)

// HojeNaEmpresa: a data de parede de agora no fuso da empresa, como meia-noite
// UTC (o formato das datas do ERP). O processo roda em UTC: entre 21h e 23h59
// de Brasília o relógio dele já está no dia seguinte. O fuso vem do store,
// quando ele sabe ler (FusoDaEmpresa); senão, America/Sao_Paulo.
func HojeNaEmpresa(ctx context.Context, store any, agora time.Time) time.Time {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.FixedZone("BRT", -3*3600)
	}
	if f, ok := store.(interface {
		FusoDaEmpresa(context.Context) (*time.Location, error)
	}); ok {
		if l, err := f.FusoDaEmpresa(ctx); err == nil && l != nil {
			loc = l
		}
	}
	w := agora.In(loc)
	return time.Date(w.Year(), w.Month(), w.Day(), 0, 0, 0, 0, time.UTC)
}
