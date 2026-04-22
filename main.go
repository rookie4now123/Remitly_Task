package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
)

// setupRouter extracts the routing logic so we can call it from our tests
func setupRouter() *gin.Engine {
	if os.Getenv("GIN_MODE") == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.Default()

	r.POST("/stocks", SetBankState)
	r.GET("/stocks", GetBankState)

	r.POST("/wallets/:wallet_id/stocks/:stock_name", TradeStock)
	r.GET("/wallets/:wallet_id", GetWallet)
	r.GET("/wallets/:wallet_id/stocks/:stock_name", GetWalletStock)

	r.GET("/log", GetLog)

	r.GET("/", func(c *gin.Context) {
		c.String(http.StatusOK, "Stock Market API is running")
	})

	r.POST("/chaos", func(c *gin.Context) {
		log.Println("Chaos monkey triggered! Killing instance...")
		c.String(http.StatusOK, "Dying...")
		go func() {
			time.Sleep(100 * time.Millisecond)
			os.Exit(1)
		}()
	})

	return r
}

func main() {
	InitDB()
	defer DB.Close()

	r := setupRouter()

	port := getEnv("APP_PORT", "8080")
	log.Printf("Starting server on port %s...", port)

	if err := r.Run(":" + port); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
