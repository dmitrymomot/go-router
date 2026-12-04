// Package openapi builds an OpenAPI 3.1 document from the route table of a
// router: the paths and methods of [router.Router.Routes], the [Operation]
// each route carries as Meta, and the request and response types it names.
//
//	r.Meta(openapi.Operation{
//		Summary:  "Show a user",
//		Tags:     []string{"users"},
//		Request:  ShowUser{},  // `param:"id"`, `query:"fields"` ...
//		Response: User{},
//	}).GET("/users/{id:int}", show)
//
//	doc := openapi.Generate(r.Routes(), openapi.Info{Title: "API", Version: "1.0.0"})
//	r.GET("/openapi.json", openapi.Handler[*Context](doc))
//
// A request type is read as Bind reads it: a field tagged `param`, `query`,
// `header` or `cookie` is a parameter, a field tagged `form` makes a form
// body, and the other fields, by their `json` names, make a JSON body. A path
// parameter that the type does not name still appears, as a string, or an
// integer for {id:int} and a uuid for {id:uuid}. Struct types become shared
// schemas under components, by their Go name.
//
// Routes without an Operation are listed with their path and method alone,
// unless [Options] says to skip them. A route of every method, such as a
// mount or a route of Any, is listed only with an Operation, and then under
// GET, POST, PUT, PATCH and DELETE. The Operation is the last one in Meta,
// as a value or a pointer. The schema covers the common shapes of
// Go types; check the result once, and describe a type it cannot, such as an
// interface field, through [Operation.Extra] or by editing the [Document].
//
// A type that encodes itself is described by how it encodes: a
// json.Marshaler as any value, an encoding.TextMarshaler as a string, a
// [16]byte named UUID as a uuid. A generic type is named after its type
// arguments, Page[Item] as Page_Item.
//
// Limits: query, header and cookie parameters are never required, and a
// request body lists no required fields; named string types get no enum,
// pointers no null, and fields no description; only JSON responses are
// described. Add what is missing through Extra or the Document.
//
// Experimental: this package may change in a minor release.
package openapi

import (
	"encoding"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dmitrymomot/go-router"
)

// Operation describes a route. Put it on the route with [router.Router.Meta].
// Request and Response are values of the types to describe, such as
// CreateUser{} and User{}; a nil one is left out. Responses adds other
// statuses, each with the type of its body or nil for none. Status is the
// status of Response, 200 when zero. Security names the security schemes of
// Info that the route needs. Extra is merged into the operation object as it
// stands, for anything this package does not model.
type Operation struct {
	Request     any
	Response    any
	Responses   map[int]any
	Extra       map[string]any
	ID          string
	Summary     string
	Description string
	Tags        []string
	Security    []string
	Status      int
	Deprecated  bool
}

// Info is the top of the document. SecuritySchemes is copied into
// components.securitySchemes as it stands, such as
// {"bearer": {"type": "http", "scheme": "bearer"}}.
type Info struct {
	SecuritySchemes map[string]any
	Title           string
	Version         string
	Description     string
	Servers         []string
}

// Options tunes [GenerateWithOptions]. OnlyDocumented leaves out the routes
// that carry no [Operation]. Skip leaves out a route it reports true for,
// such as the route of the document itself.
//
// Host keeps the routes of that host pattern and those of no host, since an
// OpenAPI path has no host; a document per host serves an application of
// several. Without Host, the first route of a method and path wins when two
// hosts register the same one.
type Options struct {
	Skip           func(r router.Route) bool
	Host           string
	OnlyDocumented bool
}

// Document is an OpenAPI 3.1 document, ready for [encoding/json].
type Document map[string]any

// Generate builds the document of routes.
func Generate(routes []router.Route, info Info) Document {
	return GenerateWithOptions(routes, info, Options{})
}

