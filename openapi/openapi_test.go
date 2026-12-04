package openapi_test

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/dmitrymomot/go-router"
	"github.com/dmitrymomot/go-router/openapi"
	"github.com/dmitrymomot/go-router/routertest"
)

type appContext struct{ router.Base }

type Address struct {
	City string `json:"city"`
}

type User struct {
	Created time.Time `json:"created"`
	Manager *User     `json:"manager,omitempty"`
	Name    string    `json:"name"`
	Tags    []string  `json:"tags,omitzero"`
	Address Address   `json:"address"`
	Avatar  []byte    `json:"avatar,omitempty"`
	Score   float64   `json:"score"`
	ID      int64     `json:"id"`
	Active  bool      `json:"active"`
	secret  string
}

type ListUsers struct {
	Fields []string `query:"fields,split"`
	Limit  int      `query:"limit" default:"20"`
	Trace  string   `header:"X-Trace"`
	Theme  string   `cookie:"theme"`
	Sort   string   `query:"sort" default:"name"`
	Odd    int      `query:"odd" default:"x"`
	Ratio  float64  `query:"ratio" default:"0.5"`
	On     bool     `query:"on" default:"true"`
}

type CreateUser struct {
	Org   string            `param:"org"`
	Name  string            `json:"name"`
	Extra map[string]string `json:"extra,omitempty"`
}

type Login struct {
	Email string `form:"email"`
}

func newAPI() *router.Router[*appContext] {
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	noop := func(*appContext) error { return nil }
	r.Meta(openapi.Operation{ID: "listUsers", Summary: "List", Tags: []string{"users"}, Request: ListUsers{}, Response: []User{}}).
		GET("/orgs/{org}/users", noop)
	r.Meta(openapi.Operation{
		Summary: "Create", Request: &CreateUser{}, Response: User{}, Status: http.StatusCreated,
		Responses: map[int]any{http.StatusConflict: nil, 499: nil}, Security: []string{"bearer"},
		Deprecated: true, Description: "d", Extra: map[string]any{"x-internal": true},
	}).POST("/orgs/{org}/users", noop)
	r.Meta(openapi.Operation{Request: Login{}}).POST("/login", noop)
	r.Meta(openapi.Operation{Request: []string{}}).PUT("/tags", noop)
	r.GET("/users/{id:int}/files/{key:uuid}/{slug:slug}/{rest...}", noop)
	r.GET("/re/{code:[a-z]{2}}", noop)
	r.Meta(&openapi.Operation{Summary: "any"}).Any("/any", noop)
	r.Any("/undocumented-any", noop)
	return r
}

