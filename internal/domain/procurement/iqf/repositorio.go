package iqf

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Repositorio lê os recebimentos e guarda critérios e correções, sempre na
// empresa da sessão.
type Repositorio interface {
	// Criterios da empresa (Padrao quando não configurados).
	Criterios(ctx context.Context) (Criterios, error)
	SalvarCriterios(ctx context.Context, c Criterios, ator uuid.UUID) error
	// Recebimentos: os eventos avaliados dos fornecedores (notas aprovadas,
	// recebimentos físicos pelo pedido e divergências da doca que afetam o IQF)
	// com a data entre de e ate (inclusive), com as correções do avaliador.
	Recebimentos(ctx context.Context, fornecedores []int64, de, ate time.Time) ([]Fatos, error)
	// RNCPorMes: RNC/CAPA de origem FORNECEDOR abertas no período, por
	// fornecedor e mês (AAAA-MM, no fuso da empresa). Canceladas não contam.
	RNCPorMes(ctx context.Context, fornecedores []int64, de, ate time.Time) (map[int64]map[string]int, error)
	// Corrigir grava (ou troca) a nota do avaliador num critério de um
	// recebimento da empresa (Fatos.Chave). Devolve ErrRecebimentoNaoEncontrado
	// se a chave não é um recebimento avaliável da empresa.
	Corrigir(ctx context.Context, recebimento string, c Criterio, nota decimal.Decimal, motivo string, ator uuid.UUID) error
	// RemoverCorrecao volta à nota calculada; a trilha guarda quem desfez.
	RemoverCorrecao(ctx context.Context, recebimento string, c Criterio, ator uuid.UUID) error
	// SalvarChecklist grava (ou troca) o checklist de atendimento de um
	// recebimento da empresa (só NF: e PC:). ErrRecebimentoNaoEncontrado se não é.
	SalvarChecklist(ctx context.Context, recebimento string, c Checklist, ator uuid.UUID) error
	// FornecedoresAvaliados: código e nome dos fornecedores da empresa com
	// algum evento avaliado no período (o painel da VAVF0300).
	FornecedoresAvaliados(ctx context.Context, de, ate time.Time) ([]FornecedorAvaliado, error)
	// LiberadoPorHomologacao: a última homologação do fornecedor na empresa foi
	// decidida à mão (não pelo IQF), aprovada ou condicional, com justificativa e
	// dentro da validade em `hoje` — o que libera a compra da classe D.
	LiberadoPorHomologacao(ctx context.Context, supplierCode int64, hoje time.Time) (bool, error)
	// Detalhe: o recebimento da empresa pela chave (NF:, PC:, DV:) com o que
	// chegou, a inspeção, a divergência e a trilha. ErrRecebimentoNaoEncontrado
	// se a chave não é um recebimento avaliável da empresa.
	Detalhe(ctx context.Context, chave string) (*Detalhe, error)
	// NomeDoFornecedor: a razão social do fornecedor da empresa ("" se não é dela).
	NomeDoFornecedor(ctx context.Context, supplierCode int64) (string, error)
}

// FornecedorAvaliado identifica um fornecedor no painel.
type FornecedorAvaliado struct {
	Code int64
	Nome string
}
