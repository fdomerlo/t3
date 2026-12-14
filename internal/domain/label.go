package domain

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var labelNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]{0,31}$`)

// Label is a reusable tag that can be attached to any task.
type Label struct {
	ID   int64
	Name string
}

func NormalizeLabel(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func (l Label) Validate() error {
	name := NormalizeLabel(l.Name)
	if name == "" {
		return fmt.Errorf("%w: label name is required", ErrInvalidInput)
	}
	if !labelNameRegex.MatchString(name) {
		return fmt.Errorf("%w: invalid label name %q (use letters, digits, ., _, / or -)", ErrInvalidInput, l.Name)
	}
	return nil
}

// NormalizeLabels cleans, deduplicates and sorts a list of label names.
func NormalizeLabels(names []string) []string {
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, raw := range names {
		name := NormalizeLabel(raw)
		if name == "" || !labelNameRegex.MatchString(name) {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ParseLabels splits a comma-separated label list.
func ParseLabels(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if name := NormalizeLabel(part); name != "" {
			out = append(out, name)
		}
	}
	return NormalizeLabels(out)
}
