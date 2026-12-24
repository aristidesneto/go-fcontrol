package controllers

import (
	"context"
	"errors"
	"go-fcontrol-api/src/middlewares"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/services"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

type TransactionController struct {
	service services.TransactionService
}

func NewTransactionController() *TransactionController {
	return &TransactionController{
		service: *services.NewTransactionService(),
	}
}

// GetTransaction aceita os filtros opcionais na query string: user_id, category_id, type,
// month (YYYY-MM) e name. Sem type retorna despesas; sem month retorna o mês atual.
func (cc *TransactionController) GetTransaction(c *gin.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	filter := services.TransactionFilter{
		UserID:     userID.Hex(),
		CategoryID: c.Query("category_id"),
		Type:       c.Query("type"),
		Month:      c.Query("month"),
		Name:       c.Query("name"),
	}

	transactions, err := cc.service.GetTransactions(ctx, filter)
	if err != nil {
		transactionError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    transactions,
	})
}

func (cc *TransactionController) GetTransactionByID(c *gin.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	transaction, err := cc.service.GetTransactionByID(ctx, userID, c.Param("id"))
	if err != nil {
		transactionError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    transaction,
	})
}

func (cc *TransactionController) CreateTransaction(c *gin.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var input models.Transaction
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid JSON payload",
			"details": err.Error(),
		})
		return
	}
	input.UserId = userID

	res, err := cc.service.CreateTransaction(ctx, input)
	if err != nil {
		transactionError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "Transaction created successfully",
		"data":    res,
	})
}

func (cc *TransactionController) UpdateTransaction(c *gin.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var input models.Transaction
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid JSON payload",
			"details": err.Error(),
		})
		return
	}

	res, err := cc.service.UpdateTransaction(ctx, userID, c.Param("id"), input)
	if err != nil {
		transactionError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Transaction updated successfully",
		"data":    res,
	})
}

func (cc *TransactionController) DeleteTransaction(c *gin.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	if err := cc.service.DeleteTransaction(ctx, userID, c.Param("id")); err != nil {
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
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrTransactionNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Transaction operation failed",
			"message": err.Error(),
		})
	}
}
