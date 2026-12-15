package employee

import (
	"context"
	"fmt"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/impressao_uc"
	"github.com/FelipePn10/panossoerp/internal/domain/acesso"
	"github.com/FelipePn10/panossoerp/internal/domain/employee/ponto"
)

// TimbreDaEmpresa: o cabeçalho da empresa (nome, CNPJ, endereço, logo) dos
// documentos impressos — o mesmo do módulo de impressão.
type TimbreDaEmpresa interface {
	Cabecalho(ctx context.Context) (impressao_uc.Cabecalho, error)
}

// DesenhoDoRH desenha os documentos do RH em PDF.
type DesenhoDoRH interface {
	EspelhoDePonto(cab impressao_uc.Cabecalho, e EspelhoImpresso) []byte
	RelatorioDoTitular(cab impressao_uc.Cabecalho, r RelatorioDoTitular) []byte
}

// EspelhoImpresso: o espelho do mês com o que a Portaria 671 pede no papel
// (empregado, admissão e horário contratual) para a pessoa conferir e assinar.
type EspelhoImpresso struct {
	Espelho
	Mes        time.Time
	CPF        string
	Admissao   *time.Time
	Jornada    ponto.Jornada
	Tolerancia int
}

// EspelhoPDF: o espelho de ponto do mês em PDF.
func (uc *PontoUseCase) EspelhoPDF(ctx context.Context, codigo int64, m string) (string, []byte, error) {
	if _, err := uc.exige(ctx, acesso.Ler); err != nil {
		return "", nil, err
	}
	if uc.Timbre == nil || uc.Desenho == nil {
		return "", nil, errorsuc.NewValidationError("a impressão não está configurada")
	}
	mes, err := uc.mes(m)
	if err != nil {
		return "", nil, err
	}
	e, x, j, err := uc.espelho(ctx, codigo, mes)
	if err != nil {
		return "", nil, err
	}
	cfg, err := uc.Store.Configuracao(ctx)
	if err != nil {
		return "", nil, err
	}
	cab, err := uc.Timbre.Cabecalho(ctx)
	if err != nil {
		return "", nil, err
	}
	pdf := uc.Desenho.EspelhoDePonto(cab, EspelhoImpresso{Espelho: *e, Mes: mes, CPF: x.CPF, Admissao: x.Admissao, Jornada: j, Tolerancia: cfg.Tolerancia})
	return fmt.Sprintf("espelho-de-ponto-%d-%s.pdf", codigo, mes.Format("2006-01")), pdf, nil
}

// RelatorioPDF: o relatório do titular (LGPD art. 18 e 19) em PDF, legível
// para entregar à pessoa.
func (uc *LGPDUseCase) RelatorioPDF(ctx context.Context, codigo int64) (string, []byte, error) {
	if uc.Timbre == nil || uc.Desenho == nil {
		return "", nil, errorsuc.NewValidationError("a impressão não está configurada")
	}
	r, err := uc.Relatorio(ctx, codigo)
	if err != nil {
		return "", nil, err
	}
	cab, err := uc.Timbre.Cabecalho(ctx)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("dados-pessoais-%d.pdf", codigo), uc.Desenho.RelatorioDoTitular(cab, *r), nil
}
