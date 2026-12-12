// Package imgtype serves artwork bytes with a safe Content-Type.
//
// Backport of upstream navidrome 3238825c (Nov 29 2026 security fix). Library files picked
// as covers are untrusted: when one is not a decodable image (HTML in cover.jpg, an SVG with
// a script, HTML bytes in embedded art) the bytes were served with no Content-Type, so Go
// sniffed text/html or text/xml and the browser ran the script in the Navidrome origin.
package imgtype

import (
	"bytes"
	"io"
	"net/http"
	"strings"
)

const sniffLen = 512

// isoImageBrands maps the ftyp major brands of the cover formats DetectContentType does not know.
var isoImageBrands = map[string]string{
	"avif": "image/avif", "avis": "image/avif",
	"heic": "image/heic", "heix": "image/heic",
	"mif1": "image/heif", "msf1": "image/heif",
}

var (
	jxlCodestream = []byte{0xFF, 0x0A}
	jxlContainer  = []byte("\x00\x00\x00\x0cJXL \r\n\x87\n")
)

// ContentType never returns a type a browser renders as a document.
func ContentType(head []byte) string {
	if ct := http.DetectContentType(head); strings.HasPrefix(ct, "image/") {
		return ct
	}
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		if ct, ok := isoImageBrands[string(head[8:12])]; ok {
			return ct
		}
	}
	if bytes.HasPrefix(head, jxlCodestream) || bytes.HasPrefix(head, jxlContainer) {
		return "image/jxl"
	}
	return "application/octet-stream"
}

// Write sends an image body typed by its sniffed bytes, with a sandboxing CSP.
// Caching headers must be set by the caller before calling it.
func Write(w http.ResponseWriter, src io.Reader) (int64, error) {
	head, err := io.ReadAll(io.LimitReader(src, sniffLen))
	if err != nil {
		return 0, err
	}
	h := w.Header()
	h.Set("Content-Type", ContentType(head))
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	n, err := w.Write(head)
	if err != nil || len(head) < sniffLen {
		return int64(n), err
	}
	rest, err := io.Copy(w, src)
	return int64(n) + rest, err
}
