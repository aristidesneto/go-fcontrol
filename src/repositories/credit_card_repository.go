package repositories

import (
	"context"
	"errors"
	"fmt"
	"go-fcontrol-api/src/models"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrInUse indica remoção bloqueada por registros que referenciam a linha.
var ErrInUse = errors.New("repositories: resource in use")

// pgForeignKeyViolation é o código SQLSTATE de violação de chave estrangeira.
const pgForeignKeyViolation = "23503"

const creditCardColumns = `id, user_id, name, closing_day, due_day, limit_cents, created_at, updated_at, last_four`

// CardTotals são os totais de um cartão no mês informado e o limite usado por parcelas em aberto.
type CardTotals struct {
	CreditCardID      uuid.UUID
	InvoiceTotalCents int64
	InvoicePaidCents  int64
	InstallmentsCount int
	OpenCents         int64
}

// InvoiceTotals são os totais de uma fatura. PaidDate é o maior paid_date entre as parcelas pagas.
type InvoiceTotals struct {
	TotalCents        int64
	PaidCents         int64
	InstallmentsCount int
	PaidDate          *time.Time
}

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
		`INSERT INTO credit_cards (id, user_id, name, closing_day, due_day, limit_cents, created_at, last_four)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		card.ID, card.UserID, card.Name, card.ClosingDay, card.DueDay, card.LimitCents, card.CreatedAt, card.LastFour,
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
		 SET name = $3, closing_day = $4, due_day = $5, limit_cents = $6, updated_at = $7, last_four = $8
		 WHERE id = $1 AND user_id = $2
		 RETURNING `+creditCardColumns,
		card.ID, card.UserID, card.Name, card.ClosingDay, card.DueDay, card.LimitCents, card.UpdatedAt, card.LastFour,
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

// invoiceSignedCents é o valor da parcela com sinal: estornos (type refund) reduzem a fatura.
const invoiceSignedCents = `CASE WHEN t.type = 'refund' THEN -i.amount_cents ELSE i.amount_cents END`

// CardSummaryTotals agrega por cartão com parcelas: a fatura do mês (month, YYYY-MM) e o limite usado,
// que soma as parcelas não pagas de faturas a partir do mês atual (today, YYYY-MM). Parcelas de meses passados
// não pagas não entram no limite. Cartões sem parcelas nessas condições não aparecem no resultado.
func (r *CreditCardRepository) CardSummaryTotals(ctx context.Context, userID uuid.UUID, month, today string) ([]CardTotals, error) {
	rows, err := r.db.Query(ctx,
		`SELECT t.credit_card_id,
			COALESCE(SUM(`+invoiceSignedCents+`) FILTER (WHERE i.invoice_month = $2), 0)::bigint,
			COALESCE(SUM(`+invoiceSignedCents+`) FILTER (WHERE i.invoice_month = $2 AND i.paid_date IS NOT NULL), 0)::bigint,
			COUNT(*) FILTER (WHERE i.invoice_month = $2),
			COALESCE(SUM(`+invoiceSignedCents+`) FILTER (WHERE i.paid_date IS NULL AND i.invoice_month >= $3), 0)::bigint
		 FROM installments i
		 JOIN transactions t ON t.id = i.transaction_id
		 WHERE i.user_id = $1 AND t.credit_card_id IS NOT NULL
		   AND (i.invoice_month = $2 OR (i.paid_date IS NULL AND i.invoice_month >= $3))
		 GROUP BY t.credit_card_id`,
		userID, month, today,
	)
	if err != nil {
		return nil, fmt.Errorf("card summary totals: %w", err)
	}
	defer rows.Close()

	var totals []CardTotals
	for rows.Next() {
		var t CardTotals
		var count int64
		if err := rows.Scan(&t.CreditCardID, &t.InvoiceTotalCents, &t.InvoicePaidCents, &count, &t.OpenCents); err != nil {
			return nil, fmt.Errorf("scan card summary totals: %w", err)
		}
		t.InstallmentsCount = int(count)
		totals = append(totals, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate card summary totals: %w", err)
	}
	return totals, nil
}

// InvoiceTotals devolve os totais da fatura do cartão no mês de vencimento (invoice_month, YYYY-MM).
func (r *CreditCardRepository) InvoiceTotals(ctx context.Context, userID, cardID uuid.UUID, month string) (InvoiceTotals, error) {
	var totals InvoiceTotals
	var count int64
	err := r.db.QueryRow(ctx,
		`SELECT COALESCE(SUM(`+invoiceSignedCents+`), 0)::bigint,
			COALESCE(SUM(`+invoiceSignedCents+`) FILTER (WHERE i.paid_date IS NOT NULL), 0)::bigint,
			COUNT(*),
			MAX(i.paid_date)
		 FROM installments i
		 JOIN transactions t ON t.id = i.transaction_id
		 WHERE i.user_id = $1 AND t.credit_card_id = $2 AND i.invoice_month = $3`,
		userID, cardID, month,
	).Scan(&totals.TotalCents, &totals.PaidCents, &count, &totals.PaidDate)
	if err != nil {
		return InvoiceTotals{}, fmt.Errorf("invoice totals: %w", err)
	}
	totals.InstallmentsCount = int(count)
	return totals, nil
}

// InvoiceItems devolve uma página das parcelas da fatura, na ordem da compra e do número da parcela.
func (r *CreditCardRepository) InvoiceItems(ctx context.Context, userID, cardID uuid.UUID, month string, limit, offset int) ([]models.CreditCardInvoiceItem, error) {
	rows, err := r.db.Query(ctx,
		`SELECT t.id, t.description, t.type, t.category_id, i.number, t.installment_count, i.amount_cents, i.paid_date, t.transaction_date
		 FROM installments i
		 JOIN transactions t ON t.id = i.transaction_id
		 WHERE i.user_id = $1 AND t.credit_card_id = $2 AND i.invoice_month = $3
		 ORDER BY t.transaction_date, t.id, i.number
		 LIMIT $4 OFFSET $5`,
		userID, cardID, month, limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("invoice items: %w", err)
	}
	defer rows.Close()

	items := make([]models.CreditCardInvoiceItem, 0, limit)
	for rows.Next() {
		var it models.CreditCardInvoiceItem
		if err := rows.Scan(&it.TransactionID, &it.Description, &it.Type, &it.CategoryID, &it.Number, &it.InstallmentCount,
			&it.AmountCents, &it.PaidDate, &it.PurchaseDate); err != nil {
			return nil, fmt.Errorf("scan invoice item: %w", err)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate invoice items: %w", err)
	}
	return items, nil
}

// SetInvoicePaid define paid_date de todas as parcelas do usuário que pertencem ao cartão e à fatura (invoice_month),
// em qualquer lançamento. paid nulo desfaz o pagamento. Retorna o número de parcelas da fatura; zero quando não há.
func (r *CreditCardRepository) SetInvoicePaid(ctx context.Context, userID, cardID uuid.UUID, invoiceMonth string, paid *time.Time) (int64, error) {
	tag, err := r.db.Exec(ctx, `UPDATE installments i SET paid_date = $4
		FROM transactions t
		WHERE t.id = i.transaction_id AND i.user_id = $1 AND t.credit_card_id = $2 AND i.invoice_month = $3`,
		userID, cardID, invoiceMonth, paid,
	)
	if err != nil {
		return 0, fmt.Errorf("set invoice paid: %w", err)
	}
	return tag.RowsAffected(), nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCreditCard(row rowScanner) (models.CreditCard, error) {
	var c models.CreditCard
	if err := row.Scan(&c.ID, &c.UserID, &c.Name, &c.ClosingDay, &c.DueDay, &c.LimitCents, &c.CreatedAt, &c.UpdatedAt, &c.LastFour); err != nil {
		return models.CreditCard{}, err
	}
	return c, nil
}
