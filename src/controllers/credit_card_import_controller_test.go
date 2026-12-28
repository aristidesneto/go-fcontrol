package controllers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/services"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var (
	importTestUser     = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	importTestCard     = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	importTestCategory = uuid.MustParse("00000000-0000-0000-0000-000000000003")
)

const importTestCSV = "purchase_date;description;installment;total_installments;amount;purchase_total_amount;purchase_reference\n2026-10-10;Loja;2;3;10,00;30,00;2026-12\n"

type importTestService struct {
	calls                      int
	userID, cardID, categoryID uuid.UUID
	month, csv                 string
	dryRun, hasDeadline        bool
	result                     models.CreditCardImportResult
	err                        error
}

func (s *importTestService) ImportCreditCardCSV(ctx context.Context, userID, cardID, categoryID uuid.UUID, month string, csv io.Reader, dryRun bool) (models.CreditCardImportResult, error) {
	s.calls++
	s.userID, s.cardID, s.categoryID = userID, cardID, categoryID
	s.month, s.dryRun = month, dryRun
	deadline, ok := ctx.Deadline()
	s.hasDeadline = ok && time.Until(deadline) > 0 && time.Until(deadline) <= 10*time.Second
	data, err := io.ReadAll(csv)
	if err != nil {
		return models.CreditCardImportResult{}, err
	}
	s.csv = string(data)
	return s.result, s.err
}

func importTestRouter(service *importTestService, authenticated bool) *gin.Engine {
	router := gin.New()
	router.POST("/credit-card/:id/import", func(c *gin.Context) {
		if authenticated {
			c.Set("user_id", importTestUser)
		}
		c.Next()
	}, NewCreditCardImportController(service).ImportCSV)
	return router
}

func importTestForm(t *testing.T, fields map[string]string, file *string) ([]byte, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if file != nil {
		part, err := writer.CreateFormFile("file", "invoice.csv")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, *file); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes(), writer.FormDataContentType()
}

func importTestFields() map[string]string {
	return map[string]string{"category_id": importTestCategory.String(), "invoice_month": "2026-12"}
}

func TestCreditCardImportPreviewAndConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		dryRunField string
		wantDryRun  bool
		wantStatus  int
	}{
		{name: "prévia por padrão", wantDryRun: true, wantStatus: http.StatusOK},
		{name: "confirmação", dryRunField: "false", wantStatus: http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := importTestFields()
			fields["user_id"] = "00000000-0000-0000-0000-000000000099"
			if tc.dryRunField != "" {
				fields["dry_run"] = tc.dryRunField
			}
			body, contentType := importTestForm(t, fields, new(importTestCSV))
			svc := &importTestService{result: models.CreditCardImportResult{
				DryRun:       tc.wantDryRun,
				Transactions: []models.Transaction{{Description: "Compra importada", AmountCents: 3000}},
			}}
			req := httptest.NewRequest(http.MethodPost, "/credit-card/"+importTestCard.String()+"/import", bytes.NewReader(body))
			req.Header.Set("Content-Type", contentType)
			response := httptest.NewRecorder()
			importTestRouter(svc, true).ServeHTTP(response, req)

			if response.Code != tc.wantStatus {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			var got struct {
				Data models.CreditCardImportResult `json:"data"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Data.DryRun != tc.wantDryRun || len(got.Data.Transactions) != 1 || got.Data.Transactions[0].Description != "Compra importada" || got.Data.Transactions[0].AmountCents != 3000 {
				t.Fatalf("resposta inesperada: %+v", got.Data)
			}
			if svc.calls != 1 || svc.userID != importTestUser || svc.cardID != importTestCard || svc.categoryID != importTestCategory || svc.month != "2026-12" || svc.csv != importTestCSV || svc.dryRun != tc.wantDryRun || !svc.hasDeadline {
				t.Fatalf("serviço chamado com argumentos inesperados: %+v", svc)
			}
		})
	}
}

func TestCreditCardImportRejectsInvalidRequests(t *testing.T) {
	for _, tc := range []struct {
		name          string
		modify        func(map[string]string)
		file          *string
		card          string
		authenticated bool
		wantStatus    int
	}{
		{name: "arquivo ausente", authenticated: true, wantStatus: http.StatusBadRequest},
		{name: "categoria ausente", file: new(importTestCSV), authenticated: true, modify: func(m map[string]string) { delete(m, "category_id") }, wantStatus: http.StatusBadRequest},
		{name: "categoria inválida", file: new(importTestCSV), authenticated: true, modify: func(m map[string]string) { m["category_id"] = "inválido" }, wantStatus: http.StatusBadRequest},
		{name: "mês ausente", file: new(importTestCSV), authenticated: true, modify: func(m map[string]string) { delete(m, "invoice_month") }, wantStatus: http.StatusBadRequest},
		{name: "dry_run inválido", file: new(importTestCSV), authenticated: true, modify: func(m map[string]string) { m["dry_run"] = "0" }, wantStatus: http.StatusBadRequest},
		{name: "cartão inválido", file: new(importTestCSV), authenticated: true, card: "inválido", wantStatus: http.StatusBadRequest},
		{name: "sem autenticação", file: new(importTestCSV), wantStatus: http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := importTestFields()
			if tc.modify != nil {
				tc.modify(fields)
			}
			body, contentType := importTestForm(t, fields, tc.file)
			card := tc.card
			if card == "" {
				card = importTestCard.String()
			}
			req := httptest.NewRequest(http.MethodPost, "/credit-card/"+card+"/import", bytes.NewReader(body))
			req.Header.Set("Content-Type", contentType)
			response := httptest.NewRecorder()
			svc := &importTestService{}
			importTestRouter(svc, tc.authenticated).ServeHTTP(response, req)
			if response.Code != tc.wantStatus || svc.calls != 0 {
				t.Fatalf("status = %d, chamadas = %d, body = %s", response.Code, svc.calls, response.Body.String())
			}
		})
	}
}

func TestCreditCardImportRejectsOversizedBody(t *testing.T) {
	for _, tc := range []struct {
		name          string
		oversizedFile bool
	}{
		{name: "arquivo", oversizedFile: true},
		{name: "dados após boundary"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := importTestCSV
			if tc.oversizedFile {
				file = strings.Repeat("a", maxCreditCardImportBodyBytes)
			}
			body, contentType := importTestForm(t, importTestFields(), &file)
			if !tc.oversizedFile {
				body = append(body, bytes.Repeat([]byte("a"), maxCreditCardImportBodyBytes)...)
			}
			req := httptest.NewRequest(http.MethodPost, "/credit-card/"+importTestCard.String()+"/import", bytes.NewReader(body))
			req.ContentLength = -1
			req.Header.Set("Content-Type", contentType)
			response := httptest.NewRecorder()
			svc := &importTestService{}
			importTestRouter(svc, true).ServeHTTP(response, req)
			if response.Code != http.StatusBadRequest || svc.calls != 0 {
				t.Fatalf("status = %d, chamadas = %d, body = %s", response.Code, svc.calls, response.Body.String())
			}
		})
	}
}

func TestCreditCardImportMapsServiceErrors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		status   int
		contains string
	}{
		{name: "validação", err: fmt.Errorf("detalhe: %w", &services.ValidationError{Fields: []services.FieldError{{Field: "invoice_month", Message: "inválido"}}}), status: http.StatusUnprocessableEntity, contains: "invoice_month"},
		{name: "cartão não encontrado", err: fmt.Errorf("detalhe: %w", services.ErrCreditCardNotFound), status: http.StatusNotFound, contains: "Cartão não encontrado"},
		{name: "erro interno", err: errors.New("segredo do banco"), status: http.StatusInternalServerError, contains: "Erro interno"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, contentType := importTestForm(t, importTestFields(), new(importTestCSV))
			req := httptest.NewRequest(http.MethodPost, "/credit-card/"+importTestCard.String()+"/import", bytes.NewReader(body))
			req.Header.Set("Content-Type", contentType)
			response := httptest.NewRecorder()
			svc := &importTestService{err: tc.err}
			importTestRouter(svc, true).ServeHTTP(response, req)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.contains) || strings.Contains(response.Body.String(), "segredo do banco") {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
		})
	}
}
