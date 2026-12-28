package state

import "testing"

// The page ends with a line holding one space and an empty line, as in play.
const foodPage = "\nОчень важно вовремя утолять голод и жажду командами ЕСТЬ(EAT) и\nПИТЬ(DRINK), иначе наступает голод, жажда и УСТАЛОСТЬ. Еду обычно\nможно купить в вашем родном городе, воду стоит носить с собой во \nфляжке, предварительно набрав ее из источника командой НАПОЛНИТЬ(FILL).\n \n\n"

func TestShortNounInAnotherCase(t *testing.T) {
	events := NewParser().Feed(foodPage + "<430/464зд 400/500ма 293/358дв 4384267оп 4268мон 3ч> ").Events
	page := events[len(events)-1].Page
	if page == nil {
		t.Fatal("the page was not recognized")
	}
	for topic, want := range map[string]bool{
		"еда": true, "Еда": true, "вода": true, "еда вода": true, "жажда": true, "голод": true, "есть": true,
		"еды": false, "ед": true, "зажарить": false, "готовить": false, "костер": false, "вода рыба": false, "": false,
	} {
		if got := page.Titles(NewHelpQuery(topic)) || page.Mentions(NewHelpQuery(topic)); got != want {
			t.Errorf("%q: %v, want %v", topic, got, want)
		}
	}
	for _, tc := range []struct {
		topic, line string
		want        bool
	}{
		{"еда", "Кусок еды.", true}, {"еда", "Рядом с едой.", true}, {"еда", "О еде.", true},
		{"еда", "Едкий дым.", false}, {"еда", "Единый мир.", false}, {"еда", "Едут люди.", false}, {"еда", "Едим вместе.", false}, {"еда", "Беду ждут.", false},
		{"заря", "До зари.", true}, {"заря", "Зарок.", false}, {"сила", "Нет силы.", true}, {"сила", "Силок.", false},
		{"душа", "Всей душой.", true}, {"вес", "Все.", false}, {"бой", "Боя нет.", false},
		// Longer words keep the old rule, also when the shortened form ends in а.
		{"палата", "Палы травы.", false}, {"школа", "В школе.", true},
	} {
		if got := NewHelpQuery(tc.topic).in([]string{tc.line}); got != tc.want {
			t.Errorf("%q in %q: %v, want %v", tc.topic, tc.line, got, tc.want)
		}
	}
}
