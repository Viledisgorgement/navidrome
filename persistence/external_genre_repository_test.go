package persistence

import (
	"context"
	"time"

	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/model/request"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pocketbase/dbx"
)

var _ = Describe("ExternalGenreRepository", func() {
	var repo model.ExternalGenreRepository
	var db dbx.Builder
	var ctx context.Context

	BeforeEach(func() {
		ctx = log.NewContext(context.TODO())
		ctx = request.WithUser(ctx, adminUser)
		db = GetDBXBuilder()
		repo = NewExternalGenreRepository(ctx, db)
	})

	AfterEach(func() {
		_, _ = db.NewQuery("DELETE FROM album_external_genre").Execute()
		_, _ = db.NewQuery("DELETE FROM album_external_genre_info").Execute()
		_, _ = db.NewQuery("DELETE FROM external_artist_genre").Execute()
	})

	It("stores and replaces album genres with their bookkeeping", func() {
		now := time.Now().Truncate(time.Second)
		Expect(repo.PutAlbumGenres(model.AlbumGenreInfo{AlbumID: "101", Status: "ok", Sources: "musicbrainz", FetchedAt: now},
			[]string{"Rock", "Psychedelic Rock"})).To(Succeed())
		Expect(repo.PutAlbumGenres(model.AlbumGenreInfo{AlbumID: "101", Status: "ok", Sources: "metalarchives", FetchedAt: now},
			[]string{"Pop Rock"})).To(Succeed())

		genres, err := repo.AlbumGenres([]string{"101", "102"})
		Expect(err).ToNot(HaveOccurred())
		Expect(genres).To(Equal(map[string][]string{"101": {"Pop Rock"}}))

		infos, err := repo.AlbumInfo([]string{"101", "102"})
		Expect(err).ToNot(HaveOccurred())
		Expect(infos).To(HaveLen(1))
		Expect(infos["101"].Sources).To(Equal("metalarchives"))
		Expect(infos["101"].FetchedAt).To(Equal(now))
	})

	It("caches artist genres", func() {
		_, err := repo.GetArtistGenres("3", "metalarchives")
		Expect(err).To(MatchError(model.ErrNotFound))
		Expect(repo.PutArtistGenres(model.ArtistGenreInfo{ArtistID: "3", Source: "metalarchives", ExternalID: "9",
			Genres: []string{"Black Metal", "Post-Rock"}, Status: "ok", FetchedAt: time.Now()})).To(Succeed())
		info, err := repo.GetArtistGenres("3", "metalarchives")
		Expect(err).ToNot(HaveOccurred())
		Expect(info.Genres).To(Equal([]string{"Black Metal", "Post-Rock"}))
		Expect(info.ExternalID).To(Equal("9"))
	})

	It("lets the album list filter by looked-up genre, by substring", func() {
		Expect(repo.PutAlbumGenres(model.AlbumGenreInfo{AlbumID: "101", Status: "ok", FetchedAt: time.Now()},
			[]string{"Atmospheric Black Metal"})).To(Succeed())
		Expect(repo.PutAlbumGenres(model.AlbumGenreInfo{AlbumID: "102", Status: "ok", FetchedAt: time.Now()},
			[]string{"Post-Rock"})).To(Succeed())

		albumRepo := NewAlbumRepository(ctx, db).(*albumRepository)
		count, err := albumRepo.CountAll(model.QueryOptions{Filters: externalGenreFilter("ext_genre", "black metal")})
		Expect(err).ToNot(HaveOccurred())
		Expect(count).To(Equal(int64(1)))
		albums, err := albumRepo.GetAll(model.QueryOptions{Filters: externalGenreFilter("ext_genre", "black metal")})
		Expect(err).ToNot(HaveOccurred())
		Expect(albums[0].ID).To(Equal("101"))
		count, err = albumRepo.CountAll(model.QueryOptions{Filters: externalGenreFilter("ext_genre", "100%")})
		Expect(err).ToNot(HaveOccurred())
		Expect(count).To(BeZero())
	})
})
