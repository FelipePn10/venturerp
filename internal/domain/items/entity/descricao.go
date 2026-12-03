package entity

import "strings"

// A descrição técnica (PDM) só é gravada quando é DIFERENTE do nome: a gerada
// pelo padrão descritivo do PDM ou a que o usuário digitou de propósito. Vazia
// quer dizer "use o nome".
//
// Antes, o cadastro gravava uma cópia do nome quando o campo vinha vazio
// (a VENT0200 manda `descrição || nome`, a entrada pela nota manda o nome). A
// estrutura, as buscas e o romaneio mostram a descrição técnica antes do nome,
// então trocar o nome de X para Y deixava o "X" congelado em todo lugar.

// Descricao é o texto com que o item aparece fora do cadastro (estrutura,
// buscas, romaneio): a descrição técnica, ou o nome quando ela não existe. É a
// mesma regra do COALESCE(NULLIF(pdm_description_technique, vazio), name) das
// consultas SQL.
func (i *Item) Descricao() string {
	if d := strings.TrimSpace(i.PDM.DescriptionTechnique); d != "" {
		return d
	}
	return strings.TrimSpace(i.Name)
}

// NormalizarDescricaoTecnica descarta a descrição técnica que é só cópia do
// nome, para que ela acompanhe o nome quando ele mudar.
//
// nomeAnterior e descricaoAnterior são o que estava gravado antes da
// alteração (vazios na criação). Cadastro antigo guarda a cópia: se a
// descrição gravada era igual ao nome gravado e não foi alterada agora, ela
// era cópia e segue o nome novo. A descrição gerada pelo padrão do PDM
// (Signature preenchida) não é tocada aqui — quem a refaz é o PDM.
func (i *Item) NormalizarDescricaoTecnica(nomeAnterior, descricaoAnterior string) {
	if i.PDM.Signature != nil {
		return
	}
	d := strings.TrimSpace(i.PDM.DescriptionTechnique)
	anterior := strings.TrimSpace(descricaoAnterior)
	if anterior != "" && anterior == strings.TrimSpace(nomeAnterior) && d == anterior {
		d = ""
	}
	if d == strings.TrimSpace(i.Name) {
		d = ""
	}
	i.PDM.DescriptionTechnique = d
}
