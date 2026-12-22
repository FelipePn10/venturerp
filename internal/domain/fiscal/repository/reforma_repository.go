package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/FelipePn10/panossoerp/internal/domain/fiscal/reforma"
)

// ReformaTributariaRepository guarda a parametrização da reforma tributária:
// a tabela oficial de cClassTrib (nacional, só leitura), as alíquotas por ano e
// o cClassTrib padrão por CFOP (ambos da empresa da sessão), e o retrato do
// grupo IBS/CBS de cada nota transmitida.
type ReformaTributariaRepository interface {
	// AliquotasDoAno devolve o cadastro da empresa para o ano, ou nil.
	AliquotasDoAno(ctx context.Context, ano int) (*reforma.Aliquotas, error)
	ListarAliquotas(ctx context.Context) ([]reforma.AliquotasCadastradas, error)
	SalvarAliquotas(ctx context.Context, ano int, a reforma.Aliquotas, fundamento string, actor uuid.UUID) error
	ExcluirAliquotas(ctx context.Context, ano int) error

	// ListarClassificacoes filtra a tabela oficial por CST e por texto.
	ListarClassificacoes(ctx context.Context, cst, busca string, somenteNFe bool) ([]reforma.ClassificacaoOficial, error)
	BuscarClassificacoes(ctx context.Context, codigos []string) (map[string]reforma.ClassificacaoOficial, error)

	ListarCFOP(ctx context.Context) ([]reforma.CFOPClassificacao, error)
	SalvarCFOP(ctx context.Context, cfop, classTrib string, observacao *string, actor uuid.UUID) error
	ExcluirCFOP(ctx context.Context, cfop string) error

	// CandidatosDaNota devolve, por linha da nota da empresa, o cClassTrib do
	// item, do CFOP e da classificação fiscal vigente na emissão.
	CandidatosDaNota(ctx context.Context, exitID int64) (map[int64]reforma.Candidatos, error)
	// CompraGovDaNota: ente governamental do cliente da nota (0 = não é) e o
	// redutor das compras governamentais do ano da emissão (zero sem cadastro).
	CompraGovDaNota(ctx context.Context, exitID int64) (reforma.CompraGov, error)
	// CreditoPresumidoResiduos: compras de resíduos sólidos (cClassTrib 410016)
	// da competência, com o crédito presumido do art. 170.
	CreditoPresumidoResiduos(ctx context.Context, ano, mes int) ([]reforma.LinhaCreditoPresumido, error)
	// Cadastro da compra governamental: clientes da empresa que são entes e o
	// redutor nacional por ano (global).
	ClientesEntesGovernamentais(ctx context.Context) ([]reforma.ClienteEnte, error)
	DefinirEnteDoCliente(ctx context.Context, code int64, ente *int) error
	ListarRedutoresCompraGov(ctx context.Context) ([]reforma.RedutorDoAno, error)
	SalvarRedutorCompraGov(ctx context.Context, ano int, redutor decimal.Decimal, observacao *string, actor uuid.UUID) error
	// CandidatosDasLinhas faz o mesmo para linhas sem nota, na data dada; o
	// resultado vem na ordem das linhas (DoItem sempre vazio).
	CandidatosDasLinhas(ctx context.Context, data time.Time, linhas []reforma.LinhaCandidata) ([]reforma.Candidatos, error)
	// DefinirClassTribDoItem grava (ou limpa, com nil) o cClassTrib próprio de
	// uma linha de nota ainda não transmitida.
	DefinirClassTribDoItem(ctx context.Context, exitID, itemID int64, classTrib *string) error
	// Parametros devolve o modo da empresa (sem cadastro: automático).
	Parametros(ctx context.Context) (reforma.Parametros, error)
	SalvarParametros(ctx context.Context, p reforma.Parametros, actor uuid.UUID) error

	// FatosDaProntidao levanta o que a prontidão de 2027 avalia (CFOPs usados
	// em notas autorizadas a partir de desde).
	FatosDaProntidao(ctx context.Context, desde time.Time) (reforma.FatosDaEmpresa, error)

	// GravarRetrato registra o que foi transmitido, linha a linha, e os totais.
	GravarRetrato(ctx context.Context, exitID int64, itens []reforma.RetratoItem, totalIBS, totalCBS decimal.Decimal) error
}