// GenerateWithOptions is [Generate] with options.
func GenerateWithOptions(routes []router.Route, info Info, opts Options) Document {
	g := &generator{schemas: map[string]any{}, names: map[reflect.Type]string{}, visiting: map[reflect.Type]bool{}}
	paths := map[string]map[string]any{}
	for _, rt := range routes {
		if opts.Skip != nil && opts.Skip(rt) {
			continue
		}
		if opts.Host != "" && rt.Host != "" && rt.Host != opts.Host {
			continue
		}
		desc, documented := operationOf(rt.Meta)
		if (opts.OnlyDocumented || rt.Method == "*") && !documented {
			continue
		}
		path, params := convertPattern(rt.Pattern)
		methods := []string{rt.Method}
		if rt.Method == "*" {
			methods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
		}
		item := paths[path]
		if item == nil {
			item = map[string]any{}
			paths[path] = item
		}
		for _, m := range methods {
			if _, taken := item[strings.ToLower(m)]; taken {
				continue
			}
			item[strings.ToLower(m)] = g.operation(m, params, desc)
		}
	}

	infoObj := map[string]any{"title": info.Title, "version": info.Version}
	if info.Description != "" {
		infoObj["description"] = info.Description
	}
	doc := Document{"openapi": "3.1.0", "info": infoObj, "paths": paths}
	if len(info.Servers) > 0 {
		servers := make([]any, len(info.Servers))
		for i, s := range info.Servers {
			servers[i] = map[string]any{"url": s}
		}
		doc["servers"] = servers
	}
	components := map[string]any{}
	if len(g.schemas) > 0 {
		components["schemas"] = g.schemas
	}
	if len(info.SecuritySchemes) > 0 {
		components["securitySchemes"] = info.SecuritySchemes
	}
	if len(components) > 0 {
		doc["components"] = components
	}
	return doc
}

// operationOf reports the last Operation in meta, by value or pointer.
func operationOf(meta []any) (Operation, bool) {
	for _, v := range slices.Backward(meta) {
		switch o := v.(type) {
		case Operation:
			return o, true
		case *Operation:
			if o != nil {
				return *o, true
			}
		}
	}
	return Operation{}, false
}

// Handler serves doc as JSON. It encodes once, up front.
//
// Handler panics if doc does not encode.
func Handler[C router.Context](doc Document) router.HandlerFunc[C] {
	body, err := json.Marshal(doc)
	if err != nil {
		panic("openapi: the document does not encode: " + err.Error())
	}
	return func(c C) error {
		res := c.Response()
		res.Header().Set(router.HeaderContentType, router.MIMEApplicationJSON)
		res.WriteHeader(http.StatusOK)
		_, err := res.Write(body)
		return err
	}
}

// pathParam is a parameter of a pattern and the schema its class implies.
type pathParam struct {
	schema map[string]any
	name   string
}

// convertPattern turns a router pattern into an OpenAPI path: {id:int}
// becomes {id}, a catch-all {p...} becomes {p}, and a regular expression is
// dropped from the name and kept as the pattern of the schema.
func convertPattern(p string) (string, []pathParam) {
	var b strings.Builder
	var params []pathParam
	for i := 0; i < len(p); i++ {
		if p[i] != '{' {
			b.WriteByte(p[i])
			continue
		}
		// A regular expression may hold braces of its own; find the brace
		// that balances.
		depth, j := 0, i+1
		for ; j < len(p); j++ {
			if p[j] == '{' {
				depth++
			} else if p[j] == '}' {
				if depth == 0 {
					break
				}
				depth--
			}
		}
		inner := p[i+1 : j]
		name, constraint, _ := strings.Cut(inner, ":")
		name = strings.TrimSuffix(name, "...")
		if name == "*" {
			name = "path"
		}
		schema := map[string]any{"type": "string"}
		switch constraint {
		case "":
		case "int":
			schema = map[string]any{"type": "integer"}
		case "uuid":
			schema["format"] = "uuid"
		case "slug":
			schema["pattern"] = "^[a-z0-9]+(?:-[a-z0-9]+)*$"
		default:
			schema["pattern"] = "^(?:" + constraint + ")$"
		}
		params = append(params, pathParam{name: name, schema: schema})
		b.WriteString("{" + name + "}")
		i = j
	}
	return b.String(), params
}

type generator struct {
	schemas  map[string]any
	names    map[reflect.Type]string
	visiting map[reflect.Type]bool
}

