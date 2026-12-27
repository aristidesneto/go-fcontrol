package configs

import (
	"errors"
	"io/fs"
	"log"
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	AppName  string
	Database Database
	Auth     Auth
}

type Auth struct {
	JWTSecret string
}

type Database struct {
	URL string
}

var EnvConfig *Config

func LoadConfig() error {
	log.Printf("Carregando configurações...")
	// Ausência do .env é válida (ex.: container com --env-file); validação abaixo cobre variáveis faltantes.
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Fatal("Error loading .env file")
	}

	appName := os.Getenv("APP_NAME")
	pgUri := os.Getenv("DATABASE_URL")
	jwtSecret := os.Getenv("JWT_SECRET")

	if appName == "" || pgUri == "" {
		return errors.New("missing required environment variables")
	}
	// HS256 exige chave com pelo menos 256 bits.
	if len(jwtSecret) < 32 {
		return errors.New("JWT_SECRET must have at least 32 bytes")
	}

	EnvConfig = &Config{
		AppName: os.Getenv("APP_NAME"),
		Database: Database{
			URL: pgUri,
		},
		Auth: Auth{
			JWTSecret: jwtSecret,
		},
	}

	return nil
}
