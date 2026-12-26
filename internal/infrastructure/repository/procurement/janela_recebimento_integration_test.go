//go:build integration

package procurement_test

import (
	"context"
	"testing"
	"time"

	"github.com/FelipePn10/panossoerp/internal/domain/procurement/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/repository/procurement"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/testutil"
)

// A janela de recebimento vem do primeiro vencimento do fornecedor que tem
// horário, e a hora da chegada é a de parede no fuso da EMPRESA (padrão
// America/Sao_Paulo), não a do banco nem a UTC. A empresa B não lê a janela
// do fornecedor da A.
func TestIntegration_JanelaDeRecebimentoDoFornecedor(t *testing.T) {
	pool := testutil.Pool(t)
	a, b := testutil.DuasEmpresas(t, pool, func(a, b testutil.Empresa) {
		testutil.Exec(t, pool, `DELETE FROM enterprise_notification_settings WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
		testutil.Exec(t, pool, `DELETE FROM suppliers WHERE enterprise_id = ANY($1)`, []int64{a.ID, b.ID})
	})
	ator := testutil.Actor(t, pool)
	forn, semJanela := testutil.UniqueCode(), testutil.UniqueCode()
	var id int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F JANELA','12345678000195',$2,$3) RETURNING id`,
		forn, ator, a.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO suppliers(code,name,document_number,created_by,enterprise_id) VALUES($1,'F SEM JANELA','11222333000181',$2,$3)`, semJanela, ator, a.ID)
	// Vencimento 1 sem horário; o 2 traz a janela 08:00–17:00 e 90 min de descarga.
	testutil.Exec(t, pool, `INSERT INTO supplier_due_dates(supplier_id,description,ranking) VALUES($1,'30 dias',1)`, id)
	testutil.Exec(t, pool, `INSERT INTO supplier_due_dates(supplier_id,description,ranking,receipt_start_time,receipt_end_time,avg_unload_minutes)
		VALUES($1,'doca',2,'08:00','17:00',90)`, id)
	repo := procurement.New(pool).(interface {
		JanelaDeRecebimento(context.Context, int64, time.Time) (entity.JanelaDeRecebimento, string, bool, error)
	})

	// 13:00 UTC = 10:00 em São Paulo.
	em := time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)
	j, hora, achou, err := repo.JanelaDeRecebimento(a.Ctx, forn, em)
	if err != nil || !achou || j.Inicio != "08:00" || j.Fim != "17:00" || j.DescargaMin != 90 || hora != "10:00" {
		t.Fatalf("janela: %+v %q %v %v", j, hora, achou, err)
	}
	if av := j.Aviso(hora); av != "" {
		t.Fatalf("10:00 cabe na janela: %q", av)
	}
	// 10:00 UTC = 07:00 em São Paulo: antes da janela.
	if j, hora, _, _ = repo.JanelaDeRecebimento(a.Ctx, forn, time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)); j.Aviso(hora) == "" || hora != "07:00" {
		t.Fatalf("07:00 local devia avisar: %q", hora)
	}
	// A empresa noutro fuso: 13:00 UTC = 22:00 em Tóquio.
	testutil.Exec(t, pool, `INSERT INTO enterprise_notification_settings(enterprise_id,timezone) VALUES($1,'Asia/Tokyo')`, a.ID)
	if _, hora, _, _ = repo.JanelaDeRecebimento(a.Ctx, forn, em); hora != "22:00" {
		t.Fatalf("fuso da empresa: %q", hora)
	}
	if _, _, achou, err = repo.JanelaDeRecebimento(a.Ctx, semJanela, em); achou || err != nil {
		t.Fatalf("fornecedor sem janela: %v %v", achou, err)
	}
	if _, _, achou, err = repo.JanelaDeRecebimento(b.Ctx, forn, em); achou || err != nil {
		t.Fatalf("empresa B leu a janela do fornecedor da A: %v %v", achou, err)
	}
}
