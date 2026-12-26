// Gera um hash bcrypt a partir da senha lida da entrada padrão, para uso em seeds.
// Uso: printf '%s' "$senha" | go run ./cmd/hashpassword
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// bcryptCost é o mesmo custo usado no cadastro de usuário (src/services/user_service.go).
const bcryptCost = 12

func main() {
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ler senha:", err)
		os.Exit(1)
	}
	password := strings.TrimRight(string(input), "\r\n")
	if password == "" {
		fmt.Fprintln(os.Stderr, "senha vazia")
		os.Exit(1)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gerar hash:", err)
		os.Exit(1)
	}
	fmt.Println(string(hash))
}
