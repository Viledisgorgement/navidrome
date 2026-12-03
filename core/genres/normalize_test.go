package genres

import (
	"testing"

	"github.com/navidrome/navidrome/adapters/musicbrainz"
	"github.com/navidrome/navidrome/model"
)

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSplitGenres(t *testing.T) {
	cases := map[string][]string{
		"Atmospheric Black Metal": {"Atmospheric Black Metal"},
		"Black/Death Metal":       {"Black Metal", "Death Metal"},
		"Black Metal (early); Atmospheric Black Metal/Post-Rock (later)": {"Black Metal", "Atmospheric Black Metal", "Post-Rock"},
		"Grindcore/Death Metal":              {"Grindcore", "Death Metal"},
		"Doom Metal with Ambient influences": {"Doom Metal", "Ambient"},
		"":                                   nil,
	}
	for in, want := range cases {
		if got := SplitGenres(in); !eq(got, want) {
			t.Errorf("SplitGenres(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalize(t *testing.T) {
	got := Normalize([]string{"black metal", "Black Metal", "post-rock", "drum and bass"})
	want := []string{"Black Metal", "Post-Rock", "Drum And Bass"}
	if !eq(got, want) {
		t.Errorf("Normalize = %q, want %q", got, want)
	}
}

func TestCountGenres(t *testing.T) {
	got := countGenres(map[string][]string{
		"a": {"Atmospheric Black Metal"},
		"b": {"Black Metal", "Folk Metal"},
		"c": {"Post-Rock"},
	})
	want := map[string]int{"Black Metal": 2, "Atmospheric Black Metal": 1, "Folk Metal": 1, "Post-Rock": 1}
	if len(got) != len(want) || got[0].Name != "Atmospheric Black Metal" || got[1].Name != "Black Metal" || got[3].Name != "Post-Rock" {
		t.Fatalf("unexpected counts %+v", got)
	}
	for _, g := range got {
		if want[g.Name] != g.Count {
			t.Errorf("%s: got %d want %d", g.Name, g.Count, want[g.Name])
		}
	}
}

func TestPickReleaseGroup(t *testing.T) {
	match := func(id, title, artist string, score int) musicbrainz.ReleaseGroupMatch {
		m := musicbrainz.ReleaseGroupMatch{Score: score}
		m.ID, m.Title = id, title
		m.ArtistCredit = append(m.ArtistCredit, struct {
			Name string `json:"name"`
		}{Name: artist})
		return m
	}
	album := model.Album{Name: "Tornet av Sorg...", AlbumArtist: "Muvitium"}
	matches := []musicbrainz.ReleaseGroupMatch{
		match("wrong-artist", "Tornet av Sorg", "Someone Else", 100),
		match("low-score", "Tornet av Sorg", "Muvitium", 60),
		match("good", "Tornet Av Sorg", "Muvitium", 98),
	}
	if got := pickReleaseGroup(matches, album); got != "good" {
		t.Errorf("got %q want good", got)
	}
	if got := pickReleaseGroup(matches[:2], album); got != "" {
		t.Errorf("got %q want none", got)
	}
}

func TestPadYear(t *testing.T) {
	if padYear(2026) != "2026" || padYear(999) != "0999" {
		t.Error("padYear")
	}
}
