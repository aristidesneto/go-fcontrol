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

type CreditCardController struct {
	service services.CreditCardService
}

func NewCreditCardController() *CreditCardController {
	return &CreditCardController{
		service: *services.NewCreditCardService(),
	}
}

// GetCreditCards lista os cartões do usuário informado em user_id (obrigatório).
func (cc *CreditCardController) GetCreditCards(c *gin.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	cards, err := cc.service.ListCreditCards(ctx, userID.Hex())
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	card, err := cc.service.GetCreditCard(ctx, userID.Hex(), c.Param("id"))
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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

	card, err := cc.service.UpdateCreditCard(ctx, c.Param("id"), input)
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	if err := cc.service.DeleteCreditCard(ctx, userID.Hex(), c.Param("id")); err != nil {
		creditCardError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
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
	case errors.Is(err, services.ErrInvalidID):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrCreditCardNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, services.ErrCreditCardInUse):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		slog.Error("Credit card request failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal server error"})
	}
}
