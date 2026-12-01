package config

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// SchemaChange represents a detected difference between struct and DB schema.
type SchemaChange struct {
	Table      string
	ChangeType string // "NEW TABLE", "NEW COLUMN", "TYPE CHANGED", "ORPHAN COLUMN"
	Detail     string
}

// SafeAutoMigrate compares current DB schema with the provided models,
// reports any detected changes, and prompts the user for confirmation
// before running AutoMigrate. If no changes are detected, it migrates silently.
func SafeAutoMigrate(db *gorm.DB, models ...interface{}) error {
	migrator := db.Migrator()
	var changes []SchemaChange

	for _, model := range models {
		// Parse model to get schema info
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return fmt.Errorf("failed to parse model: %w", err)
		}
		tableName := stmt.Schema.Table

		// Check if table exists at all
		if !migrator.HasTable(model) {
			changes = append(changes, SchemaChange{
				Table:      tableName,
				ChangeType: "NEW TABLE",
				Detail:     fmt.Sprintf("Table '%s' does not exist and will be created", tableName),
			})
			continue
		}

		// Get existing column types from DB
		existingColumns, err := migrator.ColumnTypes(model)
		if err != nil {
			log.Warnf("Could not fetch column types for '%s': %v", tableName, err)
			continue
		}

		// Build a map of existing column names -> type info
		existingColMap := make(map[string]string)
		for _, col := range existingColumns {
			dbTypeName := col.DatabaseTypeName()
			existingColMap[col.Name()] = strings.ToLower(dbTypeName)
		}

		// Check each field in the struct
		for _, field := range stmt.Schema.Fields {
			colName := field.DBName
			if colName == "" {
				continue
			}

			dbType, exists := existingColMap[colName]
			if !exists {
				changes = append(changes, SchemaChange{
					Table:      tableName,
					ChangeType: "NEW COLUMN",
					Detail:     fmt.Sprintf("Table '%s': column '%s' (Go type: %s) will be added", tableName, colName, field.FieldType.String()),
				})
				continue
			}

			// Compare the types
			expectedType := getExpectedDBType(field)
			if expectedType != "" && !isTypeCompatible(dbType, expectedType) {
				changes = append(changes, SchemaChange{
					Table:      tableName,
					ChangeType: "TYPE CHANGED",
					Detail:     fmt.Sprintf("Table '%s': column '%s' type differs (DB has: %s, Struct expects: %s)", tableName, colName, dbType, expectedType),
				})
			}
		}

		// Check for columns that exist in DB but not in struct (potential drift)
		for colName := range existingColMap {
			found := false
			for _, field := range stmt.Schema.Fields {
				if field.DBName == colName {
					found = true
					break
				}
			}
			if !found {
				changes = append(changes, SchemaChange{
					Table:      tableName,
					ChangeType: "ORPHAN COLUMN",
					Detail:     fmt.Sprintf("Table '%s': column '%s' exists in DB but not in struct (won't be dropped, but indicates drift)", tableName, colName),
				})
			}
		}
	}

	// No changes detected — migrate silently
	if len(changes) == 0 {
		log.Info("Schema is up to date. Running AutoMigrate...")
		return db.AutoMigrate(models...)
	}

	// Only brand-new tables: creating them is non-destructive, so skip the prompt
	onlyNewTables := true
	for _, change := range changes {
		if change.ChangeType != "NEW TABLE" {
			onlyNewTables = false
			break
		}
	}
	if onlyNewTables {
		log.Infof("Creating %d new table(s)...", len(changes))
		return db.AutoMigrate(models...)
	}

	// Changes detected — report and prompt
	fmt.Println()
	fmt.Println("┌──────────────────────────────────────────────────────────────────┐")
	fmt.Println("│              ⚠️  SCHEMA CHANGES DETECTED                         │")
	fmt.Println("├──────────────────────────────────────────────────────────────────┤")
	for i, change := range changes {
		fmt.Printf("│  %d. [%-14s] %s\n", i+1, change.ChangeType, change.Detail)
	}
	fmt.Println("├──────────────────────────────────────────────────────────────────┤")
	fmt.Println("│  AutoMigrate will apply these changes to the database.           │")
	fmt.Println("│  This may alter table structures and could affect existing data. │")
	fmt.Println("│  Note: AutoMigrate won't delete columns or reduce column sizes.  │")
	fmt.Println("└──────────────────────────────────────────────────────────────────┘")
	fmt.Println()

	// Check if auto-confirm is set via environment variable (useful for CI/CD)
	if os.Getenv("AUTO_MIGRATE_CONFIRM") == "yes" {
		log.Info("AUTO_MIGRATE_CONFIRM=yes, proceeding with migration...")
		return db.AutoMigrate(models...)
	}

	fmt.Print("Do you want to proceed with migration? (yes/no): ")
	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(strings.ToLower(input))

	if input == "yes" || input == "y" {
		log.Info("User confirmed. Running AutoMigrate...")
		return db.AutoMigrate(models...)
	}

	log.Warn("Migration cancelled by user. Application will continue without schema changes.")
	fmt.Println("⚠️  Migration skipped. The application may not work correctly if schema is out of sync.")
	return nil
}

