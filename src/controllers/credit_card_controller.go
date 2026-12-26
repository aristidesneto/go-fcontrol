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
