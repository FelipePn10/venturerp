package arquivo

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/domain/domainerr"
)

// TamanhoDaParte é o maior pedaço aceito por requisição: cabe com folga nos
// 10 MiB da API e nos 12 MiB do nginx, então arquivo de qualquer tamanho sobe
// sem mexer no proxy, e a queda da conexão só perde a parte em curso.
const TamanhoDaParte = 8 << 20

// ValidadeDoEnvio: envio parado por mais tempo que isso é descartado.
const ValidadeDoEnvio = 24 * time.Hour

// Padrões por empresa enquanto a VentureERP não definiu outro limite. A cota é
// um teto, não reserva disco: 2 GB cobrem bem os desenhos e PDFs de uma fábrica
// média (o mesmo conteúdo conta uma vez) sem pesar no volume compartilhado da
// VPS; quem precisa de mais recebe aumento pela VentureERP
// (deploy/production/limite-arquivos.sh). 500 MB por arquivo cobrem um
// conjunto STEP grande ou um vídeo curto.
const (
	CotaPadrao          int64 = 2 << 30
	TamanhoMaximoPadrao int64 = 500 << 20
)

// Reserva do disco: o disco do servidor é compartilhado pelas empresas e, em
// geral, pelo banco. Independentemente da cota, sempre sobra o maior entre 10%
// do disco e 2 GB — o alerta do backup avisa em 85% de uso, antes da trava.
const (
	ReservaDoDiscoPct    int64 = 10
	ReservaMinimaDoDisco int64 = 2 << 30
)

// ReservaDoDisco devolve quanto do disco nunca é ocupado por arquivos.
func ReservaDoDisco(total int64) int64 {
	if r := total * ReservaDoDiscoPct / 100; r > ReservaMinimaDoDisco {
		return r
	}
	return ReservaMinimaDoDisco
}

// ConferirDisco recusa gravar quando o que sobraria fica abaixo da reserva.
// total <= 0 = disco desconhecido: não trava (a gravação falha sozinha se faltar).
func ConferirDisco(livre, total, gravar int64) error {
	if total <= 0 {
		return nil
	}
	if livre-gravar < ReservaDoDisco(total) {
		return domainerr.NewValidation("o espaço para arquivos do servidor está no limite e o envio foi recusado para proteger o sistema; avise o suporte")
	}
	return nil
}

// Faixas aceitas para os parâmetros: abaixo do mínimo a empresa não consegue
// anexar nem um desenho; o teto do arquivo segue o que o envio em partes e o
// visualizador aguentam com folga.
const (
	CotaMinima          int64 = 100 << 20
	CotaMaxima          int64 = 10 << 40
	TamanhoMaximoMinimo int64 = 1 << 20
	TamanhoMaximoTeto   int64 = 4 << 30
)

var sha256Valido = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Arquivo guardado. O mesmo conteúdo (sha256) enviado duas vezes na mesma
// empresa ocupa o espaço uma vez só; cada envio tem a sua linha e o seu nome.
type Arquivo struct {
	ID        uuid.UUID `json:"id"`
	Nome      string    `json:"nome"`
	MIME      string    `json:"tipo_conteudo"`
	Formato   Formato   `json:"formato"`
	Tamanho   int64     `json:"tamanho"`
	SHA256    string    `json:"sha256"`
	CriadoPor uuid.UUID `json:"criado_por"`
	CriadoEm  time.Time `json:"criado_em"`
	// ConteudoRemovidoEm: o conteúdo saiu do disco (revisão obsoleta liberada
	// na VADM0300); os metadados ficam para o histórico.
	ConteudoRemovidoEm *time.Time `json:"conteudo_removido_em,omitempty"`
}

// Envio é o upload em andamento, em partes, retomável.
type Envio struct {
	ID              uuid.UUID `json:"id"`
	Nome            string    `json:"nome"`
	Tamanho         int64     `json:"tamanho"`
	Recebido        int64     `json:"recebido"`
	SHA256Informado string    `json:"sha256,omitempty"`
	CriadoPor       uuid.UUID `json:"-"`
	ExpiraEm        time.Time `json:"expira_em"`
	TamanhoDaParte  int64     `json:"tamanho_da_parte"`
}

