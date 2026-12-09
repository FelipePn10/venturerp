package accounting_uc

import (
	"context"
	"fmt"
	"time"

	errorsuc "github.com/FelipePn10/panossoerp/internal/application/usecase/errors"

	"github.com/FelipePn10/panossoerp/internal/domain/accounting/ecd"
	accountingEntity "github.com/FelipePn10/panossoerp/internal/domain/accounting/entity"
	domainrepo "github.com/FelipePn10/panossoerp/internal/domain/accounting/repository"
)

// ─── Plan ─────────────────────────────────────────────────────────────────────

type AccountingPlanUseCase struct {
	Repo domainrepo.AccountingRepository
}

func (uc *AccountingPlanUseCase) Create(ctx context.Context, p *accountingEntity.AccountingPlan) (*accountingEntity.AccountingPlan, error) {
	if p.Status == "" {
		p.Status = accountingEntity.PlanStatusIncluido
	}
	return uc.Repo.CreateAccountingPlan(ctx, p)
}

func (uc *AccountingPlanUseCase) GetActive(ctx context.Context) ([]*accountingEntity.AccountingPlan, error) {
	all, err := uc.Repo.ListAccountingPlans(ctx)
	if err != nil {
		return nil, err
	}
	var active []*accountingEntity.AccountingPlan
	for _, p := range all {
		if p.Status == accountingEntity.PlanStatusAtivo {
			active = append(active, p)
		}
	}
	return active, nil
}

func (uc *AccountingPlanUseCase) List(ctx context.Context) ([]*accountingEntity.AccountingPlan, error) {
	return uc.Repo.ListAccountingPlans(ctx)
}

// ─── Account ──────────────────────────────────────────────────────────────────

type AccountingAccountUseCase struct {
	Repo domainrepo.AccountingRepository
}

func (uc *AccountingAccountUseCase) Create(ctx context.Context, a *accountingEntity.AccountingAccount) (*accountingEntity.AccountingAccount, error) {
	return uc.Repo.CreateAccountingAccount(ctx, a)
}

func (uc *AccountingAccountUseCase) Update(ctx context.Context, a *accountingEntity.AccountingAccount) (*accountingEntity.AccountingAccount, error) {
	return uc.Repo.UpdateAccountingAccount(ctx, a)
}

func (uc *AccountingAccountUseCase) ListByPlan(ctx context.Context, planID int64) ([]*accountingEntity.AccountingAccount, error) {
	return uc.Repo.ListAccountingAccountsByPlan(ctx, planID)
}

// ─── Journal Entry ────────────────────────────────────────────────────────────

type JournalEntryUseCase struct {
	Repo domainrepo.AccountingRepository
}

func (uc *JournalEntryUseCase) Create(ctx context.Context, e *accountingEntity.AccountingJournalEntry) (*accountingEntity.AccountingJournalEntry, error) {
	if !e.Value.IsPositive() {
		return nil, errorsuc.NewValidationError("o valor de entrada deve ser maior que zero")
	}
	if e.DebitAccountID == e.CreditAccountID {
		return nil, errorsuc.NewValidationError("a conta de débito e a de crédito devem ser diferentes")
	}
	// Só conta analítica recebe lançamento, e a que exige centro de custo
	// não aceita a partida sem ele.
	for _, lado := range []struct {
		nome  string
		conta int64
		cc    *int64
	}{{"débito", e.DebitAccountID, e.DebitCCID}, {"crédito", e.CreditAccountID, e.CreditCCID}} {
		conta, err := uc.Repo.GetAccountingAccount(ctx, lado.conta)
		if err != nil {
			return nil, err
		}
		if conta.PlanID != e.PlanID {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("a conta de %s %s não é do plano do lançamento", lado.nome, conta.AccountNumber))
		}
		if !conta.IsAnalytic {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("a conta de %s %s é sintética e não recebe lançamento", lado.nome, conta.AccountNumber))
		}
		if conta.RequiresCostCenter && lado.cc == nil {
			return nil, errorsuc.NewValidationError(fmt.Sprintf("a conta de %s %s exige centro de custo", lado.nome, conta.AccountNumber))
		}
	}
	return uc.Repo.CreateJournalEntry(ctx, e)
}

