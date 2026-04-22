package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DB is a global pointer to the connection pool
var DB *pgxpool.Pool

// InitDB connects to the database and ensures tables exist
func InitDB() {
	// Build connection string from environment variables (or defaults)
	dbUser := getEnv("DB_USER", "postgres")
	dbPass := getEnv("DB_PASSWORD", "password")
	dbHost := getEnv("DB_HOST", "localhost")
	dbPort := getEnv("DB_PORT", "5433")
	dbName := getEnv("DB_NAME", "stock_market")

	dsn := fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable", dbUser, dbPass, dbHost, dbPort, dbName)
	var err error
	DB, err = pgxpool.New(context.Background(), dsn)
	if err != nil {
		log.Fatalf("Unable to connect to database: %v\n", err)
	}

	// Ping the DB to ensure connection is valid
	if err = DB.Ping(context.Background()); err != nil {
		log.Fatalf("Unable to ping database: %v\n", err)
	}

	createTables()
	log.Println("Database initialized successfully.")
}

func createTables() {
	queries := []string{
		// 1. Bank Stocks Table
		`CREATE TABLE IF NOT EXISTS bank_stocks (
			name VARCHAR(255) PRIMARY KEY,
			quantity INT NOT NULL CHECK (quantity >= 0)
		);`,
		// 2. Wallet Stocks Table
		`CREATE TABLE IF NOT EXISTS wallet_stocks (
			wallet_id VARCHAR(255) NOT NULL,
			stock_name VARCHAR(255) NOT NULL,
			quantity INT NOT NULL CHECK (quantity >= 0),
			PRIMARY KEY (wallet_id, stock_name)
		);`,
		// 3. Audit Log Table
		`CREATE TABLE IF NOT EXISTS audit_log (
			id SERIAL PRIMARY KEY,
			type VARCHAR(10) NOT NULL,
			wallet_id VARCHAR(255) NOT NULL,
			stock_name VARCHAR(255) NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		);`,
	}

	for _, query := range queries {
		_, err := DB.Exec(context.Background(), query)
		if err != nil {
			log.Fatalf("Failed to execute query: %s\nError: %v", query, err)
		}
	}
}

// getEnv reads an environment variable or returns a fallback value
func getEnv(key, fallback string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return fallback
}
