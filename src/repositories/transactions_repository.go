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

// maxTransactionsPerList limita a listagem; o filtro de mês já restringe o volume.
const maxTransactionsPerList = 500

// ErrRefundExceedsAmount indica que a soma dos estornos passaria do valor da compra.
var ErrRefundExceedsAmount = errors.New("repositories: refunds exceed transaction amount")

// TransactionQuery são os filtros da listagem. CategoryID nil, Type vazio e Name vazio significam sem filtro.
// Month é YYYY-MM e [Start, End) é o intervalo desse mês no fuso financeiro.
type TransactionQuery struct {
	UserID     uuid.UUID
	CategoryID *uuid.UUID
	Type       string
	Name       string
	Month      string
	Start      time.Time
	End        time.Time
}

type TransactionRepository struct {
	db *pgxpool.Pool
}

func NewTransactionRepository(db *pgxpool.Pool) *TransactionRepository {
	return &TransactionRepository{db: db}
}

const transactionColumns = `t.id, t.user_id, t.category_id, t.credit_card_id, t.type, t.payment_method, t.amount_cents, t.description, COALESCE(t.notes, ''), t.transaction_date, t.installment_count, t.is_recurring, t.recurrence_end, t.recurrence_id, t.created_at, t.updated_at, t.refund_of_id, (SELECT COALESCE(SUM(r.amount_cents), 0) FROM transactions r WHERE r.refund_of_id = t.id AND r.user_id = t.user_id)`

// listTransactionsSQL aplica a regra de fatura: parcelado vale pela fatura da parcela ou pelo vencimento da parcela;
// lançamento único com cartão vale pela fatura; os demais valem pela data do lançamento.
const listTransactionsSQL = `
SELECT ` + transactionColumns + `
FROM transactions t
WHERE t.user_id = $1
  AND ($2::uuid IS NULL OR t.category_id = $2)
  AND ($3::text = '' OR t.type = $3 OR ($3 = 'expense' AND t.type = 'refund'))
  AND ($4::text = '' OR t.description ILIKE '%' || $4 || '%')
  AND (
    EXISTS (SELECT 1 FROM installments i WHERE i.transaction_id = t.id AND i.invoice_month = $5)
    OR EXISTS (
      SELECT 1 FROM installments i
      WHERE i.transaction_id = t.id AND i.invoice_month IS NULL
        AND i.due_date >= ($6::timestamptz AT TIME ZONE 'America/Sao_Paulo')::date
        AND i.due_date < ($7::timestamptz AT TIME ZONE 'America/Sao_Paulo')::date
    )
  )
ORDER BY t.transaction_date DESC
LIMIT $8`

const insertTransactionSQL = `
INSERT INTO transactions (id, user_id, category_id, credit_card_id, type, payment_method, amount_cents, description, notes, transaction_date, installment_count, is_recurring, recurrence_end, recurrence_id, created_at, updated_at, refund_of_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`

const updateTransactionSQL = `
UPDATE transactions
SET category_id = $3, credit_card_id = $4, type = $5, payment_method = $6, amount_cents = $7,
    description = $8, notes = $9, transaction_date = $10,
    installment_count = $11, is_recurring = $12, recurrence_end = $13, updated_at = $14
WHERE id = $1 AND user_id = $2`

