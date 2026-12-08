package financial_uc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/application/dto/request"
	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/application/ports"
	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/entity"
	"github.com/FelipePn10/panossoerp/internal/domain/financial/repository"
	"github.com/FelipePn10/panossoerp/internal/pkg/datetime"
)

// TipoDocumentoFinanciamento marca no contas a pagar os títulos nascidos de um
// contrato de financiamento.
const TipoDocumentoFinanciamento = "FINANCIAMENTO"

// FinanciamentoUseCase cadastra contratos de financiamento/empréstimo e gera,
// numa operação só, todos os títulos a pagar das parcelas — com o principal e
// os juros de cada parcela separados no rateio do plano de contas.
type FinanciamentoUseCase struct {
	Repo   repository.FinancialRepository
	Financ repository.FinanciamentoRepository
	Auth   ports.AuthService
}

func condicoesDoDTO(dto request.FinanciamentoDTO) (entity.CondicoesFinanciamento, error) {
	sistema, ok := entity.SistemaValido(dto.Sistema)
	if !ok {
		return entity.CondicoesFinanciamento{}, errorsuc.NewValidationError("escolha o sistema de amortização: PRICE, SAC, PARCELA_FIXA ou SEM_JUROS")
	}
	primeiro, msg := datetime.Obrigatoria("vencimento da primeira parcela", dto.PrimeiroVencimento)
	if msg != "" {
		return entity.CondicoesFinanciamento{}, errorsuc.NewValidationError(msg)
	}
	return entity.CondicoesFinanciamento{
		Sistema:            sistema,
		ValorFinanciado:    dto.ValorFinanciado,
		TaxaMensal:         dto.TaxaMensal,
		ValorParcela:       dto.ValorParcela,
		QuantidadeParcelas: dto.QuantidadeParcelas,
		PrimeiroVencimento: primeiro,
	}, nil
}

func calcular(c entity.CondicoesFinanciamento) (*entity.Cronograma, error) {
	cr, err := entity.CalcularCronograma(c)
	if errors.Is(err, entity.ErrCondicoes) {
		return nil, errorsuc.NewValidationError(strings.TrimPrefix(err.Error(), entity.ErrCondicoes.Error()+": "))
	}
	return cr, err
}

// Simular devolve o cronograma sem gravar nada.
func (uc *FinanciamentoUseCase) Simular(ctx context.Context, dto request.FinanciamentoDTO) (*response.FinanciamentoSimulacaoResponse, error) {
	if !uc.Auth.CanCreateContaPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	c, err := condicoesDoDTO(dto)
	if err != nil {
		return nil, err
	}
	cr, err := calcular(c)
	if err != nil {
		return nil, err
	}
	return &response.FinanciamentoSimulacaoResponse{
		Sistema: string(c.Sistema), ValorFinanciado: cr.ValorFinanciado, TaxaMensal: cr.TaxaMensal, TaxaAnual: taxaAnual(cr.TaxaMensal),
		ValorParcela: cr.ValorParcela, TotalJuros: cr.TotalJuros, TotalPagar: cr.TotalPagar, Parcelas: parcelasResponse(cr.Parcelas),
	}, nil
}

const maxNumeroContrato = 50

