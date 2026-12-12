// Package search полнотекстовый поиск по локальному кэшу на FTS5.
//
// Индекс обновляется по событиям из outbox и только ядром. Чтение идёт
// мимо ядра: поиск ничего не меняет.
package search

import "context"

// Hit результат поиска.
type Hit struct {
	MessageID string
	AccountID string
	Score     float64
}

// Searcher граница поиска.
type Searcher interface {
	Search(ctx context.Context, query string, limit int) ([]Hit, error)
}
