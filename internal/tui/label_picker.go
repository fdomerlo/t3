package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"

	"github.com/fdomerlo/t3/internal/domain"
)

// labelPickerState implements a reusable keyboard-first multi-select label
// picker with optional live filtering and quick creation of new labels.
type labelPickerState struct {
	options  []string
	selected map[string]bool
	cursor   int
	input    textinput.Model
	typing   bool
}

func newLabelPickerInput(placeholder string) textinput.Model {
	in := textinput.New()
	in.Placeholder = placeholder
	in.Prompt = ""
	in.CharLimit = 120
	in.Width = 40
	return in
}

func (p *labelPickerState) init(catalog []domain.Label, preselected []string, placeholder string) {
	seen := make(map[string]bool, len(catalog)+len(preselected))
	opts := make([]string, 0, len(catalog)+len(preselected))
	for _, l := range catalog {
		norm := domain.NormalizeLabel(l.Name)
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		opts = append(opts, norm)
	}
	sel := make(map[string]bool, len(preselected))
	for _, raw := range preselected {
		norm := domain.NormalizeLabel(raw)
		if norm == "" {
			continue
		}
		sel[norm] = true
		if !seen[norm] {
			seen[norm] = true
			opts = append(opts, norm)
		}
	}
	sort.Strings(opts)
	p.options = opts
	p.selected = sel
	p.cursor = 0
	if p.input.CharLimit == 0 {
		p.input = newLabelPickerInput(placeholder)
	} else {
		p.input.Placeholder = placeholder
	}
	p.input.SetValue("")
	p.input.Blur()
	p.typing = len(opts) == 0
}

func (p *labelPickerState) setWidth(w int) {
	p.input.Width = maxInt(w, 12)
}

func (p labelPickerState) filteredOptions() []string {
	q := domain.NormalizeLabel(p.input.Value())
	if q == "" {
		return p.options
	}
	out := make([]string, 0, len(p.options))
	for _, opt := range p.options {
		if strings.Contains(opt, q) {
			out = append(out, opt)
		}
	}
	return out
}

func (p *labelPickerState) clampCursor() {
	opts := p.filteredOptions()
	if len(opts) == 0 {
		p.cursor = 0
		return
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
	if p.cursor >= len(opts) {
		p.cursor = len(opts) - 1
	}
}

func (p *labelPickerState) move(delta int) {
	opts := p.filteredOptions()
	if len(opts) == 0 {
		p.cursor = 0
		return
	}
	n := len(opts)
	p.cursor = (p.cursor + delta%n + n) % n
}

func (p *labelPickerState) toggleCurrent() bool {
	opts := p.filteredOptions()
	if len(opts) == 0 {
		return false
	}
	if p.cursor < 0 || p.cursor >= len(opts) {
		p.cursor = 0
	}
	lbl := opts[p.cursor]
	if p.selected == nil {
		p.selected = make(map[string]bool)
	}
	if p.selected[lbl] {
		delete(p.selected, lbl)
	} else {
		p.selected[lbl] = true
	}
	return true
}

func (p *labelPickerState) addFromInput() []string {
	added := domain.ParseLabels(p.input.Value())
	if len(added) == 0 {
		return nil
	}
	if p.selected == nil {
		p.selected = make(map[string]bool, len(added))
	}
	exists := make(map[string]bool, len(p.options))
	for _, opt := range p.options {
		exists[opt] = true
	}
	for _, lbl := range added {
		p.selected[lbl] = true
		if !exists[lbl] {
			exists[lbl] = true
			p.options = append(p.options, lbl)
		}
	}
	sort.Strings(p.options)
	p.input.SetValue("")
	p.cursor = 0
	return added
}

func (p labelPickerState) selectedList() []string {
	if len(p.selected) == 0 {
		return nil
	}
	out := make([]string, 0, len(p.selected))
	for lbl, on := range p.selected {
		if on {
			out = append(out, lbl)
		}
	}
	sort.Strings(out)
	return out
}

func (p labelPickerState) renderRows(styles Styles, innerW, maxVisible int, focused bool) []string {
	if maxVisible < 1 {
		maxVisible = 1
	}
	opts := p.filteredOptions()
	var lines []string
	if len(opts) == 0 {
		if strings.TrimSpace(p.input.Value()) != "" {
			lines = append(lines, styles.EmptyState.Render(truncateText("  Sin coincidencias (Enter crea label nueva)", innerW)))
		} else {
			lines = append(lines, styles.EmptyState.Render(truncateText("  Sin labels creadas (escribí para crear)", innerW)))
		}
	} else {
		cursor := p.cursor
		if cursor < 0 {
			cursor = 0
		}
		if cursor >= len(opts) {
			cursor = len(opts) - 1
		}
		start := 0
		if cursor >= maxVisible {
			start = cursor - maxVisible + 1
		}
		end := minInt(start+maxVisible, len(opts))
		if end-start < maxVisible && start > 0 {
			start = maxInt(0, end-maxVisible)
		}
		for i := start; i < end; i++ {
			lbl := opts[i]
			mark := "[ ]"
			if p.selected[lbl] {
				mark = "[x]"
			}
			prefix := "  "
			isCur := focused && !p.typing && i == cursor
			if isCur {
				prefix = "▶ "
			}
			row := truncateText(fmt.Sprintf("%s%s %s", prefix, mark, lbl), innerW)
			if isCur {
				lines = append(lines, styles.RowSelected.Width(innerW).Render(row))
			} else if p.selected[lbl] {
				lines = append(lines, styles.Code.Render(row))
			} else {
				lines = append(lines, styles.RowNormal.Render(row))
			}
		}
		if len(opts) > maxVisible {
			lines = append(lines, styles.Muted.Render(truncateText(fmt.Sprintf("  %d-%d/%d labels", start+1, end, len(opts)), innerW)))
		}
	}
	if p.typing || len(p.options) == 0 {
		lines = append(lines, truncateText("  + "+p.input.View(), innerW))
	}
	return lines
}
