package state

// Style is a fighting style whose own reply lines have been seen in the game.
type Style string

const (
	EvasiveStyle   Style = "уклонение"
	DefensiveStyle Style = "защита"
	StandardStyle  Style = "обычный"
)

var styleNames = map[string]Style{
	"уклонение": EvasiveStyle, "evasive": EvasiveStyle,
	"защита": DefensiveStyle, "defensive": DefensiveStyle,
	"обычный": StandardStyle, "standard": StandardStyle,
}

// NamedStyle takes full names only. The replies for агрессивный and безумие
// are not known yet, and an abbreviation can mean something else, so those
// commands keep the ordinary matching.
func NamedStyle(name string) Style { return styleNames[name] }

type styleReply struct {
	style  Style
	failed bool
}

// Whole lines as the game printed them, in lower case.
var styleReplies = map[string]styleReply{
	"вы приготовились по возможности уклоняться от боя.":                         {style: EvasiveStyle},
	"вы еще плохо помните, как драться в позиции уклонения. попробуйте еще раз.": {EvasiveStyle, true},
	"вы приготовились защищаться в бою.":                                         {style: DefensiveStyle},
	"вы еще плохо помните, как драться в защитной позиции. попробуйте еще раз.":  {DefensiveStyle, true},
	"вы приготовились к обычному бою.":                                           {style: StandardStyle},
	"вы еще плохо помните, как драться в обычном бою. попробуйте еще раз.":       {StandardStyle, true},
}

// observeStyle keeps the first line of a direct answer. A second such line in
// the same block leaves the answer ambiguous.
func (b *blockStart) observeStyle(lower string) {
	found := styleReplies[lower]
	switch {
	case found.style == "":
	case b.style.style != "":
		b.confirmation = Conflicting
	case !b.seenLine && b.newlines == 0 && !b.weakened:
		b.style = found
	}
}

// styleAnswer drops the evidence if anything else in the block disputes it.
func (b *blockStart) styleAnswer(roomShown bool) styleReply {
	if roomShown || b.confirmation != NoConfirmation || b.recallFailure != "" {
		return styleReply{}
	}
	return b.style
}
