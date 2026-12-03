package ofdocumento

import (
	"strings"
	"testing"
	"time"
)

func p(v int64) *int64 { return &v }

func TestConsolidar(t *testing.T) {
	cs := Consolidar([]Candidato{
		{DocumentoID: 1, Origem: "ITEM"},
		{DocumentoID: 1, EtapaID: p(10), Origem: "ETAPA"}, // já vale para a OF toda
		{DocumentoID: 2, EtapaID: p(10), Origem: "OPERACAO"},
		{DocumentoID: 2, EtapaID: p(10), Origem: "ETAPA"}, // mesma etapa: fica a ETAPA
		{DocumentoID: 2, EtapaID: p(20), Origem: "OPERACAO"},
	})
	if len(cs) != 3 {
		t.Fatalf("%+v", cs)
	}
	if cs[0].DocumentoID != 1 || cs[0].EtapaID != nil || cs[1].Origem != "ETAPA" || *cs[1].EtapaID != 10 || *cs[2].EtapaID != 20 {
		t.Fatalf("%+v", cs)
	}
}

func TestConferirLiberacao(t *testing.T) {
	if err := ConferirLiberacao([]Candidato{{DocumentoID: 1, Codigo: "IT", ExigeVigente: false}, {DocumentoID: 2, Codigo: "D", ExigeVigente: true, TemVigente: true}}); err != nil {
		t.Fatal(err)
	}
	err := ConferirLiberacao([]Candidato{{DocumentoID: 3, Codigo: "DES-B", ExigeVigente: true}, {DocumentoID: 3, Codigo: "DES-B", ExigeVigente: true, EtapaID: p(1)},
		{DocumentoID: 4, Codigo: "DES-A", ExigeVigente: true}})
	if err == nil || !strings.Contains(err.Error(), "DES-A, DES-B") || strings.Count(err.Error(), "DES-B") != 1 {
		t.Fatalf("%v", err)
	}
}

func TestConferirInicioDaEtapa(t *testing.T) {
	agora := time.Now()
	docs := []Documento{{Codigo: "IT-1", Revisao: 2}, {Codigo: "IT-2", Revisao: 0, EtapaID: p(9)}, {Codigo: "IT-3", Revisao: 1, EtapaID: p(10)}}
	for i := range docs {
		docs[i].ExigeCiencia = true
	}
	if err := ConferirInicioDaEtapa(docs, 10); err == nil || !strings.Contains(err.Error(), "IT-1 rev. 2, IT-3 rev. 1") || strings.Contains(err.Error(), "IT-2") {
		t.Fatalf("%v", err)
	}
	docs[0].CienciaEm, docs[2].CienciaEm = &agora, &agora
	if err := ConferirInicioDaEtapa(docs, 10); err != nil {
		t.Fatal(err)
	}
}

func TestMotivoDaAtualizacao(t *testing.T) {
	if _, err := MotivoDaAtualizacao("  ok  "); err == nil {
		t.Fatal("motivo curto aceito")
	}
	if m, err := MotivoDaAtualizacao("  ECO 12  "); err != nil || m != "ECO 12" {
		t.Fatalf("%q %v", m, err)
	}
}
