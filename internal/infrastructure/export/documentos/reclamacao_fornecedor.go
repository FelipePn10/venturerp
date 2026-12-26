package documentos

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	uc "github.com/FelipePn10/panossoerp/internal/application/usecase/impressao_uc"
	"github.com/FelipePn10/panossoerp/internal/application/usecase/recuperacao_uc"
	dom "github.com/FelipePn10/panossoerp/internal/domain/posvenda/recuperacao"
	"github.com/FelipePn10/panossoerp/internal/infrastructure/export/pdfkit"
)

// ReclamacaoFornecedor desenha a reclamação que vai ao fornecedor (VATC0320):
// o que foi apurado na entrega, as fotos tiradas na doca, o que a empresa
// exige e o prazo de resposta, com campo para o fornecedor dar o aceite.
type ReclamacaoFornecedor struct{}

var _ recuperacao_uc.DesenhoDaReclamacao = ReclamacaoFornecedor{}

var vinhoReclamacao = cor{R: 140, G: 36, B: 36}

var origemReclamacao = map[string]string{
	dom.OrigemDoca:       "conferência da entrega",
	dom.OrigemInspecao:   "inspeção de recebimento",
	dom.OrigemGarantia:   "garantia ao cliente",
	dom.OrigemTransporte: "avaria no transporte",
}

// textoDaContestacao: o histórico das contestações (o que o fornecedor
// respondeu e por que a empresa contesta) — vazio se nunca foi contestada.
func textoDaContestacao(r dom.Reclamacao) string {
	var partes []string
	n := 0
	for _, t := range r.Tratativas {
		if t.Tipo != dom.Contestacao {
			continue
		}
		n++
		resp := "sem resposta registrada"
		if t.RespostaAnterior != nil && strings.TrimSpace(*t.RespostaAnterior) != "" {
			resp = strings.TrimSpace(*t.RespostaAnterior)
		}
		partes = append(partes, fmt.Sprintf("%dª contestação — o fornecedor respondeu: \"%s\". Contestamos: %s", n, resp, t.Texto))
	}
	return strings.Join(partes, "\n")
}

// textoDoPedido: o que a empresa pede, com o prazo de resposta.
func textoDoPedido(r dom.Reclamacao, exig string) string {
	txt := fmt.Sprintf("Pedimos %s, no valor de %s, referente às divergências acima.", ou(exig, "a solução das divergências"), moeda(r.ValorReclamado))
	if r.Origem == dom.OrigemTransporte {
		txt = fmt.Sprintf("O material foi avariado no transporte sob a sua responsabilidade. Pedimos o ressarcimento do prejuízo, no valor de %s.", moeda(r.ValorReclamado))
	}
	if r.PrazoResposta != nil {
		txt += fmt.Sprintf(" Aguardamos a resposta com a providência adotada até %s.", data(*r.PrazoResposta))
	}
	if r.Origem == dom.OrigemTransporte {
		return txt + " O material avariado está à disposição para vistoria."
	}
	return txt + " O material divergente fica separado à disposição do fornecedor até a resposta."
}

// apurado descreve a divergência para quem lê: o que devia e o que chegou.
func apurado(d dom.DivergenciaReclamada) string {
	u := strings.TrimSpace(" " + d.Unidade)
	switch d.Tipo {
	case "DAMAGE":
		return fmt.Sprintf("Avaria: chegaram %s%s, %s avariados", qtd(d.Esperado), u, qtd(d.Encontrado))
	case "SHORTAGE":
		return fmt.Sprintf("Falta: deviam chegar %s%s, chegaram %s", qtd(d.Esperado), u, qtd(d.Encontrado))
	case "WRONG_ITEM":
		return fmt.Sprintf("Item errado: deviam chegar %s%s, chegaram %s de outro item", qtd(d.Esperado), u, qtd(d.Encontrado))
	case "EXCESS":
		return fmt.Sprintf("Excesso: faltavam %s%s, chegaram %s", qtd(d.Esperado), u, qtd(d.Encontrado))
	case "QUALITY":
		return fmt.Sprintf("Reprovado na inspeção de recebimento: %s%s inspecionados, %s reprovados", qtd(d.Esperado), u, qtd(d.Encontrado))
	}
	return d.Tipo
}

