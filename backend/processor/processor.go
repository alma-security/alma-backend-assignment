package processor

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/alma/assignment/db"
	"github.com/alma/assignment/models"
)

type SpanProcessor struct {
	db *db.DB
}

func New(database *db.DB) *SpanProcessor {
	return &SpanProcessor{db: database}
}

// componentInfo holds the extracted component metadata from a span.
type componentInfo struct {
	compType   models.ComponentType
	identifier string
	field      string // the DB field name: "path", "topic", or "query"
}

// Process processes raw spans, extracting app items, components, connections,
// PII data, and span metrics, storing them all in the database.
func (p *SpanProcessor) Process(ctx context.Context, rawSpans []models.RawSpan) error {
	for _, span := range rawSpans {
		if err := p.processSpan(ctx, span); err != nil {
			return fmt.Errorf("processing span %s: %w", span.Id, err)
		}
	}
	return nil
}

func (p *SpanProcessor) processSpan(ctx context.Context, span models.RawSpan) error {
	attrs := span.Attributes

	spanType := models.SpanType(attrs[models.AttrSpanType])
	source := attrs[models.AttrSource]
	destination := attrs[models.AttrDestination]

	if source == "" || destination == "" {
		return nil
	}

	srcType := determineSourceType(source)
	dstType := determineDestinationType(spanType)

	if err := p.upsertAppItem(ctx, source, srcType); err != nil {
		return fmt.Errorf("upserting source app item: %w", err)
	}
	if err := p.upsertAppItem(ctx, destination, dstType); err != nil {
		return fmt.Errorf("upserting destination app item: %w", err)
	}

	comp := extractComponent(spanType, attrs)
	if comp.identifier == "" {
		return nil
	}
	componentID := fmt.Sprintf("%s:%s", destination, comp.identifier)

	piis := detectPIIs(
		attrs[models.AttrHTTPReqBody],
		attrs[models.AttrHTTPRespBody],
		attrs[models.AttrQueuePayload],
		attrs[models.AttrDBQueryVals],
	)

	if err := p.upsertComponent(ctx, componentID, destination, comp, piis); err != nil {
		return fmt.Errorf("upserting component: %w", err)
	}

	connectionID := fmt.Sprintf("%s:%s", source, destination)
	if err := p.upsertConnection(ctx, connectionID, source, destination); err != nil {
		return fmt.Errorf("upserting connection: %w", err)
	}

	if err := p.upsertConnectionComponent(ctx, connectionID, comp); err != nil {
		return fmt.Errorf("upserting connection component: %w", err)
	}

	if err := p.updateSpanMetrics(ctx, destination, source == "internet"); err != nil {
		return fmt.Errorf("updating span metrics: %w", err)
	}

	return nil
}

func determineSourceType(source string) models.AppItemType {
	if source == "internet" {
		return models.AppItemTypeInternet
	}
	return models.AppItemTypeService
}

func determineDestinationType(spanType models.SpanType) models.AppItemType {
	switch spanType {
	case models.SpanTypeQuery:
		return models.AppItemTypeDatabase
	case models.SpanTypeMessage:
		return models.AppItemTypeQueue
	default:
		return models.AppItemTypeService
	}
}

func extractComponent(spanType models.SpanType, attrs map[string]string) componentInfo {
	switch spanType {
	case models.SpanTypeNetwork:
		return componentInfo{models.ComponentTypeEndpoint, attrs[models.AttrHTTPPath], models.FieldPath}
	case models.SpanTypeMessage:
		return componentInfo{models.ComponentTypeQueue, attrs[models.AttrQueueTopic], models.FieldTopic}
	case models.SpanTypeQuery:
		return componentInfo{models.ComponentTypeQuery, attrs[models.AttrDBQuery], models.FieldQuery}
	default:
		return componentInfo{}
	}
}

