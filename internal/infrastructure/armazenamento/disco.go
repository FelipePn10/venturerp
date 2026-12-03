// Package armazenamento guarda o conteúdo dos arquivos no disco do servidor.
//
// Layout: <raiz>/<empresa>/<ab>/<cd>/<sha256> — o mesmo conteúdo na mesma
// empresa existe uma vez só. Envios em andamento ficam em <raiz>/.envios e só
// entram no lugar definitivo por rename (atômico no mesmo sistema de arquivos):
// quem lê nunca vê arquivo pela metade.
package armazenamento

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"

	"github.com/google/uuid"

	"github.com/FelipePn10/panossoerp/internal/application/ports"
)

var shaValido = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ErrNaoEncontrado: o conteúdo não está no disco.
var ErrNaoEncontrado = errors.New("conteúdo do arquivo não encontrado no armazenamento")

type Disco struct{ raiz string }

var _ ports.Armazenamento = (*Disco)(nil)

// NovoDisco prepara a raiz (cria as pastas e confere que é gravável).
func NovoDisco(raiz string) (*Disco, error) {
	if raiz == "" {
		return nil, errors.New("pasta de arquivos não configurada (ARQUIVOS_DIR)")
	}
	abs, err := filepath.Abs(raiz)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(abs, ".envios"), 0o750); err != nil {
		return nil, fmt.Errorf("pasta de arquivos %s: %w", abs, err)
	}
	teste, err := os.CreateTemp(filepath.Join(abs, ".envios"), ".gravavel-*")
	if err != nil {
		return nil, fmt.Errorf("pasta de arquivos %s não é gravável: %w", abs, err)
	}
	_ = teste.Close()
	_ = os.Remove(teste.Name())
	return &Disco{raiz: abs}, nil
}

func (d *Disco) caminhoEnvio(id uuid.UUID) string {
	return filepath.Join(d.raiz, ".envios", id.String()+".part")
}

func (d *Disco) caminho(empresa int64, sha string) (string, error) {
	if empresa <= 0 || !shaValido.MatchString(sha) {
		return "", fmt.Errorf("endereço de arquivo inválido")
	}
	return filepath.Join(d.raiz, strconv.FormatInt(empresa, 10), sha[0:2], sha[2:4], sha), nil
}

func (d *Disco) GravarParte(ctx context.Context, envio uuid.UUID, inicio int64, r io.Reader, max int64) (int64, error) {
	f, err := os.OpenFile(d.caminhoEnvio(envio), os.O_WRONLY|os.O_CREATE, 0o640)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	// O banco é a verdade do quanto foi recebido: bytes além disso são de uma
	// parte que caiu no meio e serão reenviados.
	if err := f.Truncate(inicio); err != nil {
		return 0, err
	}
	if _, err := f.Seek(inicio, io.SeekStart); err != nil {
		return 0, err
	}
	n, err := io.Copy(f, io.LimitReader(contextReader{ctx, r}, max+1))
	if err != nil {
		_ = f.Truncate(inicio)
		return 0, err
	}
	if n > max {
		_ = f.Truncate(inicio)
		return 0, fmt.Errorf("a parte passa de %d bytes", max)
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	return n, nil
}

func (d *Disco) Cabecalho(_ context.Context, envio uuid.UUID, n int) ([]byte, error) {
	f, err := os.Open(d.caminhoEnvio(envio))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	lidos, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:lidos], nil
}

func (d *Disco) Calcular(ctx context.Context, envio uuid.UUID) (string, int64, error) {
	f, err := os.Open(d.caminhoEnvio(envio))
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, contextReader{ctx, f})
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func (d *Disco) Mover(ctx context.Context, envio uuid.UUID, empresa int64, sha string) error {
	origem := d.caminhoEnvio(envio)
	destino, err := d.caminho(empresa, sha)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destino), 0o750); err != nil {
		return err
	}
	if _, err := os.Stat(destino); err == nil {
		return d.DescartarEnvio(ctx, envio) // já existia: deduplicado
	}
	if err := os.Rename(origem, destino); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(destino)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func (d *Disco) DescartarEnvio(_ context.Context, envio uuid.UUID) error {
	if err := os.Remove(d.caminhoEnvio(envio)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (d *Disco) Abrir(_ context.Context, empresa int64, sha string) (io.ReadSeekCloser, int64, error) {
	p, err := d.caminho(empresa, sha)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, ErrNaoEncontrado
	}
	if err != nil {
		return nil, 0, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, st.Size(), nil
}

func (d *Disco) Remover(_ context.Context, empresa int64, sha string) error {
	p, err := d.caminho(empresa, sha)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// contextReader interrompe a cópia longa quando o cliente desiste.
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// Espaco: livre (para quem não é root) e total do sistema de arquivos da raiz.
func (d *Disco) Espaco(_ context.Context) (int64, int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(d.raiz, &st); err != nil {
		return 0, 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), int64(st.Blocks) * int64(st.Bsize), nil
}
