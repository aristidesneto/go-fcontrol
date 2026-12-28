package services

import (
	"testing"
	"time"

	"go-fcontrol-api/src/models"
)

func TestInvoiceCloseMonth(t *testing.T) {
	tests := []struct {
		name       string
		purchase   time.Time
		closingDay int
		want       string
	}{
		{"antes do fechamento", time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC), 10, "2026-12-01"},
		{"no dia do fechamento vai para a seguinte", time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC), 10, "2027-01-01"},
		{"depois do fechamento", time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC), 10, "2027-01-01"},
		{"fechamento 31 em fevereiro usa último dia", time.Date(2027, 2, 27, 12, 0, 0, 0, time.UTC), 31, "2027-02-01"},
		{"fechamento 31 em fevereiro, dia 28 vai para seguinte", time.Date(2027, 2, 28, 12, 0, 0, 0, time.UTC), 31, "2027-03-01"},
		{"fuso: 30/12 23h em São Paulo (02h UTC de 31/12) ainda é dezembro", time.Date(2026, 12, 31, 2, 0, 0, 0, time.UTC), 31, "2026-12-01"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := invoiceCloseMonth(tt.purchase, tt.closingDay).Format("2006-01-02")
			if got != tt.want {
				t.Fatalf("invoiceCloseMonth() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestInvoiceDueDate(t *testing.T) {
	tests := []struct {
		name       string
		closingDay int
		dueDay     int
		closeMonth time.Time
		want       string
	}{
		{"vencimento depois do fechamento no mesmo mês", 10, 20, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "2026-12-20"},
		{"vencimento antes do fechamento no mês seguinte", 10, 5, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "2027-01-05"},
		{"vencimento igual ao fechamento no mês seguinte", 10, 10, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "2027-01-10"},
		{"due_day 31 em fevereiro usa último dia", 5, 31, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), "2027-02-28"},
		{"due_day 31 em janeiro", 20, 31, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), "2027-01-31"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			card := models.CreditCard{ClosingDay: tt.closingDay, DueDay: tt.dueDay}
			got := dueDateIn(invoiceDueMonth(tt.closeMonth, card), card.DueDay).Format("2006-01-02")
			if got != tt.want {
				t.Fatalf("vencimento = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestBuildScheduleCardInstallmentsFollowInvoices(t *testing.T) {
	purchase := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	card := models.CreditCard{ClosingDay: 10, DueDay: 20}
	inv := &cardInvoice{card: card, firstDue: invoiceDueMonth(invoiceCloseMonth(purchase, card.ClosingDay), card)}

	tx := models.Transaction{AmountCents: 10000, InstallmentCount: 3}
	got := buildSchedule(tx, inv, nil)

	wantInvoices := []string{"2027-01", "2027-02", "2027-03"}
	wantDues := []string{"2027-01-20", "2027-02-20", "2027-03-20"}
	wantAmounts := []int64{3333, 3333, 3334}
	if len(got) != len(wantInvoices) {
		t.Fatalf("len(installments) = %d, want %d", len(got), len(wantInvoices))
	}
	checkCardSchedule(t, got, wantInvoices, wantDues, wantAmounts)
}

// Lançamento retroativo: invoice_month informado é o mês de vencimento da 1ª parcela.
func TestBuildScheduleRetroactiveInvoiceMonth(t *testing.T) {
	card := models.CreditCard{ClosingDay: 3, DueDay: 10}
	inv := &cardInvoice{card: card, firstDue: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}

	tx := models.Transaction{AmountCents: 6000, InstallmentCount: 2}
	got := buildSchedule(tx, inv, nil)

	checkCardSchedule(t, got, []string{"2026-11", "2026-12"}, []string{"2026-11-10", "2026-12-10"}, []int64{3000, 3000})
}

func TestNormalizeFinancialDateUsesSaoPauloCalendarDay(t *testing.T) {
	input := time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC)
	got := normalizeFinancialDate(input)
	want := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("normalizeFinancialDate(%v) = %v, want %v", input, got, want)
	}
}

func checkCardSchedule(t *testing.T, got []models.Installment, wantInvoices, wantDues []string, wantAmounts []int64) {
	t.Helper()
	if len(got) != len(wantInvoices) {
		t.Fatalf("len(installments) = %d, want %d", len(got), len(wantInvoices))
	}
	for i, inst := range got {
		if inst.InvoiceMonth != wantInvoices[i] {
			t.Errorf("parcela %d invoice_month = %s, want %s", i+1, inst.InvoiceMonth, wantInvoices[i])
		}
		if d := inst.DueDate.Format("2006-01-02"); d != wantDues[i] {
			t.Errorf("parcela %d due_date = %s, want %s", i+1, d, wantDues[i])
		}
		if inst.AmountCents != wantAmounts[i] {
			t.Errorf("parcela %d amount_cents = %v, want %v", i+1, inst.AmountCents, wantAmounts[i])
		}
	}
}
