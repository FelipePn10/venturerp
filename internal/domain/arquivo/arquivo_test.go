package arquivo

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func stlBinario(triangulos uint32) ([]byte, int64) {
	cab := make([]byte, 84)
	copy(cab, "solid exportado pelo CAD") // binário que começa com "solid"
	binary.LittleEndian.PutUint32(cab[80:], triangulos)
	return cab, 84 + 50*int64(triangulos)
}

func TestClassificarConfereExtensaoEConteudo(t *testing.T) {
	stl, tamSTL := stlBinario(1200)
	iges := []byte(strings.Repeat(" ", 72) + "S      1\n")
	casos := []struct {
		nome    string
		cab     []byte
		tamanho int64
		formato Formato
	}{
		{"desenho.PDF", []byte("%PDF-1.7\n%âãÏÓ"), 100, PDF},
		{"foto.jpg", []byte("\xff\xd8\xff\xe0\x00\x10JFIF"), 100, Imagem},
		{"foto.png", []byte("\x89PNG\r\n\x1a\n...."), 100, Imagem},
		{"foto.webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), 100, Imagem},
		{"setup.mp4", []byte("\x00\x00\x00\x18ftypmp42"), 100, Video},
		{"chapa.dxf", []byte("  0\r\nSECTION\r\n  2\r\nHEADER\r\n"), 100, DXF},
		{"chapa.dxf", []byte("999\nexportado\n  0\nSECTION\n"), 100, DXF},
		{"chapa.dwg", []byte("AC1032\x00\x00"), 100, DWG},
		{"peca.stp", []byte("\xef\xbb\xbfISO-10303-21;\nHEADER;"), 100, STEP},
		{"peca.step", []byte("ISO-10303-21;\r\n"), 100, STEP},
		{"peca.igs", iges, 100, IGES},
		{"peca.stl", []byte("solid peca\n facet normal 0 0 1\n"), 100, STL},
		{"peca.stl", stl, tamSTL, STL},
		{"peca.obj", []byte("# Blender\nv 0 0 0\nf 1 2 3\n"), 100, OBJ},
		{"peca.glb", []byte("glTF\x02\x00\x00\x00"), 100, GLTF},
		{"peca.gltf", []byte(" {\"asset\":{\"version\":\"2.0\"}}"), 100, GLTF},
		{"peca.SLDPRT", []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), 100, CADNativo},
		{"instrucao.docx", []byte("PK\x03\x04\x14\x00"), 100, Office},
		{"medidas.csv", []byte("cota;minimo;maximo\n10;9,9;10,1\n"), 100, Texto},
		{"pacote.zip", []byte("PK\x03\x04"), 100, Compacto},
		{"remessa.rem", []byte("34100000      0811\xc7ALDEIRARIA S\xc3O JO\xc3O"), 100, Texto}, // Latin-1
		{"retorno.RET", []byte("34100011300030 A000"), 100, Texto},
	}
	for _, c := range casos {
		cls, err := Classificar(c.nome, c.cab, c.tamanho)
		if err != nil {
			t.Errorf("%s: %v", c.nome, err)
			continue
		}
		if cls.Formato != c.formato || cls.MIME == "" {
			t.Errorf("%s: formato %s mime %q, queria %s", c.nome, cls.Formato, cls.MIME, c.formato)
		}
	}
}

func TestClassificarRecusa(t *testing.T) {
	casos := []struct {
		nome, trecho string
		cab          []byte
	}{
		{"virus.exe", "não permitido", []byte("MZ\x90\x00")},
		{"semextensao", "sem extensão", []byte("%PDF-1.4")},
		{"script.sh", "não permitido", []byte("#!/bin/sh")},
		{"desenho.pdf", "não confere", []byte("MZ\x90\x00 executável renomeado")},
		{"desenho.pdf", "não confere", []byte("<html><script>")},
		{"foto.jpg", "não confere", []byte("\x89PNG\r\n\x1a\n")},
		{"medidas.csv", "não confere", []byte("#!/usr/bin/env python\n")},
		{"medidas.txt", "não confere", []byte("texto\x00binario")},
		{"remessa.rem", "não confere", []byte("MZ\x90\x00binario")},
		{"peca.step", "não confere", []byte("solid peca")},
		{"chapa.dxf", "não confere", []byte("SECTION\n0\n")},
	}
	for _, c := range casos {
		if _, err := Classificar(c.nome, c.cab, 100); err == nil || !strings.Contains(err.Error(), c.trecho) {
			t.Errorf("%s: queria recusa com %q, veio %v", c.nome, c.trecho, err)
		}
	}
	// STL binário com tamanho que não bate com a contagem de triângulos e sem
	// "solid" textual válido: recusado.
	cab, tam := stlBinario(10)
	cab[0] = 0
	if _, err := Classificar("peca.stl", cab, tam+7); err == nil {
		t.Error("STL binário com tamanho divergente passou")
	}
}

func TestNomeDoArquivo(t *testing.T) {
	if n, err := NomeDoArquivo("  Desenho rev B.pdf "); err != nil || n != "Desenho rev B.pdf" {
		t.Fatalf("nome limpo: %q %v", n, err)
	}
	for _, ruim := range []string{"", "..", "../etc/passwd.pdf", `C:\temp\a.pdf`, "a\x00.pdf", strings.Repeat("a", 260) + ".pdf", "planilha.xlsm"} {
		if _, err := NomeDoArquivo(ruim); err == nil {
			t.Errorf("nome %q deveria ser recusado", ruim)
		}
	}
}

