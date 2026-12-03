package arquivo

import (
	"strings"
	"testing"
)

func vinc(id int64, sha string, tam int64, tipo, status string, emOF bool) VinculoNoEspaco {
	return VinculoNoEspaco{VinculoID: id, SHA256: sha, Tamanho: tam, DocumentoTipo: tipo, StatusRevisao: status, EmOF: emOF,
		DocumentoCodigo: "DOC", Nome: sha + ".pdf"}
}

func TestMontarUsoContaCadaConteudoUmaVezNaSituacaoMaisForte(t *testing.T) {
	u := MontarUso([]VinculoNoEspaco{
		vinc(1, "a", 100, "DESENHO", "VIGENTE", false),
		vinc(2, "a", 100, "DESENHO", "OBSOLETA", false), // mesmo conteúdo da vigente: não libera
		vinc(3, "b", 50, "DESENHO", "OBSOLETA", true),   // em OF
		vinc(4, "c", 30, "NORMA", "OBSOLETA", false),    // removível
		vinc(5, "c", 30, "NORMA", "OBSOLETA", false),    // outra revisão obsoleta com o mesmo conteúdo
		vinc(6, "d", 20, "IT", "RASCUNHO", false),
	}, []ConteudoSolto{{SHA256: "e", Tamanho: 7}, {SHA256: "a", Tamanho: 100}}, 9, 1, 2)

	sit := map[string]Fatia{}
	var total int64
	for _, f := range u.PorSituacao {
		sit[f.Chave] = f
		total += f.Bytes
	}
	if sit["VIGENTE"].Bytes != 100 || sit["OBSOLETA_EM_OF"].Bytes != 50 || sit["OBSOLETA_REMOVIVEL"].Bytes != 30 ||
		sit["RASCUNHO"].Bytes != 20 || sit["SEM_VINCULO"].Bytes != 7 || sit["ENVIO_EM_ANDAMENTO"].Bytes != 9 || total != 216 {
		t.Fatalf("por situação: %+v", u.PorSituacao)
	}
	if u.PorSituacao[0].Chave != "VIGENTE" || u.PorSituacao[len(u.PorSituacao)-1].Chave != "ENVIO_EM_ANDAMENTO" {
		t.Fatalf("ordem das situações: %+v", u.PorSituacao)
	}
	if u.PorTipo[0].Chave != "DESENHO" || u.PorTipo[0].Bytes != 150 {
		t.Fatalf("por tipo: %+v", u.PorTipo)
	}
	if len(u.Removiveis) != 2 || u.RemoviveisBytes != 30 {
		t.Fatalf("removíveis: %+v %d", u.Removiveis, u.RemoviveisBytes)
	}
	if len(u.Maiores) != 2 || u.Maiores[0].SHA256 != "a" || u.Maiores[0].Usos != 2 || u.Maiores[0].Situacao != Vigente {
		t.Fatalf("maiores: %+v", u.Maiores)
	}
	vazio := MontarUso(nil, nil, 0, 0, 10)
	if vazio.PorSituacao == nil || vazio.PorTipo == nil || vazio.Maiores == nil || vazio.Removiveis == nil {
		t.Fatal("listas vazias devem sair como [] no JSON")
	}
}

func TestConferirRemocao(t *testing.T) {
	if err := ConferirRemocao(vinc(1, "a", 1, "NORMA", "OBSOLETA", false), false); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		v        VinculoNoEspaco
		removido bool
		quer     string
	}{
		{vinc(1, "a", 1, "NORMA", "VIGENTE", false), false, "vigente"},
		{vinc(1, "a", 1, "NORMA", "RASCUNHO", false), false, "rascunho"},
		{vinc(1, "a", 1, "NORMA", "OBSOLETA", true), false, "ordem de produção"},
		{vinc(1, "a", 1, "NORMA", "OBSOLETA", false), true, "já foi removido"},
	} {
		if err := ConferirRemocao(c.v, c.removido); err == nil || !strings.Contains(err.Error(), c.quer) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if _, err := MotivoDaRemocao("  ok  "); err == nil {
		t.Error("motivo curto aceito")
	}
	if m, err := MotivoDaRemocao("  revisão substituída  "); err != nil || m != "revisão substituída" {
		t.Errorf("motivo: %q %v", m, err)
	}
	if _, err := MotivoDaRemocao(strings.Repeat("x", 501)); err == nil {
		t.Error("motivo longo aceito")
	}
}
