package sqlc

// Executor expõe a conexão (pool ou transação) destas consultas para o código
// escrito à mão que precisa gravar na MESMA transação — ex.: as horas por
// pessoa da etapa da OF. Arquivo manual: o sqlc não o gera nem apaga.
func (q *Queries) Executor() DBTX { return q.db }
