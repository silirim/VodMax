package epg

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

const sample = `<?xml version="1.0" encoding="UTF-8"?>
<tv generator-info-name="test">
  <channel id="Rai1.it"><display-name>Rai 1</display-name><display-name>RAI UNO</display-name></channel>
  <channel id="Canale5.it"><display-name>Canale 5</display-name></channel>
  <programme start="20261029200000 +0100" stop="20261029203000 +0100" channel="Rai1.it">
    <title lang="it">TG1</title><desc lang="it">Edizione delle 20.</desc><category>News</category>
  </programme>
  <programme start="20261029203000 +0100" stop="20261029230000 +0100" channel="Rai1.it">
    <title>Un film &amp; altro</title><sub-title>Prima visione</sub-title><previously-shown start="20250101"/>
  </programme>
  <programme start="20261029200000 +0100" stop="20261029200000 +0100" channel="Rai1.it"><title>Durata zero</title></programme>
  <programme start="20261029200000 +0100" stop="20261029220000 +0100" channel="Canale5.it"><title>Scartato dal filtro</title></programme>
</tv>`

func TestParse(t *testing.T) {
	var seen []string
	g, err := Parse(strings.NewReader(sample), Options{
		OnChannel: func(c Channel) { seen = append(seen, c.ID) },
		Keep:      func(ch string, start, stop time.Time) bool { return ch == "rai1.it" },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Channels) != 2 || g.Channels[0].ID != "rai1.it" || len(g.Channels[0].Names) != 2 || len(seen) != 2 {
		t.Fatalf("channels: %+v", g.Channels)
	}
	if len(g.Programmes) != 2 {
		t.Fatalf("programmes: %+v", g.Programmes)
	}
	p := g.Programmes[1]
	if p.Title != "Un film & altro" || p.Subtitle != "Prima visione" || p.Stop.Sub(p.Start) != 150*time.Minute {
		t.Fatalf("programme: %+v", p)
	}
	if g.Programmes[0].Airing != "" || p.Airing != "rerun" {
		t.Fatalf("airing: %q %q", g.Programmes[0].Airing, p.Airing)
	}
	if g.Programmes[0].Start.UTC().Hour() != 19 {
		t.Fatalf("offset not applied: %v", g.Programmes[0].Start)
	}
}

func TestParseTime(t *testing.T) {
	for _, s := range []string{"20261029200000 +0100", "202610292000 +0100", "20261029190000",
		"20261029200000+0100", "20261029200000 +01:00", "20261029190000Z", "20261029190000 Z", "20261029200000 +01"} {
		if tm, err := ParseTime(s); err != nil || tm.UTC().Hour() != 19 {
			t.Errorf("%q → %v %v", s, tm, err)
		}
	}
	if _, err := ParseTime("domani"); err == nil {
		t.Error("invalid time accepted")
	}
}

// stop is optional in XMLTV: a programme without it ends when the next one
// of its channel starts; the last one, with nothing after it, is left out.
func TestParseWithoutStop(t *testing.T) {
	const guide = `<tv>
  <programme start="20261029200000 +0100" channel="A"><title>Uno</title></programme>
  <programme start="20261029200000 +0100" channel="B"><title>Altro canale</title></programme>
  <programme start="20261029203000 +0100" channel="A"><title>Due</title></programme>
  <programme start="20261029210000 +0100" stop="20261029220000 +0100" channel="A"><title>Tre</title></programme>
</tv>`
	g, err := Parse(strings.NewReader(guide), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range g.Programmes {
		got = append(got, p.Channel+" "+p.Title+" "+p.Stop.Sub(p.Start).String())
	}
	if strings.Join(got, ", ") != "a Uno 30m0s, a Due 30m0s, a Tre 1h0m0s" {
		t.Fatalf("programmes: %v", got)
	}
}

// Guides in a single-byte encoding are read; an unknown one is refused.
func TestParseLatin1(t *testing.T) {
	doc := "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n<tv><channel id=\"a\"><display-name>Rete\xe8</display-name></channel>" +
		"<programme start=\"20261029200000 +0100\" stop=\"20261029210000 +0100\" channel=\"a\"><title>Citt\xe0</title></programme></tv>"
	g, err := Parse(strings.NewReader(doc), Options{})
	if err != nil || len(g.Programmes) != 1 || g.Programmes[0].Title != "Città" || g.Channels[0].Names[0] != "Reteè" {
		t.Fatalf("latin-1: %+v %v", g, err)
	}
	for _, enc := range []string{"windows-1252", "cp1251", "KOI8-R", "utf-8"} {
		if _, err := Parse(strings.NewReader(`<?xml version="1.0" encoding="`+enc+`"?><tv></tv>`), Options{}); err != nil {
			t.Errorf("%s: %v", enc, err)
		}
	}
	if _, err := Parse(strings.NewReader(`<?xml version="1.0" encoding="EBCDIC-X"?><tv></tv>`), Options{}); err == nil {
		t.Error("unknown encoding accepted")
	}
}

// One bad character costs that character, not the guide.
func TestParseBadCharacters(t *testing.T) {
	doc := func(decl, title string) string {
		s := decl + "<tv>"
		for i, x := range []string{"Prima", title, "Dopo"} {
			s += fmt.Sprintf(`<programme start="2026102920%02d00 +0100" stop="2026102920%02d00 +0100" channel="a"><title>%s</title></programme>`, i*10, i*10+10, x)
		}
		return s + "</tv>"
	}
	utf, latin := `<?xml version="1.0" encoding="UTF-8"?>`, `<?xml version="1.0" encoding="ISO-8859-1"?>`
	for _, c := range []struct{ decl, in, want string }{
		{utf, "Caff\xe9 nero", "Caff\uFFFD nero"},
		{"", "Citt\xc3", "Citt\uFFFD"}, // cut in the middle of a character
		{utf, "a\x0bb", "a b"},
		{utf, "a&#11;b", "a b"},
		{utf, "a&#x0B;b", "a b"},
		{utf, "a&#xFFFF;b", "a b"},
		{utf, "a\uFFFEb", "a b"},
		{utf, "Città &amp; €&#8364;&#xe0; & co", "Città & €€à & co"},
		{latin, "Citt\xe0 \x0b&#0;.", "Città   ."},
	} {
		// Read whole and a byte at a time: sequences cut between two reads.
		for _, r := range []io.Reader{strings.NewReader(doc(c.decl, c.in)), iotest.OneByteReader(strings.NewReader(doc(c.decl, c.in)))} {
			g, err := Parse(r, Options{})
			if err != nil || len(g.Programmes) != 3 || g.Programmes[1].Title != c.want {
				t.Errorf("%q: %+v %v", c.in, g.Programmes, err)
			}
		}
	}
	// A download that breaks off is still an error.
	broken := errors.New("broken")
	if _, err := Parse(io.MultiReader(strings.NewReader("<tv>"), iotest.ErrReader(broken)), Options{}); !errors.Is(err, broken) {
		t.Errorf("read error lost: %v", err)
	}
}
