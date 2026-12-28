package controllers

import (
	"context"
	"errors"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/services"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const maxCreditCardImportBodyBytes = 1 << 20

type creditCardImporter interface {
	ImportCreditCardCSV(ctx context.Context, userID, cardID, categoryID uuid.UUID, invoiceMonth string, csvData io.Reader, dryRun bool) (models.CreditCardImportResult, error)
}

type CreditCardImportController struct {
	service creditCardImporter
}

func NewCreditCardImportController(service creditCardImporter) *CreditCardImportController {
	return &CreditCardImportController{service: service}
}

// ImportCSV apresenta uma prévia ou confirma a importação de uma fatura.
func (cc *CreditCardImportController) ImportCSV(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	userID, cardID, ok := creditCardParams(c)
	if !ok {
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxCreditCardImportBodyBytes)
	if err := c.Request.ParseMultipartForm(maxCreditCardImportBodyBytes); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Formulário multipart inválido ou maior que 1 MiB"})
		return
	}
	defer func() {
		if err := c.Request.MultipartForm.RemoveAll(); err != nil {
			slog.Error("Falha ao remover arquivos temporários da importação", "error", err)
		}
	}()

	// O parser pode terminar no último boundary antes de consumir todo o corpo.
	if _, err := io.Copy(io.Discard, c.Request.Body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Formulário multipart inválido ou maior que 1 MiB"})
		return
	}

	form := c.Request.MultipartForm
	categories, months, files := form.Value["category_id"], form.Value["invoice_month"], form.File["file"]
	if len(categories) != 1 || len(months) != 1 || months[0] == "" || len(files) != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Informe file, category_id e invoice_month"})
		return
	}
	categoryID, err := uuid.Parse(categories[0])
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "category_id inválido"})
		return
	}

	dryRun := true
	if values, exists := form.Value["dry_run"]; exists {
		if len(values) != 1 || (values[0] != "true" && values[0] != "false") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dry_run deve ser true ou false"})
			return
		}
		dryRun = values[0] == "true"
	}

	file, err := files[0].Open()
	if err != nil {
		slog.Error("Falha ao abrir arquivo de importação", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro interno do servidor"})
		return
	}
	defer func() {
		if err := file.Close(); err != nil {
			slog.Error("Falha ao fechar arquivo de importação", "error", err)
		}
	}()

	result, err := cc.service.ImportCreditCardCSV(ctx, userID, cardID, categoryID, months[0], file, dryRun)
	if err != nil {
		var validationErr *services.ValidationError
		switch {
		case errors.As(err, &validationErr):
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Validation failed", "fields": validationErr.Fields})
		case errors.Is(err, services.ErrCreditCardNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "Cartão não encontrado"})
		default:
			slog.Error("Falha ao importar fatura", "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro interno do servidor"})
		}
		return
	}

	status := http.StatusOK
	if !dryRun {
		status = http.StatusCreated
	}
	c.JSON(status, gin.H{"message": "ok", "data": result})
}
