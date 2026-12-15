package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/FelipePn10/panossoerp/internal/pkg/datetime"
	"net/http"

	"github.com/FelipePn10/panossoerp/internal/infrastructure/cnab"
	"github.com/FelipePn10/panossoerp/internal/interfaces/http/handler/security"
)

// CNABHandler exposes bank exchange file generation (CNAB 240 remessa).
type CNABHandler struct {
	// Registrar grava o nosso número dos títulos remetidos (nil em teste).
	Registrar interface {
		RegistrarNossoNumero(ctx context.Context, conta int64, titulos map[int64]string) error
	}
}

func NewCNABHandler() *CNABHandler { return &CNABHandler{} }

type cnabTituloRequest struct {
	// ContaReceberID: o título do contas a receber (grava o nosso número).
	ContaReceberID int64   `json:"conta_receber_id,omitempty"`
	NossoNumero    string  `json:"nosso_numero"`
	NumeroDoc      string  `json:"numero_documento"`
	Vencimento     string  `json:"vencimento"` // YYYY-MM-DD
	Valor          float64 `json:"valor"`
	Emissao        string  `json:"emissao"` // YYYY-MM-DD
	SacadoNome     string  `json:"sacado_nome"`
	SacadoTipo     int     `json:"sacado_tipo"` // 1=CPF 2=CNPJ
	SacadoDoc      string  `json:"sacado_documento"`
	SacadoEnd      string  `json:"sacado_endereco"`
	SacadoBairro   string  `json:"sacado_bairro"`
	SacadoCidade   string  `json:"sacado_cidade"`
	SacadoUF       string  `json:"sacado_uf"`
	SacadoCEP      string  `json:"sacado_cep"`
}

type cnabRemessaRequest struct {
	// ContaBancariaID: a conta da cobrança; com ela os títulos ficam ligados.
	ContaBancariaID int64               `json:"conta_bancaria_id,omitempty"`
	Config          cnab.RemessaConfig  `json:"config"`
	Titulos         []cnabTituloRequest `json:"titulos"`
}

// GenerateRemessa240 returns a CNAB 240 remessa file (text/plain) for the given
// configuration and titles.
func (h *CNABHandler) GenerateRemessa240(w http.ResponseWriter, r *http.Request) {
	var req cnabRemessaRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "conteúdo da requisição inválido")
		return
	}

	titulos := make([]cnab.Titulo, 0, len(req.Titulos))
	for i, t := range req.Titulos {
		// Data errada num título vira remessa recusada pelo banco (ou cobrança
		// com vencimento 0001-01-01): recusa aqui, dizendo qual título.
		venc, msg := datetime.Obrigatoria("data de vencimento", t.Vencimento)
		if msg != "" {
			jsonError(w, http.StatusUnprocessableEntity, fmt.Sprintf("título %d (%s): %s", i+1, t.NumeroDoc, msg))
			return
		}
		emis, msg := datetime.Obrigatoria("data de emissão", t.Emissao)
		if msg != "" {
			jsonError(w, http.StatusUnprocessableEntity, fmt.Sprintf("título %d (%s): %s", i+1, t.NumeroDoc, msg))
			return
		}
		titulos = append(titulos, cnab.Titulo{
			NossoNumero:  t.NossoNumero,
			NumeroDoc:    t.NumeroDoc,
			Vencimento:   venc,
			Valor:        t.Valor,
			Emissao:      emis,
			SacadoNome:   t.SacadoNome,
			SacadoTipo:   t.SacadoTipo,
			SacadoDoc:    t.SacadoDoc,
			SacadoEnd:    t.SacadoEnd,
			SacadoBairro: t.SacadoBairro,
			SacadoCidade: t.SacadoCidade,
			SacadoUF:     t.SacadoUF,
			SacadoCEP:    t.SacadoCEP,
		})
	}

	content, err := cnab.GenerateRemessa240(req.Config, titulos)
	if err != nil {
		security.RespondError(w, http.StatusUnprocessableEntity,
			"não foi possível gerar a remessa CNAB 240: "+err.Error()+
				". Confira a configuração bancária (banco, agência, conta, convênio) e os dados dos títulos.")
		return
	}
	// O arquivo só sai com o nosso número gravado: sem ele o retorno não baixa.
	if req.ContaBancariaID > 0 && h.Registrar != nil {
		nossos := map[int64]string{}
		for _, t := range req.Titulos {
			if t.ContaReceberID > 0 {
				nossos[t.ContaReceberID] = t.NossoNumero
			}
		}
		if len(nossos) > 0 {
			if err := h.Registrar.RegistrarNossoNumero(r.Context(), req.ContaBancariaID, nossos); err != nil {
				security.RespondUseCaseError(w, err)
				return
			}
		}
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\"remessa.rem\"")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(content))
}
