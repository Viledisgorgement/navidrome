package persistence

import (
	"context"
	"errors"
	"strings"
	"time"

	. "github.com/Masterminds/squirrel"
	"github.com/navidrome/navidrome/model"
	"github.com/pocketbase/dbx"
)

type externalGenreRepository struct {
	sqlRepository
}

func NewExternalGenreRepository(ctx context.Context, db dbx.Builder) model.ExternalGenreRepository {
	r := &externalGenreRepository{}
	r.ctx = ctx
	r.db = db
	r.tableName = "album_external_genre"
	return r
}

// SQLite caps bound parameters; chunk big id lists
const externalGenreChunk = 500

func chunkIDs(ids []string, fn func([]string) error) error {
	for start := 0; start < len(ids); start += externalGenreChunk {
		end := min(start+externalGenreChunk, len(ids))
		if err := fn(ids[start:end]); err != nil {
			return err
		}
	}
	return nil
}

func (r *externalGenreRepository) AlbumGenres(albumIDs []string) (map[string][]string, error) {
	result := map[string][]string{}
	err := chunkIDs(albumIDs, func(ids []string) error {
		sq := Select("album_id", "genre").From("album_external_genre").
			Where(Eq{"album_id": ids}).OrderBy("album_id", "genre")
		var rows []struct {
			AlbumID string `db:"album_id"`
			Genre   string `db:"genre"`
		}
		if err := r.queryAll(sq, &rows); err != nil {
			return err
		}
		for _, row := range rows {
			result[row.AlbumID] = append(result[row.AlbumID], row.Genre)
		}
		return nil
	})
	return result, err
}

func (r *externalGenreRepository) AlbumInfo(albumIDs []string) (map[string]model.AlbumGenreInfo, error) {
	result := map[string]model.AlbumGenreInfo{}
	err := chunkIDs(albumIDs, func(ids []string) error {
		sq := Select("*").From("album_external_genre_info").Where(Eq{"album_id": ids})
		var rows []struct {
			AlbumID   string `db:"album_id"`
			Status    string `db:"status"`
			Sources   string `db:"sources"`
			FetchedAt int64  `db:"fetched_at"`
		}
		if err := r.queryAll(sq, &rows); err != nil {
			return err
		}
		for _, row := range rows {
			result[row.AlbumID] = model.AlbumGenreInfo{
				AlbumID:   row.AlbumID,
				Status:    row.Status,
				Sources:   row.Sources,
				FetchedAt: time.Unix(row.FetchedAt, 0),
			}
		}
		return nil
	})
	return result, err
}

func (r *externalGenreRepository) PutAlbumGenres(info model.AlbumGenreInfo, genres []string) error {
	if _, err := r.executeSQL(Delete("album_external_genre").Where(Eq{"album_id": info.AlbumID})); err != nil {
		return err
	}
	for _, genre := range genres {
		insert := Insert("album_external_genre").
			SetMap(map[string]any{"album_id": info.AlbumID, "genre": genre}).
			Suffix("ON CONFLICT DO NOTHING")
		if _, err := r.executeSQL(insert); err != nil {
			return err
		}
	}
	upsert := Insert("album_external_genre_info").SetMap(map[string]any{
		"album_id":   info.AlbumID,
		"status":     info.Status,
		"sources":    info.Sources,
		"fetched_at": info.FetchedAt.Unix(),
	}).Suffix("ON CONFLICT(album_id) DO UPDATE SET status = excluded.status, sources = excluded.sources, fetched_at = excluded.fetched_at")
	_, err := r.executeSQL(upsert)
	return err
}

func (r *externalGenreRepository) GetArtistGenres(artistID, source string) (*model.ArtistGenreInfo, error) {
	sq := Select("*").From("external_artist_genre").
		Where(And{Eq{"artist_id": artistID}, Eq{"source": source}})
	var row struct {
		ArtistID   string `db:"artist_id"`
		Source     string `db:"source"`
		ExternalID string `db:"external_id"`
		Genres     string `db:"genres"`
		Status     string `db:"status"`
		FetchedAt  int64  `db:"fetched_at"`
	}
	err := r.queryOne(sq, &row)
	if errors.Is(err, model.ErrNotFound) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	info := &model.ArtistGenreInfo{
		ArtistID:   row.ArtistID,
		Source:     row.Source,
		ExternalID: row.ExternalID,
		Status:     row.Status,
		FetchedAt:  time.Unix(row.FetchedAt, 0),
	}
	if row.Genres != "" {
		info.Genres = strings.Split(row.Genres, "\x1f")
	}
	return info, nil
}

func (r *externalGenreRepository) PutArtistGenres(info model.ArtistGenreInfo) error {
	upsert := Insert("external_artist_genre").SetMap(map[string]any{
		"artist_id":   info.ArtistID,
		"source":      info.Source,
		"external_id": info.ExternalID,
		"genres":      strings.Join(info.Genres, "\x1f"),
		"status":      info.Status,
		"fetched_at":  info.FetchedAt.Unix(),
	}).Suffix("ON CONFLICT(artist_id, source) DO UPDATE SET external_id = excluded.external_id, genres = excluded.genres, status = excluded.status, fetched_at = excluded.fetched_at")
	_, err := r.executeSQL(upsert)
	return err
}
