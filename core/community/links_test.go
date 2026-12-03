package community

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/navidrome/navidrome/adapters/metalarchives"
	"github.com/navidrome/navidrome/adapters/musicbrainz"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/tests"
)

func newLinksService(artist model.Artist, mbzURL, maURL string) (*service, *tests.MockExternalReleaseRepo) {
	artistRepo := tests.CreateMockArtistRepo()
	artistRepo.SetData(model.Artists{artist})
	releaseRepo := &tests.MockExternalReleaseRepo{}
	s := &service{ds: &tests.MockDataStore{MockedArtist: artistRepo, MockedExternalRelease: releaseRepo}}
	if mbzURL != "" {
		s.mbz = musicbrainz.NewClient(mbzURL)
	}
	if maURL != "" {
		s.ma = metalarchives.NewClient(maURL)
	}
	return s, releaseRepo
}

func TestArtistLinksFromMusicBrainz(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		_, _ = fmt.Fprint(w, `{"relations":[
{"type":"other databases","url":{"resource":"http://www.metal-archives.com/bands/Scasm/3540512345"}},
{"type":"bandcamp","url":{"resource":"https://scasm.bandcamp.com/album/punished"}}]}`)
	}))
	defer srv.Close()

	s, _ := newLinksService(model.Artist{ID: "ar1", Name: "Scasm", MbzArtistID: "mbid-1"}, srv.URL, "")
	links, err := s.ArtistLinks(context.Background(), "ar1")
	if err != nil {
		t.Fatal(err)
	}
	if links.MetalArchives != "https://www.metal-archives.com/bands/Scasm/3540512345" {
		t.Errorf("metal archives = %q", links.MetalArchives)
	}
	if links.Bandcamp != "https://scasm.bandcamp.com" {
		t.Errorf("bandcamp = %q", links.Bandcamp)
	}

	// Second call is served from cache
	if _, err := s.ArtistLinks(context.Background(), "ar1"); err != nil {
		t.Fatal(err)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Errorf("expected 1 MusicBrainz call, got %d", n)
	}
}

func TestArtistLinksMetalArchivesSearchFallback(t *testing.T) {
	ma := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"iTotalRecords":1,"aaData":[["<a href=\"https://www.metal-archives.com/bands/Scasm/99\">Scasm</a>","Brutal Death Metal","United States"]]}`)
	}))
	defer ma.Close()

	s, repo := newLinksService(model.Artist{ID: "ar1", Name: "Scasm"}, "", ma.URL)
	links, err := s.ArtistLinks(context.Background(), "ar1")
	if err != nil {
		t.Fatal(err)
	}
	if links.MetalArchives != "https://www.metal-archives.com/bands/Scasm/99" {
		t.Errorf("metal archives = %q", links.MetalArchives)
	}
	if links.Bandcamp != "" {
		t.Errorf("bandcamp = %q, want empty", links.Bandcamp)
	}
	info, _ := repo.GetArtistInfo("ar1", linkSourceBandcamp)
	if info == nil || info.FetchStatus != "not_found" {
		t.Errorf("bandcamp miss not cached: %+v", info)
	}
}

func TestArtistLinksReusesResolvedIDs(t *testing.T) {
	s, repo := newLinksService(model.Artist{ID: "ar1", Name: "Blood Incantation"}, "", "")
	_ = repo.PutArtistInfo(&model.ExternalArtistInfo{ArtistID: "ar1", Source: model.ReleaseSourceMetalArchives, ExternalArtistID: "3540346131"})
	_ = repo.PutArtistInfo(&model.ExternalArtistInfo{ArtistID: "ar1", Source: model.ReleaseSourceBandcamp, ExternalArtistID: "https://bloodincantation.bandcamp.com"})
	links, err := s.ArtistLinks(context.Background(), "ar1")
	if err != nil {
		t.Fatal(err)
	}
	if links.MetalArchives != "https://www.metal-archives.com/bands/Blood_Incantation/3540346131" {
		t.Errorf("metal archives = %q", links.MetalArchives)
	}
	if links.Bandcamp != "https://bloodincantation.bandcamp.com" {
		t.Errorf("bandcamp = %q", links.Bandcamp)
	}
}

func TestLinkFreshness(t *testing.T) {
	old := &model.ExternalArtistInfo{FetchStatus: "not_found", LastFetchedAt: time.Now().Add(-8 * 24 * time.Hour)}
	if linkFresh(old) {
		t.Error("week-old miss should be rechecked")
	}
	if !linkFresh(&model.ExternalArtistInfo{FetchStatus: "ok", LastFetchedAt: time.Now().Add(-8 * 24 * time.Hour)}) {
		t.Error("week-old hit should still be cached")
	}
}
