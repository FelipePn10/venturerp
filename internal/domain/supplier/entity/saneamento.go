package entity

import (
	"fmt"
	"strings"
	"time"
)

// Pendências do cadastro de fornecedor: só o que trava ou atrapalha um fluxo
// (pedido, nota de entrada, pagamento) ou que a lei cobra (situação na
// Receita, certidões). Cada uma diz como resolver.

const (
	NivelImpede = "IMPEDE" // trava um fluxo ou expõe a empresa (nota inidônea)
	NivelAvisa  = "AVISA"  // vale corrigir; não para nada hoje
)

// DocumentoValidade é o que a pendência lê de cada documento ativo.
type DocumentoValidade struct {
	ID         int64
	Tipo       string
	ValidUntil *time.Time
}

// SaneamentoFornecedor é o que a pendência lê de cada fornecedor ativo.
type SaneamentoFornecedor struct {
	Code                  int64
	Name                  string
	DocumentType          DocumentType
	DocumentNumber        string
	StateRegistration     *string
	ICMSContributor       ICMSContributor
	TypeKind              SupplierKind
	TemEndereco           bool
	TemEmail              bool // e-mail do fornecedor ou de algum contato
	DefaultPaymentMethod  PaymentMethod
	TemContaPagamento     bool // conta ou PIX ativo
	RegistrationStatus    *string
	RegistrationCheckedAt *time.Time
	Blocked               bool
	Documentos            []DocumentoValidade
}

type PendenciaCadastro struct {
	Codigo       string `json:"codigo"`
	Nivel        string `json:"nivel"`
	Mensagem     string `json:"mensagem"`
	ComoResolver string `json:"como_resolver"`
}

// NomeDocumento: o tipo do documento como o usuário o chama.
func NomeDocumento(tipo string) string {
	switch tipo {
	case "CND_FEDERAL":
		return "CND federal"
	case "CNDT":
		return "CNDT (débitos trabalhistas)"
	case "CRF_FGTS":
		return "CRF do FGTS"
	case "ISO9001":
		return "ISO 9001"
	case "IATF16949":
		return "IATF 16949"
	case "ISO14001":
		return "ISO 14001"
	case "LICENCA_AMBIENTAL":
		return "licença ambiental"
	case "ALVARA":
		return "alvará"
	default:
		return "documento"
	}
}

// PendenciasDoFornecedor aponta o que falta no cadastro de um fornecedor.
func PendenciasDoFornecedor(f SaneamentoFornecedor, hoje time.Time, diasAviso int) []PendenciaCadastro {
	var out []PendenciaCadastro
	add := func(cod, nivel, msg, como string) {
		out = append(out, PendenciaCadastro{Codigo: cod, Nivel: nivel, Mensagem: msg, ComoResolver: como})
	}
	if !f.TemEndereco {
		add("SEM_ENDERECO", NivelAvisa, "sem endereço: o pedido de compra sai sem o endereço do fornecedor",
			"cadastre o endereço na aba Endereços ou use Consultar Receita")
	}
	if !f.TemEmail {
		add("SEM_EMAIL", NivelAvisa, "sem e-mail: o pedido de compra não pode ser enviado ao fornecedor",
			"cadastre um e-mail no fornecedor ou num contato")
	}
	if (f.DefaultPaymentMethod == "PIX" || f.DefaultPaymentMethod == "TRANSFERENCIA") && !f.TemContaPagamento {
		add("SEM_CONTA_PAGAMENTO", NivelImpede, "paga por PIX/transferência, mas sem conta nem chave PIX: a remessa ao banco não paga",
			"cadastre a conta ou a chave PIX na aba Financeiro")
	}
	if f.TypeKind.RequiresStateRegistration() && f.ICMSContributor.OuPadrao().RequiresStateRegistration() &&
		(f.StateRegistration == nil || strings.TrimSpace(*f.StateRegistration) == "") {
		add("IE_OBRIGATORIA", NivelImpede, "contribuinte de ICMS sem inscrição estadual",
			"informe a inscrição estadual na aba Fiscal, ou marque o fornecedor como não contribuinte ou isento")
	}
	if f.DocumentType == DocumentCNPJ {
		status := ""
		if f.RegistrationStatus != nil {
			status = strings.ToUpper(strings.TrimSpace(*f.RegistrationStatus))
		}
		if status != "" && status != "ATIVA" {
			add("RECEITA_IRREGULAR", NivelImpede, fmt.Sprintf("CNPJ %s na Receita: a nota desse fornecedor é inidônea", status),
				"confira na Receita e bloqueie o fornecedor se a situação se confirmar")
		}
		if f.RegistrationCheckedAt == nil || f.RegistrationCheckedAt.Before(hoje.AddDate(0, -6, 0)) {
			add("RECEITA_NAO_CONSULTADA", NivelAvisa, "situação na Receita não conferida nos últimos 6 meses",
				"use Consultar Receita no cadastro do fornecedor")
		}
	}
	for _, d := range f.Documentos {
		switch SituacaoDocumento(d.ValidUntil, hoje, diasAviso) {
		case "VENCIDO":
			add("DOCUMENTO_VENCIDO", NivelAvisa, fmt.Sprintf("%s venceu em %s", NomeDocumento(d.Tipo), d.ValidUntil.Format("02/01/2006")),
				"peça o documento novo ao fornecedor e atualize na aba Documentos")
		case "A_VENCER":
			add("DOCUMENTO_A_VENCER", NivelAvisa, fmt.Sprintf("%s vence em %s", NomeDocumento(d.Tipo), d.ValidUntil.Format("02/01/2006")),
				"peça a renovação ao fornecedor")
		}
	}
	return out
}
