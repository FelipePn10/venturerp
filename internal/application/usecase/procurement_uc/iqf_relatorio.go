package procurement_uc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
)

// RelatorioIQF: o relatório de desempenho para enviar ao fornecedor — o
// resumo do período no subtítulo e cada recebimento avaliado numa linha.
type RelatorioIQF struct {
	Titulo    string
	Subtitulo string
	Arquivo   string
	Colunas   []string
	Linhas    [][]string
}

// Relatorio monta o relatório do fornecedor no período (VAVF0300 → PDF).
func (uc *IQFUseCase) Relatorio(ctx context.Context, supplierCode int64, de, ate string) (*RelatorioIQF, error) {
	ficha, err := uc.Fornecedor(ctx, supplierCode, de, ate)
	if err != nil {
		return nil, err
	}
	if ficha.SupplierName == "" {
		return nil, errorsuc.NewNotFoundError(fmt.Sprintf("fornecedor %d não encontrado nesta empresa", supplierCode))
	}
	r := ficha.Resumo
	partes := []string{fmt.Sprintf("Período de %s a %s", dataBR(ficha.De), dataBR(ficha.Ate))}
	if r.IQF != nil {
		partes = append(partes, "IQF "+notaBR(r.IQF))
	}
	if r.Classe != "" {
		partes = append(partes, fmt.Sprintf("classe %s (%s)", r.Classe, r.Situacao))
	} else if r.Situacao != "" {
		partes = append(partes, r.Situacao)
	}
	crit := []string{}
	for _, c := range []struct {
		nome string
		v    *float64
	}{{"Prazo", r.Prazo}, {"Quantidade", r.Quantidade}, {"Qualidade", r.Qualidade}, {"Preço", r.Preco},
		{"Documentação", r.Documentacao}, {"Atendimento", r.Atendimento}} {
		if c.v != nil {
			crit = append(crit, c.nome+" "+notaBR(c.v))
		}
	}
	if len(crit) > 0 {
		partes = append(partes, strings.Join(crit, ", "))
	}
	partes = append(partes, fmt.Sprintf("%d recebimento(s), %d divergência(s) no recebimento, %d RNC", r.Recebimentos, r.Divergencias, r.RNC))

	out := &RelatorioIQF{
		Titulo:    fmt.Sprintf("Avaliação de desempenho — %d %s", ficha.SupplierCode, ficha.SupplierName),
		Subtitulo: strings.Join(partes, " · "),
		Arquivo:   fmt.Sprintf("iqf_fornecedor_%d", ficha.SupplierCode),
		Colunas:   []string{"Data", "Documento", "Prazo", "Quantidade", "Qualidade", "Preço", "Documentação", "Atendimento", "Nota", "Observações"},
		Linhas:    [][]string{},
	}
	for _, rec := range ficha.Recebimentos {
		var obs []string
		for _, n := range []struct {
			nome string
			n    response.IQFNota
		}{{"prazo", rec.Prazo}, {"quantidade", rec.Quantidade}, {"qualidade", rec.Qualidade}, {"preço", rec.Preco},
			{"documentação", rec.Documentacao}, {"atendimento", rec.Atendimento}} {
			// O que pesou contra (nota abaixo de 100) leva o motivo.
			if n.n.Valor != nil && *n.n.Valor < 100 && n.n.Motivo != "" {
				obs = append(obs, n.nome+": "+n.n.Motivo)
			}
		}
		out.Linhas = append(out.Linhas, []string{dataBR(rec.DataEntrada), rec.Documento,
			notaBR(rec.Prazo.Valor), notaBR(rec.Quantidade.Valor), notaBR(rec.Qualidade.Valor), notaBR(rec.Preco.Valor),
			notaBR(rec.Documentacao.Valor), notaBR(rec.Atendimento.Valor), notaBR(rec.Nota), strings.Join(obs, "; ")})
	}
	return out, nil
}

// notaBR: "87,5"; "—" quando não avaliado.
func notaBR(v *float64) string {
	if v == nil {
		return "—"
	}
	s := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", *v), "0"), ".")
	return strings.ReplaceAll(s, ".", ",")
}

func dataBR(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return t.Format("02/01/2006")
}
