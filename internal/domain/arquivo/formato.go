// Package arquivo é o arquivo guardado pelo ERP: desenho, modelo 3D, instrução,
// foto, certificado. O banco guarda os metadados; o conteúdo fica no
// armazenamento, endereçado pelo sha256.
package arquivo

import (
	"bytes"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

// Formato é a família do arquivo: decide como ele é mostrado e se abre dentro
// do ERP ou só baixa.
type Formato string

const (
	PDF       Formato = "PDF"
	Imagem    Formato = "IMAGEM"
	Video     Formato = "VIDEO"
	DXF       Formato = "DXF"
	DWG       Formato = "DWG"
	STEP      Formato = "STEP"
	IGES      Formato = "IGES"
	STL       Formato = "STL"
	OBJ       Formato = "OBJ"
	GLTF      Formato = "GLTF"
	CADNativo Formato = "CAD_NATIVO"
	Office    Formato = "OFFICE"
	Texto     Formato = "TEXTO"
	Compacto  Formato = "ZIP"
)

// TamanhoDoCabecalho é quanto do início do arquivo a classificação lê.
const TamanhoDoCabecalho = 4096

// tipoPermitido: extensão → formato, tipo MIME servido e a conferência da
// assinatura. Extensão fora da lista é recusada; extensão na lista com conteúdo
// que não confere também (o executável renomeado para .pdf não passa).
type tipoPermitido struct {
	formato Formato
	mime    string
	confere func(cab []byte, tamanho int64) bool
}

var permitidos = map[string]tipoPermitido{
	".pdf":    {PDF, "application/pdf", comeca("%PDF-")},
	".png":    {Imagem, "image/png", comeca("\x89PNG\r\n\x1a\n")},
	".jpg":    {Imagem, "image/jpeg", comeca("\xff\xd8\xff")},
	".jpeg":   {Imagem, "image/jpeg", comeca("\xff\xd8\xff")},
	".gif":    {Imagem, "image/gif", algum(comeca("GIF87a"), comeca("GIF89a"))},
	".webp":   {Imagem, "image/webp", webp},
	".mp4":    {Video, "video/mp4", mp4},
	".dxf":    {DXF, "image/vnd.dxf", dxf},
	".dwg":    {DWG, "image/vnd.dwg", comeca("AC10")},
	".step":   {STEP, "model/step", step},
	".stp":    {STEP, "model/step", step},
	".iges":   {IGES, "model/iges", iges},
	".igs":    {IGES, "model/iges", iges},
	".stl":    {STL, "model/stl", stl},
	".obj":    {OBJ, "model/obj", textoPuro},
	".glb":    {GLTF, "model/gltf-binary", comeca("glTF")},
	".gltf":   {GLTF, "model/gltf+json", jsonObjeto},
	".3mf":    {CADNativo, "model/3mf", zip},
	".sldprt": {CADNativo, "application/octet-stream", ole},
	".sldasm": {CADNativo, "application/octet-stream", ole},
	".slddrw": {CADNativo, "application/octet-stream", ole},
	".ipt":    {CADNativo, "application/octet-stream", ole},
	".iam":    {CADNativo, "application/octet-stream", ole},
	".idw":    {CADNativo, "application/octet-stream", ole},
	".docx":   {Office, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", zip},
	".xlsx":   {Office, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", zip},
	".pptx":   {Office, "application/vnd.openxmlformats-officedocument.presentationml.presentation", zip},
	".odt":    {Office, "application/vnd.oasis.opendocument.text", zip},
	".ods":    {Office, "application/vnd.oasis.opendocument.spreadsheet", zip},
	".txt":    {Texto, "text/plain; charset=utf-8", textoPuro},
	".csv":    {Texto, "text/csv; charset=utf-8", textoPuro},
	// Remessa e retorno CNAB do banco (texto em linhas de 240/400 posições).
	".rem": {Texto, "text/plain; charset=iso-8859-1", textoLatin1},
	".ret": {Texto, "text/plain; charset=iso-8859-1", textoLatin1},
	".zip": {Compacto, "application/zip", zip},
}

// ExtensoesPermitidas, para o seletor de arquivo da tela.
func ExtensoesPermitidas() []string {
	out := make([]string, 0, len(permitidos))
	for ext := range permitidos {
		out = append(out, ext)
	}
	return out
}

// Classificacao é o resultado da conferência do arquivo.
type Classificacao struct {
	Formato Formato
	MIME    string
}

// ExtensaoPermitida responde antes do envio, só pelo nome.
func ExtensaoPermitida(nome string) bool {
	_, ok := permitidos[strings.ToLower(filepath.Ext(nome))]
	return ok
}

// Classificar confere a extensão e a assinatura do conteúdo.
func Classificar(nome string, cabecalho []byte, tamanho int64) (Classificacao, error) {
	ext := strings.ToLower(filepath.Ext(nome))
	t, ok := permitidos[ext]
	if !ok {
		return Classificacao{}, domainerr.NewValidation("tipo de arquivo não permitido: " + extOuNome(ext))
	}
	if executavel(cabecalho) || !t.confere(cabecalho, tamanho) {
		return Classificacao{}, domainerr.NewValidation("o conteúdo do arquivo não confere com a extensão " + ext)
	}
	return Classificacao{Formato: t.formato, MIME: t.mime}, nil
}

// AbreNoNavegador: formatos servidos "inline" (os demais sempre baixam). Só os
// que o navegador mostra sem executar nada.
func (f Formato) AbreNoNavegador() bool { return f == PDF || f == Imagem || f == Video }

func extOuNome(ext string) string {
	if ext == "" {
		return "sem extensão"
	}
	return ext
}

func comeca(prefixo string) func([]byte, int64) bool {
	return func(c []byte, _ int64) bool { return bytes.HasPrefix(c, []byte(prefixo)) }
}

func algum(fs ...func([]byte, int64) bool) func([]byte, int64) bool {
	return func(c []byte, n int64) bool {
		for _, f := range fs {
			if f(c, n) {
				return true
			}
		}
		return false
	}
}

func executavel(c []byte) bool {
	for _, p := range []string{"MZ", "\x7fELF", "#!", "\xca\xfe\xba\xbe", "\xcf\xfa\xed\xfe", "\xce\xfa\xed\xfe"} {
		if bytes.HasPrefix(c, []byte(p)) {
			return true
		}
	}
	return false
}

func webp(c []byte, _ int64) bool {
	return len(c) >= 12 && string(c[0:4]) == "RIFF" && string(c[8:12]) == "WEBP"
}

func mp4(c []byte, _ int64) bool { return len(c) >= 12 && string(c[4:8]) == "ftyp" }

func zip(c []byte, _ int64) bool { return bytes.HasPrefix(c, []byte("PK\x03\x04")) }

func ole(c []byte, _ int64) bool {
	return bytes.HasPrefix(c, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"))
}

// textoPuro: UTF-8 válido (o corte do cabeçalho pode partir uma runa no fim) e
// sem byte nulo.
// textoLatin1: arquivo de banco em ISO-8859-1 (qualquer byte vale, menos o nulo).
func textoLatin1(c []byte, _ int64) bool { return len(c) > 0 && bytes.IndexByte(c, 0) < 0 }

func textoPuro(c []byte, _ int64) bool {
	if bytes.IndexByte(c, 0) >= 0 {
		return false
	}
	for i := 0; i < 4 && len(c) > 0 && !utf8.Valid(c); i++ {
		c = c[:len(c)-1]
	}
	return utf8.Valid(c)
}

func jsonObjeto(c []byte, n int64) bool {
	return textoPuro(c, n) && bytes.HasPrefix(bytes.TrimLeft(c, " \t\r\n\xef\xbb\xbf"), []byte("{"))
}

// dxf: texto cujo primeiro par código/valor é "0" / "SECTION" (ou comentário 999).
func dxf(c []byte, n int64) bool {
	if !textoPuro(c, n) {
		return false
	}
	linhas := strings.FieldsFunc(string(c), func(r rune) bool { return r == '\n' || r == '\r' })
	if len(linhas) < 2 {
		return false
	}
	codigo := strings.TrimSpace(linhas[0])
	valor := strings.TrimSpace(linhas[1])
	return (codigo == "0" && valor == "SECTION") || codigo == "999"
}

func step(c []byte, _ int64) bool {
	return bytes.HasPrefix(bytes.TrimLeft(c, " \t\r\n\xef\xbb\xbf"), []byte("ISO-10303-21"))
}

// iges: registros de 80 colunas; a coluna 73 da primeira linha é a seção (S ou
// F para o formato compactado).
func iges(c []byte, n int64) bool {
	if !textoPuro(c, n) {
		return false
	}
	linha, _, _ := bytes.Cut(c, []byte("\n"))
	linha = bytes.TrimRight(linha, "\r")
	return len(linha) >= 73 && (linha[72] == 'S' || linha[72] == 'F' || linha[72] == 'C')
}

// stl: ASCII começa com "solid" e é texto; binário tem 80 bytes de cabeçalho,
// a contagem de triângulos e 50 bytes por triângulo — o tamanho tem de bater.
// Há binário que também começa com "solid", por isso a conta vem primeiro.
func stl(c []byte, n int64) bool {
	if len(c) >= 84 {
		triangulos := int64(c[80]) | int64(c[81])<<8 | int64(c[82])<<16 | int64(c[83])<<24
		if 84+50*triangulos == n {
			return true
		}
	}
	return bytes.HasPrefix(bytes.TrimLeft(c, " \t\r\n"), []byte("solid")) && textoPuro(c, n)
}
