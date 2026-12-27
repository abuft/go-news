package openapi

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestSpecIsValidAndDocumentsEveryRoute(t *testing.T) {
	doc := Doc()

	if doc.OpenAPI != "3.0.3" {
		t.Fatalf("openapi version = %q, want %q", doc.OpenAPI, "3.0.3")
	}

	paths := []string{
		"/",
		"/articles",
		"/articles/recent",
		"/search",
		"/summary",
		"/docs/",
		"/openapi.json",
		"/openapi.yaml",
	}

	for _, path := range paths {
		if doc.Paths.Find(path) == nil {
			t.Errorf("path %q is not documented", path)
		}
	}
}

func TestArticleEndpointsDocumentParameters(t *testing.T) {
	doc := Doc()

	articles := doc.Paths.Find("/articles")
	if articles == nil || articles.Get == nil {
		t.Fatal("GET /articles is not documented")
	}

	count := parameterByName(t, articles.Get, "count")
	if count.In != "query" {
		t.Errorf("count parameter location = %q, want %q", count.In, "query")
	}
	if count.Required {
		t.Error("count parameter is required, want optional")
	}
	if count.Schema == nil || count.Schema.Value == nil {
		t.Fatal("count parameter has no schema")
	}
	if min := count.Schema.Value.Min; min == nil || *min != 1 {
		t.Errorf("count minimum = %v, want 1", min)
	}
	if got := fmt.Sprint(count.Schema.Value.Default); got != "10" {
		t.Errorf("count default = %s, want 10", got)
	}

	recent := doc.Paths.Find("/articles/recent")
	if recent == nil || recent.Get == nil {
		t.Fatal("GET /articles/recent is not documented")
	}

	limit := parameterByName(t, recent.Get, "limit")
	if limit.In != "query" {
		t.Errorf("limit parameter location = %q, want %q", limit.In, "query")
	}
	if got := fmt.Sprint(limit.Schema.Value.Default); got != "10" {
		t.Errorf("limit default = %s, want 10", got)
	}
}

func TestSearchEndpointDocumentsQueryAndErrors(t *testing.T) {
	doc := Doc()

	search := doc.Paths.Find("/search")
	if search == nil || search.Get == nil {
		t.Fatal("GET /search is not documented")
	}

	query := parameterByName(t, search.Get, "q")
	if !query.Required {
		t.Error("q parameter is optional, want required")
	}
	if query.Schema == nil || query.Schema.Value == nil || query.Schema.Value.MinLength != 1 {
		t.Error("q parameter should have a schema with minLength 1")
	}

	for _, status := range []int{200, 400, 405, 500, 503} {
		if search.Get.Responses.Status(status) == nil {
			t.Errorf("GET /search does not document response %d", status)
		}
	}
}

func TestSummaryEndpointDocumentsParametersAndErrors(t *testing.T) {
	doc := Doc()

	summary := doc.Paths.Find("/summary")
	if summary == nil || summary.Get == nil {
		t.Fatal("GET /summary is not documented")
	}

	prompt := parameterByName(t, summary.Get, "prompt")
	if prompt.In != "query" {
		t.Errorf("prompt parameter location = %q, want %q", prompt.In, "query")
	}
	if prompt.Required {
		t.Error("prompt parameter is required, want optional")
	}

	count := parameterByName(t, summary.Get, "count")
	if count.Schema == nil || count.Schema.Value == nil {
		t.Fatal("count parameter has no schema")
	}
	if got := fmt.Sprint(count.Schema.Value.Default); got != "10" {
		t.Errorf("count default = %s, want 10", got)
	}
	if max := count.Schema.Value.Max; max == nil || *max != 20 {
		t.Errorf("count maximum = %v, want 20", max)
	}

	for _, status := range []int{200, 404, 405, 500, 502, 503, 504} {
		if summary.Get.Responses.Status(status) == nil {
			t.Errorf("GET /summary does not document response %d", status)
		}
	}
}

func TestSchemasDescribeTheJSONPayloads(t *testing.T) {
	doc := Doc()
	if doc.Components == nil {
		t.Fatal("document has no components")
	}

	article := doc.Components.Schemas["Article"]
	if article == nil || article.Value == nil {
		t.Fatal("Article schema is missing")
	}

	published := article.Value.Properties["Published"]
	if published == nil || published.Value == nil || !published.Value.Nullable {
		t.Error("Article.Published should be documented as nullable")
	}
	if published.Value.Type == nil || !published.Value.Type.Is("string") || published.Value.Format != "date-time" {
		t.Errorf("Article.Published type/format = %v/%q, want string/date-time",
			published.Value.Type, published.Value.Format)
	}

	searchResult := doc.Components.Schemas["SearchResult"]
	if searchResult == nil || searchResult.Value == nil {
		t.Fatal("SearchResult schema is missing")
	}

	score := searchResult.Value.Properties["Score"]
	if score == nil || score.Value == nil {
		t.Fatal("SearchResult.Score is missing")
	}
	if score.Value.Type == nil || !score.Value.Type.Is("number") || score.Value.Format != "float" {
		t.Errorf("SearchResult.Score type/format = %v/%q, want number/float",
			score.Value.Type, score.Value.Format)
	}

	summary := doc.Components.Schemas["SummaryResponse"]
	if summary == nil || summary.Value == nil {
		t.Fatal("SummaryResponse schema is missing")
	}

	generatedAt := summary.Value.Properties["generated_at"]
	if generatedAt == nil || generatedAt.Value == nil {
		t.Fatal("SummaryResponse.generated_at is missing")
	}
	if generatedAt.Value.Type == nil || !generatedAt.Value.Type.Is("string") || generatedAt.Value.Format != "date-time" {
		t.Errorf("SummaryResponse.generated_at type/format = %v/%q, want string/date-time",
			generatedAt.Value.Type, generatedAt.Value.Format)
	}
}

func TestJSONDocumentIsServable(t *testing.T) {
	if len(YAML()) == 0 {
		t.Fatal("embedded YAML document is empty")
	}

	var decoded struct {
		OpenAPI string                     `json:"openapi"`
		Paths   map[string]json.RawMessage `json:"paths"`
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(JSON(), &decoded); err != nil {
		t.Fatalf("JSON document is not valid JSON: %v", err)
	}
	if decoded.OpenAPI != "3.0.3" {
		t.Errorf("JSON openapi version = %q, want %q", decoded.OpenAPI, "3.0.3")
	}
	if len(decoded.Paths) == 0 {
		t.Error("JSON document contains no paths")
	}
	if len(decoded.Servers) != 1 || decoded.Servers[0].URL != "./" {
		t.Errorf("JSON servers = %+v, want a URL relative to the spec", decoded.Servers)
	}
}

func parameterByName(t *testing.T, op *openapi3.Operation, name string) *openapi3.Parameter {
	t.Helper()

	for _, ref := range op.Parameters {
		if ref.Value != nil && ref.Value.Name == name {
			return ref.Value
		}
	}

	t.Fatalf("parameter %q is not documented", name)

	return nil
}
