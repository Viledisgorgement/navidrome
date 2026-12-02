// Package metalarchives scrapes Encyclopaedia Metallum (metal-archives.com),
// which has no official API. It is opt-in (ND_METALARCHIVES_ENABLED), uses a
// browser-like User-Agent, is rate-limited to one request per 3 seconds, and
// callers must tolerate failure at any time: the site blocks generic clients
// with 403s and its HTML can change without notice.
package metalarchives

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	htmlesc "html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/navidrome/navidrome/log"
	"golang.org/x/net/html"
)

var (
	ErrBlocked  = errors.New("metalarchives: request blocked (403)")
	ErrNotFound = errors.New("metalarchives: band not found")
)

const requestInterval = 3 * time.Second

// Browser-like UA: metal-archives 403s obvious non-browser clients
const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"

var (
	rateMu   sync.Mutex
	lastCall time.Time
)

func rateLimit() {
	rateMu.Lock()
	defer rateMu.Unlock()
	if wait := requestInterval - time.Since(lastCall); wait > 0 {
		time.Sleep(wait)
	}
	lastCall = time.Now()
}

type Release struct {
	ID    string
	Title string
	Type  string
	Year  int
	URL   string
}

type Client struct {
	baseURL string
	hc      *http.Client
}

func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = "https://www.metal-archives.com"
	}
	return &Client{
		baseURL: baseURL,
		hc:      &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *Client) get(ctx context.Context, reqURL string) (*http.Response, error) {
	rateLimit()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusForbidden {
		resp.Body.Close()
		return nil, ErrBlocked
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("metalarchives: unexpected status %d", resp.StatusCode)
	}
	return resp, nil
}

type searchResponse struct {
	Error        string     `json:"error"`
	TotalRecords int        `json:"iTotalRecords"`
	Data         [][]string `json:"aaData"`
}

var bandLinkRe = regexp.MustCompile(`href="([^"]*/bands/[^/"]+/(\d+))"[^>]*>([^<]+)<`)

// SearchBand resolves a band name to a Metal Archives band id using the
// site's internal JSON search endpoint. Returns the id of the band whose
// name matches exactly (case-insensitive); ErrNotFound when there is no
// unambiguous match.
func (c *Client) SearchBand(ctx context.Context, name string) (string, error) {
	params := url.Values{}
	params.Set("field", "name")
	params.Set("query", name)
	resp, err := c.get(ctx, c.baseURL+"/search/ajax-band-search/?"+params.Encode())
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var parsed searchResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", fmt.Errorf("metalarchives: parsing search response: %w", err)
	}
	var matches []string
	for _, row := range parsed.Data {
		if len(row) == 0 {
			continue
		}
		m := bandLinkRe.FindStringSubmatch(row[0])
		if m == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(m[3]), strings.TrimSpace(name)) {
			matches = append(matches, m[2])
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		// Ambiguous (multiple bands share the name). Picking one at random
		// risks caching a wrong discography, so give up.
		log.Debug(ctx, "Ambiguous Metal Archives band name", "name", name, "matches", len(matches))
		return "", ErrNotFound
	}
	return "", ErrNotFound
}

type UpcomingRelease struct {
	ID    string
	Band  string
	Title string
	Type  string
	Date  string
	URL   string
}

var albumLinkCellRe = regexp.MustCompile(`href="([^"]*/albums/[^/"]+/[^/"]+/(\d+))"[^>]*>([^<]+)<`)
var bandLinkCellRe = regexp.MustCompile(`/bands/[^/"]+/\d+"[^>]*>([^<]+)<`)

const (
	upcomingPageSize = 100
	// MA lists a few hundred releases a week, so a page only covers a day
	// or two. Page through until this far ahead (or the page cap) so
	// releases announced for next month and beyond are found too.
	upcomingHorizon  = 120 * 24 * time.Hour
	upcomingMaxPages = 60
)

