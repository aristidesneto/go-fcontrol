package controllers

import (
	"context"
	"errors"
	"go-fcontrol-api/src/middlewares"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/services"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

type TransactionController struct {
	service *services.TransactionService
}

func NewTransactionController(service *services.TransactionService) *TransactionController {
	return &TransactionController{service: service}
}

// GetTransaction aceita os filtros opcionais na query string: category_id, type,
// month (YYYY-MM) e name. Sem type retorna despesas; sem month retorna o mês atual.
func (tc *TransactionController) GetTransaction(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	transactions, err := tc.service.GetTransactions(ctx, services.TransactionFilter{
		UserID:     userID,
		CategoryID: c.Query("category_id"),
		Type:       c.Query("type"),
		Month:      c.Query("month"),
		Name:       c.Query("name"),
	})
	if err != nil {
		transactionError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    transactions,
	})
}

func (tc *TransactionController) GetTransactionByID(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	transaction, err := tc.service.GetTransactionByID(ctx, userID, c.Param("id"))
	if err != nil {
		transactionError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    transaction,
	})
}

func (tc *TransactionController) CreateTransaction(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var input models.TransactionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	transaction, err := tc.service.CreateTransaction(ctx, userID, input)
	if err != nil {
		transactionError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"message": "Transaction created",
		"data":    transaction,
	})
}

func (tc *TransactionController) UpdateTransaction(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var input models.TransactionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	transaction, err := tc.service.UpdateTransaction(ctx, userID, c.Param("id"), input)
	if err != nil {
		transactionError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "Transaction updated",
		"data":    transaction,
	})
}

func (tc *TransactionController) DeleteTransaction(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	scope := services.DeleteScope(c.DefaultQuery("scope", string(services.DeleteOne)))
	if err := tc.service.DeleteTransaction(ctx, userID, c.Param("id"), scope); err != nil {
		transactionError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// transactionError mapeia erros do serviço para status HTTP.
func transactionError(c *gin.Context, err error) {
	var validationErr *services.ValidationError
	switch {
	case errors.As(err, &validationErr):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":  "Validation failed",
			"fields": validationErr.Fields,
		})
	case errors.Is(err, services.ErrInvalidID):
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid transaction id"})
	case errors.Is(err, services.ErrTransactionNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "Transaction not found"})
	default:
		slog.Error("Transaction request failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal server error"})
	}
}
