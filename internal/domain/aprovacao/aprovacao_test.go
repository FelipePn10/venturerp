package aprovacao

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func dp(s string) *decimal.Decimal { d := decimal.RequireFromString(s); return &d }
func ip(v int64) *int64            { return &v }

func politicaTeste() Politica {
	return Politica{Tipo: LiberacaoCredito, Ativa: true, Segregacao: true, Niveis: []Nivel{
		{ValorAte: dp("10000"), PerfilID: ip(1)},
		{ValorAte: dp("50000"), PerfilID: ip(2)},
		{PerfilID: ip(3)},
	}}
}

func TestPoliticaValidaENiveisEmEscalada(t *testing.T) {
	p := politicaTeste()
	if err := p.Validar(); err != nil {
		t.Fatal(err)
	}
	for valor, esperado := range map[string]int{"5000": 1, "10000": 1, "10000.01": 2, "50000": 2, "900000": 3} {
		if got := p.NiveisExigidos(decimal.RequireFromString(valor)); got != esperado {
			t.Errorf("valor %s: %d níveis, esperado %d", valor, got, esperado)
		}
	}
	ruins := []Politica{
		{Tipo: "X", Niveis: []Nivel{{PerfilID: ip(1)}}},
		{Tipo: LiberacaoCredito},
		{Tipo: LiberacaoCredito, Niveis: []Nivel{{PerfilID: ip(1)}, {PerfilID: ip(2)}}},
		{Tipo: LiberacaoCredito, Niveis: []Nivel{{ValorAte: dp("100"), PerfilID: ip(1)}, {ValorAte: dp("50"), PerfilID: ip(2)}}},
		{Tipo: LiberacaoCredito, Niveis: []Nivel{{PerfilID: ip(1), UserID: &uuid.Nil}}},
	}
	for i, r := range ruins {
		if r.Validar() == nil {
			t.Errorf("política ruim %d aceita", i)
		}
	}
}

func TestSegregacaoEAprovador(t *testing.T) {
	p := politicaTeste()
	_ = p.Validar()
	pedinte, aprovador1, aprovador2 := uuid.New(), uuid.New(), uuid.New()
	s := Solicitacao{Status: Pendente, NivelAtual: 1, NiveisExigidos: 2, Solicitante: pedinte}
	if ConferirAprovador(p, s, pedinte, true, nil) == nil {
		t.Fatal("quem pediu não aprova")
	}
	if ConferirAprovador(p, s, aprovador1, false, nil) == nil {
		t.Fatal("sem o perfil do nível não aprova")
	}
	if err := ConferirAprovador(p, s, aprovador1, true, nil); err != nil {
		t.Fatal(err)
	}
	s.NivelAtual = 2
	s.Eventos = []Evento{{Evento: "APROVADA_NIVEL", Ator: aprovador1}}
	if ConferirAprovador(p, s, aprovador1, true, nil) == nil {
		t.Fatal("a mesma pessoa não aprova dois níveis")
	}
	if err := ConferirAprovador(p, s, aprovador2, true, nil); err != nil {
		t.Fatal(err)
	}
	p.Segregacao = false
	s.NivelAtual = 1
	s.Eventos = nil
	if err := ConferirAprovador(p, s, pedinte, true, nil); err != nil {
		t.Fatalf("sem segregação quem pediu pode aprovar: %v", err)
	}
	s.Status = Aprovada
	if ConferirAprovador(p, s, aprovador2, true, nil) == nil {
		t.Fatal("solicitação concluída não se aprova de novo")
	}
}

func TestNivelDoGestor(t *testing.T) {
	perfil := int64(7)
	p := Politica{Tipo: RequisicaoMaterial, Segregacao: true, Niveis: []Nivel{{Gestor: true}}}
	if err := p.Validar(); err != nil {
		t.Fatalf("nível só do gestor é válido: %v", err)
	}
	u := uuid.New()
	if (&Politica{Tipo: RequisicaoMaterial, Niveis: []Nivel{{Gestor: true, UserID: &u}}}).Validar() == nil {
		t.Fatal("nível do gestor com usuário aceito")
	}
	pedinte, gestor, outro := uuid.New(), uuid.New(), uuid.New()
	s := Solicitacao{Status: Pendente, NivelAtual: 1, NiveisExigidos: 1, Solicitante: pedinte}
	if err := ConferirAprovador(p, s, gestor, false, &gestor); err != nil {
		t.Fatalf("o gestor aprova: %v", err)
	}
	if ConferirAprovador(p, s, outro, true, &gestor) == nil {
		t.Fatal("com gestor, o perfil não aprova no lugar dele")
	}
	if ConferirAprovador(p, s, outro, true, nil) == nil {
		t.Fatal("sem gestor e sem substituto ninguém aprova")
	}
	p.Niveis[0].PerfilID = &perfil
	if err := ConferirAprovador(p, s, outro, true, nil); err != nil {
		t.Fatalf("sem gestor, o perfil substituto aprova: %v", err)
	}
	if ConferirAprovador(p, s, pedinte, true, &pedinte) == nil {
		t.Fatal("segregação: quem pediu não aprova nem sendo o próprio gestor")
	}
}

func TestConferirDelegado(t *testing.T) {
	perfil := int64(7)
	titular, substituto, solicitante := uuid.New(), uuid.New(), uuid.New()
	p := Politica{Segregacao: true, Niveis: []Nivel{{Ordem: 1, UserID: &titular}, {Ordem: 2, PerfilID: &perfil}}}
	s := Solicitacao{Status: Pendente, NivelAtual: 1, NiveisExigidos: 2, Solicitante: solicitante}
	if err := ConferirDelegado(p, s, substituto, titular, false, nil); err != nil {
		t.Fatalf("substituto do aprovador do nível 1: %v", err)
	}
	if err := ConferirDelegado(p, s, substituto, uuid.New(), false, nil); err == nil {
		t.Fatal("substituto de quem não aprova o nível aprovou")
	}
	if err := ConferirDelegado(p, Solicitacao{Status: Pendente, NivelAtual: 1, Solicitante: substituto}, substituto, titular, false, nil); err == nil {
		t.Fatal("o substituto aprovou o que ele mesmo pediu")
	}
	// Nível 2 (perfil): o titular, que aprovou o 1 pelo substituto, não aprova o 2.
	s.NivelAtual = 2
	s.Eventos = []Evento{{Evento: "APROVADA_NIVEL", Ator: substituto, EmNomeDe: &titular}}
	if err := ConferirAprovador(p, s, titular, true, nil); err == nil {
		t.Fatal("o titular aprovou dois níveis (um pelo substituto)")
	}
	if err := ConferirDelegado(p, s, substituto, uuid.New(), true, nil); err == nil {
		t.Fatal("o substituto aprovou dois níveis")
	}
	hoje := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	for nome, d := range map[string]Delegacao{
		"mesma pessoa":  {Titular: titular, Substituto: titular, Inicio: hoje, Fim: hoje},
		"invertida":     {Titular: titular, Substituto: substituto, Inicio: hoje, Fim: hoje.AddDate(0, 0, -1)},
		"no passado":    {Titular: titular, Substituto: substituto, Inicio: hoje.AddDate(0, 0, -9), Fim: hoje.AddDate(0, 0, -1)},
		"mais de 1 ano": {Titular: titular, Substituto: substituto, Inicio: hoje, Fim: hoje.AddDate(1, 0, 2)},
	} {
		if err := d.Validar(hoje); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
}