// Criar grava o contrato e os títulos. A conferência de plano, centro,
// fornecedor e conta bancária é da empresa autenticada: o id de outra empresa
// existe no banco, mas o título apareceria no plano de contas de outro CNPJ.
func (uc *FinanciamentoUseCase) Criar(ctx context.Context, dto request.FinanciamentoDTO) (*response.FinanciamentoResponse, error) {
	if !uc.Auth.CanCreateContaPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	userID, err := uc.Auth.UserID(ctx)
	if err != nil {
		return nil, err
	}
	numero := strings.TrimSpace(dto.NumeroContrato)
	descricao := strings.TrimSpace(dto.Descricao)
	switch {
	case numero == "":
		return nil, errorsuc.NewValidationError("informe o número do contrato")
	// O título da parcela leva "<número> 600/600" num campo de 60 caracteres.
	case utf8.RuneCountInString(numero) > maxNumeroContrato:
		return nil, errorsuc.NewValidationError(fmt.Sprintf("o número do contrato tem no máximo %d caracteres", maxNumeroContrato))
	case descricao == "":
		return nil, errorsuc.NewValidationError("informe a descrição do contrato (o bem financiado ou a finalidade)")
	case utf8.RuneCountInString(descricao) > 200:
		return nil, errorsuc.NewValidationError("a descrição tem no máximo 200 caracteres")
	}
	tipo, ok := entity.TipoValido(dto.Tipo)
	if !ok {
		return nil, errorsuc.NewValidationError("escolha o tipo: FINANCIAMENTO, EMPRESTIMO, LEASING, CONSORCIO ou PARCELAMENTO")
	}
	credor := textoOpcional(dto.Credor)
	if credor != nil && utf8.RuneCountInString(*credor) > 200 {
		return nil, errorsuc.NewValidationError("o nome do credor tem no máximo 200 caracteres")
	}
	// A forma de pagamento vai para o título, que guarda até 20 caracteres.
	if f := textoOpcional(dto.FormaPagamento); f != nil && utf8.RuneCountInString(*f) > 20 {
		return nil, errorsuc.NewValidationError("a forma de pagamento tem no máximo 20 caracteres")
	}
	if dto.FornecedorID == nil && credor == nil {
		return nil, errorsuc.NewValidationError("informe o fornecedor (banco/financeira) ou o nome do credor")
	}
	contratacao, msg := datetime.Obrigatoria("data da contratação", dto.DataContratacao)
	if msg != "" {
		return nil, errorsuc.NewValidationError(msg)
	}
	c, err := condicoesDoDTO(dto)
	if err != nil {
		return nil, err
	}
	if c.PrimeiroVencimento.Before(contratacao) {
		return nil, errorsuc.NewValidationError("a primeira parcela não pode vencer antes da contratação")
	}
	if dto.PlanoContasPrincipalID <= 0 {
		return nil, errorsuc.NewValidationError("informe o plano de contas do principal (empréstimos e financiamentos)")
	}
	cr, err := calcular(c)
	if err != nil {
		return nil, err
	}

	if dto.FornecedorID != nil {
		ok, err := uc.Financ.FornecedorExiste(ctx, *dto.FornecedorID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("o fornecedor %d não existe nesta empresa ou está inativo", *dto.FornecedorID))
		}
	}
	if dto.ContaBancariaID != nil {
		ok, err := uc.Financ.ContaBancariaExiste(ctx, *dto.ContaBancariaID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("a conta bancária %d não existe nesta empresa ou está inativa", *dto.ContaBancariaID))
		}
	}

	f := &entity.Financiamento{
		NumeroContrato: numero, Descricao: descricao, Tipo: tipo, Sistema: c.Sistema,
		FornecedorID: dto.FornecedorID, Credor: credor, ContaBancariaID: dto.ContaBancariaID, FormaPagamento: textoOpcional(dto.FormaPagamento),
		DataContratacao: contratacao, PrimeiroVencimento: c.PrimeiroVencimento, QuantidadeParcelas: c.QuantidadeParcelas,
		ValorFinanciado: cr.ValorFinanciado, TaxaMensal: cr.TaxaMensal, ValorParcela: cr.ValorParcela,
		TotalJuros: cr.TotalJuros, TotalPagar: cr.TotalPagar,
		PlanoContasPrincipalID: dto.PlanoContasPrincipalID, PlanoContasJurosID: dto.PlanoContasJurosID, CentroCustoID: dto.CentroCustoID,
		Status: entity.FinanciamentoAtivo, Observacao: textoOpcional(dto.Observacao), CriadoPor: userID,
		Parcelas: cr.Parcelas,
	}

	titulos := make([]*entity.ContaPagar, len(cr.Parcelas))
	criador := CreateContaPagarUseCase{Repo: uc.Repo, Auth: uc.Auth}
	for i, p := range cr.Parcelas {
		t, err := tituloDaParcela(f, p, userID)
		if err != nil {
			return nil, err
		}
		titulos[i] = t
	}
	// Plano e centro são os mesmos em todas as parcelas: basta conferir o
	// principal e o de juros (que pode não entrar em título nenhum quando não há
	// juros, e ainda assim não pode ser de outra empresa).
	if err := criador.conferirPlanosDaEmpresa(ctx, &entity.ContaPagar{PlanoContasID: &f.PlanoContasPrincipalID, CentroCustoID: f.CentroCustoID}); err != nil {
		return nil, err
	}
	if dto.PlanoContasJurosID != nil {
		if err := criador.conferirPlanosDaEmpresa(ctx, &entity.ContaPagar{PlanoContasID: dto.PlanoContasJurosID, CentroCustoID: f.CentroCustoID}); err != nil {
			return nil, err
		}
	}

	if err := uc.conferirTipoDosPlanos(ctx, f.PlanoContasPrincipalID, dto.PlanoContasJurosID); err != nil {
		return nil, err
	}

	criado, err := uc.Financ.CriarFinanciamento(ctx, f, titulos)
	if err != nil {
		return nil, err
	}
	// Relido do banco: a resposta traz a situação de cada título, como a
	// consulta. Montada da memória, a tela mostrava "—" em todas as parcelas.
	return uc.Detalhar(ctx, criado.ID)
}

