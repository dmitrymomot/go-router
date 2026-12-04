package upload_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/upload"
)

var png = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 600)...)

type appContext struct{ router.Base }

func form(t *testing.T, files map[string][][]byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for field, contents := range files {
		for i, content := range contents {
			fw, err := mw.CreateFormFile(field, field+string(rune('a'+i))+".bin")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = fw.Write(content)
		}
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/", &buf)
	req.Header.Set(router.HeaderContentType, mw.FormDataContentType())
	return req
}

func serve(t *testing.T, req *http.Request, h router.HandlerFunc[*appContext]) *httptest.ResponseRecorder {
	t.Helper()
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	r.POST("/", h)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestOpen(t *testing.T) {
	rules := upload.Rules{MaxBytes: 1 << 10, Types: []string{"image/*"}}
	handler := func(c *appContext) error {
		f, err := upload.Open(c, "avatar", rules)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		all, _ := io.ReadAll(f)
		return c.String(http.StatusOK, f.ContentType+" "+string(rune('0'+len(all)/100)))
	}

	rec := serve(t, form(t, map[string][][]byte{"avatar": {png}}), handler)
	if rec.Code != http.StatusOK || rec.Body.String() != "image/png 6" {
		t.Errorf("png = %d %q, want 200 with the whole file", rec.Code, rec.Body.String())
	}
	rec = serve(t, form(t, map[string][][]byte{"avatar": {[]byte("<html><script>x</script>")}}), handler)
	if rec.Code != http.StatusUnsupportedMediaType || !strings.Contains(rec.Body.String(), "text/html") {
		t.Errorf("html = %d %q, want 415", rec.Code, rec.Body.String())
	}
	rec = serve(t, form(t, map[string][][]byte{"avatar": {bytes.Repeat(png, 3)}}), handler)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("big = %d, want 413", rec.Code)
	}
	rec = serve(t, form(t, map[string][][]byte{"other": {png}}), handler)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("missing = %d, want 400", rec.Code)
	}
}

func TestOpenAll(t *testing.T) {
	handler := func(c *appContext) error {
		files, err := upload.OpenAll(c, "docs", upload.Rules{Types: []string{"application/pdf", "text/plain"}})
		if err != nil {
			return err
		}
		for _, f := range files {
			_ = f.Close()
		}
		return c.String(http.StatusOK, string(rune('0'+len(files))))
	}
	pdf := []byte("%PDF-1.7\n...")
	rec := serve(t, form(t, map[string][][]byte{"docs": {pdf, []byte("hello")}}), handler)
	if rec.Code != http.StatusOK || rec.Body.String() != "2" {
		t.Errorf("two = %d %q", rec.Code, rec.Body.String())
	}
	rec = serve(t, form(t, map[string][][]byte{"docs": {pdf, png}}), handler)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a png among pdfs = %d, want 415", rec.Code)
	}
	rec = serve(t, form(t, map[string][][]byte{"x": {pdf}}), handler)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("missing = %d, want 400", rec.Code)
	}
}

func TestAnyTypeAndEmptyFile(t *testing.T) {
	rec := serve(t, form(t, map[string][][]byte{"f": {{}}}), func(c *appContext) error {
		f, err := upload.Open(c, "f", upload.Rules{})
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		return c.String(http.StatusOK, f.ContentType)
	})
	if rec.Code != http.StatusOK || rec.Body.String() != "text/plain" {
		t.Errorf("empty = %d %q", rec.Code, rec.Body.String())
	}
}

func TestOpenWithoutABase(t *testing.T) {
	// A context type that hides its Base is a bug of the caller.
	b := router.NewBase(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil))
	if _, err := upload.Open(b, "f", upload.Rules{}); router.StatusOf(err) != http.StatusBadRequest {
		t.Errorf("Open on a body that is no form = %v, want 400", err)
	}
	if _, err := upload.OpenAll(b, "f", upload.Rules{}); router.StatusOf(err) != http.StatusBadRequest {
		t.Errorf("OpenAll on a body that is no form = %v, want 400", err)
	}
}