func TestNovoEnvioConfereTamanhoECota(t *testing.T) {
	ator := uuid.New()
	agora := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	p := Parametros{CotaBytes: 1 << 30, TamanhoMaximo: 100 << 20, UsadoBytes: 1<<30 - 50<<20}
	e, err := NovoEnvio("peca.step", 40<<20, "", p, ator, agora)
	if err != nil {
		t.Fatal(err)
	}
	if e.ExpiraEm != agora.Add(ValidadeDoEnvio) || e.TamanhoDaParte != TamanhoDaParte || e.Recebido != 0 {
		t.Fatalf("envio: %+v", e)
	}
	if _, err := NovoEnvio("peca.step", 60<<20, "", p, ator, agora); err == nil || !strings.Contains(err.Error(), "não cabe") {
		t.Fatalf("cota estourada passou: %v", err)
	}
	if _, err := NovoEnvio("peca.step", 101<<20, "", Parametros{CotaBytes: 1 << 40, TamanhoMaximo: 100 << 20}, ator, agora); err == nil || !strings.Contains(err.Error(), "máximo") {
		t.Fatalf("arquivo acima do máximo passou: %v", err)
	}
	if _, err := NovoEnvio("peca.step", 0, "", p, ator, agora); err == nil {
		t.Fatal("arquivo vazio passou")
	}
	if _, err := NovoEnvio("peca.step", 10, "xyz", p, ator, agora); err == nil {
		t.Fatal("sha256 inválido passou")
	}
	if e, err := NovoEnvio("peca.step", 10, strings.Repeat("AB", 32), p, ator, agora); err != nil || e.SHA256Informado != strings.Repeat("ab", 32) {
		t.Fatalf("sha256 em maiúsculas deveria ser normalizado: %v", err)
	}
}

func TestConferirParte(t *testing.T) {
	ator := uuid.New()
	agora := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	e := &Envio{Tamanho: 20 << 20, Recebido: 8 << 20, CriadoPor: ator, ExpiraEm: agora.Add(time.Hour)}
	if err := e.ConferirParte(8<<20, 8<<20, ator, agora); err != nil {
		t.Fatal(err)
	}
	ruins := []struct {
		inicio, tamanho int64
		ator            uuid.UUID
		quando          time.Time
		trecho          string
	}{
		{8 << 20, 1, uuid.New(), agora, "outro usuário"},
		{8 << 20, 1, ator, agora.Add(2 * time.Hour), "expirou"},
		{0, 1, ator, agora, "deveria começar"},
		{16 << 20, 1, ator, agora, "deveria começar"},
		{8 << 20, 9 << 20, ator, agora, "8 MB"},
		{8 << 20, 0, ator, agora, "8 MB"},
	}
	for _, r := range ruins {
		if err := e.ConferirParte(r.inicio, r.tamanho, r.ator, r.quando); err == nil || !strings.Contains(err.Error(), r.trecho) {
			t.Errorf("%+v: queria %q, veio %v", r, r.trecho, err)
		}
	}
	e.Recebido = 16 << 20
	if err := e.ConferirParte(16<<20, 8<<20, ator, agora); err == nil || !strings.Contains(err.Error(), "passa do tamanho") {
		t.Fatalf("parte além do fim passou: %v", err)
	}
	if err := e.PodeConcluir(ator, agora); err == nil || !strings.Contains(err.Error(), "faltam") {
		t.Fatalf("concluir incompleto passou: %v", err)
	}
	e.Recebido = e.Tamanho
	if err := e.PodeConcluir(ator, agora); err != nil {
		t.Fatal(err)
	}
}

func TestLegivel(t *testing.T) {
	for n, want := range map[int64]string{10: "10 bytes", 2048: "2 KB", 5 << 20: "5,0 MB", 3 << 30: "3,0 GB"} {
		if got := Legivel(n); got != want {
			t.Errorf("Legivel(%d) = %q, queria %q", n, got, want)
		}
	}
}

func TestReservaDoDisco(t *testing.T) {
	if ReservaDoDisco(10<<30) != 2<<30 || ReservaDoDisco(100<<30) != 10<<30 {
		t.Fatalf("reserva: %d / %d", ReservaDoDisco(10<<30), ReservaDoDisco(100<<30))
	}
	casos := []struct {
		livre, total, gravar int64
		ok                   bool
	}{
		{livre: 50 << 30, total: 100 << 30, gravar: 1 << 30, ok: true},
		{livre: 11 << 30, total: 100 << 30, gravar: 1 << 30, ok: true},  // sobra exatamente a reserva
		{livre: 11 << 30, total: 100 << 30, gravar: 2 << 30, ok: false}, // furaria a reserva
		{livre: 3 << 30, total: 10 << 30, gravar: 2 << 30, ok: false},   // disco pequeno: piso de 2 GB
		{livre: 0, total: 0, gravar: 1 << 30, ok: true},                 // disco desconhecido não trava
	}
	for _, c := range casos {
		if err := ConferirDisco(c.livre, c.total, c.gravar); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
