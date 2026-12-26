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

type CategoryController struct {
	service *services.CategoryService
}

func NewCategoryController(service *services.CategoryService) *CategoryController {
	return &CategoryController{service: service}
}

func (cc *CategoryController) GetCategory(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	categories, err := cc.service.GetCategory(ctx, userID, c.Query("name"), c.Query("type"))
	if err != nil {
		slog.Error("List categories failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error to list categories"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    categories,
	})
}

func (cc *CategoryController) CreateCategory(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var category models.Category
	if err := c.ShouldBindJSON(&category); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid input binding",
			"message": err.Error(),
		})
		return
	}
	category.UserID = userID

	res, err := cc.service.CreateCategory(ctx, category)
	if err != nil {
		writeCategoryError(c, err, "Failed to create category")
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "ok",
		"data":    res,
	})
}

func (cc *CategoryController) UpdateCategory(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid category id"})
		return
	}

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var input models.Category
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid input binding",
			"message": err.Error(),
		})
		return
	}

	res, err := cc.service.UpdateCategory(ctx, userID, id, input)
	if err != nil {
		writeCategoryError(c, err, "Error to update category")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
		"data":    res,
	})
}

func (cc *CategoryController) DeleteCategory(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid category id"})
		return
	}

	userID, ok := middlewares.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	if err := cc.service.DeleteCategory(ctx, userID, id); err != nil {
		writeCategoryError(c, err, "Error to delete category")
		return
	}

	c.Status(http.StatusNoContent)
}

// writeCategoryError mapeia erros do service para HTTP. Erros internos são logados aqui, uma vez.
func writeCategoryError(c *gin.Context, err error, message string) {
	var validationErr *services.ValidationError
	switch {
	case errors.As(err, &validationErr):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":  "Validation failed",
			"fields": validationErr.Fields,
		})
	case errors.Is(err, services.ErrCategoryNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "Category not found"})
	default:
		slog.Error(message, "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": message})
	}
}
