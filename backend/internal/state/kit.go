package state

import "regexp"

// A slot in angle brackets, then an item, flags included, or --- for an empty slot.
var kitRow = regexp.MustCompile(`^<[^<>]*[а-яё][^<>]*> +[^<>\s][^<>]*$`)

// kitPage follows the answer to экипировка from its heading to the prompt.
// It only tells whose answer this is. handPage decides about the weapons.
type kitPage struct {
	started, broken bool
	rows            int
}

// line expects every line of the block. A page counts only right after the
// prompt and without one foreign line, so chat or a quote cannot pose as one.
func (k *kitPage) line(lower string, direct bool) {
	switch {
	case lower == "":
	case !k.started:
		k.started, k.broken = true, !direct || lower != "на вас надето:"
	case kitRow.MatchString(lower):
		k.rows++
	default:
		k.broken = true
	}
}

func (k kitPage) complete() bool { return !k.broken && k.rows > 0 }
