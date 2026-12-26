package repositories

import (
	"context"
	"errors"
	"fmt"
	"go-fcontrol-api/src/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrInUse indica remoção bloqueada por registros que referenciam a linha.
var ErrInUse = errors.New("repositories: resource in use")

// pgForeignKeyViolation é o código SQLSTATE de violação de chave estrangeira.
const pgForeignKeyViolation = "23503"

const creditCardColumns = `id, user_id, name, closing_day, due_day, limit_cents, created_at, updated_at`

type CreditCardRepository struct {
	db *pgxpool.Pool
}

func NewCreditCardRepository(db *pgxpool.Pool) *CreditCardRepository {
	return &CreditCardRepository{db: db}
}

// ListCreditCards retorna até limit cartões do usuário, ordenados por nome.
func (r *CreditCardRepository) ListCreditCards(ctx context.Context, userID uuid.UUID, limit int) ([]models.CreditCard, error) {
	rows, err := r.db.Query(ctx,
		`SELECT `+creditCardColumns+` FROM credit_cards WHERE user_id = $1 ORDER BY name LIMIT $2`,
		userID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list credit cards: %w", err)
	}
	defer rows.Close()

	cards := make([]models.CreditCard, 0, limit)
	for rows.Next() {
		card, err := scanCreditCard(rows)
		if err != nil {
			return nil, err
		}
		cards = append(cards, card)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate credit cards: %w", err)
	}
	return cards, nil
}

// FindByID retorna ErrNotFound quando o cartão não existe ou pertence a outro usuário.
func (r *CreditCardRepository) FindByID(ctx context.Context, id, userID uuid.UUID) (models.CreditCard, error) {
	row := r.db.QueryRow(ctx,
		`SELECT `+creditCardColumns+` FROM credit_cards WHERE id = $1 AND user_id = $2`,
		id, userID,
	)
	card, err := scanCreditCard(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.CreditCard{}, ErrNotFound
	}
	return card, err
}

func (r *CreditCardRepository) InsertCreditCard(ctx context.Context, card models.CreditCard) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO credit_cards (id, user_id, name, closing_day, due_day, limit_cents, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		card.ID, card.UserID, card.Name, card.ClosingDay, card.DueDay, card.LimitCents, card.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert credit card: %w", err)
	}
	return nil
}

// UpdateCreditCard altera os campos editáveis. O filtro inclui o dono para não alterar cartão de outro usuário.
// Retorna ErrNotFound quando não há linha do usuário com o id informado.
func (r *CreditCardRepository) UpdateCreditCard(ctx context.Context, card models.CreditCard) (models.CreditCard, error) {
	row := r.db.QueryRow(ctx,
		`UPDATE credit_cards
		 SET name = $3, closing_day = $4, due_day = $5, limit_cents = $6, updated_at = $7
		 WHERE id = $1 AND user_id = $2
		 RETURNING `+creditCardColumns,
		card.ID, card.UserID, card.Name, card.ClosingDay, card.DueDay, card.LimitCents, card.UpdatedAt,
	)
	updated, err := scanCreditCard(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.CreditCard{}, ErrNotFound
	}
	return updated, err
}

// DeleteCreditCard remove o cartão do usuário. Retorna ErrInUse quando há lançamentos vinculados
// (FK ON DELETE RESTRICT) e ErrNotFound quando não há linha removida.
func (r *CreditCardRepository) DeleteCreditCard(ctx context.Context, id, userID uuid.UUID) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM credit_cards WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgForeignKeyViolation {
			return ErrInUse
		}
		return fmt.Errorf("delete credit card: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCreditCard(row rowScanner) (models.CreditCard, error) {
	var c models.CreditCard
	if err := row.Scan(&c.ID, &c.UserID, &c.Name, &c.ClosingDay, &c.DueDay, &c.LimitCents, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return models.CreditCard{}, err
	}
	return c, nil
}
