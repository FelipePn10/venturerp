package governanca

import (
	"strings"
	"testing"
)

func TestAvaliarTrocaDeNome(t *testing.T) {
	emUso := Uso{Saldo: "10", EstruturasPai: []string{"MESA-1"}}
	casos := []struct {
		caso         string
		antes, nome  string
		uso          Uso
		querBloqueio string // trecho da mensagem; vazio = não bloqueia
		querMotivo   bool
	}{
		{caso: "mesmo nome não é troca", antes: "Parafuso M8", nome: " Parafuso M8 ", uso: emUso},
		{caso: "item sem uso troca livre", antes: "Parafuso M8", nome: "Porca M10", uso: Uso{Saldo: "0"}},
		{caso: "correção de grafia em uso pede motivo", antes: "Parafuzo sextavado M8", nome: "Parafuso sextavado M8", uso: emUso, querMotivo: true},
		{caso: "completar o nome em uso pede motivo", antes: "Chapa 3mm", nome: "Chapa aço 1020 3,00 mm 1200x3000", uso: emUso, querMotivo: true},
		{caso: "outro produto em uso bloqueia", antes: "Parafuso sextavado", nome: "Porca", uso: emUso, querBloqueio: "outro produto"},
		{caso: "medida trocada em uso bloqueia (M8→M10)", antes: "PARAFUSO M8", nome: "PARAFUSO M10", uso: emUso, querBloqueio: "medida"},
		{caso: "medida retirada em uso bloqueia", antes: "Tubo 50x30", nome: "Tubo 50", uso: emUso, querBloqueio: "medida"},
		{caso: "medida só reescrita passa (3 = 3,00)", antes: "Chapa 3 mm", nome: "Chapa 3,00 mm", uso: emUso, querMotivo: true},
		{caso: "OF consumindo conta como uso", antes: "Tubo redondo", nome: "Tubo quadrado", uso: Uso{Saldo: "0", OrdensComoMaterial: 1}, querBloqueio: "outro produto"},
		{caso: "nome de outro item ativo bloqueia mesmo sem uso", antes: "Porca M8", nome: "Porca M8 zincada", uso: Uso{Saldo: "0", MesmoNome: "PRC-9"}, querBloqueio: "PRC-9"},
		{caso: "nota em andamento bloqueia mesmo sem outro uso", antes: "Porca M8", nome: "Porca M8 zincada", uso: Uso{Saldo: "0", NotasEmAndamento: 2}, querBloqueio: "nota(s) de saída em andamento"},
		{caso: "nome vazio bloqueia", antes: "Porca M8", nome: "  ", uso: Uso{Saldo: "0"}, querBloqueio: "vazio"},
		{caso: "item sem nome ganhando nome passa", antes: "", nome: "Porca M8", uso: emUso},
		{caso: "abreviação em uso pede motivo", antes: "Parafuso sextavado M8", nome: "Paraf sext M8", uso: emUso, querMotivo: true},
		{caso: "palavras em outra ordem pede motivo", antes: "Sextavado parafuso M8", nome: "Parafuso sextavado M8", uso: emUso, querMotivo: true},
		{caso: "acento e caixa pedem motivo", antes: "cadeira giratoria", nome: "Cadeira Giratória", uso: emUso, querMotivo: true},
		{caso: "cor trocada em uso bloqueia", antes: "Cadeira giratória preta", nome: "Cadeira giratória azul", uso: emUso, querBloqueio: "preta"},
		{caso: "característica retirada em uso bloqueia", antes: "Cadeira giratória preta com braço", nome: "Cadeira giratória preta", uso: emUso, querBloqueio: "braco"},
	}
	for _, c := range casos {
		t.Run(c.caso, func(t *testing.T) {
			im := AvaliarTrocaDeNome(c.antes, c.nome, c.uso)
			err := TemBloqueio(im)
			if c.querBloqueio == "" && err != nil {
				t.Fatalf("não deveria bloquear: %v", err)
			}
			if c.querBloqueio != "" && (err == nil || !strings.Contains(err.Error(), c.querBloqueio)) {
				t.Fatalf("deveria bloquear com %q, veio %v", c.querBloqueio, err)
			}
			if got := FaltaMotivo(im, "") != nil; got != c.querMotivo {
				t.Fatalf("exige motivo = %v, quer %v (%+v)", got, c.querMotivo, im)
			}
			if FaltaMotivo(im, "correção da grafia") != nil {
				t.Fatal("com motivo informado não pode faltar motivo")
			}
		})
	}
}

// A troca de nome entra na mesma conferência de impacto do cadastro: a tela
// mostra o aviso antes de gravar e o salvar recusa pelo mesmo caminho.
func TestAvaliarImpactoIncluiATrocaDeNome(t *testing.T) {
	im := AvaliarImpacto(Retrato{Nome: "PARAFUSO M8"}, Retrato{Nome: "PARAFUSO M10"}, Uso{Saldo: "5"})
	if err := TemBloqueio(im); err == nil || !strings.Contains(err.Error(), "Nome:") {
		t.Fatalf("a troca de medida com saldo deveria bloquear: %v %+v", err, im)
	}
}
