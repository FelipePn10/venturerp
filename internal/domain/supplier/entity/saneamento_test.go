package entity

import (
	"testing"
	"time"
)

func TestPendenciasDoFornecedor(t *testing.T) {
	hoje := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	ie := "1234567890"
	ativa := "ATIVA"
	baixada := "BAIXADA"
	recente := hoje.AddDate(0, -1, 0)
	antiga := hoje.AddDate(0, -7, 0)
	dia := func(d int) *time.Time { v := hoje.AddDate(0, 0, d); return &v }
	completo := func() SaneamentoFornecedor {
		return SaneamentoFornecedor{Code: 1, Name: "Aço", DocumentType: DocumentCNPJ, StateRegistration: &ie,
			ICMSContributor: ICMSContribuinte, TypeKind: KindNormal, TemEndereco: true, TemEmail: true,
			DefaultPaymentMethod: "BOLETO", RegistrationStatus: &ativa, RegistrationCheckedAt: &recente}
	}
	casos := []struct {
		nome  string
		mudar func(*SaneamentoFornecedor)
		quer  map[string]string // código → nível
	}{
		{"cadastro completo", func(*SaneamentoFornecedor) {}, map[string]string{}},
		{"sem endereço e sem e-mail", func(f *SaneamentoFornecedor) { f.TemEndereco, f.TemEmail = false, false },
			map[string]string{"SEM_ENDERECO": NivelAvisa, "SEM_EMAIL": NivelAvisa}},
		{"PIX sem conta", func(f *SaneamentoFornecedor) { f.DefaultPaymentMethod = "PIX" }, map[string]string{"SEM_CONTA_PAGAMENTO": NivelImpede}},
		{"PIX com conta", func(f *SaneamentoFornecedor) { f.DefaultPaymentMethod, f.TemContaPagamento = "PIX", true }, map[string]string{}},
		{"contribuinte sem IE", func(f *SaneamentoFornecedor) { f.StateRegistration = nil }, map[string]string{"IE_OBRIGATORIA": NivelImpede}},
		{"transportadora sem IE", func(f *SaneamentoFornecedor) { f.StateRegistration, f.TypeKind = nil, KindTransportadora }, map[string]string{}},
		{"não contribuinte sem IE", func(f *SaneamentoFornecedor) { f.StateRegistration, f.ICMSContributor = nil, ICMSNaoContribuinte }, map[string]string{}},
		{"baixada na Receita", func(f *SaneamentoFornecedor) { f.RegistrationStatus = &baixada }, map[string]string{"RECEITA_IRREGULAR": NivelImpede}},
		{"Receita nunca consultada", func(f *SaneamentoFornecedor) { f.RegistrationStatus, f.RegistrationCheckedAt = nil, nil },
			map[string]string{"RECEITA_NAO_CONSULTADA": NivelAvisa}},
		{"Receita consultada há 7 meses", func(f *SaneamentoFornecedor) { f.RegistrationCheckedAt = &antiga }, map[string]string{"RECEITA_NAO_CONSULTADA": NivelAvisa}},
		{"CPF não consulta a Receita", func(f *SaneamentoFornecedor) {
			f.DocumentType, f.RegistrationStatus, f.RegistrationCheckedAt, f.StateRegistration, f.ICMSContributor = DocumentCPF, nil, nil, nil, ICMSNaoContribuinte
		}, map[string]string{}},
		{"documentos", func(f *SaneamentoFornecedor) {
			f.Documentos = []DocumentoValidade{{Tipo: "CND_FEDERAL", ValidUntil: dia(-1)}, {Tipo: "ISO9001", ValidUntil: dia(10)},
				{Tipo: "ALVARA", ValidUntil: nil}, {Tipo: "CNDT", ValidUntil: dia(90)}}
		}, map[string]string{"DOCUMENTO_VENCIDO": NivelAvisa, "DOCUMENTO_A_VENCER": NivelAvisa}},
	}
	for _, c := range casos {
		f := completo()
		c.mudar(&f)
		got := map[string]string{}
		for _, p := range PendenciasDoFornecedor(f, hoje, 30) {
			if p.Mensagem == "" || p.ComoResolver == "" {
				t.Errorf("%s: pendência %s sem mensagem ou como resolver", c.nome, p.Codigo)
			}
			got[p.Codigo] = p.Nivel
		}
		if len(got) != len(c.quer) {
			t.Errorf("%s: pendências %v, quer %v", c.nome, got, c.quer)
			continue
		}
		for k, v := range c.quer {
			if got[k] != v {
				t.Errorf("%s: %s = %q, quer %q", c.nome, k, got[k], v)
			}
		}
	}
}
