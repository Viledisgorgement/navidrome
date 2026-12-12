package imgtype

import (
	"bytes"
	"image"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestContentType(t *testing.T) {
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	cases := map[string]struct {
		data []byte
		want string
	}{
		"png":  {buf.Bytes(), "image/png"},
		"html": {[]byte("<html><script>alert(1)</script></html>"), "application/octet-stream"},
		"svg":  {[]byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "application/octet-stream"},
		"avif": {append([]byte{0, 0, 0, 0x1c}, []byte("ftypavif")...), "image/avif"},
		"jxl":  {[]byte{0xFF, 0x0A, 1, 2}, "image/jxl"},
	}
	for name, c := range cases {
		if got := ContentType(c.data); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestWrite(t *testing.T) {
	body := "<html>" + strings.Repeat("x", 2000) + "</html>"
	w := httptest.NewRecorder()
	n, err := Write(w, strings.NewReader(body))
	if err != nil || n != int64(len(body)) || w.Body.String() != body {
		t.Fatalf("n=%d err=%v body mismatch=%v", n, err, w.Body.String() != body)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Errorf("Content-Type = %q", ct)
	}
	if csp := w.Header().Get("Content-Security-Policy"); csp != "sandbox; default-src 'none'" {
		t.Errorf("CSP = %q", csp)
	}
}