// ListTransactions devolve os lançamentos que atendem ao filtro, com as parcelas de cada um.
func (r *TransactionRepository) ListTransactions(ctx context.Context, q TransactionQuery) ([]models.Transaction, error) {
	rows, err := r.db.Query(ctx, listTransactionsSQL,
		q.UserID, q.CategoryID, q.Type, likeEscaper.Replace(q.Name), q.Month, q.Start, q.End, maxTransactionsPerList,
	)
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	defer rows.Close()

	transactions := make([]models.Transaction, 0)
	for rows.Next() {
		t, err := scanTransaction(rows)
		if err != nil {
			return nil, fmt.Errorf("scan transaction: %w", err)
		}
		transactions = append(transactions, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	if len(transactions) == 0 {
		return transactions, nil
	}

	ids := make([]uuid.UUID, len(transactions))
	for i := range transactions {
		ids[i] = transactions[i].ID
	}
	byTransaction, err := r.installmentsByTransaction(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range transactions {
		transactions[i].Installments = byTransaction[transactions[i].ID]
		setTransactionFirstInstallment(&transactions[i])
	}
	return transactions, nil
}

// FindTransactionByID retorna ErrNotFound quando não existe ou é de outro usuário.
func (r *TransactionRepository) FindTransactionByID(ctx context.Context, id, userID uuid.UUID) (models.Transaction, error) {
	row := r.db.QueryRow(ctx,
		`SELECT `+transactionColumns+` FROM transactions t WHERE t.id = $1 AND t.user_id = $2`,
		id, userID,
	)
	t, err := scanTransaction(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Transaction{}, ErrNotFound
	}
	if err != nil {
		return models.Transaction{}, fmt.Errorf("find transaction: %w", err)
	}

	byTransaction, err := r.installmentsByTransaction(ctx, []uuid.UUID{t.ID})
	if err != nil {
		return models.Transaction{}, err
	}
	t.Installments = byTransaction[t.ID]
	setTransactionFirstInstallment(&t)
	return t, nil
}

// CreateTransactions grava os lançamentos e suas parcelas na mesma transação de banco.
func (r *TransactionRepository) CreateTransactions(ctx context.Context, ts []models.Transaction) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin create transactions: %w", err)
	}
	defer tx.Rollback(ctx)

	for _, t := range ts {
		if _, err := tx.Exec(ctx, insertTransactionSQL, transactionArgs(t)...); err != nil {
			return fmt.Errorf("insert transaction: %w", err)
		}
		if err := insertInstallments(ctx, tx, t); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit create transactions: %w", err)
	}
	return nil
}

// CreateRefund grava o estorno ligado à compra original e suas parcelas. A compra é travada antes da soma dos
// estornos, para que estornos concorrentes não ultrapassem o valor dela.
// Retorna ErrNotFound quando a compra não existe ou é de outro usuário, e ErrRefundExceedsAmount quando
// o estorno passaria do valor da compra.
func (r *TransactionRepository) CreateRefund(ctx context.Context, originalID, userID uuid.UUID, refund models.Transaction) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin create refund: %w", err)
	}
	defer tx.Rollback(ctx)

	var amount int64
	err = tx.QueryRow(ctx,
		`SELECT amount_cents FROM transactions WHERE id = $1 AND user_id = $2 FOR UPDATE`,
		originalID, userID,
	).Scan(&amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock original transaction: %w", err)
	}

	refunded, err := refundedCents(ctx, tx, originalID, userID)
	if err != nil {
		return err
	}
	if refunded+refund.AmountCents > amount {
		return ErrRefundExceedsAmount
	}

	if _, err := tx.Exec(ctx, insertTransactionSQL, transactionArgs(refund)...); err != nil {
		return fmt.Errorf("insert refund: %w", err)
	}
	if err := insertInstallments(ctx, tx, refund); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit create refund: %w", err)
	}
	return nil
}

// DeleteRecurrence remove ocorrências da série. Com from, remove as de transaction_date >= from;
// com from nil, remove a série inteira, passado e futuro.
func (r *TransactionRepository) DeleteRecurrence(ctx context.Context, recurrenceID, userID uuid.UUID, from *time.Time) error {
	_, err := r.db.Exec(ctx,
		`DELETE FROM transactions WHERE user_id = $1 AND recurrence_id = $2 AND ($3::timestamptz IS NULL OR transaction_date >= $3)`,
		userID, recurrenceID, from,
	)
	if err != nil {
		return fmt.Errorf("delete recurrence: %w", err)
	}
	return nil
}

// ReplaceTransaction atualiza o lançamento e troca todas as suas parcelas na mesma transação de banco.
// Retorna ErrNotFound quando não existe ou é de outro usuário.
func (r *TransactionRepository) ReplaceTransaction(ctx context.Context, t models.Transaction) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin replace transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, updateTransactionSQL,
		t.ID, t.UserID, t.CategoryID, t.CreditCardID, string(t.Type), string(t.PaymentMethod),
		t.AmountCents, t.Description, t.Notes, t.TransactionDate, t.InstallmentCount,
		t.IsRecurring, t.RecurrenceEnd, t.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("update transaction: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	refunded, err := refundedCents(ctx, tx, t.ID, t.UserID)
	if err != nil {
		return err
	}
	if refunded > t.AmountCents {
		return ErrRefundExceedsAmount
	}

	if _, err := tx.Exec(ctx, `DELETE FROM installments WHERE transaction_id = $1`, t.ID); err != nil {
		return fmt.Errorf("delete installments: %w", err)
	}
	if err := insertInstallments(ctx, tx, t); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit replace transaction: %w", err)
	}
	return nil
}

