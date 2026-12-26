package models

import (
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// removeAccents decompõe o texto (NFD) e descarta as marcas diacríticas (Mn).
var removeAccents = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

// User é o registro persistido. PasswordHash nunca sai pela API.
type User struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

// UserInput é o payload de cadastro. Campos gerados pelo servidor não entram aqui.
type UserInput struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// UserResponse é o usuário exposto pela API, sem dados sensíveis.
type UserResponse struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	Initials string    `json:"initials"`
}

// Initials devolve até duas letras maiúsculas do nome, sem acentos: a primeira letra do primeiro
// e do último nome; se o nome tiver uma palavra só, as duas primeiras letras dela.
func Initials(name string) string {
	plain, _, err := transform.String(removeAccents, name)
	if err != nil {
		plain = name
	}
	words := strings.Fields(plain)
	switch len(words) {
	case 0:
		return ""
	case 1:
		runes := []rune(words[0])
		if len(runes) > 2 {
			runes = runes[:2]
		}
		return strings.ToUpper(string(runes))
	default:
		first := []rune(words[0])[0]
		last := []rune(words[len(words)-1])[0]
		return strings.ToUpper(string(first) + string(last))
	}
}