// conferirTipoDosPlanos: o principal é dívida (passivo), bem (ativo — consórcio,
// leasing) ou, no plano gerencial, despesa; nunca receita nem patrimônio. Os
// juros são despesa financeira.
func (uc *FinanciamentoUseCase) conferirTipoDosPlanos(ctx context.Context, principal int64, juros *int64) error {
	planos, err := uc.Repo.ListPlanoContas(ctx)
	if err != nil {
		return err
	}
	porID := map[int64]*entity.PlanoContas{}
	for _, p := range planos {
		porID[p.ID] = p
	}
	if p := porID[principal]; p != nil {
		switch strings.ToUpper(p.Tipo) {
		case "RECEITA", "PATRIMONIO":
			return errorsuc.NewValidationError(fmt.Sprintf("o plano de contas do principal (%s — %s) é de %s: escolha uma conta de passivo (empréstimos e financiamentos), ativo ou despesa",
				p.Codigo, p.Descricao, strings.ToLower(p.Tipo)))
		}
	}
	if juros != nil {
		if p := porID[*juros]; p != nil && !strings.EqualFold(p.Tipo, "DESPESA") {
			return errorsuc.NewValidationError(fmt.Sprintf("o plano de contas dos juros (%s — %s) é de %s: escolha uma conta de despesa (despesas financeiras)",
				p.Codigo, p.Descricao, strings.ToLower(p.Tipo)))
		}
	}
	return nil
}

// tituloDaParcela: um título por parcela, com o principal no plano do principal
// e os juros no plano de juros. Sem plano de juros, a parcela inteira vai para
// o plano do principal.
func tituloDaParcela(f *entity.Financiamento, p entity.FinanciamentoParcela, userID uuid.UUID) (*entity.ContaPagar, error) {
	plano := f.PlanoContasPrincipalID
	dto := request.CreateContaPagarDTO{
		NumeroDocumento: fmt.Sprintf("%s %d/%d", f.NumeroContrato, p.Numero, f.QuantidadeParcelas),
		TipoDocumento:   TipoDocumentoFinanciamento,
		FornecedorID:    f.FornecedorID,
		ValorBruto:      p.Valor,
		Desconto:        decimal.Zero,
		ParcelaNumero:   int32(p.Numero),
		ParcelaTotal:    int32(f.QuantidadeParcelas),
		FormaPagamento:  f.FormaPagamento,
		PlanoContasID:   &plano,
		CentroCustoID:   f.CentroCustoID,
		Observacao:      observacaoDaParcela(f, p),
	}
	t := novoTitulo(dto, userID, f.DataContratacao, p.DataVencimento)
	t.ContaBancariaID = f.ContaBancariaID
	juros := f.PlanoContasJurosID
	if juros != nil && *juros != plano && p.Juros.IsPositive() && p.Principal.IsPositive() {
		if err := aplicarRateio(t, []request.RateioContaPagarDTO{
			{PlanoContasID: plano, CentroCustoID: f.CentroCustoID, Valor: p.Principal},
			{PlanoContasID: *juros, CentroCustoID: f.CentroCustoID, Valor: p.Juros},
		}); err != nil {
			return nil, err
		}
	} else if juros != nil && p.Principal.IsZero() && p.Juros.IsPositive() {
		t.PlanoContasID = juros
	}
	return t, nil
}

func observacaoDaParcela(f *entity.Financiamento, p entity.FinanciamentoParcela) *string {
	s := fmt.Sprintf("%s — parcela %d/%d (principal %s, juros %s)", f.Descricao, p.Numero, f.QuantidadeParcelas,
		p.Principal.StringFixed(2), p.Juros.StringFixed(2))
	return &s
}

func (uc *FinanciamentoUseCase) Listar(ctx context.Context, status, busca *string) ([]response.FinanciamentoResponse, error) {
	if !uc.Auth.CanListContasPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	fs, err := uc.Financ.ListFinanciamentos(ctx, repository.FinanciamentoFilter{Status: status, Busca: busca})
	if err != nil {
		return nil, err
	}
	out := make([]response.FinanciamentoResponse, 0, len(fs))
	for _, f := range fs {
		out = append(out, *financiamentoResponse(f, false))
	}
	return out, nil
}

func (uc *FinanciamentoUseCase) Detalhar(ctx context.Context, id int64) (*response.FinanciamentoResponse, error) {
	if !uc.Auth.CanListContasPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	f, err := uc.Financ.GetFinanciamento(ctx, id)
	if err != nil {
		return nil, err
	}
	return financiamentoResponse(f, true), nil
}

