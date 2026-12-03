// Package musicbrainz provides a minimal MusicBrainz API client used to
// fetch artist discographies (release groups) for the missing-albums and
// release-alerts features. It is not an agents.Interface implementation:
// the agents API has no notion of full discographies.
package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/navidrome/navidrome/consts"
	"github.com/navidrome/navidrome/log"
)

const pageSize = 100

// rate limiter shared by all requests: MusicBrainz allows 1 req/s
var (
	rateMu   sync.Mutex
	lastCall time.Time
)

func rateLimit(interval time.Duration) {
	rateMu.Lock()
	defer rateMu.Unlock()
	if wait := interval - time.Since(lastCall); wait > 0 {
		time.Sleep(wait)
	}
	lastCall = time.Now()
}

// ErrArtistNotFound means the name search returned no unambiguous match
var ErrArtistNotFound = errors.New("musicbrainz: artist not found")

type ReleaseGroup struct {
	ID               string   `json:"id"`
	Title            string   `json:"title"`
	PrimaryType      string   `json:"primary-type"`
	SecondaryTypes   []string `json:"secondary-types"`
	FirstReleaseDate string   `json:"first-release-date"`
}

type releaseGroupsResponse struct {
	Count         int            `json:"release-group-count"`
	ReleaseGroups []ReleaseGroup `json:"release-groups"`
}

type Client struct {
	baseURL string
	hc      *http.Client
}

func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = "https://musicbrainz.org"
	}
	return &Client{
		baseURL: baseURL,
		hc:      &http.Client{Timeout: 15 * time.Second},
	}
}

type artistSearchResponse struct {
	Artists []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Score int    `json:"score"`
	} `json:"artists"`
}