func (g *generator) operation(method string, pathParams []pathParam, op Operation) map[string]any {
	out := map[string]any{}
	set := func(k string, v any, ok bool) {
		if ok {
			out[k] = v
		}
	}
	set("operationId", op.ID, op.ID != "")
	set("summary", op.Summary, op.Summary != "")
	set("description", op.Description, op.Description != "")
	set("tags", op.Tags, len(op.Tags) > 0)
	set("deprecated", true, op.Deprecated)
	if len(op.Security) > 0 {
		sec := make([]any, len(op.Security))
		for i, s := range op.Security {
			sec[i] = map[string]any{s: []string{}}
		}
		out["security"] = sec
	}

	params := map[string]map[string]any{}
	order := []string{}
	inPattern := map[string]map[string]any{}
	for _, pp := range pathParams {
		inPattern[pp.name] = pp.schema
	}
	add := func(in, name string, schema any, required bool) {
		key := in + ":" + name
		if in == "path" {
			ps, ok := inPattern[name]
			if !ok {
				return // the path has no such parameter
			}
			if _, done := params[key]; done && len(ps) > 1 {
				return // the class of the pattern says more than the field
			}
		}
		if _, ok := params[key]; !ok {
			order = append(order, key)
		}
		p := map[string]any{"name": name, "in": in, "schema": schema}
		if required || in == "path" {
			p["required"] = true
		}
		params[key] = p
	}
	for _, pp := range pathParams {
		add("path", pp.name, pp.schema, true)
	}
	if op.Request != nil {
		g.requestParts(reflect.TypeOf(op.Request), method, add, out)
	}
	if len(order) > 0 {
		list := make([]any, len(order))
		for i, k := range order {
			list[i] = params[k]
		}
		out["parameters"] = list
	}

	responses := map[string]any{}
	status := op.Status
	if status == 0 {
		status = http.StatusOK
	}
	responses[strconv.Itoa(status)] = g.response(status, op.Response)
	for code, body := range op.Responses {
		responses[strconv.Itoa(code)] = g.response(code, body)
	}
	out["responses"] = responses
	maps.Copy(out, op.Extra)
	return out
}

func (g *generator) response(status int, body any) map[string]any {
	desc := http.StatusText(status)
	if desc == "" {
		desc = "Status " + strconv.Itoa(status)
	}
	r := map[string]any{"description": desc}
	if body != nil {
		r["content"] = map[string]any{router.MIMEApplicationJSON: map[string]any{"schema": g.schema(reflect.TypeOf(body))}}
	}
	return r
}

// requestParts reads the parameters and the body of a request type.
func (g *generator) requestParts(t reflect.Type, method string, add func(in, name string, schema any, required bool), out map[string]any) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		out["requestBody"] = map[string]any{"content": map[string]any{router.MIMEApplicationJSON: map[string]any{"schema": g.schema(t)}}}
		return
	}
	jsonProps, formProps := map[string]any{}, map[string]any{}
	sources := map[string]string{"param": "path", "query": "query", "header": "header", "cookie": "cookie"}
	for f := range fields(t) {
		claimed := false
		for tag, in := range sources {
			name, opts, _ := strings.Cut(f.Tag.Get(tag), ",")
			if name == "" || name == "-" {
				continue
			}
			claimed = true
			schema := g.schema(f.Type)
			if strings.Contains(opts, "split") {
				schema = map[string]any{"type": "array", "items": g.schema(elemOf(f.Type))}
			}
			if d, ok := f.Tag.Lookup("default"); ok {
				schema = withDefault(schema, d)
			}
			add(in, name, schema, false)
		}
		if name, _, _ := strings.Cut(f.Tag.Get("form"), ","); name != "" && name != "-" {
			formProps[name] = g.schema(f.Type)
			continue
		}
		if claimed {
			continue
		}
		if name, ok := jsonName(f); ok {
			jsonProps[name] = g.schema(f.Type)
		}
	}
	content := map[string]any{}
	if len(jsonProps) > 0 && method != http.MethodGet && method != http.MethodHead {
		content[router.MIMEApplicationJSON] = map[string]any{"schema": map[string]any{"type": "object", "properties": jsonProps}}
	}
	if len(formProps) > 0 && method != http.MethodGet && method != http.MethodHead {
		content[router.MIMEApplicationForm] = map[string]any{"schema": map[string]any{"type": "object", "properties": formProps}}
	}
	if len(content) > 0 {
		out["requestBody"] = map[string]any{"content": content}
	}
}

func withDefault(schema map[string]any, d string) map[string]any {
	out := make(map[string]any, len(schema)+1)
	maps.Copy(out, schema)
	switch schema["type"] {
	case "integer":
		if n, err := strconv.ParseInt(d, 10, 64); err == nil {
			out["default"] = n
			return out
		}
	case "number":
		if n, err := strconv.ParseFloat(d, 64); err == nil {
			out["default"] = n
			return out
		}
	case "boolean":
		if v, err := strconv.ParseBool(d); err == nil {
			out["default"] = v
			return out
		}
	}
	out["default"] = d
	return out
}

func elemOf(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		return t.Elem()
	}
	return t
}

// fields walks the exported fields of t, embedded structs flattened.
func fields(t reflect.Type) func(yield func(reflect.StructField) bool) {
	return func(yield func(reflect.StructField) bool) {
		for f := range t.Fields() {
			if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); f.Anonymous && name == "" && f.Tag.Get("json") != "-" {
				et := f.Type
				for et.Kind() == reflect.Pointer {
					et = et.Elem()
				}
				if et.Kind() == reflect.Struct {
					for ef := range fields(et) {
						if !yield(ef) {
							return
						}
					}
					continue
				}
			}
			if !f.IsExported() {
				continue
			}
			if !yield(f) {
				return
			}
		}
	}
}

