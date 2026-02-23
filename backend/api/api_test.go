package api

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"

	"github.com/alma/assignment/backend/processor"
	"github.com/alma/assignment/db"
	"github.com/alma/assignment/models"
)

func setupTestEnv(t *testing.T) (*db.DB, *APIBackend) {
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

	return database, New(database)
}

func makeSpan(id string, attrs map[string]string) models.RawSpan {
	return models.RawSpan{
		Id:         id,
		StartAt:    time.Now(),
		EndAt:      time.Now(),
		Attributes: attrs,
	}
}

func TestGetCatalog(t *testing.T) {
	ctx := context.Background()
	database, apiBackend := setupTestEnv(t)

	p := processor.New(database)
	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			"ebpf.span.type":     "NETWORK",
			"ebpf.source":        "internet",
			"ebpf.destination":   "mysupermarket-service",
			"ebpf.http.path":     "/checkout",
			"ebpf.http.req_body": `{"user_id": "user-789", "credit_card": {"number": "4532015112830366", "expiry": "12/25", "cvv": "123"}}`,
		}),
		makeSpan("span-2", map[string]string{
			"ebpf.span.type":      "NETWORK",
			"ebpf.source":         "mysupermarket-service",
			"ebpf.destination":    "users-service",
			"ebpf.http.path":      "/users/user-789",
			"ebpf.http.resp_body": `{"id": "user-789", "email": "john.doe@email.com", "phone": "+1-555-123-4567"}`,
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	catalog, err := apiBackend.GetCatalog(ctx)
	if err != nil {
		t.Fatalf("GetCatalog failed: %v", err)
	}

	// Verify internet exists with no components
	internet, ok := catalog.AppItems["internet"]
	if !ok {
		t.Fatal("expected internet app item")
	}
	if internet.Type != models.AppItemTypeInternet {
		t.Errorf("expected INTERNET type, got %v", internet.Type)
	}
	if len(internet.Components) != 0 {
		t.Errorf("expected 0 components for internet, got %d", len(internet.Components))
	}

	// Verify mysupermarket-service
	mss, ok := catalog.AppItems["mysupermarket-service"]
	if !ok {
		t.Fatal("expected mysupermarket-service app item")
	}
	if len(mss.Components) != 1 {
		t.Fatalf("expected 1 component for mysupermarket-service, got %d", len(mss.Components))
	}
	if mss.Components[0].Path != "/checkout" {
		t.Errorf("expected path /checkout, got %v", mss.Components[0].Path)
	}
	if !containsPII(mss.Components[0].PIIs, models.PIITypeCreditCard) {
		t.Errorf("expected CREDIT_CARD PII, got %v", mss.Components[0].PIIs)
	}

	// Verify users-service
	us, ok := catalog.AppItems["users-service"]
	if !ok {
		t.Fatal("expected users-service app item")
	}
	if len(us.Components) != 1 {
		t.Fatalf("expected 1 component for users-service, got %d", len(us.Components))
	}
	if !containsPII(us.Components[0].PIIs, models.PIITypeEmail) {
		t.Errorf("expected EMAIL PII, got %v", us.Components[0].PIIs)
	}
	if !containsPII(us.Components[0].PIIs, models.PIITypePhone) {
		t.Errorf("expected PHONE PII, got %v", us.Components[0].PIIs)
	}
}

func TestGetConnections(t *testing.T) {
	ctx := context.Background()
	database, apiBackend := setupTestEnv(t)

	p := processor.New(database)
	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			"ebpf.span.type":   "NETWORK",
			"ebpf.source":      "internet",
			"ebpf.destination": "my-service",
			"ebpf.http.path":   "/checkout",
		}),
		makeSpan("span-2", map[string]string{
			"ebpf.span.type":   "NETWORK",
			"ebpf.source":      "my-service",
			"ebpf.destination": "users-service",
			"ebpf.http.path":   "/users/user-789",
		}),
		makeSpan("span-3", map[string]string{
			"ebpf.span.type":   "MESSAGE",
			"ebpf.source":      "my-service",
			"ebpf.destination": "kafka",
			"ebpf.queue.topic": "orders-topic",
			"ebpf.action":      "queue.produce",
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	connections, err := apiBackend.GetConnections(ctx)
	if err != nil {
		t.Fatalf("GetConnections failed: %v", err)
	}

	if len(connections) != 3 {
		t.Fatalf("expected 3 connections, got %d", len(connections))
	}

	// Find the internet -> my-service connection
	found := false
	for _, conn := range connections {
		if conn.Source == "internet" && conn.Destination == "my-service" {
			found = true
			if len(conn.Components) != 1 {
				t.Errorf("expected 1 component, got %d", len(conn.Components))
			}
			if conn.Components[0].ComponentType != models.ComponentTypeEndpoint {
				t.Errorf("expected ENDPOINT, got %v", conn.Components[0].ComponentType)
			}
			if conn.Components[0].Path != "/checkout" {
				t.Errorf("expected path /checkout, got %v", conn.Components[0].Path)
			}
		}
	}
	if !found {
		t.Error("expected internet -> my-service connection")
	}
}

func TestGetBusinessImpact_AssignmentExample(t *testing.T) {
	ctx := context.Background()
	database, apiBackend := setupTestEnv(t)

	p := processor.New(database)

	// Replicate the assignment's 4-span example
	spans := []models.RawSpan{
		makeSpan("span-001", map[string]string{
			"ebpf.span.type":     "NETWORK",
			"ebpf.source":        "internet",
			"ebpf.destination":   "mysupermarket-service",
			"ebpf.http.path":     "/checkout",
			"ebpf.http.req_body": `{"user_id": "user-789", "cart_id": "cart-456", "credit_card": {"number": "4532015112830366", "expiry": "12/25", "cvv": "123"}}`,
		}),
		makeSpan("span-005", map[string]string{
			"ebpf.span.type":      "NETWORK",
			"ebpf.source":         "mysupermarket-service",
			"ebpf.destination":    "users-service",
			"ebpf.http.path":      "/users/user-789",
			"ebpf.http.resp_body": `{"id": "user-789", "username": "johndoe", "email": "john.doe@email.com", "phone": "+1-555-123-4567"}`,
		}),
		makeSpan("span-015", map[string]string{
			"ebpf.span.type":     "MESSAGE",
			"ebpf.source":        "mysupermarket-service",
			"ebpf.destination":   "kafka",
			"ebpf.queue.topic":   "orders-topic",
			"ebpf.action":        "queue.produce",
			"ebpf.queue.payload": `{"order_id": "order-101", "user_id": "user-789"}`,
		}),
		makeSpan("span-003", map[string]string{
			"ebpf.span.type":       "QUERY",
			"ebpf.source":          "users-service",
			"ebpf.destination":     "postgres-db",
			"ebpf.db.system":       "postgres",
			"ebpf.db.query":        "INSERT INTO users (username, email, phone) VALUES ($1, $2, $3)",
			"ebpf.db.query.values": `["johndoe", "john.doe@email.com", "+1-555-123-4567"]`,
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	impact, err := apiBackend.GetBusinessImpact(ctx)
	if err != nil {
		t.Fatalf("GetBusinessImpact failed: %v", err)
	}

	// Verify mysupermarket-service: score = 43.5
	mss := impact.BusinessImpact["mysupermarket-service"]
	if mss.Breakdown.PIIScore != 15 {
		t.Errorf("mysupermarket-service PII score: expected 15, got %v", mss.Breakdown.PIIScore)
	}
	if mss.Breakdown.ExposureScore != 100 {
		t.Errorf("mysupermarket-service exposure: expected 100, got %v", mss.Breakdown.ExposureScore)
	}
	expectedMSSScore := 43.5
	if math.Abs(mss.Score-expectedMSSScore) > 0.01 {
		t.Errorf("mysupermarket-service score: expected %v, got %v", expectedMSSScore, mss.Score)
	}
	if mss.RiskLevel != models.RiskLevelMedium {
		t.Errorf("mysupermarket-service risk: expected MEDIUM, got %v", mss.RiskLevel)
	}

	// Verify users-service: score = 19.5
	us := impact.BusinessImpact["users-service"]
	if us.Breakdown.PIIScore != 30 {
		t.Errorf("users-service PII score: expected 30, got %v", us.Breakdown.PIIScore)
	}
	if us.Breakdown.ExposureScore != 0 {
		t.Errorf("users-service exposure: expected 0, got %v", us.Breakdown.ExposureScore)
	}
	expectedUSScore := 19.5
	if math.Abs(us.Score-expectedUSScore) > 0.01 {
		t.Errorf("users-service score: expected %v, got %v", expectedUSScore, us.Score)
	}
	if us.RiskLevel != models.RiskLevelLow {
		t.Errorf("users-service risk: expected LOW, got %v", us.RiskLevel)
	}

	// Verify internet: score = 0
	internet := impact.BusinessImpact["internet"]
	if internet.Score != 0 {
		t.Errorf("internet score: expected 0, got %v", internet.Score)
	}
	if internet.RiskLevel != models.RiskLevelLow {
		t.Errorf("internet risk: expected LOW, got %v", internet.RiskLevel)
	}

	// Verify kafka: score = 7.5
	kafka := impact.BusinessImpact["kafka"]
	expectedKafkaScore := 7.5
	if math.Abs(kafka.Score-expectedKafkaScore) > 0.01 {
		t.Errorf("kafka score: expected %v, got %v", expectedKafkaScore, kafka.Score)
	}

	// Verify postgres-db: score = 19.5
	pgdb := impact.BusinessImpact["postgres-db"]
	expectedPGScore := 19.5
	if math.Abs(pgdb.Score-expectedPGScore) > 0.01 {
		t.Errorf("postgres-db score: expected %v, got %v", expectedPGScore, pgdb.Score)
	}
}

func TestGetBusinessImpact_RiskLevels(t *testing.T) {
	tests := []struct {
		score    float64
		expected models.RiskLevel
	}{
		{0, models.RiskLevelLow},
		{24.9, models.RiskLevelLow},
		{25, models.RiskLevelMedium},
		{49.9, models.RiskLevelMedium},
		{50, models.RiskLevelHigh},
		{69.9, models.RiskLevelHigh},
		{70, models.RiskLevelCritical},
		{100, models.RiskLevelCritical},
	}

	for _, tt := range tests {
		result := riskLevel(tt.score)
		if result != tt.expected {
			t.Errorf("riskLevel(%v): expected %v, got %v", tt.score, tt.expected, result)
		}
	}
}

func TestGetCatalog_FullDataset(t *testing.T) {
	ctx := context.Background()
	database, apiBackend := setupTestEnv(t)

	p := processor.New(database)
	spans := loadTestSpans(t)

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	catalog, err := apiBackend.GetCatalog(ctx)
	if err != nil {
		t.Fatalf("GetCatalog failed: %v", err)
	}

	if len(catalog.AppItems) != 13 {
		t.Errorf("expected 13 app items, got %d", len(catalog.AppItems))
	}

	// Verify internet has no components
	if len(catalog.AppItems["internet"].Components) != 0 {
		t.Errorf("expected 0 components for internet, got %d", len(catalog.AppItems["internet"].Components))
	}

	// Verify mysupermarket-service has components
	mss := catalog.AppItems["mysupermarket-service"]
	if len(mss.Components) == 0 {
		t.Error("expected components for mysupermarket-service")
	}

	// Verify kafka has queue components
	kafka := catalog.AppItems["kafka"]
	for _, comp := range kafka.Components {
		if comp.ComponentType != models.ComponentTypeQueue {
			t.Errorf("expected QUEUE component in kafka, got %v", comp.ComponentType)
		}
	}
}

func TestGetCatalog_EmptyDB(t *testing.T) {
	ctx := context.Background()
	_, apiBackend := setupTestEnv(t)

	catalog, err := apiBackend.GetCatalog(ctx)
	if err != nil {
		t.Fatalf("GetCatalog failed: %v", err)
	}
	if len(catalog.AppItems) != 0 {
		t.Errorf("expected 0 app items, got %d", len(catalog.AppItems))
	}
}

func TestGetConnections_EmptyDB(t *testing.T) {
	ctx := context.Background()
	_, apiBackend := setupTestEnv(t)

	connections, err := apiBackend.GetConnections(ctx)
	if err != nil {
		t.Fatalf("GetConnections failed: %v", err)
	}
	if len(connections) != 0 {
		t.Errorf("expected 0 connections, got %d", len(connections))
	}
}

func TestGetBusinessImpact_EmptyDB(t *testing.T) {
	ctx := context.Background()
	_, apiBackend := setupTestEnv(t)

	impact, err := apiBackend.GetBusinessImpact(ctx)
	if err != nil {
		t.Fatalf("GetBusinessImpact failed: %v", err)
	}
	if len(impact.BusinessImpact) != 0 {
		t.Errorf("expected 0 impacts, got %d", len(impact.BusinessImpact))
	}
}

func TestGetConnections_WithQueueAndQueryComponents(t *testing.T) {
	ctx := context.Background()
	database, apiBackend := setupTestEnv(t)

	p := processor.New(database)
	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			"ebpf.span.type":     "MESSAGE",
			"ebpf.source":        "my-service",
			"ebpf.destination":   "kafka",
			"ebpf.queue.topic":   "orders-topic",
			"ebpf.queue.payload": `{"order_id": "order-101"}`,
		}),
		makeSpan("span-2", map[string]string{
			"ebpf.span.type":       "QUERY",
			"ebpf.source":          "my-service",
			"ebpf.destination":     "postgres-db",
			"ebpf.db.query":        "SELECT * FROM users WHERE id = $1",
			"ebpf.db.query.values": `["user-1"]`,
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	connections, err := apiBackend.GetConnections(ctx)
	if err != nil {
		t.Fatalf("GetConnections failed: %v", err)
	}

	for _, conn := range connections {
		if conn.Source == "my-service" && conn.Destination == "kafka" {
			if len(conn.Components) != 1 {
				t.Fatalf("expected 1 component for kafka connection, got %d", len(conn.Components))
			}
			if conn.Components[0].ComponentType != models.ComponentTypeQueue {
				t.Errorf("expected QUEUE, got %v", conn.Components[0].ComponentType)
			}
			if conn.Components[0].Topic != "orders-topic" {
				t.Errorf("expected topic orders-topic, got %v", conn.Components[0].Topic)
			}
		}
		if conn.Source == "my-service" && conn.Destination == "postgres-db" {
			if len(conn.Components) != 1 {
				t.Fatalf("expected 1 component for postgres connection, got %d", len(conn.Components))
			}
			if conn.Components[0].ComponentType != models.ComponentTypeQuery {
				t.Errorf("expected QUERY, got %v", conn.Components[0].ComponentType)
			}
			if conn.Components[0].Query != "SELECT * FROM users WHERE id = $1" {
				t.Errorf("expected query, got %v", conn.Components[0].Query)
			}
		}
	}
}

func TestGetCatalog_AllComponentTypes(t *testing.T) {
	ctx := context.Background()
	database, apiBackend := setupTestEnv(t)

	p := processor.New(database)
	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			"ebpf.span.type":   "NETWORK",
			"ebpf.source":      "service-a",
			"ebpf.destination": "service-b",
			"ebpf.http.path":   "/api/endpoint",
		}),
		makeSpan("span-2", map[string]string{
			"ebpf.span.type":   "MESSAGE",
			"ebpf.source":      "service-a",
			"ebpf.destination": "rabbitmq",
			"ebpf.queue.topic": "events-topic",
		}),
		makeSpan("span-3", map[string]string{
			"ebpf.span.type":   "QUERY",
			"ebpf.source":      "service-a",
			"ebpf.destination": "mysql-db",
			"ebpf.db.query":    "SELECT 1",
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	catalog, err := apiBackend.GetCatalog(ctx)
	if err != nil {
		t.Fatalf("GetCatalog failed: %v", err)
	}

	// Verify endpoint component
	sb := catalog.AppItems["service-b"]
	if len(sb.Components) != 1 || sb.Components[0].ComponentType != models.ComponentTypeEndpoint {
		t.Errorf("expected ENDPOINT component for service-b")
	}
	if sb.Components[0].Path != "/api/endpoint" {
		t.Errorf("expected path /api/endpoint, got %v", sb.Components[0].Path)
	}

	// Verify queue component
	rmq := catalog.AppItems["rabbitmq"]
	if len(rmq.Components) != 1 || rmq.Components[0].ComponentType != models.ComponentTypeQueue {
		t.Errorf("expected QUEUE component for rabbitmq")
	}
	if rmq.Components[0].Topic != "events-topic" {
		t.Errorf("expected topic events-topic, got %v", rmq.Components[0].Topic)
	}

	// Verify query component
	mydb := catalog.AppItems["mysql-db"]
	if len(mydb.Components) != 1 || mydb.Components[0].ComponentType != models.ComponentTypeQuery {
		t.Errorf("expected QUERY component for mysql-db")
	}
	if mydb.Components[0].Query != "SELECT 1" {
		t.Errorf("expected query SELECT 1, got %v", mydb.Components[0].Query)
	}
}

func TestGetCatalog_NoPIIsOnComponent(t *testing.T) {
	ctx := context.Background()
	database, apiBackend := setupTestEnv(t)

	p := processor.New(database)
	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			"ebpf.span.type":   "NETWORK",
			"ebpf.source":      "service-a",
			"ebpf.destination": "service-b",
			"ebpf.http.path":   "/health",
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	catalog, err := apiBackend.GetCatalog(ctx)
	if err != nil {
		t.Fatalf("GetCatalog failed: %v", err)
	}

	sb := catalog.AppItems["service-b"]
	if len(sb.Components) != 1 {
		t.Fatalf("expected 1 component, got %d", len(sb.Components))
	}
	// PIIs should be an empty slice, not nil
	if sb.Components[0].PIIs == nil {
		t.Error("expected non-nil empty PIIs slice")
	}
	if len(sb.Components[0].PIIs) != 0 {
		t.Errorf("expected 0 PIIs, got %d", len(sb.Components[0].PIIs))
	}
}

func TestGetBusinessImpact_NoMetricsForAppItem(t *testing.T) {
	ctx := context.Background()
	database, apiBackend := setupTestEnv(t)

	// Directly insert an app item without processing any spans for metrics
	database.Insert(ctx, models.TableAppItems, map[string]any{
		models.FieldName: "orphan-service",
		models.FieldType: string(models.AppItemTypeService),
	})

	impact, err := apiBackend.GetBusinessImpact(ctx)
	if err != nil {
		t.Fatalf("GetBusinessImpact failed: %v", err)
	}

	orphan := impact.BusinessImpact["orphan-service"]
	if orphan.Score != 0 {
		t.Errorf("expected score 0 for orphan service, got %v", orphan.Score)
	}
	if orphan.RiskLevel != models.RiskLevelLow {
		t.Errorf("expected LOW risk for orphan service, got %v", orphan.RiskLevel)
	}
	if orphan.Breakdown.PIIScore != 0 {
		t.Errorf("expected PII score 0, got %v", orphan.Breakdown.PIIScore)
	}
	if orphan.Breakdown.TrafficScore != 0 {
		t.Errorf("expected traffic score 0, got %v", orphan.Breakdown.TrafficScore)
	}
	if orphan.Breakdown.ExposureScore != 0 {
		t.Errorf("expected exposure score 0, got %v", orphan.Breakdown.ExposureScore)
	}
}

func TestGetBusinessImpact_HighPIIScore(t *testing.T) {
	ctx := context.Background()
	database, apiBackend := setupTestEnv(t)

	p := processor.New(database)
	// Span with all 4 PII types: pii_score = min(100, 4*15) = 60
	spans := []models.RawSpan{
		makeSpan("span-1", map[string]string{
			"ebpf.span.type":     "NETWORK",
			"ebpf.source":        "internet",
			"ebpf.destination":   "sensitive-service",
			"ebpf.http.path":     "/submit",
			"ebpf.http.req_body": `{"email": "a@b.com", "phone": "+1-555-000-0000", "credit_card": {"number": "4532015112830366"}, "password": "secret"}`,
		}),
	}

	if err := p.Process(ctx, spans); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	impact, err := apiBackend.GetBusinessImpact(ctx)
	if err != nil {
		t.Fatalf("GetBusinessImpact failed: %v", err)
	}

	ss := impact.BusinessImpact["sensitive-service"]
	if ss.Breakdown.PIIScore != 60 {
		t.Errorf("expected PII score 60, got %v", ss.Breakdown.PIIScore)
	}
	if ss.Breakdown.ExposureScore != 100 {
		t.Errorf("expected exposure score 100, got %v", ss.Breakdown.ExposureScore)
	}
	// score = 60*0.4 + traffic*0.3 + 100*0.3 = 24 + traffic + 30
	if ss.RiskLevel != models.RiskLevelHigh && ss.RiskLevel != models.RiskLevelCritical {
		t.Errorf("expected HIGH or CRITICAL risk, got %v", ss.RiskLevel)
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

func containsPII(piis []models.PIIType, expected models.PIIType) bool {
	for _, p := range piis {
		if p == expected {
			return true
		}
	}
	return false
}
