package armazenamento

import (
	"context"
	"time"

	"github.com/google/uuid"

	arquivorepo "github.com/FelipePn10/panossoerp/internal/infrastructure/repository/arquivo"
)

type filaDaVarredura interface {
	EnviosVencidos(ctx context.Context, agora time.Time, max int) ([]uuid.UUID, error)
	ApagarOrfaos(ctx context.Context, antes time.Time, max int) ([]arquivorepo.Conteudo, error)
	Liberar(ctx context.Context, c arquivorepo.Conteudo, remover func() error) (bool, error)
}

type registrador interface {
	Info(msg string, args ...any)
	Error(msg string, args ...any)
}

// Varredura apaga, de hora em hora, o envio abandonado e o arquivo que ninguém
// vinculou depois de 24 h (a pessoa subiu e desistiu de gravar o documento).
// O conteúdo só sai do disco quando nenhum arquivo da empresa o usa mais.
type Varredura struct {
	fila      filaDaVarredura
	disco     *Disco
	logger    registrador
	intervalo time.Duration
	prazo     time.Duration
	porCiclo  int
}

func NovaVarredura(f filaDaVarredura, d *Disco, logger registrador) *Varredura {
	return &Varredura{fila: f, disco: d, logger: logger, intervalo: time.Hour, prazo: 24 * time.Hour, porCiclo: 500}
}

func (v *Varredura) Run(ctx context.Context) {
	t := time.NewTicker(v.intervalo)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			v.Ciclo(ctx, time.Now())
		}
	}
}

// Ciclo devolve quantos envios e quantos conteúdos foram apagados.
func (v *Varredura) Ciclo(ctx context.Context, agora time.Time) (envios, conteudos int) {
	ids, err := v.fila.EnviosVencidos(ctx, agora, v.porCiclo)
	if err != nil {
		v.logger.Error("varredura de arquivos: envios vencidos", "erro", err)
	}
	for _, id := range ids {
		if err := v.disco.DescartarEnvio(ctx, id); err != nil {
			v.logger.Error("varredura de arquivos: descartar envio", "envio", id, "erro", err)
			continue
		}
		envios++
	}
	orfaos, err := v.fila.ApagarOrfaos(ctx, agora.Add(-v.prazo), v.porCiclo)
	if err != nil {
		v.logger.Error("varredura de arquivos: órfãos", "erro", err)
	}
	for _, c := range orfaos {
		c := c
		apagou, err := v.fila.Liberar(ctx, c, func() error { return v.disco.Remover(ctx, c.Empresa, c.SHA256) })
		if err != nil {
			v.logger.Error("varredura de arquivos: liberar conteúdo", "empresa", c.Empresa, "erro", err)
			continue
		}
		if apagou {
			conteudos++
		}
	}
	if envios+conteudos > 0 {
		v.logger.Info("varredura de arquivos", "envios", envios, "conteudos", conteudos)
	}
	return envios, conteudos
}
