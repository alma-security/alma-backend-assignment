package api

import (
	"context"
	"fmt"
	"math"

	"github.com/alma/assignment/db"
	"github.com/alma/assignment/models"
)

type APIBackend struct {
	db *db.DB
}

func New(database *db.DB) *APIBackend {
	return &APIBackend{db: database}
}

// GetCatalog returns all discovered app items with their components and PII metadata.
func (a *APIBackend) GetCatalog(ctx context.Context) (*models.CatalogResponse, error) {
	appItems, err := a.db.All(ctx, models.TableAppItems)
	if err != nil {
		return nil, fmt.Errorf("fetching app items: %w", err)
	}

	result := &models.CatalogResponse{
		AppItems: make(map[string]models.CatalogAppItem),
	}

	for _, item := range appItems {
		name, _ := item[models.FieldName].(string)
		itemType, _ := item[models.FieldType].(string)

		comps, err := a.db.Select(ctx, models.TableComponents).
			Where(models.FieldAppItemName, name).Execute(ctx)
		if err != nil {
			return nil, fmt.Errorf("fetching components for %s: %w", name, err)
		}

		catalogItem := models.CatalogAppItem{
			Name:       name,
			Type:       models.AppItemType(itemType),
			Components: []models.CatalogComponent{},
		}

		for _, comp := range comps {
			catalogItem.Components = append(catalogItem.Components, buildCatalogComponent(comp))
		}

		result.AppItems[name] = catalogItem
	}

	return result, nil
}

func buildCatalogComponent(record db.Record) models.CatalogComponent {
	compType := models.ComponentType(record[models.FieldComponentType].(string))

	comp := models.CatalogComponent{
		ComponentType: compType,
		PIIs:          []models.PIIType{},
	}

	switch compType {
	case models.ComponentTypeEndpoint:
		comp.Path, _ = record[models.FieldPath].(string)
	case models.ComponentTypeQueue:
		comp.Topic, _ = record[models.FieldTopic].(string)
	case models.ComponentTypeQuery:
		comp.Query, _ = record[models.FieldQuery].(string)
	}

	if piisStr, ok := record[models.FieldPIIs].(string); ok {
		if parsed := models.ParsePIIs(piisStr); len(parsed) > 0 {
			comp.PIIs = parsed
		}
	}

	return comp
}

// GetConnections returns all app-item-to-app-item connections with their components.
func (a *APIBackend) GetConnections(ctx context.Context) ([]models.ConnectionEntry, error) {
	connections, err := a.db.All(ctx, models.TableConnections)
	if err != nil {
		return nil, fmt.Errorf("fetching connections: %w", err)
	}

	var result []models.ConnectionEntry

	for _, conn := range connections {
		connID, _ := conn[models.FieldID].(string)
		source, _ := conn[models.FieldSource].(string)
		destination, _ := conn[models.FieldDestination].(string)

		ccRecords, err := a.db.Select(ctx, models.TableConnectionComponents).
			Where(models.FieldConnectionID, connID).Execute(ctx)
		if err != nil {
			return nil, fmt.Errorf("fetching connection components for %s: %w", connID, err)
		}

		entry := models.ConnectionEntry{
			Source:      source,
			Destination: destination,
			Components:  []models.ConnectionComponent{},
		}

		for _, cc := range ccRecords {
			entry.Components = append(entry.Components, buildConnectionComponent(cc))
		}

		result = append(result, entry)
	}

	return result, nil
}

func buildConnectionComponent(record db.Record) models.ConnectionComponent {
	compType := models.ComponentType(record[models.FieldComponentType].(string))

	comp := models.ConnectionComponent{
		ComponentType: compType,
	}

	switch compType {
	case models.ComponentTypeEndpoint:
		comp.Path, _ = record[models.FieldPath].(string)
	case models.ComponentTypeQueue:
		comp.Topic, _ = record[models.FieldTopic].(string)
	case models.ComponentTypeQuery:
		comp.Query, _ = record[models.FieldQuery].(string)
	}

	return comp
}

// GetBusinessImpact calculates and returns the business impact score for each app item.
func (a *APIBackend) GetBusinessImpact(ctx context.Context) (*models.BusinessImpactResponse, error) {
	appItems, err := a.db.All(ctx, models.TableAppItems)
	if err != nil {
		return nil, fmt.Errorf("fetching app items: %w", err)
	}

	allMetrics, err := a.db.All(ctx, models.TableSpanMetrics)
	if err != nil {
		return nil, fmt.Errorf("fetching span metrics: %w", err)
	}
	totalSpanCount := 0
	for _, m := range allMetrics {
		count, _ := m[models.FieldSpanCount].(int)
		totalSpanCount += count
	}

	result := &models.BusinessImpactResponse{
		BusinessImpact: make(map[string]models.AppItemImpact),
	}

	for _, item := range appItems {
		name, _ := item[models.FieldName].(string)

		var spanCount int
		var isExposed bool
		if m, err := a.db.Get(ctx, models.TableSpanMetrics, name); err == nil {
			spanCount, _ = m[models.FieldSpanCount].(int)
			isExposed, _ = m[models.FieldIsExposed].(bool)
		}

		comps, err := a.db.Select(ctx, models.TableComponents).
			Where(models.FieldAppItemName, name).Execute(ctx)
		if err != nil {
			return nil, fmt.Errorf("fetching components for %s: %w", name, err)
		}

		uniquePIIs := make(map[models.PIIType]bool)
		for _, comp := range comps {
			if piisStr, ok := comp[models.FieldPIIs].(string); ok {
				for _, pii := range models.ParsePIIs(piisStr) {
					uniquePIIs[pii] = true
				}
			}
		}

		piiScore := math.Min(100, float64(len(uniquePIIs))*15)

		var trafficScore float64
		if totalSpanCount > 0 {
			trafficScore = (float64(spanCount) / float64(totalSpanCount)) * 100
		}

		var exposureScore float64
		if isExposed {
			exposureScore = 100
		}

		score := (piiScore * 0.4) + (trafficScore * 0.3) + (exposureScore * 0.3)

		result.BusinessImpact[name] = models.AppItemImpact{
			Name:  name,
			Score: score,
			Breakdown: models.ImpactBreakdown{
				PIIScore:      piiScore,
				TrafficScore:  trafficScore,
				ExposureScore: exposureScore,
			},
			RiskLevel: riskLevel(score),
		}
	}

	return result, nil
}

func riskLevel(score float64) models.RiskLevel {
	switch {
	case score >= 70:
		return models.RiskLevelCritical
	case score >= 50:
		return models.RiskLevelHigh
	case score >= 25:
		return models.RiskLevelMedium
	default:
		return models.RiskLevelLow
	}
}