func gen(t *testing.T, opts openapi.Options) map[string]any {
	t.Helper()
	doc := openapi.GenerateWithOptions(newAPI().Routes(), openapi.Info{
		Title: "API", Version: "1", Description: "d", Servers: []string{"https://api.example.com"},
		SecuritySchemes: map[string]any{"bearer": map[string]any{"type": "http", "scheme": "bearer"}},
	}, opts)
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func at(v any, path ...string) any {
	for _, k := range path {
		switch m := v.(type) {
		case map[string]any:
			v = m[k]
		default:
			return nil
		}
	}
	return v
}

func TestGenerate(t *testing.T) {
	doc := gen(t, openapi.Options{})
	if doc["openapi"] != "3.1.0" || at(doc, "info", "title") != "API" {
		t.Fatalf("doc = %v", doc)
	}
	list := at(doc, "paths", "/orgs/{org}/users", "get").(map[string]any)
	if list["operationId"] != "listUsers" {
		t.Errorf("operationId = %v", list["operationId"])
	}
	params, _ := json.Marshal(list["parameters"])
	for _, want := range []string{
		`"in":"path","name":"org","required":true`,
		`"in":"query","name":"fields","schema":{"items":{"type":"string"},"type":"array"}`,
		`"in":"query","name":"limit","schema":{"default":20,"type":"integer"}`,
		`"in":"header","name":"X-Trace"`,
		`"in":"cookie","name":"theme"`,
		`"schema":{"default":"name","type":"string"}`,
		`"schema":{"default":"x","type":"integer"}`,
		`"schema":{"default":0.5,"type":"number"}`,
		`"schema":{"default":true,"type":"boolean"}`,
	} {
		if !strings.Contains(string(params), want) {
			t.Errorf("parameters = %s, want %s", params, want)
		}
	}
	if list["requestBody"] != nil {
		t.Errorf("a GET has a body: %v", list["requestBody"])
	}
	if at(list, "responses", "200", "content", "application/json", "schema", "items", "$ref") != "#/components/schemas/User" {
		t.Errorf("response = %v", list["responses"])
	}

	create := at(doc, "paths", "/orgs/{org}/users", "post").(map[string]any)
	if at(create, "requestBody", "content", "application/json", "schema", "properties", "name", "type") != "string" {
		t.Errorf("body = %v", create["requestBody"])
	}
	if at(create, "requestBody", "content", "application/json", "schema", "properties", "Org") != nil {
		t.Error("a param field is in the body")
	}
	if at(create, "responses", "201") == nil || at(create, "responses", "409", "description") != "Conflict" ||
		at(create, "responses", "499", "description") != "Status 499" {
		t.Errorf("responses = %v", create["responses"])
	}
	if create["deprecated"] != true || create["x-internal"] != true || create["security"] == nil {
		t.Errorf("create = %v", create)
	}

	user := at(doc, "components", "schemas", "User").(map[string]any)
	userJSON, _ := json.Marshal(user)
	for _, want := range []string{
		`"created":{"format":"date-time","type":"string"}`,
		`"manager":{"$ref":"#/components/schemas/User"}`,
		`"avatar":{"contentEncoding":"base64","type":"string"}`,
		`"id":{"format":"int64","type":"integer"}`,
		`"address":{"$ref":"#/components/schemas/Address"}`,
	} {
		if !strings.Contains(string(userJSON), want) {
			t.Errorf("User = %s, want %s", userJSON, want)
		}
	}
	required, _ := json.Marshal(user["required"])
	if strings.Contains(string(required), "manager") || strings.Contains(string(required), "tags") || !strings.Contains(string(required), "name") {
		t.Errorf("required = %s", required)
	}
	_ = User{}.secret
	if strings.Contains(string(userJSON), "secret") {
		t.Error("an unexported field is in the schema")
	}

	if at(doc, "paths", "/login", "post", "requestBody", "content", "application/x-www-form-urlencoded") == nil {
		t.Error("the form body is missing")
	}
	if at(doc, "paths", "/tags", "put", "requestBody", "content", "application/json", "schema", "type") != "array" {
		t.Error("a slice body is missing")
	}
	files, _ := json.Marshal(at(doc, "paths", "/users/{id}/files/{key}/{slug}/{rest}", "get", "parameters"))
	for _, want := range []string{`"type":"integer"`, `"format":"uuid"`, `"pattern":"^[a-z0-9]+`} {
		if !strings.Contains(string(files), want) {
			t.Errorf("file params = %s, want %s", files, want)
		}
	}
	if at(doc, "paths", "/re/{code}", "get") == nil {
		t.Errorf("paths = %v", doc["paths"])
	}
	for _, m := range []string{"get", "post", "put", "patch", "delete"} {
		if at(doc, "paths", "/any", m) == nil {
			t.Errorf("Any is missing %s", m)
		}
	}
	if at(doc, "paths", "/undocumented-any") != nil {
		t.Error("an undocumented route of every method is listed")
	}
	if at(doc, "servers") == nil || at(doc, "components", "securitySchemes", "bearer") == nil {
		t.Error("servers or security schemes are missing")
	}
}

func TestOnlyDocumentedAndSkip(t *testing.T) {
	doc := gen(t, openapi.Options{OnlyDocumented: true, Skip: func(r router.Route) bool { return r.Pattern == "/login" }})
	paths := doc["paths"].(map[string]any)
	if paths["/undocumented-any"] != nil || paths["/any"] == nil || paths["/login"] != nil || paths["/tags"] == nil {
		t.Errorf("paths = %v", paths)
	}
}

func TestHandler(t *testing.T) {
	r := newAPI()
	doc := openapi.Generate(r.Routes(), openapi.Info{Title: "API", Version: "1"})
	r.GET("/openapi.json", openapi.Handler[*appContext](doc))
	routertest.Get(r, "/openapi.json").Expect(t).Status(http.StatusOK).ContentType(router.MIMEApplicationJSON).Contains(`"openapi":"3.1.0"`)

	defer func() {
		if recover() == nil {
			t.Error("a document that does not encode did not panic")
		}
	}()
	openapi.Handler[*appContext](openapi.Document{"bad": make(chan int)})
}

type Item struct {
	Name string `json:"name"`
}

type Page[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next,omitempty"`
}

type UUID [16]byte

func (u UUID) MarshalText() ([]byte, error) {
	return []byte("00000000-0000-0000-0000-000000000000"), nil
}

type Meta struct {
	Created time.Time `json:"created"`
}

type Thing struct {
	Meta  `json:",omitzero"`
	ID    UUID            `json:"id"`
	Addr  netip.Addr      `json:"addr"`
	Raw   json.RawMessage `json:"raw"`
	Inner Meta            `json:"inner"`
}

type GetThing struct {
	ID     UUID   `param:"id"`
	Ghost  string `param:"ghost"`
	Filter string `form:"filter"`
}

// The cases of the deep review: generic names, self-encoding types, an
// embedded struct with an unnamed tag, a param the path lacks, a form on GET,
// and the same route on two hosts.
func TestSchemasOfTrickyTypes(t *testing.T) {
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	noop := func(*appContext) error { return nil }
	r.Meta(openapi.Operation{Request: GetThing{}, Response: Page[Thing]{}}).GET("/things/{id:uuid}", noop)
	r.Host("a.example.com", func(h *router.Router[*appContext]) {
		h.Meta(openapi.Operation{Summary: "a"}).GET("/same", noop)
	})
	r.Host("b.example.com", func(h *router.Router[*appContext]) {
		h.Meta(openapi.Operation{Summary: "b"}).GET("/same", noop)
	})

	doc := openapi.Generate(r.Routes(), openapi.Info{Title: "T", Version: "1"})
	b, _ := json.Marshal(doc)
	var out map[string]any
	_ = json.Unmarshal(b, &out)

	schemas := at(out, "components", "schemas").(map[string]any)
	for name := range schemas {
		for _, c := range name {
			if c != '_' && c != '-' && c != '.' && (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
				t.Errorf("component name %q is not valid", name)
				break
			}
		}
	}
	if schemas["Page_Thing"] == nil {
		t.Errorf("schemas = %v, want Page_Thing", schemas)
	}
	thing, _ := json.Marshal(schemas["Thing"])
	for _, want := range []string{
		`"id":{"format":"uuid","type":"string"}`, `"addr":{"type":"string"}`, `"raw":{}`,
		`"created":{"format":"date-time","type":"string"}`, `"inner":{"$ref":"#/components/schemas/Meta"}`,
	} {
		if !strings.Contains(string(thing), want) {
			t.Errorf("Thing = %s, want %s", thing, want)
		}
	}
	if strings.Contains(string(thing), `"Meta"`) {
		t.Errorf("Thing = %s, want Meta flattened", thing)
	}

	get := at(out, "paths", "/things/{id}", "get").(map[string]any)
	params, _ := json.Marshal(get["parameters"])
	if !strings.Contains(string(params), `"format":"uuid"`) || strings.Contains(string(params), "ghost") {
		t.Errorf("parameters = %s, want the uuid class and no ghost", params)
	}
	if get["requestBody"] != nil {
		t.Errorf("a GET has a body: %v", get["requestBody"])
	}
	if at(out, "paths", "/same", "get", "summary") != "a" {
		t.Errorf("/same = %v, want the first host", at(out, "paths", "/same"))
	}
	only := openapi.GenerateWithOptions(r.Routes(), openapi.Info{}, openapi.Options{Host: "b.example.com"})
	if s := only["paths"].(map[string]map[string]any)["/same"]["get"].(map[string]any)["summary"]; s != "b" {
		t.Errorf("Host b: summary = %v", s)
	}
}

func TestUUIDByName(t *testing.T) {
	type UUID [16]byte // a uuid type that does not encode itself, as some do
	type T struct {
		ID UUID `json:"id"`
	}
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	r.Meta(openapi.Operation{Response: T{}}).GET("/", func(*appContext) error { return nil })
	b, _ := json.Marshal(openapi.Generate(r.Routes(), openapi.Info{}))
	if !strings.Contains(string(b), `"id":{"format":"uuid","type":"string"}`) {
		t.Errorf("doc = %s", b)
	}
}

type Tree map[string]Tree

func TestRecursiveNamedMap(t *testing.T) {
	type T struct {
		Root Tree `json:"root"`
	}
	r := router.New(func(http.ResponseWriter, *http.Request) *appContext { return new(appContext) })
	r.Meta(openapi.Operation{Response: T{}}).GET("/", func(*appContext) error { return nil })
	b, _ := json.Marshal(openapi.Generate(r.Routes(), openapi.Info{}))
	if !strings.Contains(string(b), `"root":{"additionalProperties":{},"type":"object"}`) {
		t.Errorf("doc = %s", b)
	}
}
