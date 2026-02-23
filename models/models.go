package models

import (
	"encoding/json"
	"time"
)

type RawSpan struct {
	Id         string            `json:"id"`
	Kind       string            `json:"kind"`
	Name       string            `json:"name"`
	StartAt    time.Time         `json:"start_at"`
	EndAt      time.Time         `json:"end_at"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

type RawSpansFile struct {
	Spans []RawSpan `json:"spans"`
}

// SpanType represents the eBPF span classification.
type SpanType string

const (
	SpanTypeNetwork SpanType = "NETWORK"
	SpanTypeMessage SpanType = "MESSAGE"
	SpanTypeQuery   SpanType = "QUERY"
)

// Span attribute keys.
const (
	AttrSpanType     = "ebpf.span.type"
	AttrSource       = "ebpf.source"
	AttrDestination  = "ebpf.destination"
	AttrHTTPPath     = "ebpf.http.path"
	AttrHTTPReqBody  = "ebpf.http.req_body"
	AttrHTTPRespBody = "ebpf.http.resp_body"
	AttrQueueTopic   = "ebpf.queue.topic"
	AttrQueuePayload = "ebpf.queue.payload"
	AttrDBQuery      = "ebpf.db.query"
	AttrDBQueryVals  = "ebpf.db.query.values"
)

// Table names.
const (
	TableAppItems             = "app_items"
	TableComponents           = "components"
	TableConnections          = "connections"
	TableConnectionComponents = "connection_components"
	TableSpanMetrics          = "span_metrics"
)

// Field names shared across processor and API.
const (
	FieldName          = "name"
	FieldType          = "type"
	FieldID            = "id"
	FieldAppItemName   = "app_item_name"
	FieldComponentType = "component_type"
	FieldPath          = "path"
	FieldTopic         = "topic"
	FieldQuery         = "query"
	FieldPIIs          = "piis"
	FieldSource        = "source"
	FieldDestination   = "destination"
	FieldConnectionID  = "connection_id"
	FieldSpanCount     = "span_count"
	FieldIsExposed     = "is_exposed"
)

// AppItemType represents the type of an app item in the catalog.
type AppItemType string

const (
	AppItemTypeService  AppItemType = "SERVICE"
	AppItemTypeDatabase AppItemType = "DATABASE"
	AppItemTypeQueue    AppItemType = "QUEUE"
	AppItemTypeInternet AppItemType = "INTERNET"
)

// PIIType represents a type of personally identifiable information.
type PIIType string

const (
	PIITypeEmail      PIIType = "EMAIL"
	PIITypePhone      PIIType = "PHONE"
	PIITypeCreditCard PIIType = "CREDIT_CARD"
	PIITypePassword   PIIType = "PASSWORD"
)

// ComponentType represents the type of a component.
type ComponentType string

const (
	ComponentTypeEndpoint ComponentType = "ENDPOINT"
	ComponentTypeQueue    ComponentType = "QUEUE"
	ComponentTypeQuery    ComponentType = "QUERY"
)

// RiskLevel represents the risk classification of a business impact score.
type RiskLevel string

const (
	RiskLevelLow      RiskLevel = "LOW"
	RiskLevelMedium   RiskLevel = "MEDIUM"
	RiskLevelHigh     RiskLevel = "HIGH"
	RiskLevelCritical RiskLevel = "CRITICAL"
)

// CatalogResponse is the response for GetCatalog.
type CatalogResponse struct {
	AppItems map[string]CatalogAppItem `json:"app_items"`
}

// CatalogAppItem represents a single app item in the catalog.
type CatalogAppItem struct {
	Name       string             `json:"name"`
	Type       AppItemType        `json:"type"`
	Components []CatalogComponent `json:"components"`
}

// CatalogComponent represents a component belonging to an app item.
type CatalogComponent struct {
	ComponentType ComponentType `json:"component_type"`
	Path          string        `json:"path,omitempty"`
	Topic         string        `json:"topic,omitempty"`
	Query         string        `json:"query,omitempty"`
	PIIs          []PIIType     `json:"piis"`
}

// ConnectionEntry represents a connection between two app items.
type ConnectionEntry struct {
	Source      string                `json:"source"`
	Destination string                `json:"destination"`
	Components  []ConnectionComponent `json:"components"`
}

// ConnectionComponent represents a component accessed via a connection.
type ConnectionComponent struct {
	ComponentType ComponentType `json:"component_type"`
	Path          string        `json:"path,omitempty"`
	Topic         string        `json:"topic,omitempty"`
	Query         string        `json:"query,omitempty"`
}

// BusinessImpactResponse is the response for GetBusinessImpact.
type BusinessImpactResponse struct {
	BusinessImpact map[string]AppItemImpact `json:"business_impact"`
}

// AppItemImpact represents the business impact score for an app item.
type AppItemImpact struct {
	Name      string          `json:"name"`
	Score     float64         `json:"score"`
	Breakdown ImpactBreakdown `json:"breakdown"`
	RiskLevel RiskLevel       `json:"risk_level"`
}

// ImpactBreakdown contains the sub-scores of a business impact calculation.
type ImpactBreakdown struct {
	PIIScore      float64 `json:"pii_score"`
	TrafficScore  float64 `json:"traffic_score"`
	ExposureScore float64 `json:"exposure_score"`
}

// ParsePIIs decodes a JSON-encoded PII array string into a typed slice.
func ParsePIIs(piisJSON string) []PIIType {
	if piisJSON == "" || piisJSON == "[]" {
		return nil
	}
	var piis []PIIType
	if err := json.Unmarshal([]byte(piisJSON), &piis); err != nil {
		return nil
	}
	return piis
}

// EncodePIIs encodes a slice of PIIType into a JSON string.
func EncodePIIs(piis []PIIType) string {
	if len(piis) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(piis)
	return string(b)
}
