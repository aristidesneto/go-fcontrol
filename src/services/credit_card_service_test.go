package services

import (
	"errors"
	"strings"
	"testing"

	"go-fcontrol-api/src/models"

	"github.com/google/uuid"
)

func withLastFour(in models.CreditCardInput, v *string) models.CreditCardInput {
	in.LastFour = v
	return in
}

func TestValidateCreditCardInput(t *testing.T) {
	userID := uuid.New()
	negative := int64(-1)
	zero := int64(0)
	fourDigits := "1234"
	threeDigits := "123"
	fiveDigits := "12345"
	withLetter := "12a4"

	valid := models.CreditCardInput{UserID: userID, Name: "Nubank", ClosingDay: 3, DueDay: 10}

	tests := []struct {
		name   string
		input  models.CreditCardInput
		fields []string
	}{
		{name: "válido", input: valid},
		{name: "limite zero é válido", input: withLimit(valid, &zero)},
		{name: "dia de fechamento mínimo e máximo", input: models.CreditCardInput{UserID: userID, Name: "X", ClosingDay: 1, DueDay: 31}},
		{name: "nome vazio", input: models.CreditCardInput{UserID: userID, ClosingDay: 3, DueDay: 10}, fields: []string{"name"}},
		{name: "nome com 61 caracteres", input: models.CreditCardInput{UserID: userID, Name: strings.Repeat("a", 61), ClosingDay: 3, DueDay: 10}, fields: []string{"name"}},
		{name: "fechamento zero", input: models.CreditCardInput{UserID: userID, Name: "X", ClosingDay: 0, DueDay: 10}, fields: []string{"closing_day"}},
		{name: "vencimento 32", input: models.CreditCardInput{UserID: userID, Name: "X", ClosingDay: 3, DueDay: 32}, fields: []string{"due_day"}},
		{name: "limite negativo", input: withLimit(valid, &negative), fields: []string{"limit_cents"}},
		{name: "últimos 4 dígitos válidos", input: withLastFour(valid, &fourDigits)},
		{name: "últimos 4 dígitos ausentes", input: valid},
		{name: "últimos 4 dígitos com 3 caracteres", input: withLastFour(valid, &threeDigits), fields: []string{"last_four"}},
		{name: "últimos 4 dígitos com 5 caracteres", input: withLastFour(valid, &fiveDigits), fields: []string{"last_four"}},
		{name: "últimos 4 dígitos com letra", input: withLastFour(valid, &withLetter), fields: []string{"last_four"}},
		{name: "sem usuário", input: models.CreditCardInput{Name: "X", ClosingDay: 3, DueDay: 10}, fields: []string{"user_id"}},
		{name: "todos os campos inválidos", input: models.CreditCardInput{}, fields: []string{"user_id", "name", "closing_day", "due_day"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCreditCardInput(tt.input)
			if len(tt.fields) == 0 {
				if err != nil {
					t.Fatalf("validateCreditCardInput() = %v, want nil", err)
				}
				return
			}

			var validationErr *ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("validateCreditCardInput() = %v, want ValidationError", err)
			}
			got := make([]string, 0, len(validationErr.Fields))
			for _, f := range validationErr.Fields {
				got = append(got, f.Field)
			}
			if strings.Join(got, ",") != strings.Join(tt.fields, ",") {
				t.Fatalf("fields = %v, want %v", got, tt.fields)
			}
		})
	}
}

func withLimit(in models.CreditCardInput, limit *int64) models.CreditCardInput {
	in.LimitCents = limit
	return in
}
