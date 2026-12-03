// Package genres looks up album genres on MusicBrainz and Metal Archives for
// libraries whose files carry no genre tags, and caches them in the database
// (the audio files are never modified). Lookups run in a single background
// worker so the external rate limits (MusicBrainz 1 req/s, Metal Archives
// 1 req/3s, both enforced in the adapters) are always respected.
package genres

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/navidrome/navidrome/adapters/metalarchives"
	"github.com/navidrome/navidrome/adapters/musicbrainz"
	"github.com/navidrome/navidrome/conf"
	"github.com/navidrome/navidrome/consts"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
)

const (
	okTTL         = 90 * 24 * time.Hour
	retryTTL      = 24 * time.Hour
	artistTTL     = 90 * 24 * time.Hour
	queueSize     = 20000
	maBlockPause  = time.Hour
	maxRGGenres   = 5
	maxArtGenres  = 3
	minMatchScore = 90
)

// GenreCount is one entry of the genre filter menu
type GenreCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// YearGenres is the genre summary of a Releases year
type YearGenres struct {
	Enabled bool                `json:"enabled"`
	Sources []string            `json:"sources"`
	Total   int                 `json:"total"`
	Pending int                 `json:"pending"`
	Genres  []GenreCount        `json:"genres"`
	Albums  map[string][]string `json:"albums"`
}

type Service interface {
	// ForYear returns the genres of the albums released in the given year,
	// queueing a background lookup for albums not looked up yet.
	ForYear(ctx context.Context, year int) (*YearGenres, error)
}

var (
	instance     *service
	instanceOnce sync.Once
)

// GetInstance returns the process-wide service, so there is only ever one
// worker hitting the external sites.
func GetInstance(ds model.DataStore) Service {
	instanceOnce.Do(func() {
		instance = newService(ds, conf.Server.MusicBrainz.Enabled, conf.Server.MetalArchives.Enabled)
	})
	return instance
}

type job struct {
	album model.Album
}

type service struct {
	ds    model.DataStore
	mbz   *musicbrainz.Client
	ma    *metalarchives.Client
	queue chan job

	mu        sync.Mutex
	queued    map[string]bool
	maBlocked time.Time
	startOnce sync.Once
}

func newService(ds model.DataStore, mbzEnabled, maEnabled bool) *service {
	s := &service{ds: ds, queue: make(chan job, queueSize), queued: map[string]bool{}}
	if mbzEnabled {
		s.mbz = musicbrainz.NewClient(conf.Server.MusicBrainz.BaseURL)
	}
	if maEnabled {
		s.ma = metalarchives.NewClient(conf.Server.MetalArchives.BaseURL)
	}
	return s
}

func (s *service) sources() []string {
	var sources []string
	if s.ma != nil {
		sources = append(sources, model.ReleaseSourceMetalArchives)
	}
	if s.mbz != nil {
		sources = append(sources, model.ReleaseSourceMusicBrainz)
	}
	return sources
}

// releaseYearExpr matches the Releases page's year (see album repository)
const releaseYearExpr = "substr(coalesce(nullif(date,''), nullif(original_date,''), nullif(release_date,''), cast(max_year as text)), 1, 4) = ?"

func (s *service) ForYear(ctx context.Context, year int) (*YearGenres, error) {
	albums, err := s.ds.Album(ctx).GetAll(model.QueryOptions{
		Filters: squirrel.And{
			squirrel.Expr(releaseYearExpr, padYear(year)),
			squirrel.Eq{"album.missing": false},
		},
	})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(albums))
	for i, a := range albums {
		ids[i] = a.ID
	}
	repo := s.ds.ExternalGenre(ctx)
	albumGenres, err := repo.AlbumGenres(ids)
	if err != nil {
		return nil, err
	}
	infos, err := repo.AlbumInfo(ids)
	if err != nil {
		return nil, err
	}

	result := &YearGenres{
		Enabled: s.mbz != nil || s.ma != nil,
		Sources: s.sources(),
		Total:   len(albums),
		Albums:  albumGenres,
	}
	if result.Enabled {
		for _, a := range albums {
			info, ok := infos[a.ID]
			if ok && !stale(info) {
				continue
			}
			s.enqueue(a)
			result.Pending++
		}
	}
	result.Genres = countGenres(albumGenres)
	return result, nil
}

func padYear(year int) string {
	y := []byte("0000")
	for i, n := 3, year; i >= 0 && n > 0; i, n = i-1, n/10 {
		y[i] = byte('0' + n%10)
	}
	return string(y)
}

