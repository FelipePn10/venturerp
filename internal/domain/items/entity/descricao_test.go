package entity

import "testing"

func TestDescricaoUsaATecnicaOuONome(t *testing.T) {
	casos := []struct {
		nome, tecnica, quer string
	}{
		{"Parafuso", "", "Parafuso"},
		{" Parafuso ", "   ", "Parafuso"},
		{"Parafuso", "PARAF SEXT M8x20 ZB", "PARAF SEXT M8x20 ZB"},
	}
	for _, c := range casos {
		i := &Item{Name: c.nome, PDM: PDM{DescriptionTechnique: c.tecnica}}
		if got := i.Descricao(); got != c.quer {
			t.Errorf("Descricao(nome=%q, técnica=%q) = %q, quer %q", c.nome, c.tecnica, got, c.quer)
		}
	}
}

func TestNormalizarDescricaoTecnica(t *testing.T) {
	assinatura := "abc"
	casos := []struct {
		caso                          string
		nome, tecnica                 string // depois de aplicar a alteração
		nomeAnterior, tecnicaAnterior string // o que estava gravado
		assinatura                    *string
		quer                          string
	}{
		{caso: "criação com a cópia do nome", nome: "X", tecnica: "X", quer: ""},
		{caso: "criação com a cópia do nome e espaços", nome: "X ", tecnica: " X", quer: ""},
		{caso: "criação com descrição própria", nome: "X", tecnica: "X técnico", quer: "X técnico"},
		{caso: "criação sem descrição", nome: "X", tecnica: "", quer: ""},
		// Cadastro antigo: a cópia "X" ficou gravada. A tela reenvia "X" ao trocar o nome.
		{caso: "renomeia com a cópia antiga reenviada", nome: "Y", tecnica: "X", nomeAnterior: "X", tecnicaAnterior: "X", quer: ""},
		{caso: "renomeia sem mexer na descrição (sem PDM no corpo)", nome: "Y", tecnica: "X", nomeAnterior: "X", tecnicaAnterior: "X", quer: ""},
		{caso: "tela nova manda o nome novo como reserva", nome: "Y", tecnica: "Y", nomeAnterior: "X", tecnicaAnterior: "", quer: ""},
		{caso: "descrição própria sobrevive à troca do nome", nome: "Y", tecnica: "Desc técnica", nomeAnterior: "X", tecnicaAnterior: "Desc técnica", quer: "Desc técnica"},
		{caso: "usuário digita descrição nova junto com o nome", nome: "Y", tecnica: "Nova", nomeAnterior: "X", tecnicaAnterior: "X", quer: "Nova"},
		{caso: "padrão PDM não é tocado", nome: "X", tecnica: "X", assinatura: &assinatura, quer: "X"},
		{caso: "padrão PDM não segue o nome", nome: "Y", tecnica: "X", nomeAnterior: "X", tecnicaAnterior: "X", assinatura: &assinatura, quer: "X"},
	}
	for _, c := range casos {
		t.Run(c.caso, func(t *testing.T) {
			i := &Item{Name: c.nome, PDM: PDM{DescriptionTechnique: c.tecnica, Signature: c.assinatura}}
			i.NormalizarDescricaoTecnica(c.nomeAnterior, c.tecnicaAnterior)
			if i.PDM.DescriptionTechnique != c.quer {
				t.Fatalf("descrição técnica = %q, quer %q", i.PDM.DescriptionTechnique, c.quer)
			}
		})
	}
}
