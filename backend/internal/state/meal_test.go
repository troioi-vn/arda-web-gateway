package state

import "testing"

func TestMealIsRecognised(t *testing.T) {
	const prompt = "<449/449зд 477/487ма 356/356дв 1526636оп 11797мон 14ч>"
	for text, want := range map[string]bool{
		"Вы достали пирог с грибами из сумки.\nВы съели пирог с грибами.\nК вам пришло чувство сытости.\n": true,
		"Вы съели пирог с грибами.\n":            true,
		"Вы достали пирог с грибами из сумки.\n": false,
		"Вы достали пирог с грибами из сумки.\nГость машет рукой.\nВы съели пирог с грибами.\n": false,
		"К вам пришло чувство сытости.\n":   false,
		"Вы не голодны.\n":                  false,
		"\nВы съели пирог с грибами.\n":     false,
		"Гость говорит 'Вы съели пирог.'\n": false,
		"Гость съел пирог с грибами.\n":     false,
		"Вы съели пирог с грибами. Шутка\n": false,
	} {
		var got bool
		for i := range len(text) {
			got = false
			p := NewParser()
			for _, part := range []string{text[:i], text[i:] + "\n" + prompt} {
				for _, e := range p.Feed(part).Events {
					got = got || e.Kind == Prompted && e.Ate
				}
			}
			if got != want {
				t.Fatalf("%q split at %d: %v", text, i, got)
			}
		}
	}
}
