package nativeapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/navidrome/navidrome/core/genres"
	"github.com/navidrome/navidrome/log"
)

func (api *Router) addReleaseGenresRoute(r chi.Router) {
	r.Get("/releases/genres", api.getReleaseGenres)
}

// getReleaseGenres returns the genres of a Releases year (from MusicBrainz /
// Metal Archives) and queues lookups for albums that have none cached yet.
func (api *Router) getReleaseGenres(w http.ResponseWriter, r *http.Request) {
	year, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil || year <= 0 {
		http.Error(w, "invalid year", http.StatusBadRequest)
		return
	}
	result, err := genres.GetInstance(api.ds).ForYear(r.Context(), year)
	if err != nil {
		log.Error(r.Context(), "Error retrieving release genres", "year", year, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, r, result)
}
