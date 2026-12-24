package storage

import (
	"regexp"
	"testing"

	"github.com/qdrant/go-client/qdrant"
)

func TestPointIDIsStableUUIDv5(t *testing.T) {
	tests := []struct {
		name      string
		articleID string
		want      string
	}{
		{
			name:      "url article ID",
			articleID: "http://heise.de/-11571571",
			want:      "e08fe813-722d-5b2b-96df-658eaa937edf",
		},
		{
			name:      "other url article ID",
			articleID: "https://example.com/other",
			want:      "937043da-539a-54fe-be81-383bc60f7f3b",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pointID(tt.articleID); got != tt.want {
				t.Fatalf("pointID(%q) = %q, want %q", tt.articleID, got, tt.want)
			}
		})
	}
}

func TestPointIDIsDeterministicAndUnique(t *testing.T) {
	uuidPattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

	first := pointID("article-1")
	if !uuidPattern.MatchString(first) {
		t.Fatalf("pointID(%q) = %q, want a version 5 UUID", "article-1", first)
	}
	if again := pointID("article-1"); again != first {
		t.Errorf("pointID is not deterministic: %q != %q", first, again)
	}
	if other := pointID("article-2"); other == first {
		t.Errorf("different article IDs produced the same point ID %q", first)
	}
}

func TestArticleIDFromPoint(t *testing.T) {
	const pointUUID = "e08fe813-722d-5b2b-96df-658eaa937edf"

	tests := []struct {
		name    string
		payload map[string]*qdrant.Value
		want    string
	}{
		{
			name: "uses the article ID from the payload",
			payload: map[string]*qdrant.Value{
				articleIDPayloadKey: {
					Kind: &qdrant.Value_StringValue{StringValue: "http://heise.de/-11571571"},
				},
			},
			want: "http://heise.de/-11571571",
		},
		{
			name: "falls back to the point UUID",
			want: pointUUID,
		},
		{
			name: "falls back to the point UUID for an empty payload value",
			payload: map[string]*qdrant.Value{
				articleIDPayloadKey: {
					Kind: &qdrant.Value_StringValue{StringValue: ""},
				},
			},
			want: pointUUID,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			point := &qdrant.ScoredPoint{
				Id:      &qdrant.PointId{PointIdOptions: &qdrant.PointId_Uuid{Uuid: pointUUID}},
				Payload: tt.payload,
			}

			if got := articleIDFromPoint(point); got != tt.want {
				t.Errorf("articleIDFromPoint() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseAddress(t *testing.T) {
	tests := []struct {
		address  string
		wantHost string
		wantPort int
	}{
		{address: "", wantHost: "localhost", wantPort: 6334},
		{address: "qdrant", wantHost: "qdrant", wantPort: 6334},
		{address: "qdrant:6334", wantHost: "qdrant", wantPort: 6334},
		{address: "qdrant:1234", wantHost: "qdrant", wantPort: 1234},
		{address: " localhost:6333 ", wantHost: "localhost", wantPort: 6333},
		{address: "[::1]:6334", wantHost: "::1", wantPort: 6334},
		{address: "localhost:not-a-port", wantHost: "localhost", wantPort: 6334},
	}

	for _, tt := range tests {
		t.Run(tt.address, func(t *testing.T) {
			host, port := parseAddress(tt.address)
			if host != tt.wantHost || port != tt.wantPort {
				t.Errorf("parseAddress(%q) = (%q, %d), want (%q, %d)",
					tt.address, host, port, tt.wantHost, tt.wantPort)
			}
		})
	}
}
