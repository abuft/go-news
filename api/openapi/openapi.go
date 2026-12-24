// Package openapi embeds, validates and serves the API's OpenAPI 3.0 document.
//
// The document is parsed and validated once at startup, so an invalid spec
// fails fast instead of being served to clients. Tests in this package also
// assert that every HTTP route and parameter is documented.
package openapi

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"
)

//go:embed openapi.yaml
var specYAML []byte

var (
	doc      *openapi3.T
	specJSON []byte
)

func init() {
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = false

	loaded, err := loader.LoadFromData(specYAML)
	if err != nil {
		panic(fmt.Sprintf("openapi: load spec: %v", err))
	}

	if err := loaded.Validate(context.Background()); err != nil {
		panic(fmt.Sprintf("openapi: validate spec: %v", err))
	}

	encoded, err := json.Marshal(loaded)
	if err != nil {
		panic(fmt.Sprintf("openapi: encode spec as JSON: %v", err))
	}

	doc = loaded
	specJSON = encoded
}

// Doc returns the parsed and validated OpenAPI document.
func Doc() *openapi3.T {
	return doc
}

// YAML returns the embedded YAML document.
func YAML() []byte {
	return specYAML
}

// JSON returns the JSON encoding of the OpenAPI document.
func JSON() []byte {
	return specJSON
}

// Register registers the /openapi.yaml and /openapi.json handlers on mux.
func Register(mux *http.ServeMux) {
	mux.HandleFunc("/openapi.yaml", serveSpec(specYAML, "application/yaml; charset=utf-8"))
	mux.HandleFunc("/openapi.json", serveSpec(specJSON, "application/json; charset=utf-8"))
}

// serveSpec returns a GET-only handler that writes body with contentType.
func serveSpec(body []byte, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(body)
	}
}
