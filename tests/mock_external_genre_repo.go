package tests

import "github.com/navidrome/navidrome/model"

// MockExternalGenreRepo is a no-op ExternalGenreRepository
type MockExternalGenreRepo struct{}

func (m *MockExternalGenreRepo) AlbumGenres([]string) (map[string][]string, error) {
	return map[string][]string{}, nil
}

func (m *MockExternalGenreRepo) AlbumInfo([]string) (map[string]model.AlbumGenreInfo, error) {
	return map[string]model.AlbumGenreInfo{}, nil
}

func (m *MockExternalGenreRepo) PutAlbumGenres(model.AlbumGenreInfo, []string) error { return nil }

func (m *MockExternalGenreRepo) GetArtistGenres(string, string) (*model.ArtistGenreInfo, error) {
	return nil, model.ErrNotFound
}

func (m *MockExternalGenreRepo) PutArtistGenres(model.ArtistGenreInfo) error { return nil }
