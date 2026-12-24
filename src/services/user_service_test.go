package services

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateUserInput(t *testing.T) {
	tests := []struct {
		name     string
		userName string
		email    string
		password string
		wantErr  []string
	}{
		{"válido", "Ana", "ana@example.com", "senha12345", nil},
		{"nome vazio", "", "ana@example.com", "senha12345", []string{"name"}},
		{"nome longo", strings.Repeat("a", 101), "ana@example.com", "senha12345", []string{"name"}},
		{"email sem arroba", "Ana", "ana.example.com", "senha12345", []string{"email"}},
		{"email com nome de exibição", "Ana", "Ana <ana@example.com>", "senha12345", []string{"email"}},
		{"email vazio", "Ana", "", "senha12345", []string{"email"}},
		{"senha curta", "Ana", "ana@example.com", "1234567", []string{"password"}},
		{"senha de 8 caracteres", "Ana", "ana@example.com", "12345678", nil},
		{"senha acima de 72 bytes", "Ana", "ana@example.com", strings.Repeat("a", 73), []string{"password"}},
		{"senha de 72 bytes", "Ana", "ana@example.com", strings.Repeat("a", 72), nil},
		{"todos inválidos", "", "x", "curta", []string{"name", "email", "password"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateUserInput(tt.userName, tt.email, tt.password)
			if len(tt.wantErr) == 0 {
				if err != nil {
					t.Fatalf("erro inesperado: %v", err)
				}
				return
			}
			var vErr *ValidationError
			if !errors.As(err, &vErr) {
				t.Fatalf("esperado ValidationError, veio %v", err)
			}
			got := make([]string, 0, len(vErr.Fields))
			for _, f := range vErr.Fields {
				got = append(got, f.Field)
			}
			if strings.Join(got, ",") != strings.Join(tt.wantErr, ",") {
				t.Fatalf("campos com erro = %v, esperado %v", got, tt.wantErr)
			}
		})
	}
}
