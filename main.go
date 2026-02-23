package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/alma/assignment/backend/api"
	"github.com/alma/assignment/backend/processor"
	"github.com/alma/assignment/db"
	"github.com/alma/assignment/ebpf_agent"
	"github.com/alma/assignment/models"
)

var database *db.DB

func main() {
	ctx := context.Background()

	createDBSchema()

	ebpfAgent := ebpf_agent.NewEBPFAgent("data/ebpf_spans.json")
	spans, err := ebpfAgent.GetSpans()
	if err != nil {
		fmt.Printf("Error loading spans: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Loaded %d spans\n", len(spans))

	p := processor.New(database)

	if err := p.Process(ctx, spans); err != nil {
		fmt.Printf("Error processing spans: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Processed spans successfully")

	apiBackend := api.New(database)

	catalog, err := apiBackend.GetCatalog(ctx)
	if err != nil {
		fmt.Printf("Error getting catalog: %v\n", err)
		os.Exit(1)
	}
	catalogJSON, _ := json.MarshalIndent(catalog, "", "  ")
	fmt.Println("\n=== Catalog ===")
	fmt.Println(string(catalogJSON))

	connections, err := apiBackend.GetConnections(ctx)
	if err != nil {
		fmt.Printf("Error getting connections: %v\n", err)
		os.Exit(1)
	}
	connectionsJSON, _ := json.MarshalIndent(connections, "", "  ")
	fmt.Println("\n=== Connections ===")
	fmt.Println(string(connectionsJSON))

	impact, err := apiBackend.GetBusinessImpact(ctx)
	if err != nil {
		fmt.Printf("Error getting business impact: %v\n", err)
		os.Exit(1)
	}
	impactJSON, _ := json.MarshalIndent(impact, "", "  ")
	fmt.Println("\n=== Business Impact ===")
	fmt.Println(string(impactJSON))
}

func createDBSchema() {
	ctx := context.Background()
	database = db.New()

	tables := []db.TableSchema{
		{
			Name: models.TableAppItems,
			Fields: []db.Field{
				{Name: models.FieldName, Type: db.FieldTypeString},
				{Name: models.FieldType, Type: db.FieldTypeString},
			},
			PrimaryKey: models.FieldName,
		},
		{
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
		},
		{
			Name: models.TableConnections,
			Fields: []db.Field{
				{Name: models.FieldID, Type: db.FieldTypeString},
				{Name: models.FieldSource, Type: db.FieldTypeString},
				{Name: models.FieldDestination, Type: db.FieldTypeString},
			},
			PrimaryKey: models.FieldID,
			Indexes:    []string{models.FieldSource, models.FieldDestination},
		},
		{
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
		},
		{
			Name: models.TableSpanMetrics,
			Fields: []db.Field{
				{Name: models.FieldAppItemName, Type: db.FieldTypeString},
				{Name: models.FieldSpanCount, Type: db.FieldTypeInt},
				{Name: models.FieldIsExposed, Type: db.FieldTypeBool},
			},
			PrimaryKey: models.FieldAppItemName,
		},
	}

	for _, schema := range tables {
		if err := database.CreateTable(ctx, schema); err != nil {
			fmt.Printf("Error creating table %s: %v\n", schema.Name, err)
			os.Exit(1)
		}
	}
}