func (ReclamacaoFornecedor) ReclamacaoAoFornecedor(cab uc.Cabecalho, ri recuperacao_uc.ReclamacaoImpressa) []byte {
	r, dd := ri.Reclamacao, ri.Dados
	doc := pdfkit.New()
	const mg = 30.0
	f := novaFolha(doc, mg, 22)
	f.logo = logo(doc, cab.Emitente.Logo)
	ac := marca(cab.Emitente.CorMarca, vinhoReclamacao)
	titulo := fmt.Sprintf("Reclamação ao fornecedor nº %d", r.Numero)
	rodapeSimples(doc, mg, ac, titulo+" · "+emitidoPor(cab))
	f.continua = func() float64 {
		f.texto(mg, mg+10, neg, 8.5, ac, strings.ToUpper(titulo)+" (continuação)")
		f.p.StrokeLine(mg, mg+15, f.w-mg, mg+15, 0.8, ac)
		return mg + 24
	}
	cabecalhoRH(f, cab, ac, "RECLAMAÇÃO AO FORNECEDOR", fmt.Sprintf("Nº %d", r.Numero),
		juntar(" · ", "aberta em "+data(r.CreatedAt), origemReclamacao[r.Origem]))

	forn := juntar(" · ", fmt.Sprint(r.SupplierCode), ou(dd.FornecedorNome, r.FornecedorNome))
	campos(f, [][2]string{{"Fornecedor", forn}, {"CNPJ/CPF", cnpj(dd.FornecedorDocumento)},
		{"Cidade", juntar("/", dd.FornecedorCidade, dd.FornecedorUF)}, {"E-mail", dd.FornecedorEmail}}, []float64{2.6, 1.3, 1.3, 1.8})
	pedido := ""
	if r.PedidoNumero != nil {
		pedido = fmt.Sprint(*r.PedidoNumero)
	}
	exig := ""
	if r.Exigencia != nil {
		exig = dom.RotuloExigencia(*r.Exigencia)
	}
	campos(f, [][2]string{{"Pedido de compra", pedido}, {"Nota(s) fiscal(is)", strings.Join(dd.Notas, ", ")},
		{"O que exigimos", exig}, {"Responder até", dataP(r.PrazoResposta)}}, []float64{1, 1.6, 2.6, 1})

	faixa(f, ac, "O QUE APURAMOS")
	f.cabe(30)
	f.y += f.paragrafo(mg, f.y+8, f.cw(), reg, 8, tinta, r.Motivo, 11) + 6

	if len(r.Divergencias) > 0 {
		faixa(f, ac, "DIVERGÊNCIAS DA ENTREGA")
		t := f.tabela(mg, f.cw(), []col{{"Item", 2.2, pdfkit.AlignLeft}, {"Situação apurada", 3, pdfkit.AlignLeft},
			{"Qtd. reclamada", 0.9, pdfkit.AlignRight}, {"Preço do pedido", 0.9, pdfkit.AlignRight}, {"Valor", 0.9, pdfkit.AlignRight}},
			estiloTabela{cabFundo: ac, cabTexto: branco, grade: linha, zebra: &fundo, altLinha: 13, tam: 7.2})
		t.cabecalho()
		total := decimal.Zero
		for _, d := range r.Divergencias {
			valor := moeda(d.Valor)
			if d.Tipo == "EXCESS" {
				valor = "retirar"
			}
			t.linha([]string{juntar(" ", fmt.Sprint(d.ItemCode), d.ItemNome), apurado(d), qtd(d.Quantidade), moeda(d.PrecoUnitario), valor}, reg, tinta, nil)
			total = total.Add(d.Valor)
		}
		v := mistura(ac, branco, 0.88)
		t.linha([]string{"", "Total reclamado", "", "", moeda(total)}, neg, tinta, &v)
		f.y += 8
	}

	if c := textoDaContestacao(r); c != "" {
		faixa(f, ac, "CONTESTAÇÃO DA SUA RESPOSTA")
		for _, linha := range strings.Split(c, "\n") {
			f.cabe(30)
			f.y += f.paragrafo(mg, f.y+8, f.cw(), reg, 8, tinta, linha, 11) + 4
		}
		f.y += 2
	}

	faixa(f, ac, "O QUE PEDIMOS")
	f.cabe(40)
	f.y += f.paragrafo(mg, f.y+8, f.cw(), reg, 8, tinta, textoDoPedido(r, exig), 11) + 6

	if len(ri.Fotos) > 0 {
		faixa(f, ac, "REGISTRO FOTOGRÁFICO")
		const gap, altFoto, altLegenda = 12.0, 170.0, 30.0
		w := (f.cw() - gap) / 2
		for i, ft := range ri.Fotos {
			img, err := doc.AddImage(ft.Imagem)
			if err != nil {
				continue
			}
			col := i % 2
			if col == 0 {
				f.cabe(altFoto + altLegenda + 8)
			}
			x := mg + float64(col)*(w+gap)
			f.p.StrokeRect(x, f.y, w, altFoto, 0.5, linha)
			iw, ih := img.Fit(w-8, altFoto-8)
			f.p.DrawImage(img, x+(w-iw)/2, f.y+(altFoto-ih)/2, iw, ih)
			leg := ou(ft.Legenda, ft.Nome)
			f.texto(x, f.y+altFoto+10, neg, 7, tinta, fit(fmt.Sprintf("Foto %d — %s", i+1, leg), neg, 7, w))
			quem := juntar(" · ", dataHora(ft.Quando), ft.Por)
			if ft.Origem == "CONFERENCIA" {
				quem = juntar(" · ", quem, "na conferência do recebimento")
			}
			f.texto(x, f.y+altFoto+20, reg, 6.4, cinza, fit(quem, reg, 6.4, w))
			if col == 1 || i == len(ri.Fotos)-1 {
				f.y += altFoto + altLegenda + 6
			}
		}
	}
	if len(ri.Anexos) > 0 {
		f.cabe(30)
		f.y += f.paragrafo(mg, f.y+8, f.cw(), ita, 7, cinza, "Outros registros guardados com a reclamação: "+strings.Join(ri.Anexos, ", ")+".", 10) + 6
	}

	// Aceite do fornecedor.
	f.cabe(110)
	faixa(f, ac, "RESPOSTA DO FORNECEDOR")
	f.y += 6
	for i, s := range []string{"Aceitamos e atenderemos o pedido", "Aceitamos em parte (detalhar abaixo)", "Não aceitamos (justificar abaixo)"} {
		x := mg + float64(i)*(f.cw()/3)
		f.p.StrokeRect(x, f.y, 9, 9, 0.6, tinta)
		f.texto(x+14, f.y+7.5, reg, 7, tinta, fit(s, reg, 7, f.cw()/3-20))
	}
	f.y += 22
	for k := 0; k < 2; k++ {
		f.p.StrokeLine(mg, f.y, f.w-mg, f.y, 0.4, linha)
		f.y += 16
	}
	f.y += 16
	meia := (f.cw() - 40) / 2
	for i, rot := range []string{"Fornecedor — nome, assinatura e data", cab.Emitente.Nome + " — compras / qualidade"} {
		x := mg + float64(i)*(meia+40)
		f.p.StrokeLine(x, f.y, x+meia, f.y, 0.6, tinta)
		f.p.TextCenter(x+meia/2, f.y+10, reg, 7, cinza, fit(rot, reg, 7, meia))
	}
	return doc.Render()
}
