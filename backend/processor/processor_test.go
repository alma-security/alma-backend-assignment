package processor

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/alma/assignment/db"
	"github.com/alma/assignment/models"
)

func setupTestDB(t *testing.T) *db.DB {
	t.Helper()
	ctx := context.Background()
	database := db.New()

	database.CreateTable(ctx, db.TableSchema{
		Name: models.TableAppItems,
		Fields: []db.Field{
			{Name: models.FieldName, Type: db.FieldTypeString},
			{Name: models.FieldType, Type: db.FieldTypeString},
		},
		PrimaryKey: models.FieldName,
	})

	database.CreateTable(ctx, db.TableSchema{
		Name: models.TableComponents,
		Fields: []db.Field{
			{Name: models.FieldID, Type: db.FieldTypeString},
			{Name: models.FieldAppItemName, Type: db.FieldTypeString},
			{Name: models.FieldComponentType, Type: db.FieldTypeString},
			{Name: models.FieldPath, Type: db.FieldTypeString},
			{Name: models.FieldTopic, Type: db.FieldTypeString},
			{Name: models.FieldQuery, Type: db.FieldTypeString},
			{Name: models.FieldPIIs, Type: db.FieldTypeJSON},
		},
		PrimaryKey: models.FieldID,
		Indexes:    []string{models.FieldAppItemName},
	})

	database.CreateTable(ctx, db.TableSchema{
		Name: models.TableConnections,
		Fields: []db.Field{
			{Name: models.FieldID, Type: db.FieldTypeString},
			{Name: models.FieldSource, Type: db.FieldTypeString},
			{Name: models.FieldDestination, Type: db.FieldTypeString},
		},
		PrimaryKey: models.FieldID,
		Indexes:    []string{models.FieldSource, models.FieldDestination},
	})

	database.CreateTable(ctx, db.TableSchema{
		Name: models.TableConnectionComponents,
		Fields: []db.Field{
			{Name: models.FieldID, Type: db.FieldTypeString},
			{Name: models.FieldConnectionID, Type: db.FieldTypeString},
			{Name: models.FieldComponentType, Type: db.FieldTypeString},
			{Name: models.FieldPath, Type: db.FieldTypeString},
			{Name: models.FieldTopic, Type: db.FieldTypeString},
			{Name: models.FieldQuery, Type: db.FieldTypeString},
		},
		PrimaryKey: models.FieldID,
		Indexes:    []string{models.FieldConnectionID},
	})

	database.CreateTable(ctx, db.TableSchema{
		Name: models.TableSpanMetrics,
		Fields: []db.Field{
			{Name: models.FieldAppItemName, Type: db.FieldTypeString},
			{Name: models.FieldSpanCount, Type: db.FieldTypeInt},
			{Name: models.FieldIsExposed, Type: db.FieldTypeBool},
		},
		PrimaryKey: models.FieldAppItemName,
	})

	return database
}

func makeSpan(id string, attrs map[string]string) models.RawSpan {
	return models.RawSpan{
		Id:         id,
		StartAt:    time.Now(),
		EndAt:      time.Now(),
		Attributes: attrs,
	}
}

func TestProcess_NetworkSpan(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeNetwork),
			models.AttrSource:      "service-a",
			models.AttrDestination: "service-b",
			models.AttrHTTPPath:    "/api/users",
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Verify app items
	srcItem, err := database.Get(ctx, models.TableAppItems, "service-a")
	if err != nil {
		t.Fatalf("expected source app item: %v", err)
	}
	if srcItem[models.FieldType] != string(models.AppItemTypeService) {
		t.Errorf("expected source type SERVICE, got %v", srcItem[models.FieldType])
	}

	dstItem, err := database.Get(ctx, models.TableAppItems, "service-b")
	if err != nil {
		t.Fatalf("expected dest app item: %v", err)
	}
	if dstItem[models.FieldType] != string(models.AppItemTypeService) {
		t.Errorf("expected dest type SERVICE, got %v", dstItem[models.FieldType])
	}

	// Verify component
	comp, err := database.Get(ctx, models.TableComponents, "service-b:/api/users")
	if err != nil {
		t.Fatalf("expected component: %v", err)
	}
	if comp[models.FieldComponentType] != string(models.ComponentTypeEndpoint) {
		t.Errorf("expected ENDPOINT component, got %v", comp[models.FieldComponentType])
	}
	if comp[models.FieldPath] != "/api/users" {
		t.Errorf("expected path /api/users, got %v", comp[models.FieldPath])
	}

	// Verify connection
	conn, err := database.Get(ctx, models.TableConnections, "service-a:service-b")
	if err != nil {
		t.Fatalf("expected connection: %v", err)
	}
	if conn[models.FieldSource] != "service-a" {
		t.Errorf("expected source service-a, got %v", conn[models.FieldSource])
	}

	// Verify span metrics
	metrics, err := database.Get(ctx, models.TableSpanMetrics, "service-b")
	if err != nil {
		t.Fatalf("expected span metrics: %v", err)
	}
	if metrics[models.FieldSpanCount] != 1 {
		t.Errorf("expected span_count 1, got %v", metrics[models.FieldSpanCount])
	}
	if metrics[models.FieldIsExposed] != false {
		t.Errorf("expected is_exposed false, got %v", metrics[models.FieldIsExposed])
	}
}