// DeleteTransaction remove o lançamento; as parcelas saem por cascata.
// Retorna ErrNotFound quando não existe ou é de outro usuário, e ErrInUse quando há estornos ligados a ele.
func (r *TransactionRepository) DeleteTransaction(ctx context.Context, id, userID uuid.UUID) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM transactions WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgForeignKeyViolation {
			return ErrInUse
		}
		return fmt.Errorf("delete transaction: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetInstallmentPaid define paid_date de uma parcela. Retorna ErrNotFound quando a parcela não existe ou é de outro usuário.
func (r *TransactionRepository) SetInstallmentPaid(ctx context.Context, transactionID, userID uuid.UUID, number int, paid *time.Time) error {
	tag, err := r.db.Exec(ctx, `UPDATE installments SET paid_date = $4 WHERE transaction_id = $1 AND number = $2 AND user_id = $3`,
		transactionID, number, userID, paid,
	)
	if err != nil {
		return fmt.Errorf("set installment paid: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *TransactionRepository) installmentsByTransaction(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]models.Installment, error) {
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = id.String()
	}
	rows, err := r.db.Query(ctx,
		`SELECT transaction_id, number, amount_cents,
		       (due_date::timestamp + TIME '12:00:00') AT TIME ZONE 'UTC',
	       COALESCE(invoice_month, ''), paid_date, amount_imported
		FROM installments
		WHERE transaction_id = ANY($1::uuid[])
		ORDER BY transaction_id, number`,
		keys,
	)
	if err != nil {
		return nil, fmt.Errorf("list installments: %w", err)
	}
	defer rows.Close()

	byTransaction := make(map[uuid.UUID][]models.Installment, len(ids))
	for rows.Next() {
		var transactionID uuid.UUID
		var inst models.Installment
		if err := rows.Scan(&transactionID, &inst.Number, &inst.AmountCents, &inst.DueDate, &inst.InvoiceMonth, &inst.PaidDate, &inst.Imported); err != nil {
			return nil, fmt.Errorf("scan installment: %w", err)
		}
		byTransaction[transactionID] = append(byTransaction[transactionID], inst)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list installments: %w", err)
	}
	return byTransaction, nil
}

func setTransactionFirstInstallment(t *models.Transaction) {
	if len(t.Installments) == 0 {
		return
	}
	t.DueDate = t.Installments[0].DueDate
	t.InvoiceMonth = t.Installments[0].InvoiceMonth
}

func insertInstallments(ctx context.Context, tx pgx.Tx, t models.Transaction) error {
	for _, inst := range t.Installments {
		if _, err := tx.Exec(ctx,
			`INSERT INTO installments (transaction_id, number, user_id, amount_cents, due_date, invoice_month, paid_date, amount_imported)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			t.ID, inst.Number, t.UserID, inst.AmountCents, inst.DueDate, nullIfEmpty(inst.InvoiceMonth), inst.PaidDate, inst.Imported,
		); err != nil {
			return fmt.Errorf("insert installment %d: %w", inst.Number, err)
		}
	}
	return nil
}

// transactionArgs são os valores de insertTransactionSQL, na ordem das colunas.
func transactionArgs(t models.Transaction) []any {
	return []any{
		t.ID, t.UserID, t.CategoryID, t.CreditCardID, string(t.Type), string(t.PaymentMethod),
		t.AmountCents, t.Description, t.Notes, t.TransactionDate, t.InstallmentCount,
		t.IsRecurring, t.RecurrenceEnd, t.RecurrenceID, t.CreatedAt, t.UpdatedAt, t.RefundOfID,
	}
}

func scanTransaction(row rowScanner) (models.Transaction, error) {
	var t models.Transaction
	if err := row.Scan(
		&t.ID, &t.UserID, &t.CategoryID, &t.CreditCardID, &t.Type, &t.PaymentMethod,
		&t.AmountCents, &t.Description, &t.Notes, &t.TransactionDate,
		&t.InstallmentCount, &t.IsRecurring, &t.RecurrenceEnd, &t.RecurrenceID, &t.CreatedAt, &t.UpdatedAt, &t.RefundOfID, &t.RefundedCents,
	); err != nil {
		return models.Transaction{}, err
	}
	return t, nil
}

// refundedCents soma os estornos já gravados de uma compra.
func refundedCents(ctx context.Context, tx pgx.Tx, originalID, userID uuid.UUID) (int64, error) {
	var sum int64
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(SUM(amount_cents), 0)::bigint FROM transactions WHERE refund_of_id = $1 AND user_id = $2`,
		originalID, userID,
	).Scan(&sum); err != nil {
		return 0, fmt.Errorf("sum refunds: %w", err)
	}
	return sum, nil
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
