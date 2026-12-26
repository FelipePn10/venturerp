package repository

import "context"

// AvisoDaNota: o aviso de recebimento que a nota do fornecedor abriu, ou o
// aviso aberto à mão para o mesmo pedido ao qual ela se juntou.
type AvisoDaNota struct {
	ID     int64
	Numero int64
	// Novo: o aviso nasceu agora (não existia aviso da nota nem do pedido).
	Novo bool
}

// AvisoPelaNotaRepository abre o aviso de recebimento pela nota de entrada
// importada: as linhas de pedido da nota, com as quantidades dela.
type AvisoPelaNotaRepository interface {
	// AbrirAvisoDaNota devolve nil quando a nota não tem linha de pedido que
	// movimente estoque.
	AbrirAvisoDaNota(ctx context.Context, entryID int64) (*AvisoDaNota, error)
}
