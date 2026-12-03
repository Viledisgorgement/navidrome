package backgrounds

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"sync"
	"time"

	. "github.com/Masterminds/squirrel"
	"github.com/navidrome/navidrome/core/artwork"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
	xdraw "golang.org/x/image/draw"
)

// Metal-edition: the login page background is a mosaic of random album covers
// from the user's own library instead of Navidrome's stock photos.
//
// The endpoint is unauthenticated (it is shown before login), so it only ever
// returns a single composed JPEG: no album IDs, names or other library data
// leave the server. Generation is serialized and the result is reused for a
// short window, so hammering the endpoint can't turn into a resize storm.
const (
	mosaicCols        = 6
	mosaicRows        = 4
	mosaicTileSize    = 320
	mosaicCandidates  = mosaicCols * mosaicRows * 2 // extra picks to cover albums with no art
	mosaicMinTiles    = 4                           // below this, fall back to the stock images
	mosaicReuseWindow = 5 * time.Second
	mosaicTileTimeout = 5 * time.Second
	mosaicWorkers     = 4
	mosaicJPEGQuality = 85
)

type albumArtMosaic struct {
	ds  model.DataStore
	art artwork.Artwork

	mu     sync.Mutex
	last   []byte
	lastAt time.Time
}

func newAlbumArtMosaic(ds model.DataStore, art artwork.Artwork) *albumArtMosaic {
	return &albumArtMosaic{ds: ds, art: art}
}

// get returns a JPEG mosaic of random album covers, reusing a very recent one
// if several requests arrive at once.
func (m *albumArtMosaic) get(ctx context.Context) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.last != nil && time.Since(m.lastAt) < mosaicReuseWindow {
		return m.last, nil
	}
	// Don't let the client's disconnect abort a half-built mosaic that the next
	// visitor could use, but keep an upper bound on total work.
	genCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	data, err := m.generate(genCtx)
	if err != nil {
		return nil, err
	}
	m.last, m.lastAt = data, time.Now()
	return data, nil
}

func (m *albumArtMosaic) generate(ctx context.Context) ([]byte, error) {
	start := time.Now()
	// No user is logged in here, so the album query isn't library-filtered. That's
	// fine: only cover images are used, nothing else about the albums is returned.
	albums, err := m.ds.Album(ctx).GetAll(model.QueryOptions{
		Sort:    "random",
		Max:     mosaicCandidates,
		Filters: Eq{"album.missing": false},
	})
	if err != nil {
		return nil, err
	}

	want := mosaicCols * mosaicRows
	tiles := m.loadTiles(ctx, albums, want)
	if len(tiles) < mosaicMinTiles {
		return nil, errors.New("not enough album covers for login background")
	}

	dst := image.NewRGBA(image.Rect(0, 0, mosaicCols*mosaicTileSize, mosaicRows*mosaicTileSize))
	for i := 0; i < want; i++ {
		tile := tiles[i%len(tiles)] // repeat covers if the library is small
		x, y := (i%mosaicCols)*mosaicTileSize, (i/mosaicCols)*mosaicTileSize
		r := image.Rect(x, y, x+mosaicTileSize, y+mosaicTileSize)
		if tile.Bounds().Dx() == mosaicTileSize && tile.Bounds().Dy() == mosaicTileSize {
			draw.Draw(dst, r, tile, tile.Bounds().Min, draw.Src)
		} else {
			xdraw.ApproxBiLinear.Scale(dst, r, tile, tile.Bounds(), draw.Src, nil)
		}
	}

	buf := new(bytes.Buffer)
	if err := jpeg.Encode(buf, dst, &jpeg.Options{Quality: mosaicJPEGQuality}); err != nil {
		return nil, err
	}
	log.Debug(ctx, "Generated album art login background", "tiles", len(tiles), "elapsed", time.Since(start))
	return buf.Bytes(), nil
}

// loadTiles fetches square covers for the given albums with limited
// concurrency, skipping any album whose art is unavailable.
func (m *albumArtMosaic) loadTiles(ctx context.Context, albums model.Albums, want int) []image.Image {
	results := make([]image.Image, len(albums))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range mosaicWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				results[i] = m.loadTile(ctx, albums[i])
			}
		}()
	}
	for i := range albums {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	tiles := make([]image.Image, 0, want)
	for _, img := range results {
		if img != nil {
			tiles = append(tiles, img)
			if len(tiles) == want {
				break
			}
		}
	}
	return tiles
}

func (m *albumArtMosaic) loadTile(ctx context.Context, al model.Album) image.Image {
	ctx, cancel := context.WithTimeout(ctx, mosaicTileTimeout)
	defer cancel()
	r, _, err := m.art.Get(ctx, al.CoverArtID(), mosaicTileSize, true)
	if err != nil {
		return nil
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		log.Trace(ctx, "Could not decode cover for login background", "album", al.ID, err)
		return nil
	}
	return img
}
