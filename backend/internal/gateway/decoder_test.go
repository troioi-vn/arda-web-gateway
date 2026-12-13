package gateway

import (
	"testing"

	"golang.org/x/text/encoding/charmap"
)

func TestTextDecoderDecodeCP1251(t *testing.T) {
	t.Parallel()

	encoder := charmap.Windows1251.NewEncoder()
	source := "\x1b[32mПривет, Арда!\x1b[0m\n"
	encoded, err := encoder.Bytes([]byte(source))
	if err != nil {
		t.Fatalf("encode cp1251: %v", err)
	}

	decoder := NewTextDecoder()
	got := decoder.Decode(encoded)
	if got != source {
		t.Fatalf("decoded text mismatch:\nwant=%q\ngot =%q", source, got)
	}
}

func TestFixSmaugYaArtifact(t *testing.T) {
	t.Parallel()

	input := "землЯ и каплЯ, но Ярость и Я."
	want := "земля и капля, но Ярость и Я."

	got := fixSmaugYaArtifact(input)
	if got != want {
		t.Fatalf("artifact fix mismatch:\nwant=%q\ngot =%q", want, got)
	}
}

func TestArdaChunkBoundaries(t *testing.T) {
	decoder := NewTextDecoder()
	var got string
	for _, part := range []string{"Земл", "Я\n", "\rЯрость\r", "\n"} {
		b, err := charmap.Windows1251.NewEncoder().Bytes([]byte(part))
		if err != nil {
			t.Fatal(err)
		}
		got += decoder.Decode(b)
	}
	if got != "Земля\nЯрость\n" {
		t.Fatalf("decoded %q", got)
	}
	var f TelnetFilter
	f.Filter([]byte{255, 251})
	if got := string(f.Filter([]byte{1, '?'})); got != "?" || !f.PrivateInput {
		t.Fatal("missed WILL ECHO")
	}
	f.Filter([]byte{255, 252, 1})
	if f.PrivateInput {
		t.Fatal("missed WONT ECHO")
	}
}

func TestTelnetPreservesCP1251YaAndStripsGoAhead(t *testing.T) {
	var f TelnetFilter
	got := f.Filter([]byte{255, 255, ' ', 255})
	got = append(got, f.Filter([]byte{'!', 255, 249})...)
	if text := NewTextDecoder().Decode(got); text != "я я!" {
		t.Fatalf("decoded %q", text)
	}
}
