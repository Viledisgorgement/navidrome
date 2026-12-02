package model

import "time"

// AlbumGenreInfo is the lookup bookkeeping for one album's external genres
type AlbumGenreInfo struct {
	AlbumID   string
	Status    string // "ok", "none", "partial", "error"
	Sources   string
	FetchedAt time.Time
}

// ArtistGenreInfo caches an artist's genres from one external source
type ArtistGenreInfo struct {
	ArtistID   string
	Source     string
	ExternalID string
	Genres     []string
	Status     string // "ok", "not_found", "error"
	FetchedAt  time.Time
}

// ExternalGenreRepository stores genres fetched from MusicBrainz and Metal
// Archives, for libraries whose files have no genre tags.
type ExternalGenreRepository interface {
	// AlbumGenres returns the cached genres of each given album
	AlbumGenres(albumIDs []string) (map[string][]string, error)
	// AlbumInfo returns the lookup bookkeeping of each given album
	AlbumInfo(albumIDs []string) (map[string]AlbumGenreInfo, error)
	// PutAlbumGenres replaces an album's genres and its bookkeeping
	PutAlbumGenres(info AlbumGenreInfo, genres []string) error
	GetArtistGenres(artistID, source string) (*ArtistGenreInfo, error)
	PutArtistGenres(info ArtistGenreInfo) error
}
