package db

import (
	"context"
	"fmt"
	"testing"
)

func TestExampleUsage(t *testing.T) {
	ctx := context.Background()
	database := New()

	database.CreateTable(ctx, TableSchema{
		Name: "users",
		Fields: []Field{
			{Name: "user_id", Type: FieldTypeString},
			{Name: "user_name", Type: FieldTypeString},
			{Name: "f_name", Type: FieldTypeString},
			{Name: "last_name", Type: FieldTypeString},
			{Name: "age", Type: FieldTypeInt},
			{Name: "email", Type: FieldTypeString},
		},
		PrimaryKey: "user_id",
		Indexes:    []string{"email", "user_name"},
	})

	database.CreateTable(ctx, TableSchema{
		Name: "profile_images",
		Fields: []Field{
			{Name: "image_id", Type: FieldTypeString},
			{Name: "user_id", Type: FieldTypeString},
			{Name: "url", Type: FieldTypeString},
			{Name: "is_primary", Type: FieldTypeBool},
		},
		PrimaryKey: "image_id",
		Indexes:    []string{"user_id"},
	})

	database.Insert(ctx, "users", Record{
		"user_id":   "u1",
		"user_name": "johndoe",
		"f_name":    "John",
		"last_name": "Doe",
		"age":       30,
		"email":     "john@example.com",
	})

	database.Insert(ctx, "users", Record{
		"user_id":   "u2",
		"user_name": "janedoe",
		"f_name":    "Jane",
		"last_name": "Doe",
		"age":       28,
		"email":     "jane@example.com",
	})

	database.Insert(ctx, "users", Record{
		"user_id":   "u3",
		"user_name": "bobsmith",
		"f_name":    "Bob",
		"last_name": "Smith",
		"age":       35,
		"email":     "bob@example.com",
	})

	database.Insert(ctx, "profile_images", Record{
		"image_id":   "img1",
		"user_id":    "u1",
		"url":        "https://cdn.example.com/john-avatar.jpg",
		"is_primary": true,
	})

	database.Insert(ctx, "profile_images", Record{
		"image_id":   "img2",
		"user_id":    "u1",
		"url":        "https://cdn.example.com/john-cover.jpg",
		"is_primary": false,
	})

	database.Insert(ctx, "profile_images", Record{
		"image_id":   "img3",
		"user_id":    "u2",
		"url":        "https://cdn.example.com/jane-avatar.jpg",
		"is_primary": true,
	})

	fmt.Println("=== GET single user by primary key ===")
	user, _ := database.Get(ctx, "users", "u1")
	fmt.Printf("User: %s %s (%s)\n", user["f_name"], user["last_name"], user["email"])

	fmt.Println("\n=== SELECT with WHERE filter ===")
	does, _ := database.Select(ctx, "users").
		Where("last_name", "Doe").
		Execute(ctx)
	fmt.Printf("Users with last_name='Doe': %d\n", len(does))
	for _, u := range does {
		fmt.Printf("  - %s %s\n", u["f_name"], u["last_name"])
	}

	fmt.Println("\n=== SELECT with LIMIT ===")
	limited, _ := database.Select(ctx, "users").
		Limit(2).
		Execute(ctx)
	fmt.Printf("First 2 users: %d\n", len(limited))

	fmt.Println("\n=== INNER JOIN users with profile_images ===")
	joined, _ := database.Join("users", "profile_images").
		On("user_id", "user_id").
		Execute(ctx)
	fmt.Printf("Users with images (inner join): %d records\n", len(joined))
	for _, r := range joined {
		fmt.Printf("  - %s: %s\n", r["users.user_name"], r["profile_images.url"])
	}

	fmt.Println("\n=== LEFT JOIN users with profile_images ===")
	leftJoined, _ := database.Join("users", "profile_images").
		On("user_id", "user_id").
		Type(LeftJoin).
		Execute(ctx)
	fmt.Printf("All users with optional images (left join): %d records\n", len(leftJoined))
	for _, r := range leftJoined {
		url := r["profile_images.url"]
		if url == nil {
			url = "(no image)"
		}
		fmt.Printf("  - %s: %v\n", r["users.user_name"], url)
	}

	fmt.Println("\n=== JOIN with WHERE filter ===")
	primaryImages, _ := database.Join("users", "profile_images").
		On("user_id", "user_id").
		Where("profile_images.is_primary", true).
		Execute(ctx)
	fmt.Printf("Users with primary images: %d records\n", len(primaryImages))
	for _, r := range primaryImages {
		fmt.Printf("  - %s: %s\n", r["users.user_name"], r["profile_images.url"])
	}

	fmt.Println("\n=== UPSERT (update existing) ===")
	database.Upsert(ctx, "users", Record{
		"user_id": "u1",
		"age":     31,
	})
	updated, _ := database.Get(ctx, "users", "u1")
	fmt.Printf("Updated age for John: %v\n", updated["age"])

	fmt.Println("\n=== COUNT ===")
	count, _ := database.Count(ctx, "users")
	fmt.Printf("Total users: %d\n", count)

	fmt.Println("\n=== DELETE ===")
	database.Delete(ctx, "users", "u3")
	countAfter, _ := database.Count(ctx, "users")
	fmt.Printf("Users after delete: %d\n", countAfter)

	fmt.Println("\n=== INSERT BATCH ===")
	batchUsers := []Record{
		{"user_id": "u10", "user_name": "alice", "f_name": "Alice", "last_name": "Wonder", "age": 29, "email": "alice@example.com"},
		{"user_id": "u11", "user_name": "charlie", "f_name": "Charlie", "last_name": "Brown", "age": 32, "email": "charlie@example.com"},
		{"user_id": "u12", "user_name": "diana", "f_name": "Diana", "last_name": "Prince", "age": 27, "email": "diana@example.com"},
	}
	err := database.InsertBatch(ctx, "users", batchUsers)
	if err != nil {
		fmt.Printf("InsertBatch failed: %v\n", err)
	} else {
		countAfterBatch, _ := database.Count(ctx, "users")
		fmt.Printf("Users after batch insert: %d\n", countAfterBatch)
	}

	fmt.Println("\n=== UPSERT BATCH ===")
	upsertRecords := []Record{
		{"user_id": "u10", "age": 30},                  // Update existing - only update age
		{"user_id": "u11", "email": "charlie_new@example.com"}, // Update existing - only update email
		{"user_id": "u20", "user_name": "newuser", "f_name": "New", "last_name": "User", "age": 25, "email": "new@example.com"}, // Insert new
	}
	err = database.UpsertBatch(ctx, "users", upsertRecords)
	if err != nil {
		fmt.Printf("UpsertBatch failed: %v\n", err)
	} else {
		countAfterUpsert, _ := database.Count(ctx, "users")
		fmt.Printf("Users after batch upsert: %d\n", countAfterUpsert)
		// Verify partial update preserved other fields
		alice, _ := database.Get(ctx, "users", "u10")
		fmt.Printf("Alice's updated age: %v, preserved name: %s\n", alice["age"], alice["f_name"])
	}
}