// Parametros de armazenamento da empresa.
type Parametros struct {
	CotaBytes     int64 `json:"cota_bytes"`
	TamanhoMaximo int64 `json:"tamanho_maximo"`
	UsadoBytes    int64 `json:"usado_bytes"`
	// Arquivos: conteúdos distintos guardados (o mesmo enviado duas vezes conta uma).
	Arquivos int64 `json:"arquivos"`
	// Personalizado: a empresa tem valor próprio; false = valem os padrões.
	Personalizado bool       `json:"personalizado"`
	AtualizadoEm  *time.Time `json:"atualizado_em,omitempty"`
	AtualizadoPor *uuid.UUID `json:"atualizado_por,omitempty"`
	// AlteradoPor: quem da VentureERP alterou (limite-arquivos.sh); Observacao,
	// o motivo combinado com o cliente.
	AlteradoPor *string `json:"alterado_por,omitempty"`
	Observacao  *string `json:"observacao,omitempty"`
	// Armazenamento: false quando o servidor não tem ARQUIVOS_DIR (envio desligado).
	ArmazenamentoAtivo bool `json:"armazenamento_ativo"`
	// Disco onde os arquivos ficam — compartilhado entre as empresas da VPS;
	// só informativo (a cota de cada uma pode somar mais que o disco).
	DiscoLivre int64 `json:"disco_livre,omitempty"`
	DiscoTotal int64 `json:"disco_total,omitempty"`
	// DiscoReserva: abaixo deste livre, nenhum envio é aceito (de nenhuma empresa).
	DiscoReserva int64 `json:"disco_reserva,omitempty"`
	// Limites aceitos, para a tela não repetir as regras.
	CotaMinima          int64 `json:"cota_minima"`
	CotaMaxima          int64 `json:"cota_maxima"`
	TamanhoMaximoMinimo int64 `json:"tamanho_maximo_minimo"`
	TamanhoMaximoTeto   int64 `json:"tamanho_maximo_teto"`
	CotaPadrao          int64 `json:"cota_padrao"`
	TamanhoMaximoPadrao int64 `json:"tamanho_maximo_padrao"`
}

// NomeDoArquivo limpa e confere o nome informado: só o nome, sem pasta.
func NomeDoArquivo(nome string) (string, error) {
	limpo := strings.TrimSpace(nome)
	switch {
	case limpo == "" || limpo == "." || limpo == "..":
		return "", domainerr.NewValidation("informe o nome do arquivo")
	case strings.ContainsAny(limpo, "/\\\x00") || filepath.Base(limpo) != limpo:
		return "", domainerr.NewValidation("o nome do arquivo não pode conter pasta")
	case !utf8.ValidString(limpo) || utf8.RuneCountInString(limpo) > 255:
		return "", domainerr.NewValidation("o nome do arquivo passa de 255 caracteres ou é inválido")
	case !ExtensaoPermitida(limpo):
		return "", domainerr.NewValidation("tipo de arquivo não permitido: " + extOuNome(strings.ToLower(filepath.Ext(limpo))))
	}
	return limpo, nil
}

// ConferirCota: o arquivo inteiro tem de caber no que a empresa ainda tem.
func ConferirCota(p Parametros, tamanho int64) error {
	if p.UsadoBytes+tamanho > p.CotaBytes {
		return domainerr.NewValidation(fmt.Sprintf("a empresa usa %s de %s de espaço para arquivos; este não cabe", Legivel(p.UsadoBytes), Legivel(p.CotaBytes)))
	}
	return nil
}

// NovoEnvio abre o upload depois de conferir nome, tamanho e cota.
func NovoEnvio(nome string, tamanho int64, sha string, p Parametros, ator uuid.UUID, agora time.Time) (*Envio, error) {
	limpo, err := NomeDoArquivo(nome)
	if err != nil {
		return nil, err
	}
	sha = strings.ToLower(strings.TrimSpace(sha))
	switch {
	case tamanho <= 0:
		return nil, domainerr.NewValidation("o arquivo está vazio")
	case tamanho > p.TamanhoMaximo:
		return nil, domainerr.NewValidation(fmt.Sprintf("o arquivo tem %s e o máximo da empresa é %s", Legivel(tamanho), Legivel(p.TamanhoMaximo)))
	case ConferirCota(p, tamanho) != nil:
		return nil, ConferirCota(p, tamanho)
	case sha != "" && !sha256Valido.MatchString(sha):
		return nil, domainerr.NewValidation("sha256 informado é inválido")
	}
	return &Envio{ID: uuid.New(), Nome: limpo, Tamanho: tamanho, SHA256Informado: sha, CriadoPor: ator,
		ExpiraEm: agora.Add(ValidadeDoEnvio), TamanhoDaParte: TamanhoDaParte}, nil
}