func (uc *JournalEntryUseCase) ListByPeriod(ctx context.Context, planID int64, empresaID int, from, to time.Time) ([]*accountingEntity.AccountingJournalEntry, error) {
	return uc.Repo.ListJournalEntries(ctx, planID, empresaID, from, to)
}

// ─── Demonstrative ───────────────────────────────────────────────────────────

type DemonstrativeUseCase struct {
	Repo domainrepo.AccountingRepository
}

func (uc *DemonstrativeUseCase) Create(ctx context.Context, d *accountingEntity.AccountingDemonstrative) (*accountingEntity.AccountingDemonstrative, error) {
	return uc.Repo.CreateDemonstrative(ctx, d)
}

func (uc *DemonstrativeUseCase) List(ctx context.Context) ([]*accountingEntity.AccountingDemonstrative, error) {
	return uc.Repo.ListDemonstratives(ctx)
}

func (uc *DemonstrativeUseCase) AddItem(ctx context.Context, item *accountingEntity.AccountingDemonstrativeItem) (*accountingEntity.AccountingDemonstrativeItem, error) {
	return uc.Repo.CreateDemonstrativeItem(ctx, item)
}

// ─── ECD Use Case ─────────────────────────────────────────────────────────────

type ECDUseCase struct {
	Repo domainrepo.AccountingRepository
}

type ECDRequest struct {
	PlanID    int64
	EmpresaID int
	From      time.Time
	To        time.Time
	Empresa   ecd.ECDEmpresa
	Livros    []ecd.ECDLivro
}

func (uc *ECDUseCase) GenerateECD(ctx context.Context, req ECDRequest) (string, error) {
	plan, err := uc.Repo.GetAccountingPlan(ctx, req.PlanID)
	if err != nil {
		return "", fmt.Errorf("loading plan: %w", err)
	}

	accounts, err := uc.Repo.ListAccountingAccountsByPlan(ctx, req.PlanID)
	if err != nil {
		return "", fmt.Errorf("loading accounts: %w", err)
	}

	entries, err := uc.Repo.ListJournalEntries(ctx, req.PlanID, req.EmpresaID, req.From, req.To)
	if err != nil {
		return "", fmt.Errorf("loading entries: %w", err)
	}

	contas := make([]ecd.ECDConta, 0, len(accounts))
	numeroDaConta := make(map[int64]string, len(accounts))
	for _, a := range accounts {
		numeroDaConta[a.ID] = a.AccountNumber
		tipoCta := "A"
		if !a.IsAnalytic {
			tipoCta = "S"
		}
		rc := ""
		if a.ReducedCode != nil {
			rc = *a.ReducedCode
		}
		contas = append(contas, ecd.ECDConta{
			CodCta:  a.AccountNumber,
			CodECD:  a.AccountNumber,
			TipoCta: tipoCta,
			DescCta: a.Description,
			CtaRef:  rc,
		})
	}

	lancamentos := make([]ecd.ECDLancamento, 0, len(entries))
	for _, e := range entries {
		// I250 cita a conta pelo mesmo código do I050, não pelo id interno.
		debito, okD := numeroDaConta[e.DebitAccountID]
		credito, okC := numeroDaConta[e.CreditAccountID]
		if !okD || !okC {
			return "", fmt.Errorf("o lançamento %s usa conta fora do plano de contas da ECD", e.EntryNumber)
		}
		lancamentos = append(lancamentos, ecd.ECDLancamento{
			NumLcto:  e.EntryNumber,
			DtLcto:   e.EntryDate,
			CodHist:  e.HistoryCode,
			DescHist: e.Description,
			Partidas: []ecd.ECDPartida{
				{CodCta: debito, VlLcto: e.Value, IndDC: "D"},
				{CodCta: credito, VlLcto: e.Value, IndDC: "C"},
			},
		})
	}

	params := ecd.ECDParams{
		Empresa: req.Empresa,
		Periodo: ecd.ECDPeriodo{
			DataInicial: req.From,
			DataFinal:   req.To,
		},
		Plano: ecd.ECDPlano{
			Numero:    plan.PlanNumber,
			Descricao: plan.Description,
		},
		Contas:      contas,
		Livros:      req.Livros,
		Lancamentos: lancamentos,
	}

	return ecd.Generate(params), nil
}
