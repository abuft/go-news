package storage

import (
	"context"
	"crypto/sha1"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/qdrant/go-client/qdrant"
)

const (
	vectorDimension = 768

	// articleIDPayloadKey is the payload key holding the original article ID.
	// Qdrant point IDs must be UUIDs, so the article ID is kept in the payload
	// to map search matches back to stored articles.
	articleIDPayloadKey = "article_id"

	// defaultQdrantHost and defaultQdrantPort are the Qdrant gRPC defaults.
	defaultQdrantHost = "localhost"
	defaultQdrantPort = 6334
)

// pointNamespace is the RFC 4122 DNS namespace UUID, used to derive stable
// point IDs from article IDs.
var pointNamespace = [16]byte{
	0x6b, 0xa7, 0xb8, 0x10, 0x9d, 0xad, 0x11, 0xd1,
	0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8,
}

type QdrantClient struct {
	collectionsClient qdrant.CollectionsClient
	pointsClient      qdrant.PointsClient
	collectionName    string
}

func NewQdrantClient(ctx context.Context, address, collectionName string) (*QdrantClient, error) {
	host, port := parseAddress(address)
	if collectionName == "" {
		collectionName = "articles"
	}

	conn, err := qdrant.NewClient(&qdrant.Config{
		Host: host,
		Port: port,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create Qdrant client: %w", err)
	}

	client := &QdrantClient{
		collectionsClient: conn.GetCollectionsClient(),
		pointsClient:      conn.GetPointsClient(),
		collectionName:    collectionName,
	}

	if err := client.ensureCollection(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure collection: %w", err)
	}

	return client, nil
}

// parseAddress splits an address of the form "host:port" into its gRPC host
// and port. Empty or port-less addresses use the Qdrant gRPC defaults.
func parseAddress(address string) (string, int) {
	address = strings.TrimSpace(address)
	if address == "" {
		return defaultQdrantHost, defaultQdrantPort
	}

	host, portValue, err := net.SplitHostPort(address)
	if err != nil {
		return address, defaultQdrantPort
	}

	port, err := strconv.Atoi(portValue)
	if err != nil || port <= 0 || port > 65535 {
		return host, defaultQdrantPort
	}

	return host, port
}

func (qc *QdrantClient) ensureCollection(ctx context.Context) error {
	exists, err := qc.collectionsClient.CollectionExists(ctx, &qdrant.CollectionExistsRequest{
		CollectionName: qc.collectionName,
	})
	if err != nil {
		return fmt.Errorf("failed to check if collection exists: %w", err)
	}

	if exists == nil || exists.Result == nil {
		return fmt.Errorf("collection existence response is empty")
	}

	if exists.Result.Exists {
		return nil
	}

	_, err = qc.collectionsClient.Create(ctx, &qdrant.CreateCollection{
		CollectionName: qc.collectionName,
		VectorsConfig: qdrant.NewVectorsConfig(&qdrant.VectorParams{
			Size:     vectorDimension,
			Distance: qdrant.Distance_Cosine,
		}),
	})
	if err != nil {
		return fmt.Errorf("failed to create collection: %w", err)
	}

	return nil
}

func (qc *QdrantClient) Store(ctx context.Context, id string, vector []float32, metadata map[string]interface{}) error {
	payload := make(map[string]*qdrant.Value, len(metadata)+1)
	for k, v := range metadata {
		payload[k] = valueToQuadrant(v)
	}
	// Keep the original article ID: the point ID itself is a UUID derived from
	// it, which search results use to look the article up again.
	payload[articleIDPayloadKey] = valueToQuadrant(id)

	point := &qdrant.PointStruct{
		Id:      &qdrant.PointId{PointIdOptions: &qdrant.PointId_Uuid{Uuid: pointID(id)}},
		Vectors: qdrant.NewVectors(vector...),
		Payload: payload,
	}

	_, err := qc.pointsClient.Upsert(ctx, &qdrant.UpsertPoints{
		CollectionName: qc.collectionName,
		Points:         []*qdrant.PointStruct{point},
	})
	if err != nil {
		return fmt.Errorf("failed to upsert point: %w", err)
	}

	return nil
}

func (qc *QdrantClient) Search(ctx context.Context, vector []float32, limit int) ([]SearchMatch, error) {
	if limit <= 0 {
		limit = 10
	}

	limitValue := uint64(limit)

	response, err := qc.pointsClient.Query(ctx, &qdrant.QueryPoints{
		CollectionName: qc.collectionName,
		Query:          qdrant.NewQuery(vector...),
		Limit:          &limitValue,
		WithPayload:    qdrant.NewWithPayload(true),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to search points: %w", err)
	}

	matches := make([]SearchMatch, len(response.Result))
	for i, point := range response.Result {
		matches[i] = SearchMatch{
			ID:    articleIDFromPoint(point),
			Score: point.Score,
		}
	}

	return matches, nil
}

// pointID returns a deterministic name-based (version 5) UUID for articleID.
//
// Article IDs are usually URLs or feed GUIDs, while Qdrant point IDs must be
// unsigned integers or UUIDs. Deriving the point ID from the article ID keeps
// upserts idempotent; the original ID is kept in the payload.
func pointID(articleID string) string {
	hash := sha1.New()
	hash.Write(pointNamespace[:])
	hash.Write([]byte(articleID))
	sum := hash.Sum(nil)

	var id [16]byte
	copy(id[:], sum[:16])
	id[6] = (id[6] & 0x0f) | 0x50 // UUID version 5 (SHA-1 name-based)
	id[8] = (id[8] & 0x3f) | 0x80 // RFC 4122 variant

	return fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
}

// articleIDFromPoint returns the original article ID stored in the point's
// payload, falling back to the point's UUID when the payload is missing it.
func articleIDFromPoint(point *qdrant.ScoredPoint) string {
	if value := point.GetPayload()[articleIDPayloadKey]; value != nil {
		if articleID := value.GetStringValue(); articleID != "" {
			return articleID
		}
	}

	return point.GetId().GetUuid()
}

type SearchMatch struct {
	ID    string
	Score float32
}

func valueToQuadrant(v any) *qdrant.Value {
	switch val := v.(type) {
	case string:
		return &qdrant.Value{Kind: &qdrant.Value_StringValue{StringValue: val}}
	case int:
		return &qdrant.Value{Kind: &qdrant.Value_IntegerValue{IntegerValue: int64(val)}}
	case float64:
		return &qdrant.Value{Kind: &qdrant.Value_DoubleValue{DoubleValue: val}}
	case bool:
		return &qdrant.Value{Kind: &qdrant.Value_BoolValue{BoolValue: val}}
	default:
		return &qdrant.Value{Kind: &qdrant.Value_StringValue{StringValue: fmt.Sprintf("%v", val)}}
	}
}