func TestProcess_MessageSpan(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeMessage),
			models.AttrSource:      "my-service",
			models.AttrDestination: "kafka",
			models.AttrQueueTopic:  "orders-topic",
			"ebpf.action":          "queue.produce",
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	dstItem, _ := database.Get(ctx, models.TableAppItems, "kafka")
	if dstItem[models.FieldType] != string(models.AppItemTypeQueue) {
		t.Errorf("expected QUEUE type, got %v", dstItem[models.FieldType])
	}

	comp, _ := database.Get(ctx, models.TableComponents, "kafka:orders-topic")
	if comp[models.FieldComponentType] != string(models.ComponentTypeQueue) {
		t.Errorf("expected QUEUE component, got %v", comp[models.FieldComponentType])
	}
	if comp[models.FieldTopic] != "orders-topic" {
		t.Errorf("expected topic orders-topic, got %v", comp[models.FieldTopic])
	}
}

func TestProcess_QuerySpan(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	query := "INSERT INTO users (username, email) VALUES ($1, $2)"
	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeQuery),
			models.AttrSource:      "users-service",
			models.AttrDestination: "postgres-db",
			"ebpf.db.system":       "postgres",
			models.AttrDBQuery:     query,
			models.AttrDBQueryVals: `["johndoe", "john@example.com"]`,
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	dstItem, _ := database.Get(ctx, models.TableAppItems, "postgres-db")
	if dstItem[models.FieldType] != string(models.AppItemTypeDatabase) {
		t.Errorf("expected DATABASE type, got %v", dstItem[models.FieldType])
	}

	comp, _ := database.Get(ctx, models.TableComponents, "postgres-db:"+query)
	if comp[models.FieldComponentType] != string(models.ComponentTypeQuery) {
		t.Errorf("expected QUERY component, got %v", comp[models.FieldComponentType])
	}
	if comp[models.FieldQuery] != query {
		t.Errorf("expected query %q, got %v", query, comp[models.FieldQuery])
	}

	piis := models.ParsePIIs(comp[models.FieldPIIs].(string))
	if !containsPIIType(piis, models.PIITypeEmail) {
		t.Errorf("expected EMAIL PII, got %v", piis)
	}
}

func TestProcess_InternetExposure(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeNetwork),
			models.AttrSource:      "internet",
			models.AttrDestination: "my-service",
			models.AttrHTTPPath:    "/checkout",
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	srcItem, _ := database.Get(ctx, models.TableAppItems, "internet")
	if srcItem[models.FieldType] != string(models.AppItemTypeInternet) {
		t.Errorf("expected INTERNET type, got %v", srcItem[models.FieldType])
	}

	metrics, _ := database.Get(ctx, models.TableSpanMetrics, "my-service")
	if metrics[models.FieldIsExposed] != true {
		t.Errorf("expected is_exposed true, got %v", metrics[models.FieldIsExposed])
	}
}

func TestProcess_PIIInReqBody(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeNetwork),
			models.AttrSource:      "internet",
			models.AttrDestination: "my-service",
			models.AttrHTTPPath:    "/signup",
			models.AttrHTTPReqBody: `{"email": "john@example.com", "password": "secret123", "phone": "+1-555-123-4567"}`,
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	comp, _ := database.Get(ctx, models.TableComponents, "my-service:/signup")
	piis := models.ParsePIIs(comp[models.FieldPIIs].(string))

	if !containsPIIType(piis, models.PIITypeEmail) {
		t.Errorf("expected EMAIL PII, got %v", piis)
	}
	if !containsPIIType(piis, models.PIITypePhone) {
		t.Errorf("expected PHONE PII, got %v", piis)
	}
	if !containsPIIType(piis, models.PIITypePassword) {
		t.Errorf("expected PASSWORD PII, got %v", piis)
	}
}