func stale(info model.AlbumGenreInfo) bool {
	ttl := okTTL
	if info.Status == "error" || info.Status == "partial" {
		ttl = retryTTL
	}
	return time.Since(info.FetchedAt) > ttl
}

// countGenres builds the filter menu. A genre's count is the number of
// albums the filter would show for it, which matches by substring: picking
// "Black Metal" also lists "Atmospheric Black Metal" albums.
func countGenres(albumGenres map[string][]string) []GenreCount {
	names := map[string]string{}
	for _, genres := range albumGenres {
		for _, g := range genres {
			names[strings.ToLower(g)] = g
		}
	}
	counts := make([]GenreCount, 0, len(names))
	for lower, name := range names {
		n := 0
		for _, genres := range albumGenres {
			for _, g := range genres {
				if strings.Contains(strings.ToLower(g), lower) {
					n++
					break
				}
			}
		}
		counts = append(counts, GenreCount{Name: name, Count: n})
	}
	// Alphabetical, case-insensitive, so a genre is easy to find in the menu
	sort.Slice(counts, func(i, j int) bool {
		a, b := strings.ToLower(counts[i].Name), strings.ToLower(counts[j].Name)
		if a != b {
			return a < b
		}
		return counts[i].Name < counts[j].Name
	})
	return counts
}

func (s *service) enqueue(a model.Album) {
	s.startOnce.Do(func() { go s.run() })
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.queued[a.ID] {
		return
	}
	select {
	case s.queue <- job{album: a}:
		s.queued[a.ID] = true
	default:
		// queue full: it is picked up again on the next page load
	}
}

func (s *service) run() {
	ctx := context.Background()
	for j := range s.queue {
		s.lookup(ctx, j.album)
		s.mu.Lock()
		delete(s.queued, j.album.ID)
		s.mu.Unlock()
	}
}

// lookup fetches one album's genres. Metal Archives gives the band's genre,
// MusicBrainz the release group's genres, falling back to the artist's
// genres when nothing else was found.
func (s *service) lookup(ctx context.Context, album model.Album) {
	var genres []string
	var sources []string
	failed := false
	artistKnown := album.AlbumArtistID != "" && !album.Compilation &&
		album.AlbumArtist != consts.VariousArtists && album.AlbumArtistID != consts.VariousArtistsID

	if s.ma != nil && artistKnown {
		g, err := s.metalArchivesGenres(ctx, album)
		if err != nil {
			failed = true
		}
		if len(g) > 0 {
			genres = append(genres, g...)
			sources = append(sources, model.ReleaseSourceMetalArchives)
		}
	}
	if s.mbz != nil {
		g, err := s.releaseGroupGenres(ctx, album)
		if err != nil {
			failed = true
		}
		if len(g) == 0 && len(genres) == 0 && artistKnown {
			g, err = s.mbzArtistGenres(ctx, album)
			if err != nil {
				failed = true
			}
		}
		if len(g) > 0 {
			genres = append(genres, g...)
			sources = append(sources, model.ReleaseSourceMusicBrainz)
		}
	}

	genres = Normalize(genres)
	status := "ok"
	switch {
	case failed && len(genres) > 0:
		status = "partial"
	case failed:
		status = "error"
	case len(genres) == 0:
		status = "none"
	}
	info := model.AlbumGenreInfo{
		AlbumID:   album.ID,
		Status:    status,
		Sources:   strings.Join(sources, ","),
		FetchedAt: time.Now(),
	}
	if err := s.ds.ExternalGenre(ctx).PutAlbumGenres(info, genres); err != nil {
		log.Warn(ctx, "Error saving album genres", "album", album.Name, err)
		return
	}
	log.Debug(ctx, "Looked up album genres", "album", album.Name, "artist", album.AlbumArtist, "genres", genres, "status", status)
}

