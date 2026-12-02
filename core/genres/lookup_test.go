package genres

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/navidrome/navidrome/adapters/musicbrainz"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/tests"
)

type recordingGenreRepo struct {
	tests.MockExternalGenreRepo
	info   model.AlbumGenreInfo
	genres []string
}

func (r *recordingGenreRepo) PutAlbumGenres(info model.AlbumGenreInfo, genres []string) error {
	r.info, r.genres = info, genres
	return nil
}

type genreDS struct {
	tests.MockDataStore
	repo *recordingGenreRepo
}

func (d *genreDS) ExternalGenre(context.Context) model.ExternalGenreRepository { return d.repo }

func TestLookupUsesReleaseGroupGenres(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "NavidromeMetalEdition/") {
			t.Errorf("unexpected User-Agent %q", ua)
		}
		switch {
		case r.URL.Path == "/ws/2/release-group" && r.URL.Query().Get("query") != "":
			_, _ = w.Write([]byte(`{"release-groups":[{"id":"rg1","title":"Inner Gate","score":100,"artist-credit":[{"name":"Funeral Dancer"}]}]}`))
		case r.URL.Path == "/ws/2/release-group/rg1":
			_, _ = w.Write([]byte(`{"genres":[{"name":"post-rock","count":1},{"name":"atmospheric black metal","count":3},{"name":"zero","count":0}]}`))
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ds := &genreDS{repo: &recordingGenreRepo{}}
	s := &service{ds: ds, mbz: musicbrainz.NewClient(srv.URL), queued: map[string]bool{}}
	s.lookup(context.Background(), model.Album{ID: "a1", Name: "Inner Gate", AlbumArtist: "Funeral Dancer", AlbumArtistID: "ar1"})

	want := []string{"Atmospheric Black Metal", "Post-Rock"}
	if !eq(ds.repo.genres, want) {
		t.Errorf("genres = %q, want %q", ds.repo.genres, want)
	}
	if ds.repo.info.Status != "ok" || ds.repo.info.Sources != "musicbrainz" {
		t.Errorf("unexpected info %+v", ds.repo.info)
	}
}