// jsonName is the member name of f, as encoding/json/v2 names it.
func jsonName(f reflect.StructField) (string, bool) {
	tag := f.Tag.Get("json")
	if tag == "-" {
		return "", false
	}
	name, _, _ := strings.Cut(tag, ",")
	if name == "" {
		name = f.Name
	}
	return strings.Trim(name, "'"), true
}

var (
	timeType          = reflect.TypeFor[time.Time]()
	rawMessageType    = reflect.TypeFor[json.RawMessage]()
	jsonMarshalerType = reflect.TypeFor[json.Marshaler]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

// marshals reports whether t, or a pointer to it, implements iface.
func marshals(t, iface reflect.Type) bool {
	return t.Implements(iface) || reflect.PointerTo(t).Implements(iface)
}

func (g *generator) schema(t reflect.Type) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	// A type that encodes itself is not what its kind says: a uuid is a
	// [16]byte, an address a struct.
	switch {
	case t == timeType:
		return map[string]any{"type": "string", "format": "date-time"}
	case t == rawMessageType:
		return map[string]any{}
	case t.Name() == "UUID" && t.Kind() == reflect.Array && t.Len() == 16 && t.Elem().Kind() == reflect.Uint8:
		return map[string]any{"type": "string", "format": "uuid"}
	case marshals(t, jsonMarshalerType):
		return map[string]any{}
	case marshals(t, textMarshalerType):
		return map[string]any{"type": "string"}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		s := map[string]any{"type": "integer"}
		if t.Kind() == reflect.Int64 || t.Kind() == reflect.Uint64 {
			s["format"] = "int64"
		} else if t.Kind() == reflect.Int32 || t.Kind() == reflect.Uint32 {
			s["format"] = "int32"
		}
		return s
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array, reflect.Map:
		// A named type that holds itself, such as type T map[string]T,
		// would recurse forever; its inner level is left open.
		if t.Name() != "" {
			if g.visiting[t] {
				return map[string]any{}
			}
			g.visiting[t] = true
			defer delete(g.visiting, t)
		}
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return map[string]any{"type": "string", "contentEncoding": "base64"}
		}
		return map[string]any{"type": "array", "items": g.schema(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": g.schema(t.Elem())}
	case reflect.Struct:
		return g.structRef(t)
	}
	return map[string]any{}
}

func (g *generator) structRef(t reflect.Type) map[string]any {
	if t.Name() == "" {
		return g.structSchema(t)
	}
	name, ok := g.names[t]
	if !ok {
		base := componentName(t.Name())
		name = base
		for n := 2; g.schemas[name] != nil; n++ {
			name = fmt.Sprintf("%s%d", base, n)
		}
		g.names[t] = name
		g.schemas[name] = map[string]any{} // a placeholder, so a cycle ends
		g.schemas[name] = g.structSchema(t)
	}
	return map[string]any{"$ref": "#/components/schemas/" + name}
}

// componentName makes a Go type name a valid component name, which allows
// only letters, digits, '.', '_' and '-': Page[example.com/pkg.Item] becomes
// Page_Item, with each type argument by its name alone.
func componentName(goName string) string {
	var b strings.Builder
	flush := func(tok string) {
		if tok == "" {
			return
		}
		if i := strings.LastIndexByte(tok, '.'); i >= 0 {
			tok = tok[i+1:]
		}
		if b.Len() > 0 {
			b.WriteByte('_')
		}
		for _, r := range tok {
			if r < 0x80 && (r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
				b.WriteRune(r)
			} else {
				b.WriteByte('_')
			}
		}
	}
	start := 0
	for i := range len(goName) {
		switch goName[i] {
		case '[', ']', ',', '*', ' ':
			flush(goName[start:i])
			start = i + 1
		}
	}
	flush(goName[start:])
	return b.String()
}

func (g *generator) structSchema(t reflect.Type) map[string]any {
	props := map[string]any{}
	var required []string
	for f := range fields(t) {
		name, ok := jsonName(f)
		if !ok {
			continue
		}
		props[name] = g.schema(f.Type)
		_, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Type.Kind() != reflect.Pointer && !strings.Contains(opts, "omitempty") && !strings.Contains(opts, "omitzero") {
			required = append(required, name)
		}
	}
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}
