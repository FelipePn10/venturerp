package handler

import (
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/ponto"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	employeeuc "github.com/FelipePn10/panossoerp/internal/application/usecase/employee"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// EmployeePontoHandler: ponto (AFD), jornadas e banco de horas.
type EmployeePontoHandler struct{ UC *employeeuc.PontoUseCase }

func idDaRotaPonto(w http.ResponseWriter, r *http.Request, nome string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, nome), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "identificador inválido", http.StatusBadRequest)
		return 0, false
	}
	return id, true
}

func semCorpo(w http.ResponseWriter, err error) {
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *EmployeePontoHandler) Configuracao(w http.ResponseWriter, r *http.Request) {
	v, err := h.UC.Configuracao(r.Context())
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeePontoHandler) SalvarConfiguracao(w http.ResponseWriter, r *http.Request) {
	var req employeeuc.ConfiguracaoPontoDTO
	if !security.DecodeBody(w, r, &req) {
		return
	}
	v, err := h.UC.SalvarConfiguracao(r.Context(), req)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeePontoHandler) Jornadas(w http.ResponseWriter, r *http.Request) {
	v, err := h.UC.Jornadas(r.Context())
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeePontoHandler) IncluirJornada(w http.ResponseWriter, r *http.Request) {
	var req employeeuc.JornadaDTO
	if !security.DecodeBody(w, r, &req) {
		return
	}
	id, err := h.UC.SalvarJornada(r.Context(), 0, req)
	respond(w, http.StatusCreated, map[string]int64{"id": id}, err)
}

func (h *EmployeePontoHandler) AlterarJornada(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRotaPonto(w, r, "id")
	if !ok {
		return
	}
	var req employeeuc.JornadaDTO
	if !security.DecodeBody(w, r, &req) {
		return
	}
	_, err := h.UC.SalvarJornada(r.Context(), id, req)
	respond(w, http.StatusOK, map[string]int64{"id": id}, err)
}

func (h *EmployeePontoHandler) ExcluirJornada(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRotaPonto(w, r, "id")
	if !ok {
		return
	}
	semCorpo(w, h.UC.ExcluirJornada(r.Context(), id))
}

func (h *EmployeePontoHandler) AtribuirJornada(w http.ResponseWriter, r *http.Request) {
	code, ok := idDaRotaPonto(w, r, "code")
	if !ok {
		return
	}
	var req struct {
		Jornada *int64 `json:"schedule_id"`
	}
	if !security.DecodeBody(w, r, &req) {
		return
	}
	semCorpo(w, h.UC.AtribuirJornada(r.Context(), code, req.Jornada))
}

func (h *EmployeePontoHandler) Importar(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 45<<20)
	var req struct {
		Nome     string `json:"file_name"`
		Conteudo string `json:"content"`
	}
	if !security.DecodeBody(w, r, &req) {
		return
	}
	v, err := h.UC.Importar(r.Context(), req.Nome, req.Conteudo)
	respond(w, http.StatusCreated, v, err)
}

func (h *EmployeePontoHandler) Importacoes(w http.ResponseWriter, r *http.Request) {
	v, err := h.UC.Importacoes(r.Context())
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeePontoHandler) Mes(w http.ResponseWriter, r *http.Request) {
	v, err := h.UC.Mes(r.Context(), r.URL.Query().Get("month"))
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeePontoHandler) Espelho(w http.ResponseWriter, r *http.Request) {
	code, ok := idDaRotaPonto(w, r, "code")
	if !ok {
		return
	}
	v, err := h.UC.Espelho(r.Context(), code, r.URL.Query().Get("month"))
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeePontoHandler) IncluirBatida(w http.ResponseWriter, r *http.Request) {
	var req employeeuc.IncluirBatidaDTO
	if !security.DecodeBody(w, r, &req) {
		return
	}
	id, err := h.UC.IncluirBatida(r.Context(), req)
	respond(w, http.StatusCreated, map[string]int64{"id": id}, err)
}

func (h *EmployeePontoHandler) DesconsiderarBatida(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRotaPonto(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Motivo string `json:"reason"`
	}
	if !security.DecodeBody(w, r, &req) {
		return
	}
	semCorpo(w, h.UC.DesconsiderarBatida(r.Context(), id, req.Motivo))
}

func (h *EmployeePontoHandler) Fechamentos(w http.ResponseWriter, r *http.Request) {
	ano, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil {
		ano = time.Now().Year()
	}
	v, err := h.UC.Fechamentos(r.Context(), ano)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeePontoHandler) Fechar(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mes string `json:"month"`
	}
	if !security.DecodeBody(w, r, &req) {
		return
	}
	v, err := h.UC.Fechar(r.Context(), req.Mes)
	respond(w, http.StatusCreated, v, err)
}

func (h *EmployeePontoHandler) Fechamento(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRotaPonto(w, r, "id")
	if !ok {
		return
	}
	v, err := h.UC.Fechamento(r.Context(), id)
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeePontoHandler) Reabrir(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRotaPonto(w, r, "id")
	if !ok {
		return
	}
	semCorpo(w, h.UC.Reabrir(r.Context(), id))
}

func (h *EmployeePontoHandler) CSV(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRotaPonto(w, r, "id")
	if !ok {
		return
	}
	nome, b, err := h.UC.CSVParaContador(r.Context(), id)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", nome))
	_, _ = w.Write(b)
}

func (h *EmployeePontoHandler) LayoutContador(w http.ResponseWriter, r *http.Request) {
	v, err := h.UC.LayoutContador(r.Context())
	respond(w, http.StatusOK, v, err)
}

func (h *EmployeePontoHandler) SalvarLayoutContador(w http.ResponseWriter, r *http.Request) {
	var req ponto.LayoutContador
	if !security.DecodeBody(w, r, &req) {
		return
	}
	v, err := h.UC.SalvarLayoutContador(r.Context(), req)
	respond(w, http.StatusOK, v, err)
}

// Variaveis: o arquivo do fechamento no layout do sistema de folha do contador.
func (h *EmployeePontoHandler) Variaveis(w http.ResponseWriter, r *http.Request) {
	id, ok := idDaRotaPonto(w, r, "id")
	if !ok {
		return
	}
	nome, b, err := h.UC.VariaveisParaContador(r.Context(), id)
	if err != nil {
		security.RespondUseCaseError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", nome))
	_, _ = w.Write(b)
}
