package repository

import (
	"time"

	"context"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/entity"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type FiscalRepository interface {
	// Fiscal Entries
	CreateEntry(ctx context.Context, e *entity.FiscalEntry) (*entity.FiscalEntry, error)
	CreateEntryItem(ctx context.Context, item *entity.FiscalEntryItem) (*entity.FiscalEntryItem, error)
	GetEntryByID(ctx context.Context, id int64) (*entity.FiscalEntry, error)
	GetEntryItems(ctx context.Context, fiscalEntryID int64) ([]*entity.FiscalEntryItem, error)
	ListEntries(ctx context.Context) ([]*entity.FiscalEntry, error)
	ListEntriesByStatus(ctx context.Context, status entity.FiscalEntryStatus) ([]*entity.FiscalEntry, error)
	UpdateEntryStatus(ctx context.Context, id int64, status entity.FiscalEntryStatus) (*entity.FiscalEntry, error)
	GetNextNFNumber(ctx context.Context) (int64, error)
	// NFNumberExists diz se a empresa já usou esse número na série (série 1 e 001 são a mesma).
	NFNumberExists(ctx context.Context, numero int64, serie string) (bool, error)

	// Fiscal Exits
	CreateExit(ctx context.Context, e *entity.FiscalExit) (*entity.FiscalExit, error)
	CreateExitItem(ctx context.Context, item *entity.FiscalExitItem) (*entity.FiscalExitItem, error)
	GetExitByID(ctx context.Context, id int64) (*entity.FiscalExit, error)
	GetExitItems(ctx context.Context, fiscalExitID int64) ([]*entity.FiscalExitItem, error)
	// RascunhoDeBeneficiamento devolve o rascunho de nota já criado para a remessa de
	// beneficiamento (nulo quando não há). É o que permite RETOMAR um faturamento que
	// falhou no meio, em vez de criar outra nota ao repetir — não há transação
	// possível entre o módulo fiscal e o razão de material de terceiro.
	RascunhoDeBeneficiamento(ctx context.Context, remessaID int64) (*entity.FiscalExit, error)
	ListExits(ctx context.Context) ([]*entity.FiscalExit, error)
	ListExitsByStatus(ctx context.Context, status entity.FiscalExitStatus) ([]*entity.FiscalExit, error)
	UpdateExitStatus(ctx context.Context, id int64, status entity.FiscalExitStatus) (*entity.FiscalExit, error)
	UpdateExitAuthorization(ctx context.Context, id int64, chaveAcesso, protocolo, focusRef, xmlPath, danfePath string) (*entity.FiscalExit, error)
	// ExitXML: as cópias guardadas do XML autorizado e do XML do cancelamento
	// ("" quando ainda não há).
	ExitXML(ctx context.Context, id int64) (autorizado, cancelamento string, err error)
	SaveExitXML(ctx context.Context, id int64, xml string) error
	SaveExitCancelXML(ctx context.Context, id int64, xml string) error
	// UpdateExitNumbering grava o número e a série que a SEFAZ autorizou (a
	// Focus numera a nota; o número do rascunho é provisório).
	UpdateExitNumbering(ctx context.Context, id, numero int64, serie string) error
	CancelExitWithMotivo(ctx context.Context, id int64, motivo string, userID uuid.UUID) (*entity.FiscalExit, error)

	// Fiscal Config
	GetFiscalConfig(ctx context.Context) (*entity.FiscalConfig, error)
	UpdateFiscalConfig(ctx context.Context, cfg *entity.FiscalConfig) (*entity.FiscalConfig, error)
	SetBranding(ctx context.Context, logo []byte, logoMime, brandColor string, by uuid.UUID) error

	// NCM Tax Table
	GetNcmTax(ctx context.Context, ncm string) (*entity.NcmTaxTable, error)
	ListNcmTaxes(ctx context.Context) ([]*entity.NcmTaxTable, error)
	UpsertNcmTax(ctx context.Context, n *entity.NcmTaxTable) (*entity.NcmTaxTable, error)
	DeleteNcmTax(ctx context.Context, ncm string) error

	// Tax Scenarios
	ListTaxScenarios(ctx context.Context) ([]*entity.TaxScenario, error)

	// ICMS Tables
	GetICMSInterstate(ctx context.Context, originUF, destUF string) (*decimal.Decimal, error)
	GetICMSInternal(ctx context.Context, uf string, em time.Time) (*decimal.Decimal, *decimal.Decimal, error)
	ListICMSInterstate(ctx context.Context) (map[string]decimal.Decimal, error)
	ListICMSInternal(ctx context.Context, em time.Time) (map[string]struct{ ICMS, FCP decimal.Decimal }, error)
	UpsertICMSInterstate(ctx context.Context, originUF, destUF string, aliq decimal.Decimal) error
	UpsertICMSInternal(ctx context.Context, uf string, aliqICMS, aliqFCP decimal.Decimal) error

	// Focus NF-e Logs
	SaveFocusLog(ctx context.Context, fiscalExitID int64, endpoint, method, reqBody, respBody string, statusCode, durationMs int) error

	// Carta de Correção (CC-e)
	SaveCartaCorrecao(ctx context.Context, fiscalExitID int64, texto, focusRef string, userID uuid.UUID) (int, error)
	ListCartasCorrecao(ctx context.Context, fiscalExitID int64) ([]*entity.CartaCorrecao, error)

	// CT-e
	CreateCTe(ctx context.Context, c *entity.FiscalCTe) (*entity.FiscalCTe, error)
	GetCTeByID(ctx context.Context, id int64) (*entity.FiscalCTe, error)
	ListCTe(ctx context.Context) ([]*entity.FiscalCTe, error)
	UpdateCTeStatus(ctx context.Context, id int64, status string) (*entity.FiscalCTe, error)
	UpdateCTeAuthorization(ctx context.Context, id int64, chaveAcesso, protocolo, focusRef string) (*entity.FiscalCTe, error)
}
