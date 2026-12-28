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
	"github.com/google/uuid"
)

type CreditCardController struct {
	service *services.CreditCardService
}

func NewCreditCardController(service *services.CreditCardService) *CreditCardController {
	return &CreditCardController{service: service}
}

// GetCreditCards lista os cartões do usuário autenticado.
func (cc *CreditCardController) GetCreditCards(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	cards, err := cc.service.ListCreditCards(ctx, userID)
	if err != nil {
		creditCardError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    cards,
	})
}

func (cc *CreditCardController) GetCreditCardByID(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, id, ok := creditCardParams(c)
	if !ok {
		return
	}

	card, err := cc.service.GetCreditCard(ctx, userID, id)
	if err != nil {
		creditCardError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    card,
	})
}

func (cc *CreditCardController) CreateCreditCard(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var input models.CreditCardInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid JSON payload",
			"details": err.Error(),
		})
		return
	}
	input.UserID = userID

	card, err := cc.service.CreateCreditCard(ctx, input)
	if err != nil {
		creditCardError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "Credit card created successfully",
		"data":    card,
	})
}

func (cc *CreditCardController) UpdateCreditCard(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, id, ok := creditCardParams(c)
	if !ok {
		return
	}

	var input models.CreditCardInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid JSON payload",
			"details": err.Error(),
		})
		return
	}

	card, err := cc.service.UpdateCreditCard(ctx, userID, id, input)
	if err != nil {
		creditCardError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Credit card updated successfully",
		"data":    card,
	})
}

// DeleteCreditCard remove o cartão do usuário autenticado.
func (cc *CreditCardController) DeleteCreditCard(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, id, ok := creditCardParams(c)
	if !ok {
		return
	}

	if err := cc.service.DeleteCreditCard(ctx, userID, id); err != nil {
		creditCardError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

// maxInvoicePaymentBodyBytes limita o body do PATCH de pagamento da fatura.
const maxInvoicePaymentBodyBytes = 1024

// GetCreditCardSummary devolve, por cartão, a fatura do mês (query month, padrão mês atual) e o limite usado.
func (cc *CreditCardController) GetCreditCardSummary(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	summaries, err := cc.service.GetCreditCardSummary(ctx, userID, c.Query("month"))
	if err != nil {
		creditCardError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    summaries,
	})
}

// GetCreditCardInvoice devolve o cabeçalho da fatura e uma página dos itens (query month, page, page_size).
func (cc *CreditCardController) GetCreditCardInvoice(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, id, ok := creditCardParams(c)
	if !ok {
		return
	}
	page, ok := queryInt(c, "page", 1)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid page or page_size"})
		return
	}
	pageSize, ok := queryInt(c, "page_size", 50)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid page or page_size"})
		return
	}

	invoice, err := cc.service.GetCreditCardInvoice(ctx, userID, id, c.Query("month"), page, pageSize)
	if err != nil {
		creditCardError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    invoice,
	})
}

// PayCreditCardInvoice marca ou desmarca o pagamento de todas as parcelas da fatura do mês (query month).
func (cc *CreditCardController) PayCreditCardInvoice(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, id, ok := creditCardParams(c)
	if !ok {
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxInvoicePaymentBodyBytes)
	var input models.InvoicePaymentInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	header, err := cc.service.PayCreditCardInvoice(ctx, userID, id, c.Query("month"), input.PaidDate)
	if err != nil {
		creditCardError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Invoice updated",
		"data":    header,
	})
}

// queryInt lê um inteiro opcional da query string. Retorna def quando ausente; ok=false quando não é inteiro.
func queryInt(c *gin.Context, key string, def int) (int, bool) {
	raw := c.Query(key)
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}
	return n, true
}

// creditCardParams lê o usuário do token e o id da rota. Responde 401 ou 400 e retorna ok=false quando inválidos.
func creditCardParams(c *gin.Context) (uuid.UUID, uuid.UUID, bool) {
	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return uuid.Nil, uuid.Nil, false
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid credit card id"})
		return uuid.Nil, uuid.Nil, false
	}
	return userID, id, true
}

// creditCardError mapeia erros do serviço para status HTTP.
func creditCardError(c *gin.Context, err error) {
	var validationErr *services.ValidationError
	switch {
	case errors.As(err, &validationErr):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":  "Validation failed",
			"fields": validationErr.Fields,
		})
	case errors.Is(err, services.ErrCreditCardNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrCreditCardInUse):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		slog.Error("Credit card request failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal server error"})
	}
}
