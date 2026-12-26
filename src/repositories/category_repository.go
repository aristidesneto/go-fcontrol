package repositories

import (
	"context"
	"errors"
	"fmt"
	"go-fcontrol-api/src/models"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// maxCategoryList limita a quantidade de categorias retornadas por listagem.
const maxCategoryList = 500

// likeEscaper escapa os curingas do LIKE para que a busca por nome seja literal.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

type CategoryRepository struct {
	db *pgxpool.Pool
}

func NewCategoryRepository(db *pgxpool.Pool) *CategoryRepository {
	return &CategoryRepository{db: db}
}

// ListCategories lista as categorias do usuário. name busca por trecho sem diferenciar maiúsculas.
func (r *CategoryRepository) ListCategories(ctx context.Context, userID uuid.UUID, name, categoryType string) ([]models.Category, error) {
	query := `SELECT id, user_id, name, color, type FROM categories WHERE user_id = $1`
	args := []any{userID}
	if name != "" {
		args = append(args, "%"+likeEscaper.Replace(name)+"%")
		query += fmt.Sprintf(" AND name ILIKE $%d", len(args))
	}
	if categoryType != "" {
		args = append(args, categoryType)
		query += fmt.Sprintf(" AND type = $%d", len(args))
	}
	args = append(args, maxCategoryList)
	query += fmt.Sprintf(" ORDER BY name LIMIT $%d", len(args))

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer rows.Close()

	categories := make([]models.Category, 0)
	for rows.Next() {
		var c models.Category
		if err := rows.Scan(&c.ID, &c.UserID, &c.Name, &c.Color, &c.Type); err != nil {
			return nil, fmt.Errorf("scan category: %w", err)
		}
		categories = append(categories, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate categories: %w", err)
	}
	return categories, nil
}

// FindByIDAndUser retorna ErrNotFound quando a categoria não existe ou é de outro usuário.
func (r *CategoryRepository) FindByIDAndUser(ctx context.Context, id, userID uuid.UUID) (models.Category, error) {
	var c models.Category
	err := r.db.QueryRow(ctx,
		`SELECT id, user_id, name, color, type FROM categories WHERE id = $1 AND user_id = $2`,
		id, userID,
	).Scan(&c.ID, &c.UserID, &c.Name, &c.Color, &c.Type)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Category{}, ErrNotFound
	}
	if err != nil {
		return models.Category{}, fmt.Errorf("find category: %w", err)
	}
	return c, nil
}

func (r *CategoryRepository) InsertCategory(ctx context.Context, c models.Category) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO categories (id, user_id, name, color, type) VALUES ($1, $2, $3, $4, $5)`,
		c.ID, c.UserID, c.Name, c.Color, c.Type,
	)
	if err != nil {
		return fmt.Errorf("insert category: %w", err)
	}
	return nil
}

// UpdateCategory altera nome, cor e tipo. Retorna ErrNotFound quando não há linha do usuário.
func (r *CategoryRepository) UpdateCategory(ctx context.Context, id, userID uuid.UUID, c models.Category) (models.Category, error) {
	var updated models.Category
	err := r.db.QueryRow(ctx,
		`UPDATE categories SET name = $3, color = $4, type = $5
		 WHERE id = $1 AND user_id = $2
		 RETURNING id, user_id, name, color, type`,
		id, userID, c.Name, c.Color, c.Type,
	).Scan(&updated.ID, &updated.UserID, &updated.Name, &updated.Color, &updated.Type)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Category{}, ErrNotFound
	}
	if err != nil {
		return models.Category{}, fmt.Errorf("update category: %w", err)
	}
	return updated, nil
}

// DeleteCategory remove a categoria do usuário. Retorna ErrNotFound quando não há linha removida.
func (r *CategoryRepository) DeleteCategory(ctx context.Context, id, userID uuid.UUID) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM categories WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return fmt.Errorf("delete category: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
