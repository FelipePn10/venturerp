package ports

import (
	"context"
	"io"

	"github.com/google/uuid"
)

// Armazenamento guarda o conteúdo dos arquivos fora do banco. A implementação
// padrão é o disco do servidor (custo zero); S3/R2 entram depois sem tocar nas
// regras. O conteúdo é endereçado pelo sha256 dentro da pasta da empresa.
type Armazenamento interface {
	// GravarParte acrescenta a parte ao envio em andamento, a partir de inicio.
	// Lê no máximo max bytes e devolve quantos gravou.
	GravarParte(ctx context.Context, envio uuid.UUID, inicio int64, r io.Reader, max int64) (int64, error)
	// Cabecalho devolve os primeiros n bytes do envio (classificação do formato).
	Cabecalho(ctx context.Context, envio uuid.UUID, n int) ([]byte, error)
	// Calcular devolve o sha256 e o tamanho do envio completo.
	Calcular(ctx context.Context, envio uuid.UUID) (sha256 string, tamanho int64, err error)
	// Mover coloca o envio no lugar definitivo da empresa; se o conteúdo já
	// existe, só descarta o envio (deduplicação). Chamado dentro da trava do
	// conteúdo, junto com a gravação da linha do arquivo.
	Mover(ctx context.Context, envio uuid.UUID, empresa int64, sha256 string) error
	// DescartarEnvio apaga a parte temporária (envio cancelado ou expirado).
	DescartarEnvio(ctx context.Context, envio uuid.UUID) error
	// Abrir devolve o conteúdo para leitura com salto (Range) e o tamanho.
	Abrir(ctx context.Context, empresa int64, sha256 string) (io.ReadSeekCloser, int64, error)
	// Remover apaga o conteúdo da empresa (só quando nenhum arquivo o usa).
	Remover(ctx context.Context, empresa int64, sha256 string) error
	// Espaco informa o espaço livre e total onde os arquivos ficam (o
	// administrador não define cota maior que o disco sem saber).
	Espaco(ctx context.Context) (livre, total int64, err error)
}