// ConferirParte: a parte começa onde a anterior parou (retomada sem buraco nem
// sobreposição), não passa do limite e não passa do fim do arquivo.
func (e *Envio) ConferirParte(inicio, tamanho int64, ator uuid.UUID, agora time.Time) error {
	switch {
	case ator != e.CriadoPor:
		return domainerr.NewValidation("este envio é de outro usuário")
	case agora.After(e.ExpiraEm):
		return domainerr.NewValidation("o envio expirou; envie o arquivo de novo")
	case inicio != e.Recebido:
		return domainerr.NewValidation(fmt.Sprintf("a parte deveria começar em %d (já recebidos %d bytes)", e.Recebido, e.Recebido))
	case tamanho <= 0 || tamanho > TamanhoDaParte:
		return domainerr.NewValidation("a parte deve ter entre 1 byte e 8 MB")
	case inicio+tamanho > e.Tamanho:
		return domainerr.NewValidation("a parte passa do tamanho declarado do arquivo")
	}
	return nil
}

// PodeConcluir: tudo recebido, pelo mesmo usuário, dentro da validade.
func (e *Envio) PodeConcluir(ator uuid.UUID, agora time.Time) error {
	switch {
	case ator != e.CriadoPor:
		return domainerr.NewValidation("este envio é de outro usuário")
	case agora.After(e.ExpiraEm):
		return domainerr.NewValidation("o envio expirou; envie o arquivo de novo")
	case e.Recebido != e.Tamanho:
		return domainerr.NewValidation(fmt.Sprintf("faltam %d bytes do arquivo", e.Tamanho-e.Recebido))
	}
	return nil
}

// Legivel formata bytes para a mensagem ao usuário.
func Legivel(n int64) string {
	const k = 1024
	switch {
	case n >= k*k*k:
		return strings.Replace(fmt.Sprintf("%.1f GB", float64(n)/(k*k*k)), ".", ",", 1)
	case n >= k*k:
		return strings.Replace(fmt.Sprintf("%.1f MB", float64(n)/(k*k)), ".", ",", 1)
	case n >= k:
		return fmt.Sprintf("%d KB", n/k)
	}
	return fmt.Sprintf("%d bytes", n)
}

// Repository guarda metadados de arquivos e envios, sempre na empresa do contexto.
type Repository interface {
	// Parametros: limites da empresa (definidos pela VentureERP) e uso.
	Parametros(ctx context.Context) (Parametros, error)
	// Espaco lista o que ocupa o espaço: os vínculos vivos com revisões, os
	// arquivos sem vínculo e as reservas de envio em andamento.
	Espaco(ctx context.Context) (vinculos []VinculoNoEspaco, soltos []ConteudoSolto, enviosBytes, enviosQtd int64, err error)
	// RemoverConteudo marca os vínculos como removidos (conferidos por
	// ConferirRemocao dentro da transação, com as linhas travadas) e chama
	// remover para cada conteúdo que nenhum arquivo vivo usa mais. Devolve
	// quantos vínculos saíram e quantos bytes voltaram.
	RemoverConteudo(ctx context.Context, vinculos []int64, motivo string, ator uuid.UUID, remover func(sha256 string) error) (int, int64, error)

	CriarEnvio(ctx context.Context, e *Envio) error
	Envio(ctx context.Context, id uuid.UUID) (*Envio, error)
	// ReservarEnvio reserva o envio para gravar a parte que começa em
	// recebido; false quando outra requisição está gravando ou já avançou.
	ReservarEnvio(ctx context.Context, id uuid.UUID, recebido int64, ate time.Time) (bool, error)
	// LiberarEnvio grava o novo total recebido (de → para) e solta a reserva.
	LiberarEnvio(ctx context.Context, id uuid.UUID, de, para int64) error
	ApagarEnvio(ctx context.Context, id uuid.UUID) error

	// Criar grava a linha; mover coloca o conteúdo no lugar definitivo, na
	// mesma trava (a varredura não apaga o conteúdo que acabou de entrar).
	Criar(ctx context.Context, a *Arquivo, mover func() error) error
	Obter(ctx context.Context, id uuid.UUID) (*Arquivo, error)
	ObterVarios(ctx context.Context, ids []uuid.UUID) ([]Arquivo, error)
}
