package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type cookieInput struct {
	Theme string   `cookie:"theme"`
	Lang  string   `cookie:"lang" default:"en"`
	IDs   []int    `cookie:"ids,split"`
	Seen  []string `cookie:"seen"`
	Page  int      `query:"page"`
}

func cookieRequest(target string, cookies ...*http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	return req
}

func TestBindReadsCookies(t *testing.T) {
	b := NewBase(httptest.NewRecorder(), cookieRequest("/?page=2",
		&http.Cookie{Name: "theme", Value: "dark"},
		&http.Cookie{Name: "ids", Value: "1,2"},
		&http.Cookie{Name: "seen", Value: "a"},
		&http.Cookie{Name: "seen", Value: "b"},
	))
	got, err := b.Bind[cookieInput]()
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != "dark" || got.Lang != "en" || len(got.IDs) != 2 || got.IDs[1] != 2 ||
		len(got.Seen) != 2 || got.Page != 2 {
		t.Errorf("Bind = %+v", got)
	}
}

func TestBindCookie(t *testing.T) {
	b := NewBase(httptest.NewRecorder(), cookieRequest("/", &http.Cookie{Name: "ids", Value: "1,x"}))
	_, err := b.BindCookie[cookieInput]()
	if StatusOf(err) != http.StatusBadRequest {
		t.Errorf("BindCookie of a bad int = %v, want 400", err)
	}
	b = NewBase(httptest.NewRecorder(), cookieRequest("/"))
	got, err := b.BindCookie[cookieInput]()
	if err != nil || got.Lang != "en" {
		t.Errorf("BindCookie with no cookies = %+v, %v, want the default", got, err)
	}
}

// A JSON body cannot set a field that a cookie fills.
func TestBindJSONLeavesACookieFieldAlone(t *testing.T) {
	type in struct {
		Theme string `cookie:"theme"`
	}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"Theme":"evil"}`))
	req.Header.Set(HeaderContentType, MIMEApplicationJSON)
	got, err := NewBase(httptest.NewRecorder(), req).Bind[in]()
	if err != nil || got.Theme != "" {
		t.Errorf("Bind = %+v, %v, want Theme left empty", got, err)
	}
}
