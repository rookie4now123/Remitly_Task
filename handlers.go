package main

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

type TradeRequest struct {
	Type string `json:"type"` // "buy" or "sell"
}

type StockItem struct {
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
}

type BankStateRequest struct {
	Stocks []StockItem `json:"stocks"`
}

func SetBankState(c *gin.Context) {
	var req BankStateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	ctx := context.Background()
	tx, err := DB.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start transaction"})
		return
	}
	defer tx.Rollback(ctx)

	// Keep track of the stock names we are setting
	var stockNames []string

	for _, stock := range req.Stocks {
		stockNames = append(stockNames, stock.Name)
		// UPSERT: If stock exists, update it. If not, insert it.
		_, err = tx.Exec(ctx, `
			INSERT INTO bank_stocks (name, quantity) 
			VALUES ($1, $2)
			ON CONFLICT (name) 
			DO UPDATE SET quantity = $2`, stock.Name, stock.Quantity)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update stock"})
			return
		}
	}

	// Delete any stock that was NOT in the request to ensure strict "Set" behavior
	if len(stockNames) > 0 {
		_, err = tx.Exec(ctx, "DELETE FROM bank_stocks WHERE name != ALL($1)", stockNames)
	} else {
		// If they passed an empty array {"stocks": []}, clear the bank
		_, err = tx.Exec(ctx, "DELETE FROM bank_stocks")
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to clean up old bank state"})
		return
	}

	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to commit transaction"})
		return
	}

	c.Status(http.StatusOK)
}

func GetBankState(c *gin.Context) {
	ctx := context.Background()
	rows, err := DB.Query(ctx, "SELECT name, quantity FROM bank_stocks")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch bank stocks"})
		return
	}
	defer rows.Close()

	var stocks []StockItem
	for rows.Next() {
		var s StockItem
		if err := rows.Scan(&s.Name, &s.Quantity); err != nil {
			continue
		}
		stocks = append(stocks, s)
	}

	// If stocks is nil, return empty array instead of null
	if stocks == nil {
		stocks = []StockItem{}
	}

	c.JSON(http.StatusOK, gin.H{"stocks": stocks})
}

func TradeStock(c *gin.Context) {
	walletID := c.Param("wallet_id")
	stockName := c.Param("stock_name")

	var req TradeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	if req.Type != "buy" && req.Type != "sell" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Type must be 'buy' or 'sell'"})
		return
	}

	ctx := context.Background()
	tx, err := DB.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start transaction"})
		return
	}
	defer tx.Rollback(ctx)

	// Lock the bank row inside the transaction so existence and quantity checks
	// cannot race with concurrent bank-state updates.
	var bankQuantity int
	err = tx.QueryRow(ctx, "SELECT quantity FROM bank_stocks WHERE name = $1 FOR UPDATE", stockName).Scan(&bankQuantity)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.Status(http.StatusNotFound)
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	if req.Type == "buy" {
		if bankQuantity < 1 {
			c.Status(http.StatusBadRequest)
			return
		}

		cmd, err := tx.Exec(ctx, "UPDATE bank_stocks SET quantity = quantity - 1 WHERE name = $1", stockName)
		if err != nil || cmd.RowsAffected() == 0 {
			c.Status(http.StatusBadRequest) // 400 if no stock in bank
			return
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO wallet_stocks (wallet_id, stock_name, quantity) 
			VALUES ($1, $2, 1) 
			ON CONFLICT (wallet_id, stock_name) 
			DO UPDATE SET quantity = wallet_stocks.quantity + 1`,
			walletID, stockName)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update wallet"})
			return
		}
	} else {
		// If the stock was delisted from the bank, selling should fail with 404.
		// The locked query above already guarantees the bank row exists here.

		// --- SELL LOGIC ---
		// Deduct 1 from wallet
		cmd, err := tx.Exec(ctx, "UPDATE wallet_stocks SET quantity = quantity - 1 WHERE wallet_id = $1 AND stock_name = $2 AND quantity >= 1", walletID, stockName)
		if err != nil || cmd.RowsAffected() == 0 {
			c.Status(http.StatusBadRequest) // 400 if no stock in wallet
			return
		}

		// Add 1 to bank
		_, err = tx.Exec(ctx, "UPDATE bank_stocks SET quantity = quantity + 1 WHERE name = $1", stockName)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update bank"})
			return
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (type, wallet_id, stock_name) 
		VALUES ($1, $2, $3)`, req.Type, walletID, stockName)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to write audit log"})
		return
	}

	// 4. Commit Transaction
	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to commit transaction"})
		return
	}

	c.Status(http.StatusOK)
}

type LogItem struct {
	Type      string `json:"type"`
	WalletID  string `json:"wallet_id"`
	StockName string `json:"stock_name"`
}

type WalletResponse struct {
	ID     string      `json:"id"`
	Stocks []StockItem `json:"stocks"`
}

func GetWallet(c *gin.Context) {
	walletID := c.Param("wallet_id")
	ctx := context.Background()

	rows, err := DB.Query(ctx, "SELECT stock_name, quantity FROM wallet_stocks WHERE wallet_id = $1 AND quantity > 0", walletID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch wallet"})
		return
	}
	defer rows.Close()

	var stocks []StockItem
	for rows.Next() {
		var s StockItem
		if err := rows.Scan(&s.Name, &s.Quantity); err != nil {
			continue
		}
		stocks = append(stocks, s)
	}

	if stocks == nil {
		stocks = []StockItem{}
	}

	c.JSON(http.StatusOK, WalletResponse{
		ID:     walletID,
		Stocks: stocks,
	})
}

func GetWalletStock(c *gin.Context) {
	walletID := c.Param("wallet_id")
	stockName := c.Param("stock_name")
	ctx := context.Background()

	var quantity int
	err := DB.QueryRow(ctx, "SELECT quantity FROM wallet_stocks WHERE wallet_id = $1 AND stock_name = $2", walletID, stockName).Scan(&quantity)

	if err != nil {
		if err == pgx.ErrNoRows {
			// If wallet doesn't own the stock, it effectively has 0
			c.JSON(http.StatusOK, 0)
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	c.JSON(http.StatusOK, quantity)
}

func GetLog(c *gin.Context) {
	ctx := context.Background()

	rows, err := DB.Query(ctx, "SELECT type, wallet_id, stock_name FROM audit_log ORDER BY id ASC")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch log"})
		return
	}
	defer rows.Close()

	var logs []LogItem
	for rows.Next() {
		var l LogItem
		if err := rows.Scan(&l.Type, &l.WalletID, &l.StockName); err != nil {
			continue
		}
		logs = append(logs, l)
	}

	if logs == nil {
		logs = []LogItem{}
	}

	c.JSON(http.StatusOK, gin.H{"log": logs})
}
