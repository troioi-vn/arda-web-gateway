package state

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
)

func extended(t *testing.T, rows string) *catalog.Set {
	t.Helper()
	data, err := os.ReadFile("../catalog/phrases.txt")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), "\nEND", "\n"+rows+"\nEND", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	set, err := catalog.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestCatalogEveryRule(t *testing.T) {
	set := catalog.Default()
	if err := CheckCatalog(set); err != nil {
		t.Fatal(err)
	}
	for _, r := range set.Rules() {
		var q Inbox
		q.record(strings.ToUpper(r.Phrase), nil)
		switch r.Kind {
		case catalog.Zone:
			if len(q.events) != 1 || q.events[0].Kind != "zone_reset" || q.events[0].Zone != r.Name {
				t.Fatal(r, q.events)
			}
		case catalog.Start:
			if len(q.events) != 0 || len(q.Spells()) != 1 || q.Spells()[0].Effect != r.Name || !q.Spells()[0].StartObserved {
				t.Fatal(r, q.Spells())
			}
		case catalog.End, catalog.Notice:
			if len(q.events) != 1 || q.events[0].Kind != "effect_expired" || q.events[0].Effect != r.Name || len(q.Spells()) != 0 {
				t.Fatal(r, q.events)
			}
		}
		var control Inbox
		control.record("Гость говорит '"+r.Phrase+"'", nil)
		control.record(r.Phrase+" Почти.", nil)
		if len(control.events) != 0 || len(control.Spells()) != 0 {
			t.Fatal(r, control.events)
		}
	}
}

func TestCatalogHistorical(t *testing.T) {
	var q Inbox
	for _, s := range []string{
		"Ветер завывает среди скал!..", "Какой-то шорох раздался невдалеке. Может, разбойники идут?",
		"Комочки земли сыплются вам за шиворот", "Таинственный шорох доносится со всех сторон...",
		"Ваше тело окружилось подобием магического доспеха.",
		"Магический доспех, окружающий ваше тело, исчез!",
	} {
		q.record(s, nil)
	}
	if len(q.events) != 3 || len(q.Spells()) != 1 || q.events[0].Zone != "Маленькая долина (архив)" || q.events[1].Zone != "Разбойничье логово (Скрытая долина)" || q.events[2].Zone != "Заброшенная нора" {
		t.Fatal(q.Snapshot(), q.Spells())
	}
	q.record("Магический доспех, окружающий ваше тело, исчез.", nil)
	if len(q.Spells()) != 0 || q.events[3].Effect != "доспех" {
		t.Fatal(q.Snapshot())
	}
}

func TestCatalogReserved(t *testing.T) {
	for _, phrase := range []string{"Вы ослепли!", "Вы прозрели.", "Гость покинул Арду и затерялся во тьме за пределами мира.", "Вы попросили у маслютика дать вам задание.", "Вы отравлены!", "Вы не можете влезть туда.", "Успешно сохранен.", "Вы начали копать...", "Вам хочется есть!", "Вы не смогли сконцентрироваться.", "Вы уже на месте.", "Ваши глаза ничего не видят!"} {
		for _, rule := range []string{"zone|Роща|", "end|доспех|", "notice|ветер|"} {
			set := extended(t, rule+phrase+"|test")
			if err := CheckCatalog(set); err == nil || !strings.Contains(err.Error(), "conflicts") {
				t.Fatal(phrase, err)
			}
			f := classifyLine(phrase, set)
			if f.zone != "" || f.expired != "" || f.started != "" {
				t.Fatal(f)
			}
		}
	}
	set := extended(t, "zone|Роща|Вы ослепли.|test")
	if err := CheckCatalog(set); err == nil || !strings.Contains(err.Error(), "blinded") {
		t.Fatal(err)
	}
	var q Inbox
	q.observeLine(classifyLine("Вы ослепли!", set), nil)
	if q.Vision() != "blinded" || len(q.PendingStops(nil)) != 1 {
		t.Fatal(q.Snapshot())
	}
}

func TestCatalogBoundaries(t *testing.T) {
	next := extended(t, "zone|Роща|Шумят деревья.|test\nstart|плавать|Волна поднимает вас.|test\nnotice|ветер|Тихий ветер стих.|test")
	if err := CheckCatalog(next); err != nil {
		t.Fatal(err)
	}
	one, two := NewService("", slog.Default()), NewService("", slog.Default())
	var a, b Inbox
	ingest := func(s *Service, q *Inbox, line string, set *catalog.Set) {
		t.Helper()
		if err := s.IngestWithCatalog("fixture", line, q, set); err != nil {
			t.Fatal(err)
		}
	}
	ingest(one, &a, "Шумят деревья.\nШумят де", nil)
	ingest(two, &b, "Шумят де", nil)
	ingest(one, &a, "ревья.\nВолна поднимает вас.\n<100/125зд 20/20ма ", next)
	ingest(two, &b, "ревья.\n", nil)
	ingest(one, &a, "20/40дв 20оп> ", nil)
	if !a.HasPrompt || len(a.events) != 1 || len(b.events) != 0 || len(a.Spells()) != 1 || len(b.Spells()) != 0 {
		t.Fatal(a.Snapshot(), b.Snapshot())
	}
	ingest(two, nil, "Тихий ветер стих.\nШумят де", next)
	ingest(two, &b, "ревья.\n", next)
	if len(b.events) != 0 {
		t.Fatal(b.Snapshot())
	}
	ingest(one, &a, "Тихий ветер стих.\n", next)
	ingest(one, &a, "Тихий ветер стих.\n", nil)
	if len(a.events) != 2 || a.events[1].Effect != "ветер" || a.events[1].Count != 1 || len(a.PendingStops(nil)) != 1 || len(a.Spells()) != 1 {
		t.Fatal(a.Snapshot())
	}
	other := extended(t, "notice|бриз|Тихий ветер стих.|test")
	ingest(one, &a, "Тихий ветер стих.\n", other)
	if len(a.events) != 3 || a.events[1].Effect != "ветер" || a.events[2].Effect != "бриз" {
		t.Fatal(a.Snapshot())
	}
}
