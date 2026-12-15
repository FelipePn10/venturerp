package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/audit"
)

type sinkDeTeste struct{ eventos []audit.Event }

func (s *sinkDeTeste) Record(e audit.Event) { s.eventos = append(s.eventos, e) }

func TestAuditRegistraLeituraDeDadoPessoal(t *testing.T) {
	sink := &sinkDeTeste{}
	r := chi.NewRouter()
	r.Use(Audit(sink))
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	r.Get("/api/employee-rh/{code}/personal", ok)
	r.Get("/api/employee-rh/payroll/{id}", ok)
	r.Get("/api/employee-rh/ponto/month/{code}", ok)
	r.Get("/api/employee/{code}", ok)
	r.Put("/api/employee/{code}", ok)
	for _, c := range []struct{ metodo, caminho string }{
		{"GET", "/api/employee-rh/1002/personal"}, {"GET", "/api/employee-rh/payroll/7"}, {"GET", "/api/employee-rh/ponto/month/1003?month=2026-10"},
		{"GET", "/api/employee/1002"}, {"PUT", "/api/employee/1002"},
	} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(c.metodo, c.caminho, nil))
	}
	if len(sink.eventos) != 4 {
		t.Fatalf("esperava 3 leituras do RH e 1 alteração: %+v", sink.eventos)
	}
	quer := []struct {
		rota    string
		titular int64
	}{{"/api/employee-rh/{code}/personal", 1002}, {"/api/employee-rh/payroll/{id}", 0}, {"/api/employee-rh/ponto/month/{code}", 1003}, {"/api/employee/{code}", 0}}
	for i, q := range quer {
		if e := sink.eventos[i]; e.Route != q.rota || e.SubjectEmployeeCode != q.titular {
			t.Errorf("%d: %s titular %d, esperava %s %d", i, e.Route, e.SubjectEmployeeCode, q.rota, q.titular)
		}
	}
}
