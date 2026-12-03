package community

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/navidrome/navidrome/adapters/metalarchives"
	"github.com/navidrome/navidrome/adapters/musicbrainz"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
)

// Cached link lookups live in external_artist_info under their own source
// names, so they never disturb the discography and release-alert bookkeeping
// stored under "musicbrainz", "metalarchives" and "bandcamp".
const (
	linkSourceMetalArchives = "link:metalarchives"
	linkSourceBandcamp      = "link:bandcamp"

	linkFoundTTL    = 30 * 24 * time.Hour
	linkNotFoundTTL = 7 * 24 * time.Hour
	linkErrorTTL    = 24 * time.Hour
)

// ArtistLinks are external pages for an artist. A field is empty when the
// artist has no such page (or none could be found unambiguously).
type ArtistLinks struct {
	MetalArchives string `json:"metalArchives,omitempty"`
	Bandcamp      string `json:"bandcamp,omitempty"`
}

func linkFresh(info *model.ExternalArtistInfo) bool {
	if info == nil {
		return false
	}
	ttl := linkErrorTTL
	switch info.FetchStatus {
	case "ok":
		ttl = linkFoundTTL
	case "not_found":
		ttl = linkNotFoundTTL
	}
	return time.Since(info.LastFetchedAt) < ttl
}

// metalArchivesBandURL builds a band page URL from a band id. MA only uses
// the id; the name part is cosmetic.
func metalArchivesBandURL(name, bandID string) string {
	slug := url.PathEscape(strings.ReplaceAll(strings.TrimSpace(name), " ", "_"))
	if slug == "" {
		slug = "_"
	}
	return "https://www.metal-archives.com/bands/" + slug + "/" + bandID
}

// ArtistLinks returns the artist's Metal Archives and Bandcamp pages.
// Sources, in order: links on the artist's MusicBrainz entry (exact, needs
// an mbid), ids already resolved by the discography and release-alert jobs,
// then (Metal Archives only, when enabled) a band name search that skips
// ambiguous names. Results, including misses, are cached.
func (s *service) ArtistLinks(ctx context.Context, artistID string) (*ArtistLinks, error) {
	artist, err := s.ds.Artist(ctx).Get(artistID)
	if err != nil {
		return nil, err
	}
	repo := s.ds.ExternalRelease(ctx)

	maInfo, _ := repo.GetArtistInfo(artistID, linkSourceMetalArchives)
	bcInfo, _ := repo.GetArtistInfo(artistID, linkSourceBandcamp)
	if linkFresh(maInfo) && linkFresh(bcInfo) {
		return &ArtistLinks{MetalArchives: maInfo.ExternalArtistID, Bandcamp: bcInfo.ExternalArtistID}, nil
	}

	var links ArtistLinks
	mbFailed := false
	if s.mbz != nil {
		if mbid := s.resolveMbid(ctx, artist, repo); mbid != "" {
			mbLinks, err := s.mbz.ArtistLinks(ctx, mbid)
			if err != nil {
				log.Warn(ctx, "MusicBrainz link lookup failed", "artist", artist.Name, err)
				mbFailed = true
			} else {
				links.MetalArchives = mbLinks.MetalArchives
				links.Bandcamp = mbLinks.Bandcamp
			}
		}
	}

	maStatus := "not_found"
	if links.MetalArchives == "" {
		if prev, err := repo.GetArtistInfo(artistID, model.ReleaseSourceMetalArchives); err == nil && prev.ExternalArtistID != "" {
			links.MetalArchives = metalArchivesBandURL(artist.Name, prev.ExternalArtistID)
		} else if s.ma != nil {
			bandID, err := s.ma.SearchBand(ctx, artist.Name)
			switch {
			case err == nil:
				links.MetalArchives = metalArchivesBandURL(artist.Name, bandID)
			case !errors.Is(err, metalarchives.ErrNotFound):
				log.Warn(ctx, "Metal Archives band search failed", "artist", artist.Name, err)
				maStatus = "error"
			}
		}
	}
	if links.MetalArchives != "" {
		maStatus = "ok"
	}

	bcStatus := "not_found"
	if links.Bandcamp == "" {
		if prev, err := repo.GetArtistInfo(artistID, model.ReleaseSourceBandcamp); err == nil && prev.ExternalArtistID != "" {
			links.Bandcamp = prev.ExternalArtistID
		} else if mbFailed {
			// The MusicBrainz lookup itself failed; try again tomorrow
			bcStatus = "error"
		}
	}
	if links.Bandcamp != "" {
		bcStatus = "ok"
	}

	now := time.Now()
	_ = repo.PutArtistInfo(&model.ExternalArtistInfo{ArtistID: artistID, Source: linkSourceMetalArchives,
		ExternalArtistID: links.MetalArchives, LastFetchedAt: now, FetchStatus: maStatus})
	_ = repo.PutArtistInfo(&model.ExternalArtistInfo{ArtistID: artistID, Source: linkSourceBandcamp,
		ExternalArtistID: links.Bandcamp, LastFetchedAt: now, FetchStatus: bcStatus})
	return &links, nil
}

// resolveMbid returns the artist's MusicBrainz id from tags, from an
// earlier resolution, or from a strict one-time name search (whose result
// is saved for the discography and release-alert jobs to reuse).
func (s *service) resolveMbid(ctx context.Context, artist *model.Artist, repo model.ExternalReleaseRepository) string {
	if mbid := artistMbid(artist, repo); mbid != "" {
		return mbid
	}
	mbid, err := s.mbz.SearchArtist(ctx, artist.Name)
	if err != nil {
		if !errors.Is(err, musicbrainz.ErrArtistNotFound) {
			log.Warn(ctx, "MusicBrainz artist search failed", "artist", artist.Name, err)
		}
		return ""
	}
	if _, err := repo.GetArtistInfo(artist.ID, model.ReleaseSourceMusicBrainz); errors.Is(err, model.ErrNotFound) {
		// LastFetchedAt is left zero so the discography still refreshes
		_ = repo.PutArtistInfo(&model.ExternalArtistInfo{ArtistID: artist.ID, Source: model.ReleaseSourceMusicBrainz, ExternalArtistID: mbid})
	}
	return mbid
}