func (p *SpanProcessor) upsertAppItem(ctx context.Context, name string, appItemType models.AppItemType) error {
	return p.db.InsertOnConflict(ctx, models.TableAppItems, db.Record{
		models.FieldName: name,
		models.FieldType: string(appItemType),
	}, db.ConflictOptions{Action: db.ConflictDoNothing})
}

// piiUnionMergeFunc merges two JSON-encoded PII arrays by taking their union.
var piiUnionMergeFunc = func(existing, newVal any) any {
	var existingPIIs, newPIIs []string

	if existStr, ok := existing.(string); ok && existStr != "" {
		json.Unmarshal([]byte(existStr), &existingPIIs)
	}
	if newStr, ok := newVal.(string); ok && newStr != "" {
		json.Unmarshal([]byte(newStr), &newPIIs)
	}

	seen := make(map[string]bool)
	for _, p := range existingPIIs {
		seen[p] = true
	}
	for _, p := range newPIIs {
		if !seen[p] {
			existingPIIs = append(existingPIIs, p)
			seen[p] = true
		}
	}

	result, _ := json.Marshal(existingPIIs)
	return string(result)
}

func (p *SpanProcessor) upsertComponent(ctx context.Context, componentID, appItemName string, comp componentInfo, piis []models.PIIType) error {
	record := db.Record{
		models.FieldID:            componentID,
		models.FieldAppItemName:   appItemName,
		models.FieldComponentType: string(comp.compType),
		models.FieldPath:          "",
		models.FieldTopic:         "",
		models.FieldQuery:         "",
		models.FieldPIIs:          models.EncodePIIs(piis),
	}
	record[comp.field] = comp.identifier

	return p.db.InsertOnConflict(ctx, models.TableComponents, record, db.ConflictOptions{
		Action:       db.ConflictDoUpdate,
		UpdateFields: []string{models.FieldPIIs},
		MergeFuncs: map[string]db.MergeFunc{
			models.FieldPIIs: piiUnionMergeFunc,
		},
	})
}

func (p *SpanProcessor) upsertConnection(ctx context.Context, connectionID, source, destination string) error {
	return p.db.InsertOnConflict(ctx, models.TableConnections, db.Record{
		models.FieldID:          connectionID,
		models.FieldSource:      source,
		models.FieldDestination: destination,
	}, db.ConflictOptions{Action: db.ConflictDoNothing})
}

func (p *SpanProcessor) upsertConnectionComponent(ctx context.Context, connectionID string, comp componentInfo) error {
	ccID := fmt.Sprintf("%s:%s:%s", connectionID, string(comp.compType), comp.identifier)

	record := db.Record{
		models.FieldID:            ccID,
		models.FieldConnectionID:  connectionID,
		models.FieldComponentType: string(comp.compType),
		models.FieldPath:          "",
		models.FieldTopic:         "",
		models.FieldQuery:         "",
	}
	record[comp.field] = comp.identifier

	return p.db.InsertOnConflict(ctx, models.TableConnectionComponents, record, db.ConflictOptions{
		Action: db.ConflictDoNothing,
	})
}

func (p *SpanProcessor) updateSpanMetrics(ctx context.Context, destination string, isFromInternet bool) error {
	return p.db.InsertOnConflict(ctx, models.TableSpanMetrics, db.Record{
		models.FieldAppItemName: destination,
		models.FieldSpanCount:   1,
		models.FieldIsExposed:   isFromInternet,
	}, db.ConflictOptions{
		Action:       db.ConflictDoUpdate,
		UpdateFields: []string{models.FieldSpanCount, models.FieldIsExposed},
		MergeFuncs: map[string]db.MergeFunc{
			models.FieldSpanCount: func(existing, newVal any) any {
				existingCount, _ := existing.(int)
				newCount, _ := newVal.(int)
				return existingCount + newCount
			},
			models.FieldIsExposed: func(existing, newVal any) any {
				existingBool, _ := existing.(bool)
				newBool, _ := newVal.(bool)
				return existingBool || newBool
			},
		},
	})
}
