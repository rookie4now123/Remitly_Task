package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
)

var router *gin.Engine

func TestMain(m *testing.M) {
	// Set test environment variables (Using 5432 to match your Windows Docker setup)
	os.Setenv("DB_PORT", "5433")
	os.Setenv("GIN_MODE", "release")

	// Initialize DB and Router
	InitDB()
	router = setupRouter()

	// Run all tests
	code := m.Run()

	// Clean up
	DB.Close()
	os.Exit(code)
}

// Helper function to clear database between tests
func clearDatabase() {
	ctx := context.Background()
	DB.Exec(ctx, "TRUNCATE TABLE bank_stocks, wallet_stocks, audit_log CASCADE")
}

func TestSetAndGetBankState(t *testing.T) {
	clearDatabase()

	// 1. Set Bank State
	body := []byte(`{"stocks": [{"name":"AAPL", "quantity":100}]}`)
	req, _ := http.NewRequest("POST", "/stocks", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK, got %d", w.Code)
	}

	// 2. Get Bank State
	req, _ = http.NewRequest("GET", "/stocks", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK, got %d", w.Code)
	}

	var response struct {
		Stocks []StockItem `json:"stocks"`
	}
	json.Unmarshal(w.Body.Bytes(), &response)

	if len(response.Stocks) != 1 || response.Stocks[0].Name != "AAPL" || response.Stocks[0].Quantity != 100 {
		t.Fatalf("Bank state mismatch. Got: %+v", response.Stocks)
	}
}

func TestBuyStockSuccess(t *testing.T) {
	clearDatabase()

	// Inject stock into bank manually
	DB.Exec(context.Background(), "INSERT INTO bank_stocks (name, quantity) VALUES ('TSLA', 10)")

	body := []byte(`{"type": "buy"}`)
	req, _ := http.NewRequest("POST", "/wallets/Alice/stocks/TSLA", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for successful buy, got %d", w.Code)
	}
}

func TestBuyNonExistentStockReturns404(t *testing.T) {
	clearDatabase() // Bank is empty

	body := []byte(`{"type": "buy"}`)
	req, _ := http.NewRequest("POST", "/wallets/Bob/stocks/GHOST", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// Requirement: If the stock doesn't exist this should return 404
	if w.Code != http.StatusNotFound {
		t.Fatalf("Expected 404 Not Found, got %d", w.Code)
	}
}

func TestBuyEmptyStockReturns400(t *testing.T) {
	clearDatabase()
	DB.Exec(context.Background(), "INSERT INTO bank_stocks (name, quantity) VALUES ('TSLA', 0)")

	body := []byte(`{"type": "buy"}`)
	req, _ := http.NewRequest("POST", "/wallets/Bob/stocks/TSLA", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// Requirement: If there is no stock in the bank buy should fail with 400
	if w.Code != http.StatusBadRequest {
		t.Fatalf("Expected 400 Bad Request, got %d", w.Code)
	}
}

func TestSellWithoutStockReturns400(t *testing.T) {
	clearDatabase()
	DB.Exec(context.Background(), "INSERT INTO bank_stocks (name, quantity) VALUES ('TSLA', 10)")

	body := []byte(`{"type": "sell"}`)
	req, _ := http.NewRequest("POST", "/wallets/Bob/stocks/TSLA", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// Requirement: If there is no stock in the wallet sell should fail with 400
	if w.Code != http.StatusBadRequest {
		t.Fatalf("Expected 400 Bad Request, got %d", w.Code)
	}
}

func TestConcurrentBuysOnlyOneSucceeds(t *testing.T) {
	clearDatabase()
	DB.Exec(context.Background(), "INSERT INTO bank_stocks (name, quantity) VALUES ('TSLA', 1)")

	const buyers = 10

	var successCount int32
	var badRequestCount int32
	var notFoundCount int32
	var wg sync.WaitGroup

	for i := 0; i < buyers; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			body := []byte(`{"type": "buy"}`)
			req, _ := http.NewRequest("POST", "/wallets/Alice/stocks/TSLA", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")

			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			switch w.Code {
			case http.StatusOK:
				atomic.AddInt32(&successCount, 1)
			case http.StatusBadRequest:
				atomic.AddInt32(&badRequestCount, 1)
			case http.StatusNotFound:
				atomic.AddInt32(&notFoundCount, 1)
			default:
				t.Errorf("Unexpected status code: %d", w.Code)
			}
		}()
	}

	wg.Wait()

	if successCount != 1 {
		t.Fatalf("Expected exactly 1 successful buy, got %d", successCount)
	}

	if badRequestCount != buyers-1 {
		t.Fatalf("Expected %d failed buys with 400, got %d", buyers-1, badRequestCount)
	}

	if notFoundCount != 0 {
		t.Fatalf("Expected 0 failed buys with 404, got %d", notFoundCount)
	}

	var bankQty int
	err := DB.QueryRow(context.Background(), "SELECT quantity FROM bank_stocks WHERE name = 'TSLA'").Scan(&bankQty)
	if err != nil {
		t.Fatalf("Failed to read bank quantity: %v", err)
	}

	if bankQty != 0 {
		t.Fatalf("Expected bank quantity 0 after concurrent buys, got %d", bankQty)
	}

	var walletQty int
	err = DB.QueryRow(context.Background(), "SELECT quantity FROM wallet_stocks WHERE wallet_id = 'Alice' AND stock_name = 'TSLA'").Scan(&walletQty)
	if err != nil {
		t.Fatalf("Failed to read wallet quantity: %v", err)
	}

	if walletQty != 1 {
		t.Fatalf("Expected wallet quantity 1 after concurrent buys, got %d", walletQty)
	}
}