func TestProcess_PIIInRespBody(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:     string(models.SpanTypeNetwork),
			models.AttrSource:       "service-a",
			models.AttrDestination:  "users-service",
			models.AttrHTTPPath:     "/users/user-789",
			models.AttrHTTPRespBody: `{"id": "user-789", "email": "john@example.com", "phone": "+1-555-123-4567"}`,
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	comp, _ := database.Get(ctx, models.TableComponents, "users-service:/users/user-789")
	piis := models.ParsePIIs(comp[models.FieldPIIs].(string))

	if !containsPIIType(piis, models.PIITypeEmail) {
		t.Errorf("expected EMAIL PII, got %v", piis)
	}
	if !containsPIIType(piis, models.PIITypePhone) {
		t.Errorf("expected PHONE PII, got %v", piis)
	}
}

func TestProcess_PIIMerging(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeNetwork),
			models.AttrSource:      "service-a",
			models.AttrDestination: "my-service",
			models.AttrHTTPPath:    "/endpoint",
			models.AttrHTTPReqBody: `{"email": "john@example.com"}`,
		}),
		makeSpan("span-2", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeNetwork),
			models.AttrSource:      "service-a",
			models.AttrDestination: "my-service",
			models.AttrHTTPPath:    "/endpoint",
			models.AttrHTTPReqBody: `{"phone": "+1-555-123-4567"}`,
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	comp, _ := database.Get(ctx, models.TableComponents, "my-service:/endpoint")
	piis := models.ParsePIIs(comp[models.FieldPIIs].(string))

	if !containsPIIType(piis, models.PIITypeEmail) {
		t.Errorf("expected EMAIL PII after merge, got %v", piis)
	}
	if !containsPIIType(piis, models.PIITypePhone) {
		t.Errorf("expected PHONE PII after merge, got %v", piis)
	}

	metrics, _ := database.Get(ctx, models.TableSpanMetrics, "my-service")
	if metrics[models.FieldSpanCount] != 2 {
		t.Errorf("expected span_count 2, got %v", metrics[models.FieldSpanCount])
	}
}

func TestProcess_FullDataset(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := loadTestSpans(t)

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	appItemCount, _ := database.Count(ctx, models.TableAppItems)
	if appItemCount != 13 {
		t.Errorf("expected 13 app items, got %d", appItemCount)
	}

	connCount, _ := database.Count(ctx, models.TableConnections)
	if connCount != 12 {
		t.Errorf("expected 12 connections, got %d", connCount)
	}
}

func TestProcess_EmptySpans(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	if err := p.Process(ctx, []models.RawSpan{}); err != nil {
		t.Fatalf("Process failed on empty spans: %v", err)
	}

	count, _ := database.Count(ctx, models.TableAppItems)
	if count != 0 {
		t.Errorf("expected 0 app items, got %d", count)
	}
}

func TestProcess_MissingSource(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeNetwork),
			models.AttrDestination: "service-b",
			models.AttrHTTPPath:    "/api/users",
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	count, _ := database.Count(ctx, models.TableAppItems)
	if count != 0 {
		t.Errorf("expected 0 app items for missing source, got %d", count)
	}
}

func TestProcess_MissingDestination(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType: string(models.SpanTypeNetwork),
			models.AttrSource:   "service-a",
			models.AttrHTTPPath: "/api/users",
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	count, _ := database.Count(ctx, models.TableAppItems)
	if count != 0 {
		t.Errorf("expected 0 app items for missing destination, got %d", count)
	}
}

func TestProcess_UnknownSpanType(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:    "UNKNOWN_TYPE",
			models.AttrSource:      "service-a",
			models.AttrDestination: "service-b",
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// App items should still be created
	count, _ := database.Count(ctx, models.TableAppItems)
	if count != 2 {
		t.Errorf("expected 2 app items, got %d", count)
	}

	// But no components (extractComponent returns empty for unknown type)
	compCount, _ := database.Count(ctx, models.TableComponents)
	if compCount != 0 {
		t.Errorf("expected 0 components for unknown span type, got %d", compCount)
	}

	// No connections since component identifier is empty
	connCount, _ := database.Count(ctx, models.TableConnections)
	if connCount != 0 {
		t.Errorf("expected 0 connections for unknown span type, got %d", connCount)
	}
}

