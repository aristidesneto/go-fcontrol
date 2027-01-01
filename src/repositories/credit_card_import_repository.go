package repositories

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"go-fcontrol-api/src/models"
)

// ReconcileCreditCardImport consulta, decide e grava na mesma transação; confirmações
// do mesmo cartão são serializadas antes de consultar as candidatas.
func (r *TransactionRepository) ReconcileCreditCardImport(ctx context.Context, userID, cardID uuid.UUID, dryRun bool, lookups []models.CreditCardImportLookup, resolve func([][]models.CreditCardImportMatch) ([]models.CreditCardImportWrite, error)) error {
	options := pgx.TxOptions{}
	if dryRun {
		options.AccessMode = pgx.ReadOnly
		options.IsoLevel = pgx.RepeatableRead
	}
	tx, err := r.db.BeginTx(ctx, options)
	if err != nil {
		return fmt.Errorf("iniciar importação: %w", err)
	}
	defer tx.Rollback(ctx)

	if !dryRun {
		var id uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM credit_cards WHERE id = $1 AND user_id = $2 FOR UPDATE`, cardID, userID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("travar cartão: %w", err)
		}
	}

	matches := make([][]models.CreditCardImportMatch, len(lookups))
	ids := make(map[uuid.UUID]struct{})
	for n, lookup := range lookups {
		want := lookup.Transaction
		inst := want.Installments[lookup.Installment-1]
		query := `
SELECT t.id, COALESCE(p.purchase_id, '')
FROM transactions t
LEFT JOIN credit_card_import_identities p
  ON p.transaction_id = t.id AND p.user_id = t.user_id AND p.credit_card_id = t.credit_card_id
WHERE t.user_id = $1 AND t.credit_card_id = $2 AND (
  t.id = $3::uuid OR ($4::text <> '' AND p.purchase_id = $4) OR (
    (t.transaction_date AT TIME ZONE 'America/Sao_Paulo')::date = $5::date
    AND t.description = $6 AND t.amount_cents = $7 AND t.installment_count = $8
    AND t.type = 'expense' AND t.payment_method = 'credit_card'
    AND EXISTS (SELECT 1 FROM installments i WHERE i.transaction_id = t.id AND i.user_id = $1
      AND i.number = $9 AND i.invoice_month = $10)
  )
)
ORDER BY t.id`
		if !dryRun {
			query += ` FOR SHARE OF t`
		}
		rows, err := tx.Query(ctx, query, userID, cardID, lookup.TransactionID, lookup.PurchaseID, want.TransactionDate.Format("2006-01-02"), want.Description, want.AmountCents, want.InstallmentCount, lookup.Installment, inst.InvoiceMonth)
		if err != nil {
			return fmt.Errorf("buscar candidatas: %w", err)
		}
		matches[n] = make([]models.CreditCardImportMatch, 0)
		for rows.Next() {
			var match models.CreditCardImportMatch
			if err := rows.Scan(&match.Transaction.ID, &match.PurchaseID); err != nil {
				rows.Close()
				return fmt.Errorf("ler candidata: %w", err)
			}
			ids[match.Transaction.ID] = struct{}{}
			matches[n] = append(matches[n], match)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return fmt.Errorf("buscar candidatas: %w", err)
		}
	}

	transactions := make(map[uuid.UUID]models.Transaction, len(ids))
	if len(ids) != 0 {
		keys := make([]string, 0, len(ids))
		for id := range ids {
			keys = append(keys, id.String())
		}
		rows, err := tx.Query(ctx, `SELECT `+transactionColumns+` FROM transactions t WHERE t.user_id = $1 AND t.credit_card_id = $2 AND t.id = ANY($3::uuid[])`, userID, cardID, keys)
		if err != nil {
			return fmt.Errorf("buscar lançamentos candidatos: %w", err)
		}
		for rows.Next() {
			t, err := scanTransaction(rows)
			if err != nil {
				rows.Close()
				return fmt.Errorf("ler lançamento candidato: %w", err)
			}
			transactions[t.ID] = t
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return fmt.Errorf("buscar lançamentos candidatos: %w", err)
		}
		rows, err = tx.Query(ctx, `SELECT i.transaction_id, i.number, i.amount_cents, (i.due_date::timestamp + TIME '12:00:00') AT TIME ZONE 'UTC', COALESCE(i.invoice_month, ''), i.paid_date, i.amount_imported
FROM installments i JOIN transactions t ON t.id = i.transaction_id AND t.user_id = i.user_id
WHERE i.user_id = $1 AND t.credit_card_id = $2 AND i.transaction_id = ANY($3::uuid[])
ORDER BY i.transaction_id, i.number`, userID, cardID, keys)
		if err != nil {
			return fmt.Errorf("buscar parcelas: %w", err)
		}
		for rows.Next() {
			var id uuid.UUID
			var inst models.Installment
			if err := rows.Scan(&id, &inst.Number, &inst.AmountCents, &inst.DueDate, &inst.InvoiceMonth, &inst.PaidDate, &inst.Imported); err != nil {
				rows.Close()
				return fmt.Errorf("ler parcela: %w", err)
			}
			t := transactions[id]
			t.Installments = append(t.Installments, inst)
			transactions[id] = t
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return fmt.Errorf("buscar parcelas: %w", err)
		}
		for id, t := range transactions {
			setTransactionFirstInstallment(&t)
			transactions[id] = t
		}
	}
	for n := range matches {
		for i := range matches[n] {
			matches[n][i].Transaction = transactions[matches[n][i].Transaction.ID]
		}
	}

	writes, err := resolve(matches)
	if err != nil {
		return err
	}
	if dryRun {
		return nil
	}
	for _, write := range writes {
		if write.Create {
			if _, err := tx.Exec(ctx, insertTransactionSQL, transactionArgs(write.Transaction)...); err != nil {
				return fmt.Errorf("inserir lançamento: %w", err)
			}
			if err := insertInstallments(ctx, tx, write.Transaction); err != nil {
				return err
			}
		}
		if write.Update {
			for _, inst := range write.Transaction.Installments {
				if _, err := tx.Exec(ctx, `UPDATE installments SET amount_cents = $3, amount_imported = $4 WHERE transaction_id = $1 AND number = $2 AND user_id = $5 AND paid_date IS NULL`, write.Transaction.ID, inst.Number, inst.AmountCents, inst.Imported, userID); err != nil {
					return fmt.Errorf("atualizar parcela %d: %w", inst.Number, err)
				}
			}
		}
		if write.Link {
			if _, err := tx.Exec(ctx, `INSERT INTO credit_card_import_identities (user_id, credit_card_id, purchase_id, transaction_id) VALUES ($1, $2, $3, $4)`, userID, cardID, write.PurchaseID, write.Transaction.ID); err != nil {
				return fmt.Errorf("vincular identidade da compra: %w", err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("confirmar importação: %w", err)
	}
	return nil
}
