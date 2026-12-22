package reforma

import (
	"strings"
	"testing"
	"time"
)

var dez2026 = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)

func achar(ps []Pendencia, assunto string) *Pendencia {
	for i := range ps {
		if ps[i].Assunto == assunto {
			return &ps[i]
		}
	}
	return nil
}

func TestProntidaoEmpresaPronta(t *testing.T) {
	if ps := AvaliarProntidao(FatosDaEmpresa{ParametrosGravados: true, Modo: ModoAutomatico}, dez2026); len(ps) != 0 {
		t.Fatalf("empresa pronta não tem pendência: %+v", ps)
	}
}

func TestProntidaoContasFaltando(t *testing.T) {
	ps := AvaliarProntidao(FatosDaEmpresa{ParametrosGravados: true, ContasFaltando: []string{"IBS sobre vendas", "CBS a recolher"}}, dez2026)
	p := achar(ps, AssuntoContas)
	if p == nil || p.Nivel != NivelAtencao || p.Tela != "VCTB0200" || !strings.Contains(p.Mensagem, "CBS a recolher") {
		t.Fatalf("contas: %+v", ps)
	}
}

func TestProntidaoModoSomenteAtual(t *testing.T) {
	f := FatosDaEmpresa{ParametrosGravados: true, Modo: ModoSomenteAtual}
	if p := achar(AvaliarProntidao(f, dez2026), AssuntoModo); p == nil || p.Nivel != NivelAtencao || p.Tela != "VFIS0670" {
		t.Fatal("em 2026 o modo só atual precisa de atenção")
	}
	if p := achar(AvaliarProntidao(f, time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)), AssuntoModo); p == nil || p.Nivel != NivelInfo {
		t.Fatal("em 2027 o modo só atual não vale mais: só informa")
	}
}

func TestProntidaoCobrancaNaoConfirmada(t *testing.T) {
	p := achar(AvaliarProntidao(FatosDaEmpresa{}, dez2026), AssuntoCobranca)
	if p == nil || p.Nivel != NivelInfo || p.Tela != "VFIS0670" {
		t.Fatal("sem parâmetros gravados: confirmar cobrança por fora ou embutida")
	}
}

func TestProntidaoCFOPEspecialSemClassTrib(t *testing.T) {
	p := achar(AvaliarProntidao(FatosDaEmpresa{ParametrosGravados: true, CFOPsSemClassTrib: []string{"5910", "6152"}}, dez2026), AssuntoCFOP)
	if p == nil || p.Nivel != NivelAtencao || p.Tela != "VFIS0670" || !strings.Contains(p.Mensagem, "5910") || !strings.Contains(p.Mensagem, "6152") {
		t.Fatalf("CFOP especial: %+v", p)
	}
}

// Simples: a única pendência é cadastrar as alíquotas efetivas do DAS (VFIS0670),
// obrigatórias na NF-e a partir de 01/03/2027; cadastradas, nada falta.
func TestProntidaoSimplesCobraAsAliquotasDoDAS(t *testing.T) {
	ps := AvaliarProntidao(FatosDaEmpresa{Regime: "1", ContasFaltando: []string{"IBS sobre vendas"}}, dez2026)
	if len(ps) != 1 || ps[0].Assunto != AssuntoSimples || ps[0].Nivel != NivelAtencao || ps[0].Tela != "VFIS0670" ||
		!strings.Contains(ps[0].Mensagem, "01/03/2027") || strings.Contains(ps[0].Mensagem, "será atualizado") {
		t.Fatalf("Simples sem alíquota: %+v", ps)
	}
	if ps := AvaliarProntidao(FatosDaEmpresa{Regime: "1", SimplesPronto: true}, dez2026); len(ps) != 0 {
		t.Fatalf("Simples com alíquota cadastrada não tem pendência: %+v", ps)
	}
}

func TestCFOPEspecial(t *testing.T) {
	for _, c := range []string{"5910", "6911", "5949", "6949", "5151", "6152", "5901", "5902", "6925", "7101"} {
		if !CFOPEspecial(c) {
			t.Errorf("%s deveria ser especial", c)
		}
	}
	for _, c := range []string{"5101", "6102", "5405", "5124", "", "59"} {
		if CFOPEspecial(c) {
			t.Errorf("%s não é especial", c)
		}
	}
}

func TestSimplesNacionalPeloRegime(t *testing.T) {
	for regime, quer := range map[string]bool{"1": true, " Simples Nacional ": true, "3": false, "": false, "lucro real": false} {
		if SimplesNacional(regime) != quer {
			t.Errorf("SimplesNacional(%q) = %v", regime, !quer)
		}
	}
}

func TestProntidaoNFSeSemNBS(t *testing.T) {
	p := achar(AvaliarProntidao(FatosDaEmpresa{ParametrosGravados: true, NFSeSemNBS: 3}, dez2026), AssuntoNBS)
	if p == nil || p.Nivel != NivelAtencao || p.Tela != "VNFS0100" || !strings.Contains(p.Mensagem, "3") {
		t.Fatalf("NFS-e sem NBS: %+v", p)
	}
	if achar(AvaliarProntidao(FatosDaEmpresa{ParametrosGravados: true}, dez2026), AssuntoNBS) != nil {
		t.Fatal("sem NFS-e sem NBS não há pendência")
	}
}

func TestProntidaoNCMsComIPIQueVaiAZero(t *testing.T) {
	p := achar(AvaliarProntidao(FatosDaEmpresa{ParametrosGravados: true, NCMsComIPI: []string{"73089010", "94036000"}}, dez2026), AssuntoIPIZFM)
	if p == nil || p.Nivel != NivelInfo || p.Tela != "VFIS0110" || !strings.Contains(p.Mensagem, "73089010") {
		t.Fatalf("NCM com IPI: %+v", p)
	}
}