func TestProcess_NetworkSpanMissingPath(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeNetwork),
			models.AttrSource:      "service-a",
			models.AttrDestination: "service-b",
			// No HTTP path
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// App items created but no component (empty identifier)
	count, _ := database.Count(ctx, models.TableAppItems)
	if count != 2 {
		t.Errorf("expected 2 app items, got %d", count)
	}

	compCount, _ := database.Count(ctx, models.TableComponents)
	if compCount != 0 {
		t.Errorf("expected 0 components when path is missing, got %d", compCount)
	}
}

func TestProcess_MultipleSpansSameDestination(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeNetwork),
			models.AttrSource:      "service-a",
			models.AttrDestination: "service-b",
			models.AttrHTTPPath:    "/api/v1",
		}),
		makeSpan("span-2", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeNetwork),
			models.AttrSource:      "service-a",
			models.AttrDestination: "service-b",
			models.AttrHTTPPath:    "/api/v2",
		}),
		makeSpan("span-3", map[string]string{
			models.AttrSpanType:    string(models.SpanTypeNetwork),
			models.AttrSource:      "service-a",
			models.AttrDestination: "service-b",
			models.AttrHTTPPath:    "/api/v1",
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// 2 unique components
	compCount, _ := database.Count(ctx, models.TableComponents)
	if compCount != 2 {
		t.Errorf("expected 2 unique components, got %d", compCount)
	}

	// 1 connection
	connCount, _ := database.Count(ctx, models.TableConnections)
	if connCount != 1 {
		t.Errorf("expected 1 connection, got %d", connCount)
	}

	// Span count should be 3
	metrics, _ := database.Get(ctx, models.TableSpanMetrics, "service-b")
	if metrics[models.FieldSpanCount] != 3 {
		t.Errorf("expected span_count 3, got %v", metrics[models.FieldSpanCount])
	}
}

func TestProcess_PIIInQueuePayload(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			models.AttrSpanType:     string(models.SpanTypeMessage),
			models.AttrSource:       "producer-service",
			models.AttrDestination:  "kafka",
			models.AttrQueueTopic:   "user-events",
			models.AttrQueuePayload: `{"email": "user@example.com", "phone": "+1-555-999-8888"}`,
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	comp, _ := database.Get(ctx, models.TableComponents, "kafka:user-events")
	piis := models.ParsePIIs(comp[models.FieldPIIs].(string))

	if !containsPIIType(piis, models.PIITypeEmail) {
		t.Errorf("expected EMAIL PII in queue payload, got %v", piis)
	}
	if !containsPIIType(piis, models.PIITypePhone) {
		t.Errorf("expected PHONE PII in queue payload, got %v", piis)
	}
}

func TestProcess_NilSpans(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	if err := p.Process(ctx, nil); err != nil {
		t.Fatalf("Process failed on nil spans: %v", err)
	}
}

func TestProcess_SpanWithNoAttributes(t *testing.T) {
	ctx := context.Background()
	database := setupTestDB(t)
	p := New(database)

	spans := []models.RawSpan{
		{
			Id:         "span-no-attrs",
			Attributes: nil,
		},
	}

	// Should not error - gracefully handles missing attributes
	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	count, _ := database.Count(ctx, models.TableAppItems)
	if count != 0 {
		t.Errorf("expected 0 app items for span with no attributes, got %d", count)
	}
}

func loadTestSpans(t *testing.T) []models.RawSpan {
	t.Helper()
	data, err := os.ReadFile("../../data/ebpf_spans.json")
	if err != nil {
		t.Fatalf("failed to read test spans file: %v", err)
	}
	var spansFile models.RawSpansFile
	if err := json.Unmarshal(data, &spansFile); err != nil {
		t.Fatalf("failed to parse test spans: %v", err)
	}
	return spansFile.Spans
}

func containsPIIType(piis []models.PIIType, expected models.PIIType) bool {
	for _, p := range piis {
		if p == expected {
			return true
		}
	}
	return false
}
