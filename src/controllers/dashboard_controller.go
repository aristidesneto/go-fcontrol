package controllers

import (
	"context"
	"errors"
	"go-fcontrol-api/src/middlewares"
	"go-fcontrol-api/src/services"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

type DashboardController struct {
	service *services.DashboardService
}

func NewDashboardController(service *services.DashboardService) *DashboardController {
	return &DashboardController{service: service}
}

// GetSummary aceita month (YYYY-MM, padrão: mês atual) e due_days (0 a 365, padrão: 7) na query string.
func (dc *DashboardController) GetSummary(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	summary, err := dc.service.GetSummary(ctx, services.DashboardFilter{
		UserID:  userID,
		Month:   c.Query("month"),
		DueDays: c.Query("due_days"),
	})
	if err != nil {
		dashboardError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    summary,
	})
}

// dashboardError mapeia erros do serviço do dashboard para status HTTP.
func dashboardError(c *gin.Context, err error) {
	var validationErr *services.ValidationError
	if errors.As(err, &validationErr) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":  "Validation failed",
			"fields": validationErr.Fields,
		})
		return
	}
	slog.Error("Dashboard request failed", "error", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal server error"})
}
