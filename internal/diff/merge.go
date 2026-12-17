package diff

import (
	"maps"
	"slices"
)

// merge pairs two lists by key and visits the keys in UTF-8 byte order. A side
// that lacks the key is nil.
func merge[T any](before, after []T, key func(T) string, visit func(key string, before, after *T)) {
	type pair struct{ before, after *T }
	pairs := make(map[string]pair, len(after))
	for i := range before {
		pairs[key(before[i])] = pair{before: &before[i]}
	}
	for i := range after {
		k := key(after[i])
		p := pairs[k]
		p.after = &after[i]
		pairs[k] = p
	}
	for _, k := range slices.Sorted(maps.Keys(pairs)) {
		visit(k, pairs[k].before, pairs[k].after)
	}
}