func (s *service) metalArchivesGenres(ctx context.Context, album model.Album) ([]string, error) {
	repo := s.ds.ExternalGenre(ctx)
	cached, err := repo.GetArtistGenres(album.AlbumArtistID, model.ReleaseSourceMetalArchives)
	if err == nil && !artistStale(cached) {
		return cached.Genres, nil
	}
	s.mu.Lock()
	blocked := time.Now().Before(s.maBlocked)
	s.mu.Unlock()
	if blocked {
		return nil, metalarchives.ErrBlocked
	}

	info := model.ArtistGenreInfo{
		ArtistID:  album.AlbumArtistID,
		Source:    model.ReleaseSourceMetalArchives,
		FetchedAt: time.Now(),
	}
	id, genre, err := s.ma.SearchBandGenre(ctx, album.AlbumArtist)
	switch {
	case errors.Is(err, metalarchives.ErrNotFound):
		info.Status = "not_found"
	case errors.Is(err, metalarchives.ErrBlocked):
		log.Warn(ctx, "Metal Archives is blocking requests; pausing genre lookups there for an hour")
		s.mu.Lock()
		s.maBlocked = time.Now().Add(maBlockPause)
		s.mu.Unlock()
		return nil, err
	case err != nil:
		log.Warn(ctx, "Metal Archives band search failed", "artist", album.AlbumArtist, err)
		return nil, err
	default:
		info.Status = "ok"
		info.ExternalID = id
		info.Genres = SplitGenres(genre)
	}
	_ = repo.PutArtistGenres(info)
	return info.Genres, nil
}

func artistStale(info *model.ArtistGenreInfo) bool {
	ttl := artistTTL
	if info.Status == "error" {
		ttl = retryTTL
	}
	return time.Since(info.FetchedAt) > ttl
}

func (s *service) releaseGroupGenres(ctx context.Context, album model.Album) ([]string, error) {
	rgid := album.MbzReleaseGroupID
	if rgid == "" {
		artist := album.AlbumArtist
		if album.Compilation || artist == consts.VariousArtists {
			artist = ""
		}
		matches, err := s.mbz.SearchReleaseGroups(ctx, artist, album.Name, 5)
		if err != nil {
			log.Warn(ctx, "MusicBrainz release group search failed", "album", album.Name, err)
			return nil, err
		}
		rgid = pickReleaseGroup(matches, album)
		if rgid == "" {
			return nil, nil
		}
	}
	genres, err := s.mbz.ReleaseGroupGenres(ctx, rgid)
	if err != nil {
		log.Warn(ctx, "MusicBrainz release group genre lookup failed", "album", album.Name, err)
		return nil, err
	}
	return topGenres(genres, maxRGGenres), nil
}

// pickReleaseGroup accepts a search hit only when the title matches and
// (for non-compilations) the artist credit matches too, so a wrong album's
// genres are never cached.
func pickReleaseGroup(matches []musicbrainz.ReleaseGroupMatch, album model.Album) string {
	title := simplify(album.Name)
	artist := simplify(album.AlbumArtist)
	for _, m := range matches {
		if m.Score < minMatchScore || simplify(m.Title) != title {
			continue
		}
		if !album.Compilation && artist != "" && album.AlbumArtist != consts.VariousArtists &&
			!strings.Contains(simplify(m.ArtistName()), artist) {
			continue
		}
		return m.ID
	}
	return ""
}

func (s *service) mbzArtistGenres(ctx context.Context, album model.Album) ([]string, error) {
	repo := s.ds.ExternalGenre(ctx)
	cached, err := repo.GetArtistGenres(album.AlbumArtistID, model.ReleaseSourceMusicBrainz)
	if err == nil && !artistStale(cached) {
		return cached.Genres, nil
	}
	info := model.ArtistGenreInfo{
		ArtistID:  album.AlbumArtistID,
		Source:    model.ReleaseSourceMusicBrainz,
		FetchedAt: time.Now(),
	}
	mbid := album.MbzAlbumArtistID
	if mbid == "" && cached != nil {
		mbid = cached.ExternalID
	}
	if mbid == "" {
		mbid, err = s.mbz.SearchArtist(ctx, album.AlbumArtist)
		if errors.Is(err, musicbrainz.ErrArtistNotFound) {
			info.Status = "not_found"
			_ = repo.PutArtistGenres(info)
			return nil, nil
		}
		if err != nil {
			log.Warn(ctx, "MusicBrainz artist search failed", "artist", album.AlbumArtist, err)
			return nil, err
		}
	}
	info.ExternalID = mbid
	genres, err := s.mbz.ArtistGenres(ctx, mbid)
	if err != nil {
		log.Warn(ctx, "MusicBrainz artist genre lookup failed", "artist", album.AlbumArtist, err)
		info.Status = "error"
		_ = repo.PutArtistGenres(info)
		return nil, err
	}
	info.Status = "ok"
	info.Genres = topGenres(genres, maxArtGenres)
	_ = repo.PutArtistGenres(info)
	return info.Genres, nil
}

func topGenres(genres []musicbrainz.Genre, limit int) []string {
	var names []string
	for _, g := range genres {
		if len(names) == limit {
			break
		}
		if g.Count <= 0 {
			continue
		}
		names = append(names, g.Name)
	}
	return names
}