// UpcomingReleases fetches MA's upcoming releases list, which is sorted by
// date, paging through it until upcomingHorizon (or the end of the list).
// A failure after the first page returns what was fetched so far.
func (c *Client) UpcomingReleases(ctx context.Context) ([]UpcomingRelease, error) {
	horizon := time.Now().Add(upcomingHorizon).Format("2006-01-02")
	var releases []UpcomingRelease
	for page := 0; page < upcomingMaxPages; page++ {
		if ctx.Err() != nil {
			return releases, ctx.Err()
		}
		rows, total, err := c.upcomingPage(ctx, page*upcomingPageSize)
		if err != nil {
			if page == 0 {
				return nil, err
			}
			log.Warn(ctx, "Metal Archives upcoming releases: stopping early", "page", page, err)
			break
		}
		releases = append(releases, rows...)
		// total is MA's full list size; when it's missing, page until empty
		if len(rows) == 0 || (total > 0 && (page+1)*upcomingPageSize >= total) {
			break
		}
		if last := rows[len(rows)-1].Date; isoDateRe.MatchString(last) && last > horizon {
			break
		}
	}
	return releases, nil
}

func (c *Client) upcomingPage(ctx context.Context, offset int) ([]UpcomingRelease, int, error) {
	params := url.Values{}
	params.Set("sEcho", "1")
	params.Set("iDisplayStart", strconv.Itoa(offset))
	params.Set("iDisplayLength", strconv.Itoa(upcomingPageSize))
	resp, err := c.get(ctx, c.baseURL+"/release/ajax-upcoming/json/1?"+params.Encode())
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	var parsed searchResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, 0, fmt.Errorf("metalarchives: parsing upcoming releases: %w", err)
	}
	var releases []UpcomingRelease
	for _, row := range parsed.Data {
		// Expected row: [band link html, album link html, type, genre, date, added]
		if len(row) < 5 {
			continue
		}
		band := bandLinkCellRe.FindStringSubmatch(row[0])
		album := albumLinkCellRe.FindStringSubmatch(row[1])
		if band == nil || album == nil {
			continue
		}
		releases = append(releases, UpcomingRelease{
			ID:    album[2],
			Band:  strings.TrimSpace(htmlesc.UnescapeString(band[1])),
			Title: strings.TrimSpace(htmlesc.UnescapeString(album[3])),
			Type:  normalizeType(strings.TrimSpace(row[2])),
			Date:  NormalizeDate(row[4]),
			URL:   album[1],
		})
	}
	return releases, parsed.TotalRecords, nil
}

var (
	maFullDateRe  = regexp.MustCompile(`^([A-Za-z]+)\s+(\d{1,2})(?:st|nd|rd|th)?,\s*(\d{4})$`)
	maMonthDateRe = regexp.MustCompile(`^([A-Za-z]+)\s+(\d{4})$`)
	isoDateRe     = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)
)

// NormalizeDate converts MA display dates ("September 9th, 2026") to ISO
// form ("2026-09-09"), or "2026-09" when MA only knows the month, so they
// sort correctly next to MusicBrainz dates. Anything it can't parse ("TBA")
// is returned trimmed but otherwise unchanged.
func NormalizeDate(s string) string {
	s = strings.TrimSpace(s)
	if isoDateRe.MatchString(s) {
		return s
	}
	if m := maFullDateRe.FindStringSubmatch(s); m != nil {
		month, err := time.Parse("January", m[1])
		if err != nil {
			return s
		}
		day, _ := strconv.Atoi(m[2])
		if day < 1 || day > 31 {
			return s
		}
		return fmt.Sprintf("%s-%02d-%02d", m[3], int(month.Month()), day)
	}
	if m := maMonthDateRe.FindStringSubmatch(s); m != nil {
		month, err := time.Parse("January", m[1])
		if err != nil {
			return s
		}
		return fmt.Sprintf("%s-%02d", m[2], int(month.Month()))
	}
	return s
}