// SearchArtist resolves an artist name to a MusicBrainz artist id, for
// libraries whose files carry no mbz tags. Only a unique exact-name match
// with a perfect search score is accepted; anything ambiguous returns
// ErrArtistNotFound rather than guessing.
func (c *Client) SearchArtist(ctx context.Context, name string) (string, error) {
	rateLimit(time.Second)
	escaped := strings.ReplaceAll(name, `"`, `\"`)
	params := url.Values{}
	params.Set("query", fmt.Sprintf(`artist:"%s"`, escaped))
	params.Set("limit", "5")
	params.Set("fmt", "json")
	reqURL := fmt.Sprintf("%s/ws/2/artist?%s", c.baseURL, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", fmt.Sprintf("NavidromeMetalEdition/%s (https://github.com/navidrome/navidrome)", consts.Version))
	req.Header.Set("Accept", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("musicbrainz: artist search status %d", resp.StatusCode)
	}
	var parsed artistSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", err
	}
	var matches []string
	for _, artist := range parsed.Artists {
		if artist.Score == 100 && strings.EqualFold(strings.TrimSpace(artist.Name), strings.TrimSpace(name)) {
			matches = append(matches, artist.ID)
		}
	}
	if len(matches) != 1 {
		return "", ErrArtistNotFound
	}
	return matches[0], nil
}

// ReleaseGroupsByArtist returns all release groups credited to the given
// MusicBrainz artist id, paging through the browse API.
func (c *Client) ReleaseGroupsByArtist(ctx context.Context, mbid string) ([]ReleaseGroup, error) {
	var all []ReleaseGroup
	for offset := 0; ; offset += pageSize {
		page, total, err := c.releaseGroupsPage(ctx, mbid, offset)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(all) >= total || len(page) == 0 {
			break
		}
	}
	return all, nil
}

func (c *Client) releaseGroupsPage(ctx context.Context, mbid string, offset int) ([]ReleaseGroup, int, error) {
	rateLimit(time.Second)
	params := url.Values{}
	params.Set("artist", mbid)
	params.Set("limit", fmt.Sprint(pageSize))
	params.Set("offset", fmt.Sprint(offset))
	params.Set("fmt", "json")
	reqURL := fmt.Sprintf("%s/ws/2/release-group?%s", c.baseURL, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", fmt.Sprintf("NavidromeMetalEdition/%s (https://github.com/navidrome/navidrome)", consts.Version))
	req.Header.Set("Accept", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Warn(ctx, "MusicBrainz request failed", "url", reqURL, "status", resp.StatusCode)
		return nil, 0, fmt.Errorf("musicbrainz: unexpected status %d", resp.StatusCode)
	}
	var parsed releaseGroupsResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, 0, err
	}
	return parsed.ReleaseGroups, parsed.Count, nil
}

// ReleaseType maps a release group's types to a single normalized label.
// Secondary types win over the primary type because e.g. a live album has
// primary type "Album" + secondary "Live".
func (rg ReleaseGroup) ReleaseType() string {
	for _, secondary := range rg.SecondaryTypes {
		switch secondary {
		case "Live":
			return "Live"
		case "Compilation":
			return "Compilation"
		case "Demo":
			return "Demo"
		case "Remix":
			return "Remix"
		case "Soundtrack":
			return "Soundtrack"
		}
	}
	switch rg.PrimaryType {
	case "Album":
		return "Full-length"
	case "EP":
		return "EP"
	case "Single":
		return "Single"
	case "Broadcast":
		return "Broadcast"
	case "Other", "":
		return "Other"
	}
	return rg.PrimaryType
}

// Year extracts the release year from the first release date ("2006-03-27").
func (rg ReleaseGroup) Year() int {
	if len(rg.FirstReleaseDate) < 4 {
		return 0
	}
	var year int
	_, _ = fmt.Sscanf(rg.FirstReleaseDate[:4], "%d", &year)
	return year
}

// ReleaseGroupMatch is a release group returned by a title/artist search
type ReleaseGroupMatch struct {
	ReleaseGroup
	Score        int `json:"score"`
	ArtistCredit []struct {
		Name string `json:"name"`
	} `json:"artist-credit"`
}

// ArtistName joins the artist credit into a display name
func (m ReleaseGroupMatch) ArtistName() string {
	names := make([]string, 0, len(m.ArtistCredit))
	for _, c := range m.ArtistCredit {
		names = append(names, c.Name)
	}
	return strings.Join(names, ", ")
}

// SearchReleaseGroups finds release groups by album title and (optionally) artist name
func (c *Client) SearchReleaseGroups(ctx context.Context, artist, album string, limit int) ([]ReleaseGroupMatch, error) {
	rateLimit(time.Second)
	query := fmt.Sprintf(`releasegroup:"%s"`, luceneEscape(album))
	if artist != "" {
		query += fmt.Sprintf(` AND artist:"%s"`, luceneEscape(artist))
	}
	params := url.Values{}
	params.Set("query", query)
	params.Set("limit", fmt.Sprint(limit))
	params.Set("fmt", "json")
	reqURL := fmt.Sprintf("%s/ws/2/release-group?%s", c.baseURL, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", fmt.Sprintf("NavidromeMetalEdition/%s (https://github.com/navidrome/navidrome)", consts.Version))
	req.Header.Set("Accept", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("musicbrainz: release group search status %d", resp.StatusCode)
	}
	var parsed struct {
		ReleaseGroups []ReleaseGroupMatch `json:"release-groups"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	return parsed.ReleaseGroups, nil
}

func luceneEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

type artistURLRels struct {
	Relations []struct {
		Type string `json:"type"`
		URL  struct {
			Resource string `json:"resource"`
		} `json:"url"`
	} `json:"relations"`
}

// ArtistBandcampURL returns the artist's Bandcamp page linked on
// MusicBrainz ("https://name.bandcamp.com"), or "" when there is none.
func (c *Client) ArtistBandcampURL(ctx context.Context, mbid string) (string, error) {
	links, err := c.ArtistLinks(ctx, mbid)
	if err != nil {
		return "", err
	}
	return links.Bandcamp, nil
}

// ArtistLinks holds external pages linked from a MusicBrainz artist entry.
// Empty fields mean MusicBrainz has no such link.
type ArtistLinks struct {
	Bandcamp      string
	MetalArchives string
}

// ArtistLinks returns the Bandcamp and Metal Archives pages linked from
// the artist's MusicBrainz url-relations.
func (c *Client) ArtistLinks(ctx context.Context, mbid string) (ArtistLinks, error) {
	var links ArtistLinks
	rateLimit(time.Second)
	reqURL := fmt.Sprintf("%s/ws/2/artist/%s?inc=url-rels&fmt=json", c.baseURL, url.PathEscape(mbid))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return links, err
	}
	req.Header.Set("User-Agent", fmt.Sprintf("NavidromeMetalEdition/%s (https://github.com/navidrome/navidrome)", consts.Version))
	req.Header.Set("Accept", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return links, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return links, fmt.Errorf("musicbrainz: artist lookup status %d", resp.StatusCode)
	}
	var parsed artistURLRels
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return links, err
	}
	return parseArtistLinks(parsed), nil
}

func parseArtistLinks(parsed artistURLRels) ArtistLinks {
	var links ArtistLinks
	for _, rel := range parsed.Relations {
		u, err := url.Parse(rel.URL.Resource)
		if err != nil || u.Host == "" {
			continue
		}
		host := strings.ToLower(u.Host)
		switch {
		case rel.Type == "bandcamp" && links.Bandcamp == "":
			// Keep only the artist root; some links point at an album page
			links.Bandcamp = "https://" + u.Host
		case links.MetalArchives == "" && (host == "metal-archives.com" || strings.HasSuffix(host, ".metal-archives.com")) &&
			(strings.HasPrefix(u.Path, "/bands/") || strings.HasPrefix(u.Path, "/band/")):
			u.Scheme = "https"
			u.Host = "www.metal-archives.com"
			links.MetalArchives = u.String()
		}
	}
	return links
}

// Genre is a MusicBrainz genre with its vote count
type Genre struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// ReleaseGroupGenres returns the genres voted on a release group, most
// voted first.
func (c *Client) ReleaseGroupGenres(ctx context.Context, rgid string) ([]Genre, error) {
	return c.lookupGenres(ctx, "release-group", rgid)
}

// ArtistGenres returns the genres voted on an artist, most voted first.
func (c *Client) ArtistGenres(ctx context.Context, mbid string) ([]Genre, error) {
	return c.lookupGenres(ctx, "artist", mbid)
}

func (c *Client) lookupGenres(ctx context.Context, entity, id string) ([]Genre, error) {
	rateLimit(time.Second)
	reqURL := fmt.Sprintf("%s/ws/2/%s/%s?inc=genres&fmt=json", c.baseURL, entity, url.PathEscape(id))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", fmt.Sprintf("NavidromeMetalEdition/%s (https://github.com/navidrome/navidrome)", consts.Version))
	req.Header.Set("Accept", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("musicbrainz: %s genre lookup status %d", entity, resp.StatusCode)
	}
	var parsed struct {
		Genres []Genre `json:"genres"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	sort.SliceStable(parsed.Genres, func(i, j int) bool {
		return parsed.Genres[i].Count > parsed.Genres[j].Count
	})
	return parsed.Genres, nil
}
