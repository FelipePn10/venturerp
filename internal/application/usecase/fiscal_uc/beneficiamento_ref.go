package fiscal_uc

import (
	"context"
	"strings"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/focusnfe"
)

type chavesDasRemessas interface {
	ChavesDasRemessasDaNota(ctx context.Context, exitID int64) ([]string, error)
}

// referenciarRemessasDoBeneficiamento põe no NFref a chave de CADA nota do
// cliente cujo material a nota devolve: com matéria-prima de duas NF-e, a nota
// de retorno referencia as duas, não só a da remessa principal.
func referenciarRemessasDoBeneficiamento(ctx context.Context, repo any, exit *entity.FiscalExit, payload *focusnfe.NFEPayload) error {
	// Não filtra por exit.CustomerMaterialRemittanceID: a leitura da nota não
	// carrega essa coluna. Nota que não é de beneficiamento não tem movimento e
	// a consulta volta vazia.
	r, ok := repo.(chavesDasRemessas)
	if !ok {
		return nil
	}
	chaves, err := r.ChavesDasRemessasDaNota(ctx, exit.ID)
	if err != nil {
		return err
	}
	tem := map[string]bool{}
	for _, ref := range payload.NotasReferenciadas {
		tem[strings.TrimSpace(ref.ChaveNFe)] = true
	}
	for _, c := range chaves {
		if !tem[c] {
			payload.NotasReferenciadas = append(payload.NotasReferenciadas, focusnfe.NFERef{ChaveNFe: c})
			tem[c] = true
		}
	}
	return nil
}