// Discography fetches and parses the band's "Complete discography" table.
func (c *Client) Discography(ctx context.Context, bandID string) ([]Release, error) {
	resp, err := c.get(ctx, fmt.Sprintf("%s/band/discography/id/%s/tab/all", c.baseURL, bandID))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	doc, err := html.Parse(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("metalarchives: parsing discography html: %w", err)
	}
	return parseDiscographyTable(doc), nil
}

var albumLinkRe = regexp.MustCompile(`/albums/[^/]+/[^/]+/(\d+)$`)

// parseDiscographyTable walks the discography HTML. Each row is expected to
// be: [album link, type, year, reviews]. Rows that don't fit are skipped.
func parseDiscographyTable(doc *html.Node) []Release {
	var releases []Release
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "tr" {
			if release, ok := parseRow(n); ok {
				releases = append(releases, release)
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	return releases
}

func parseRow(tr *html.Node) (Release, bool) {
	var cells []*html.Node
	for cell := tr.FirstChild; cell != nil; cell = cell.NextSibling {
		if cell.Type == html.ElementNode && cell.Data == "td" {
			cells = append(cells, cell)
		}
	}
	if len(cells) < 3 {
		return Release{}, false
	}
	link := findLink(cells[0])
	title := strings.TrimSpace(textContent(cells[0]))
	relType := strings.TrimSpace(textContent(cells[1]))
	year, _ := strconv.Atoi(strings.TrimSpace(textContent(cells[2])))
	if title == "" || relType == "" {
		return Release{}, false
	}
	release := Release{
		Title: title,
		Type:  normalizeType(relType),
		Year:  year,
		URL:   link,
	}
	if m := albumLinkRe.FindStringSubmatch(link); m != nil {
		release.ID = m[1]
	} else {
		release.ID = fmt.Sprintf("%s-%d", strings.ToLower(strings.ReplaceAll(title, " ", "-")), year)
	}
	return release, true
}

func normalizeType(t string) string {
	if strings.EqualFold(t, "Live album") {
		return "Live"
	}
	return t
}

func findLink(n *html.Node) string {
	if n.Type == html.ElementNode && n.Data == "a" {
		for _, attr := range n.Attr {
			if attr.Key == "href" {
				return attr.Val
			}
		}
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if link := findLink(child); link != "" {
			return link
		}
	}
	return ""
}

func textContent(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var sb strings.Builder
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		sb.WriteString(textContent(child))
	}
	return sb.String()
}

// SearchBandGenre resolves a band name like SearchBand, also returning the
// genre string shown in the search results ("Atmospheric Black Metal"), so
// a genre costs a single request. ErrNotFound when the name is unknown or
// ambiguous.
func (c *Client) SearchBandGenre(ctx context.Context, name string) (id, genre string, err error) {
	params := url.Values{}
	params.Set("field", "name")
	params.Set("query", name)
	resp, err := c.get(ctx, c.baseURL+"/search/ajax-band-search/?"+params.Encode())
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	var parsed searchResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", "", fmt.Errorf("metalarchives: parsing search response: %w", err)
	}
	return pickBandGenre(parsed, name)
}

// pickBandGenre picks the single exact-name match from a band search.
// Expected row: [band link html, genre, country].
func pickBandGenre(parsed searchResponse, name string) (string, string, error) {
	var id, genre string
	matches := 0
	for _, row := range parsed.Data {
		if len(row) < 2 {
			continue
		}
		m := bandLinkRe.FindStringSubmatch(row[0])
		if m == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(htmlesc.UnescapeString(m[3])), strings.TrimSpace(name)) {
			matches++
			id = m[2]
			genre = strings.TrimSpace(htmlesc.UnescapeString(row[1]))
		}
	}
	if matches != 1 {
		return "", "", ErrNotFound
	}
	return id, genre, nil
}