// Cancelar encerra o contrato: os títulos em aberto são cancelados; os pagos
// ficam como estão.
func (uc *FinanciamentoUseCase) Cancelar(ctx context.Context, id int64) (*response.FinanciamentoResponse, error) {
	if !uc.Auth.CanCancelContaPagar(ctx) {
		return nil, errorsuc.ErrUnauthorized
	}
	if _, err := uc.Financ.CancelarFinanciamento(ctx, id); err != nil {
		return nil, err
	}
	return uc.Detalhar(ctx, id)
}

func textoOpcional(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	v := strings.TrimSpace(*s)
	return &v
}

// principalEmAberto: o pagamento parcial quita primeiro os juros da parcela e
// o que sobra amortiza o principal.
func principalEmAberto(p entity.FinanciamentoParcela) decimal.Decimal {
	amortizado := decimal.Max(decimal.Zero, p.ValorPago.Sub(p.Juros))
	return decimal.Max(decimal.Zero, p.Principal.Sub(amortizado))
}

// taxaAnual: equivalente composta, (1+i)^12 − 1, em %.
func taxaAnual(mensalPct decimal.Decimal) decimal.Decimal {
	if !mensalPct.IsPositive() {
		return decimal.Zero
	}
	um := decimal.NewFromInt(1)
	i := mensalPct.Div(decimal.NewFromInt(100))
	return um.Add(i).Pow(decimal.NewFromInt(12)).Sub(um).Mul(decimal.NewFromInt(100)).Round(4)
}

func dataISO(t time.Time) string { return t.Format("2006-01-02") }

func parcelasResponse(ps []entity.FinanciamentoParcela) []response.FinanciamentoParcelaResponse {
	out := make([]response.FinanciamentoParcelaResponse, len(ps))
	for i, p := range ps {
		r := response.FinanciamentoParcelaResponse{
			Numero: p.Numero, DataVencimento: dataISO(p.DataVencimento), Valor: p.Valor, Principal: p.Principal, Juros: p.Juros,
			SaldoDevedor: p.SaldoDevedor, ContaPagarID: p.ContaPagarID, StatusTitulo: p.StatusTitulo, ValorPago: p.ValorPago,
		}
		if p.DataPagamento != nil {
			s := dataISO(*p.DataPagamento)
			r.DataPagamento = &s
		}
		out[i] = r
	}
	return out
}

func financiamentoResponse(f *entity.Financiamento, comParcelas bool) *response.FinanciamentoResponse {
	r := &response.FinanciamentoResponse{
		ID: f.ID, NumeroContrato: f.NumeroContrato, Descricao: f.Descricao, Tipo: string(f.Tipo), Sistema: string(f.Sistema),
		FornecedorID: f.FornecedorID, Credor: f.Credor, ContaBancariaID: f.ContaBancariaID, FormaPagamento: f.FormaPagamento,
		DataContratacao: dataISO(f.DataContratacao), PrimeiroVencimento: dataISO(f.PrimeiroVencimento), QuantidadeParcelas: f.QuantidadeParcelas,
		ValorFinanciado: f.ValorFinanciado, TaxaMensal: f.TaxaMensal, TaxaAnual: taxaAnual(f.TaxaMensal), ValorParcela: f.ValorParcela,
		TotalJuros: f.TotalJuros, TotalPagar: f.TotalPagar,
		PlanoContasPrincipalID: f.PlanoContasPrincipalID, PlanoContasJurosID: f.PlanoContasJurosID, CentroCustoID: f.CentroCustoID,
		Status: string(f.Status), Observacao: f.Observacao, CreatedAt: f.CreatedAt,
		TotalPago: decimal.Zero, SaldoDevedor: decimal.Zero,
	}
	for _, p := range f.Parcelas {
		status := ""
		if p.StatusTitulo != nil {
			status = *p.StatusTitulo
		}
		r.TotalPago = r.TotalPago.Add(p.ValorPago)
		switch status {
		case string(entity.ContaPagarStatusPago):
			r.ParcelasPagas++
		case string(entity.ContaPagarStatusCancelado):
			r.ParcelasCanceladas++
		default:
			r.ParcelasEmAberto++
			r.SaldoDevedor = r.SaldoDevedor.Add(principalEmAberto(p))
			if r.ProximoVencimento == nil {
				s := dataISO(p.DataVencimento)
				r.ProximoVencimento = &s
			}
		}
	}
	// Todas pagas: o contrato está quitado, mesmo que ninguém o tenha encerrado.
	if f.Status == entity.FinanciamentoAtivo && len(f.Parcelas) > 0 && r.ParcelasEmAberto == 0 && r.ParcelasPagas > 0 {
		r.Status = string(entity.FinanciamentoQuitado)
	}
	if comParcelas {
		r.Parcelas = parcelasResponse(f.Parcelas)
	}
	return r
}
