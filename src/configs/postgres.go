package configs

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DB é o pool de conexões com o PostgreSQL. Inicializado por InitPostgres.
var DB *pgxpool.Pool

// InitPostgres abre o pool e valida a conexão com ping.
func InitPostgres() error {
	log.Printf("Iniciando PostgreSQL...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, EnvConfig.Database.URL)
	if err != nil {
		return fmt.Errorf("criando pool PostgreSQL: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return fmt.Errorf("PostgreSQL não respondeu ao ping: %w", err)
	}

	log.Println("✅ Conectado ao PostgreSQL")
	DB = pool
	return nil
}

// ClosePostgres fecha o pool. Seguro de chamar sem InitPostgres.
func ClosePostgres() {
	if DB != nil {
		DB.Close()
		log.Println("🛑 Conexão com PostgreSQL encerrada")
	}
}
