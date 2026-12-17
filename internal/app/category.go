package app

import (
	"context"
	"slices"
	"strings"

	"github.com/jfxdev/scout/internal/gardarr"
)

// addCategory returns the spelling of category to send to a worker, so that an
// addition never creates a category that differs from an existing one only in
// case. qBittorrent, one per worker, tells "Games" and "games" apart; Gardarr
// keeps a global registry of categories and passes the name through as given.
//
// A spelling already used by torrents on the destination worker wins: the
// requested one, else the one in Gardarr's registry, else the most used. With
// none on the worker, the registry's spelling is used (the requested one if
// the registry has it), and failing that the category as requested. The registry is read only when needed and only as a
// hint: when it cannot be read, the worker's torrents decide alone.
func (s *Service) addCategory(ctx context.Context, category, workerID string, listing gardarr.Listing) string {
	if category == "" {
		return ""
	}
	used := map[string]int{}
	for _, t := range listing.Torrents {
		if t.WorkerID == workerID && strings.EqualFold(t.Category, category) {
			used[t.Category]++
		}
	}
	if used[category] > 0 {
		return category
	}
	var registered []string
	if categories, err := s.Torrents.Categories(ctx); err == nil {
		for _, c := range categories {
			if strings.EqualFold(c.Name, category) {
				registered = append(registered, c.Name)
			}
		}
	}
	return pickCategory(category, used, registered)
}

func pickCategory(category string, used map[string]int, registered []string) string {
	slices.Sort(registered)
	for _, name := range registered {
		if used[name] > 0 {
			return name
		}
	}
	if len(used) > 0 {
		names := make([]string, 0, len(used))
		for name := range used {
			names = append(names, name)
		}
		// Most used first, then by name, so the choice is stable.
		slices.SortFunc(names, func(a, b string) int {
			if used[a] != used[b] {
				return used[b] - used[a]
			}
			return strings.Compare(a, b)
		})
		return names[0]
	}
	if len(registered) > 0 && !slices.Contains(registered, category) {
		return registered[0]
	}
	return category
}
