# CNPJ alfanumérico (IN RFB 2.229/2024)

A Receita emite CNPJ com letras desde julho de 2026: 12 posições com letra ou
número + 2 dígitos verificadores numéricos (ex.: `12.ABC.345/01DE-35`). O cálculo
é o módulo 11 de sempre (pesos 2..9 da direita para a esquerda), com cada
caractere valendo **código ASCII − 48** — '0'..'9' valem 0..9, 'A' vale 17. O CNPJ
só com números continua dando o mesmo resultado. CPF não muda.

## Regra única

| Onde | Função |
|------|--------|
| Backend | `validation.LimparDocumento` (tira a máscara, guarda números e letras em maiúscula), `ValidateCNPJ`/`ValidateCNPJOrCPF`, `CNPJAlfanumerico`, `FormatarDocumento` (máscara de exibição) |
| Frontend | `limparDocumento`, `validateCNPJ`/`validateCNPJOrCPF`, `cnpjAlfanumerico`, `mascararCNPJ` (`@/utils/validation`); `documentoComMascara`, `chaveEmGrupos` (`@/utils/documentoFiscal`); `chaveValida`/`lerChaveNFe` (`@/utils/chaveNFe`) |

**Nunca "só dígitos" em CNPJ ou chave de acesso.** Apagar as letras transformava
`12ABC34501DE35` em `123450135` e fazia `12ABC…` e `12XYZ…` virarem o mesmo
documento (cliente errado na busca, fornecedor errado na nota de entrada).
"Só dígitos" continua certo para CFOP, NCM, CEP, telefone, IE, código do município.

## Chave de acesso (NF-e, CT-e)

As posições 7–20 levam o CNPJ do emitente — com letras quando ele tem o CNPJ
novo (NT 2025.001 / NT 2026.004, produção em 01/07/2026). O dígito da chave usa
o mesmo ASCII − 48. `LerChaveNFe` aceita letras só nessas posições.

## Banco

- Comparação por documento: `regexp_replace(upper(x), '[^0-9A-Z]', '', 'g')`; em
  fornecedor, a coluna gerada `suppliers.document_digits` (000561).
- Raiz do CNPJ do cliente (grupo econômico): índice `ix_customers_cnpj_root`
  refeito com a expressão nova (000566).

## Onde o CNPJ com letras ainda não passa

- **CNAB 240** (pagamento e cobrança por arquivo): os leiautes publicados pelos
  bancos são numéricos (a FEBRABAN só tem a v11.0 preliminar). O título de
  favorecido/cliente com CNPJ com letras fica **fora** da remessa com o aviso
  "pague fora da remessa (PIX ou internet banking)"; empresa com CNPJ com letras
  não gera o arquivo. Liberar quando o banco publicar o leiaute novo.
- **Inter (boleto com Pix) e Frete Rápido**: o documento vai com as letras; se a
  API do parceiro recusar, o erro dela aparece na tela.

Testes: `internal/pkg/validation` (exemplo oficial da Receita, chave),
`fiscal_uc` (XML de NF-e e CT-e), `focusnfe` (envio), `pagamento` e `cnab`
(recusa com motivo), integração de cliente e de fornecedor da nota;
frontend `npm run test:cnpj-alfanumerico`.
