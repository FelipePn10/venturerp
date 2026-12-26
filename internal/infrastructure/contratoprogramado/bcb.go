package contratoprogramado

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/usecase/procurement_uc"
)

// BancoCentral lê as séries mensais de índices do SGS (Sistema Gerenciador de
// Séries Temporais) do Banco Central — a fonte pública e oficial do IPCA,
// IGP-M, INPC e dos demais.
type BancoCentral struct {
	Base    string
	Cliente *http.Client
}

func NovoBancoCentral() *BancoCentral {
	return &BancoCentral{Base: "https://api.bcb.gov.br/dados/serie", Cliente: &http.Client{Timeout: 20 * time.Second}}
}

// respostaRuim é uma resposta que chegou, mas não se lê.
type respostaRuim struct{ error }

type pontoSGS struct {
	Data  string `json:"data"`
	Valor string `json:"valor"`
}

func (b *BancoCentral) Serie(ctx context.Context, serie int, de, ate time.Time) ([]procurement_uc.ValorOficial, error) {
	url := fmt.Sprintf("%s/bcdata.sgs.%d/dados?formato=json&dataInicial=%s&dataFinal=%s",
		strings.TrimRight(b.Base, "/"), serie, de.Format("02/01/2006"), ate.AddDate(0, 1, -1).Format("02/01/2006"))
	var ultimo error
	// O serviço às vezes responde vazio ou com erro passageiro: tenta de novo.
	for tentativa := 0; tentativa < 3; tentativa++ {
		if tentativa > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(tentativa) * 2 * time.Second):
			}
		}
		vals, err := b.buscar(ctx, url)
		if err == nil {
			return vals, nil
		}
		var def respostaRuim
		if errors.As(err, &def) {
			return nil, err // a resposta veio, mas errada: repetir não adianta
		}
		ultimo = err
	}
	return nil, ultimo
}

func (b *BancoCentral) buscar(ctx context.Context, url string) ([]procurement_uc.ValorOficial, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := b.Cliente.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	corpo, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Banco Central respondeu %d", resp.StatusCode)
	}
	if len(strings.TrimSpace(string(corpo))) == 0 {
		return nil, fmt.Errorf("Banco Central respondeu vazio")
	}
	var pontos []pontoSGS
	if err := json.Unmarshal(corpo, &pontos); err != nil {
		return nil, respostaRuim{fmt.Errorf("resposta do Banco Central ilegível: %w", err)}
	}
	out := make([]procurement_uc.ValorOficial, 0, len(pontos))
	for _, p := range pontos {
		d, err := time.Parse("02/01/2006", strings.TrimSpace(p.Data))
		if err != nil {
			return nil, respostaRuim{fmt.Errorf("data %q do Banco Central inválida", p.Data)}
		}
		v, err := decimal.NewFromString(strings.TrimSpace(p.Valor))
		if err != nil {
			return nil, respostaRuim{fmt.Errorf("valor %q do Banco Central inválido", p.Valor)}
		}
		out = append(out, procurement_uc.ValorOficial{Competencia: time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC), Percentual: v})
	}
	return out, nil
}
