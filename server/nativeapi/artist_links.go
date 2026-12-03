package nativeapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
)

// getArtistLinks returns the artist's Metal Archives and Bandcamp pages,
// when it has them.
func (api *Router) getArtistLinks(w http.ResponseWriter, r *http.Request) {
	artistID := chi.URLParam(r, "id")
	links, err := api.community.ArtistLinks(r.Context(), artistID)
	if errors.Is(err, model.ErrNotFound) {
		http.Error(w, "artist not found", http.StatusNotFound)
		return
	}
	if err != nil {
		log.Error(r.Context(), "Error retrieving artist links", "artistId", artistID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, r, links)
}