// getExpectedDBType derives the expected DB type from GORM schema field metadata.
func getExpectedDBType(field *schema.Field) string {
	// If explicit type is set in gorm tag (e.g., gorm:"type:text")
	if t, ok := field.TagSettings["TYPE"]; ok {
		return strings.ToLower(t)
	}

	// Map based on DataType and Size
	switch field.DataType {
	case schema.String:
		if field.Size > 0 {
			return fmt.Sprintf("varchar(%d)", field.Size)
		}
		return "longtext"
	case schema.Int, schema.Uint:
		return "bigint"
	case schema.Bool:
		return "tinyint"
	case schema.Float:
		return "double"
	case schema.Time:
		return "datetime"
	}

	return ""
}

// isTypeCompatible checks if the DB type is compatible with the expected type.
func isTypeCompatible(dbType, expectedType string) bool {
	dbType = strings.ToLower(strings.TrimSpace(dbType))
	expectedType = strings.ToLower(strings.TrimSpace(expectedType))

	// Exact match
	if dbType == expectedType {
		return true
	}

	// Normalize: strip size/precision suffixes for base type comparison
	// e.g., "varchar(100)" -> "varchar", "bigint unsigned" -> "bigint"
	dbBase := extractBaseType(dbType)
	expectedBase := extractBaseType(expectedType)

	// If base types match, it's compatible (e.g., "varchar" vs "varchar(100)")
	// MySQL ColumnTypes often returns just "varchar" without the size
	if dbBase == expectedBase {
		return true
	}

	// Prefix match handles "bigint unsigned" vs "bigint"
	if strings.HasPrefix(dbType, expectedType) || strings.HasPrefix(expectedType, dbType) {
		return true
	}

	// Both are text variants (text, longtext, mediumtext, tinytext)
	if strings.Contains(dbType, "text") && strings.Contains(expectedType, "text") {
		return true
	}

	// Both are int variants (int, bigint, tinyint, smallint, mediumint)
	if strings.Contains(dbType, "int") && strings.Contains(expectedType, "int") {
		return true
	}

	// datetime/timestamp are interchangeable
	if (strings.Contains(dbType, "datetime") || strings.Contains(dbType, "timestamp")) &&
		(strings.Contains(expectedType, "datetime") || strings.Contains(expectedType, "timestamp")) {
		return true
	}

	// double/float/decimal are numeric
	if (strings.Contains(dbType, "double") || strings.Contains(dbType, "float") || strings.Contains(dbType, "decimal")) &&
		(strings.Contains(expectedType, "double") || strings.Contains(expectedType, "float") || strings.Contains(expectedType, "decimal")) {
		return true
	}

	return false
}

// extractBaseType strips size/precision info from a type string.
// "varchar(100)" -> "varchar", "bigint unsigned" -> "bigint", "int" -> "int"
func extractBaseType(t string) string {
	// Strip anything in parentheses: varchar(100) -> varchar
	if idx := strings.Index(t, "("); idx != -1 {
		t = t[:idx]
	}
	// Strip modifiers like "unsigned", "signed"
	if idx := strings.Index(t, " "); idx != -1 {
		t = t[:idx]
	}
	return strings.TrimSpace(t)
}
