package state

import (
	"regexp"
	"strings"
)

// The caster sees "Электрокнут царапает осину." Someone else's whip names its
// owner first, as in "Электрокнут Олегуса задевает вас." The verb must
// therefore directly follow the spell, with at most a short adverb between.
// Strong blows are decorated, such as "##ОХРЕНАЧИВАЕТ##" and "<-уродует->".
var lashLine = regexp.MustCompile(`^электрокнут (?:(?:слегка|чуть) )?(?:\p{L}+(?:ет|ит)|[#<*=~-]+\p{L}+(?:ет|ит)[#>*=~-]+) [\p{L} -]{1,120}[.!]+$`)

func ownLash(lower string) bool {
	return lashLine.MatchString(lower) && !strings.HasSuffix(strings.TrimRight(lower, ".!"), " вас")
}

// ownKick opens the answer to лягнуть and пнуть, hit or miss.
var ownKick = regexp.MustCompile(`^вы (?:лягнули|пнули) [^'"«»:!?]{1,120}[.!]$`)
