package controllers

import (
	"context"
	"errors"
	"go-fcontrol-api/src/middlewares"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/services"
	"log/slog"
	"net/http"
	"strconv"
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

// maxRefundBodyBytes limita o corpo do POST de estorno.
const maxRefundBodyBytes = 4096

// RefundTransaction registra um estorno da despesa do path. O estorno é um lançamento próprio, com categoria,
// cartão e forma de pagamento herdados da compra.
func (tc *TransactionController) RefundTransaction(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRefundBodyBytes)
	var input models.RefundInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	refund, err := tc.service.RefundTransaction(ctx, userID, c.Param("id"), input)
	if err != nil {
		transactionError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"message": "Refund created",
		"data":    refund,
	})
}

// maxInstallmentPaymentBodyBytes limita o corpo do PATCH de pagamento de parcela.
const maxInstallmentPaymentBodyBytes = 1024

// SetInstallmentPaid marca (paid_date) ou desmarca (paid_date nulo) o pagamento de uma parcela.
func (tc *TransactionController) SetInstallmentPaid(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	number, err := strconv.Atoi(c.Param("number"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid installment number"})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxInstallmentPaymentBodyBytes)
	var input models.InstallmentPaymentInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	transaction, err := tc.service.SetInstallmentPaid(ctx, userID, c.Param("id"), number, input.PaidDate)
	if err != nil {
		transactionError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "Installment updated",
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
	case errors.Is(err, services.ErrInstallmentNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "Installment not found"})
	case errors.Is(err, services.ErrTransactionNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "Transaction not found"})
	case errors.Is(err, services.ErrTransactionInUse):
		c.JSON(http.StatusConflict, gin.H{"error": "Transaction has refunds and cannot be deleted"})
	default:
		slog.Error("Transaction request failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal server error"})
	}
}
