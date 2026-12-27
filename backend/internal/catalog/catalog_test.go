package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestCatalogReference(t *testing.T) {
	got, err := os.ReadFile("../../../docs/phrases.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != Default().Markdown(false) {
		t.Fatal("phrase reference drift, run make catalog-docs")
	}
	for _, r := range Default().Rules() {
		if (r.Kind == Zone) != strings.Contains(Default().Markdown(true), r.Phrase) {
			t.Fatal(r)
		}
	}
}

func TestCatalogInvalid(t *testing.T) {
	row := "zone | Роща | Шумят деревья. | fixture\n"
	for _, tc := range []struct{ name, data, want string }{
		{"header", strings.Replace(defaults, "source", "sources", 1), "1: expected header"},
		{"typo", header + "\nzon | Нора | Шумят деревья. | fixture\nEND", "2: unknown kind"},
		{"column", header + "\n" + strings.TrimSpace(row) + " | extra\nEND", "2: expected exactly four"},
		{"timer", header + "\nstart|доспе|Шумят деревья.|x\nEND", "2: unknown timer"},
		{"notice", header + "\nnotice|плавать|Шумят деревья.|x\nEND", "2: expected a lower-case"},
		{"source", header + "\nzone|Роща|Шумят деревья.| \nEND", "2: empty source"},
		{"blank", header + "\nzone| |Шумят деревья.|x\nEND", "2: empty name"},
		{"phrase", header + "\nzone|Роща| |x\nEND", "2: empty phrase"},
		{"duplicate", header + "\n" + row + "zone|Лес| ШУМЯТ деревья!.. |x\nEND", "3: duplicate"},
		{"cross", header + "\n" + row + "end|плавать|шумят деревья|x\nEND", "conflicting phrase with line 2"},
		{"quoted", header + "\nzone|Роща|Гость говорит 'Шумят деревья.'|x\nEND", "2: expected a literal"},
		{"pattern", header + "\nzone|Роща|Шумят .*|x\nEND", "2: expected a literal"},
		{"partial", header + "\n" + row, "missing END"},
		{"garbage", defaults + "noise", "unexpected content"},
		{"missing", header + "\n" + row + "END", "missing or changed built-in"},
		{"bytes", header + "\n" + row + "\xff", "3: invalid UTF-8"},
		{"ansi", header + "\n" + row + "\033", "3: invalid UTF-8"},
		{"size", strings.Repeat("a", maxBytes+1), "exceeds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "phrases.txt")
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if set, err := Load(path); set != nil || err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), path) {
				t.Fatal(set, err)
			}
		})
	}
}

func TestCatalogConcurrentReaders(t *testing.T) {
	var store Store
	next, err := parse(strings.Replace(defaults, "\nEND", "\nzone|Роща|Шумят деревья.|test\nstart|плавать|Волна поднимает вас.|test\nEND", 1))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			for range 5000 {
				s := store.Current()
				if (s.Lookup("шумят деревья.").Name == "Роща") != (s.Lookup("волна поднимает вас.").Name == Swim) {
					t.Error("partial catalog")
					return
				}
			}
		})
	}
	for range 5000 {
		store.Replace(next)
		store.Replace(Default())
	}
	wg.Wait()
}
