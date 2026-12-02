-- +goose Up
-- +goose StatementBegin
-- Genres looked up from MusicBrainz / Metal Archives for albums whose files
-- carry no genre tags. Kept apart from the tag tables so a rescan never
-- touches them and the audio files are never rewritten.
CREATE TABLE album_external_genre(
    album_id VARCHAR(255) NOT NULL
        REFERENCES album(id)
            ON DELETE CASCADE
            ON UPDATE CASCADE,
    genre VARCHAR NOT NULL,
    PRIMARY KEY(album_id, genre)
);
CREATE INDEX album_external_genre_genre ON album_external_genre(genre);

CREATE TABLE album_external_genre_info(
    album_id VARCHAR(255) NOT NULL PRIMARY KEY
        REFERENCES album(id)
            ON DELETE CASCADE
            ON UPDATE CASCADE,
    status VARCHAR(32) NOT NULL,
    sources VARCHAR(255),
    fetched_at INTEGER NOT NULL
);

CREATE TABLE external_artist_genre(
    artist_id VARCHAR(255) NOT NULL
        REFERENCES artist(id)
            ON DELETE CASCADE
            ON UPDATE CASCADE,
    source VARCHAR(32) NOT NULL,
    external_id VARCHAR(255),
    genres VARCHAR,
    status VARCHAR(32) NOT NULL,
    fetched_at INTEGER NOT NULL,
    PRIMARY KEY(artist_id, source)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE album_external_genre;
DROP TABLE album_external_genre_info;
DROP TABLE external_artist_genre;
-- +goose StatementEnd
