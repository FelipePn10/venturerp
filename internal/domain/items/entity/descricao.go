package entity

import "strings"

// A descrição técnica (PDM) fica SEMPRE preenchida: a gerada pelo padrão
// descritivo do PDM, a que o usuário digitou de propósito ou, sem nenhuma das
// duas, uma cópia do nome.
//
// A cópia do nome é o que a estrutura (VENT0210), as buscas, o romaneio, os
// relatórios e dezenas de consultas leem — muitas sem cair para o nome quando
// o campo está vazio. A v1.19.23 (migração 000513) chegou a gravar vazio para
// dizer "use o nome", e a descrição sumiu da estrutura de produto: a correção
// é manter a cópia, mas fazê-la acompanhar o nome quando ele é trocado.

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

// NormalizarDescricaoTecnica preenche a descrição técnica com o nome quando
// ela vem vazia e faz a cópia do nome acompanhar o nome novo.
//
// nomeAnterior e descricaoAnterior são o que estava gravado antes da
// alteração (vazios na criação). A descrição gravada era cópia quando igual ao
// nome gravado, ou vazia (cadastro deixado assim pela migração 000513); se ela
// não foi alterada agora, segue o nome novo. Descrição própria (diferente do
// nome) é preservada. A gerada pelo padrão do PDM (Signature preenchida) não é
// tocada aqui — quem a refaz é o PDM.
func (i *Item) NormalizarDescricaoTecnica(nomeAnterior, descricaoAnterior string) {
	if i.PDM.Signature != nil {
		return
	}
	nome := strings.TrimSpace(i.Name)
	d := strings.TrimSpace(i.PDM.DescriptionTechnique)
	anterior := strings.TrimSpace(descricaoAnterior)
	eraCopia := anterior == "" || anterior == strings.TrimSpace(nomeAnterior)
	if d == "" || (eraCopia && d == anterior) {
		d = nome
	}
	i.PDM.DescriptionTechnique = d
}
