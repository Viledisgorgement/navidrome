package backgrounds

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"time"

	"github.com/navidrome/navidrome/core/artwork"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/tests"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type fakeArtwork struct {
	calls   atomic.Int32
	missing map[string]bool
}

func (f *fakeArtwork) Get(_ context.Context, id model.ArtworkID, size int, _ bool) (io.ReadCloser, time.Time, error) {
	f.calls.Add(1)
	if f.missing[id.ID] {
		return nil, time.Time{}, artwork.ErrUnavailable
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(0, 0, color.Black)
	buf := new(bytes.Buffer)
	_ = jpeg.Encode(buf, img, nil)
	return io.NopCloser(buf), time.Time{}, nil
}

func (f *fakeArtwork) GetOrPlaceholder(context.Context, string, int, bool) (io.ReadCloser, time.Time, error) {
	return nil, time.Time{}, errors.New("not used")
}

var _ = Describe("Album art login background", func() {
	var ds *tests.MockDataStore
	var art *fakeArtwork
	var albumRepo *tests.MockAlbumRepo

	BeforeEach(func() {
		albumRepo = tests.CreateMockAlbumRepo()
		ds = &tests.MockDataStore{MockedAlbum: albumRepo}
		art = &fakeArtwork{missing: map[string]bool{}}
	})

	albums := func(n int) model.Albums {
		res := make(model.Albums, n)
		for i := range res {
			res[i] = model.Album{ID: string(rune('a' + i)), Name: "secret album name"}
		}
		return res
	}

	It("serves a JPEG mosaic of random album covers", func() {
		albumRepo.SetData(albums(10))
		h := NewHandler(ds, art)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/backgrounds", nil))

		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Header().Get("content-type")).To(Equal("image/jpeg"))
		Expect(w.Body.String()).ToNot(ContainSubstring("secret album name"))
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
		Expect(err).ToNot(HaveOccurred())
		Expect(cfg.Width).To(Equal(mosaicCols * mosaicTileSize))
		Expect(cfg.Height).To(Equal(mosaicRows * mosaicTileSize))
		Expect(albumRepo.Options.Sort).To(Equal("random"))
	})

	It("skips albums without art", func() {
		albumRepo.SetData(albums(6))
		art.missing["a"], art.missing["b"] = true, true
		m := newAlbumArtMosaic(ds, art)
		data, err := m.get(context.Background())
		Expect(err).ToNot(HaveOccurred())
		Expect(data).ToNot(BeEmpty())
	})

	It("fails when the library has too little art, so the stock images are used", func() {
		albumRepo.SetData(albums(2))
		m := newAlbumArtMosaic(ds, art)
		_, err := m.get(context.Background())
		Expect(err).To(HaveOccurred())
	})

	It("reuses a very recent mosaic instead of regenerating", func() {
		albumRepo.SetData(albums(10))
		m := newAlbumArtMosaic(ds, art)
		first, err := m.get(context.Background())
		Expect(err).ToNot(HaveOccurred())
		calls := art.calls.Load()
		second, err := m.get(context.Background())
		Expect(err).ToNot(HaveOccurred())
		Expect(second).To(Equal(first))
		Expect(art.calls.Load()).To(Equal(calls))
	})
})
