package state

import "testing"

func TestStyleReply(t *testing.T) {
	const (
		evasive  = "Вы приготовились по возможности уклоняться от боЯ.\n"
		standard = "Вы приготовились к обычному бою.\n"
		failed   = "Вы еще плохо помните, как дратьсЯ в позиции уклонениЯ. Попробуйте еще раз.\n"
	)
	for name, tc := range map[string]struct {
		text   string
		style  Style
		failed bool
	}{
		"evasive":          {text: evasive, style: EvasiveStyle},
		"evasive failed":   {text: failed, style: EvasiveStyle, failed: true},
		"standard":         {text: standard, style: StandardStyle},
		"standard failed":  {"Вы еще плохо помните, как дратьсЯ в обычном бою. Попробуйте еще раз.\n", StandardStyle, true},
		"defensive":        {text: "Вы приготовились защищатьсЯ в бою.\n", style: DefensiveStyle},
		"defensive failed": {"Вы еще плохо помните, как дратьсЯ в защитной позиции. Попробуйте еще раз.\n", DefensiveStyle, true},
		"trailing line":    {text: evasive + "Вы замерзаете.\n", style: EvasiveStyle},
		"after a tick":     {text: "\n" + evasive},
		"second line":      {text: "Хорошо.\n" + evasive},
		"quoted":           {text: "Гость говорит 'Вы приготовились к обычному бою.'\n"},
		"longer":           {text: "Вы приготовились к обычному бою. Или нет.\n"},
		"shorter":          {text: "Вы приготовились к обычному бою\n"},
		"two at once":      {text: failed + standard},
		"with a room":      {text: evasive + "Поле.\nВыходы: север.\n"},
		"question":         {text: "Какой стиль боЯ выбрать (сейчас обычный)?\n"},
	} {
		t.Run(name, func(t *testing.T) {
			_, p, _ := liveInbox()
			p.Feed(clockPrompt(14))
			// A network read can end inside the line.
			runes := []rune(tc.text)
			p.Feed(string(runes[:len(runes)/2]))
			events := p.Feed(string(runes[len(runes)/2:]) + "\n" + clockPrompt(14)).Events
			e := events[len(events)-1]
			if e.Kind != Prompted || e.Style != tc.style || e.StyleFailed != tc.failed {
				t.Fatalf("%+v", e)
			}
		})
	}
}
