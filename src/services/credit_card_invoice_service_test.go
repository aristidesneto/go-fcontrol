package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-fcontrol-api/src/models"
	"go-fcontrol-api/src/repositories"
)

// invoiceTestNow é 28/12/2026 12:00 UTC (09:00 em São Paulo): mês atual usado pelos testes da fatura.
// Não usa financeLocation: ela é definida em init(), depois da inicialização de variáveis de pacote.
var invoiceTestNow = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

// fakeInvoiceCardStore implementa creditCardStore com os resultados que cada teste configura.
type fakeInvoiceCardStore struct {
	creditCardStore
	cards     []models.CreditCard
	totals    []repositories.CardTotals
	invTotals repositories.InvoiceTotals
	affected  int64
	setCalled bool
	setPaid   *time.Time
}

func (f *fakeInvoiceCardStore) ListCreditCards(_ context.Context, _ uuid.UUID, _ int) ([]models.CreditCard, error) {
	return f.cards, nil
}

func (f *fakeInvoiceCardStore) FindByID(_ context.Context, id, _ uuid.UUID) (models.CreditCard, error) {
	for _, c := range f.cards {
		if c.ID == id {
			return c, nil
		}
	}
	return models.CreditCard{}, repositories.ErrNotFound
}

func (f *fakeInvoiceCardStore) CardSummaryTotals(_ context.Context, _ uuid.UUID, _, _ string) ([]repositories.CardTotals, error) {
	return f.totals, nil
}

func (f *fakeInvoiceCardStore) InvoiceTotals(_ context.Context, _, _ uuid.UUID, _ string) (repositories.InvoiceTotals, error) {
	return f.invTotals, nil
}

func (f *fakeInvoiceCardStore) InvoiceItems(_ context.Context, _, _ uuid.UUID, _ string, _, _ int) ([]models.CreditCardInvoiceItem, error) {
	return nil, nil
}

func (f *fakeInvoiceCardStore) SetInvoicePaid(_ context.Context, _, _ uuid.UUID, _ string, paid *time.Time) (int64, error) {
	f.setCalled = true
	f.setPaid = paid
	return f.affected, nil
}

// invoiceFieldErrors extrai os campos do ValidationError ou falha o teste.
func invoiceFieldErrors(t *testing.T, err error) []FieldError {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want *ValidationError", err)
	}
	return ve.Fields
}

func TestCreditCardSummaryAvailableLimit(t *testing.T) {
	user := uuid.New()
	limit := int64(100000)
	limited := models.CreditCard{ID: uuid.New(), Name: "Visa", ClosingDay: 10, DueDay: 20, LimitCents: &limit}
	unlimited := models.CreditCard{ID: uuid.New(), Name: "Outro", ClosingDay: 5, DueDay: 15}
	fake := &fakeInvoiceCardStore{
		cards:  []models.CreditCard{limited, unlimited},
		totals: []repositories.CardTotals{{CreditCardID: limited.ID, OpenCents: 120000}},
	}
	svc := &CreditCardService{repo: fake, now: func() time.Time { return invoiceTestNow }}

	got, err := svc.GetCreditCardSummary(context.Background(), user, "")
	if err != nil {
		t.Fatalf("GetCreditCardSummary: %v", err)
	}
	if got[0].InvoiceMonth != "2026-12" {
		t.Fatalf("InvoiceMonth = %q, want mês atual 2026-12", got[0].InvoiceMonth)
	}
	if got[0].UsedLimitCents != 120000 || got[0].AvailableLimitCents == nil || *got[0].AvailableLimitCents != -20000 {
		t.Fatalf("limite do cartão com limite = usado %d, disponível %v; want 120000 e -20000 (uso acima do limite)",
			got[0].UsedLimitCents, got[0].AvailableLimitCents)
	}
	if got[1].AvailableLimitCents != nil {
		t.Fatalf("AvailableLimitCents sem limite = %d, want nil", *got[1].AvailableLimitCents)
	}
}

func TestInvoiceDates(t *testing.T) {
	tests := []struct {
		name        string
		closingDay  int
		dueDay      int
		dueMonth    time.Time
		wantClosing string
		wantDue     string
	}{
		{"vencimento depois do fechamento no mesmo mês", 10, 20, time.Date(2027, 1, 1, 0, 0, 0, 0, financeLocation), "2027-01-10", "2027-01-20"},
		{"vencimento antes do fechamento cai no mês seguinte", 25, 5, time.Date(2027, 2, 1, 0, 0, 0, 0, financeLocation), "2027-01-25", "2027-02-05"},
		{"dia 31 do vencimento em fevereiro usa o último dia", 10, 31, time.Date(2027, 2, 1, 0, 0, 0, 0, financeLocation), "2027-02-10", "2027-02-28"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			card := models.CreditCard{ClosingDay: tt.closingDay, DueDay: tt.dueDay}
			closing, due := invoiceDates(card, tt.dueMonth)
			if got := closing.Format("2006-01-02"); got != tt.wantClosing {
				t.Errorf("closing = %s, want %s", got, tt.wantClosing)
			}
			if got := due.Format("2006-01-02"); got != tt.wantDue {
				t.Errorf("due = %s, want %s", got, tt.wantDue)
			}
		})
	}
}

func TestInvoiceStatus(t *testing.T) {
	tests := []struct {
		name  string
		count int
		total int64
		paid  int64
		want  string
	}{
		{"sem parcelas", 0, 0, 0, invoiceStatusEmpty},
		{"nada pago", 2, 100, 0, invoiceStatusUnpaid},
		{"pago parcial", 2, 100, 40, invoiceStatusPartial},
		{"tudo pago", 2, 100, 100, invoiceStatusPaid},
		{"só estorno, não pago", 1, -8000, 0, invoiceStatusUnpaid},
		{"só estorno, pago", 1, -8000, -8000, invoiceStatusPaid},
		{"compra e estorno se anulam", 2, 0, 0, invoiceStatusPaid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := invoiceStatus(tt.count, tt.total, tt.paid); got != tt.want {
				t.Fatalf("invoiceStatus = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCreditCardInvoicePagination(t *testing.T) {
	user := uuid.New()
	card := models.CreditCard{ID: uuid.New(), Name: "Visa", ClosingDay: 10, DueDay: 20}
	fake := &fakeInvoiceCardStore{
		cards:     []models.CreditCard{card},
		invTotals: repositories.InvoiceTotals{InstallmentsCount: 101},
	}
	svc := &CreditCardService{repo: fake, now: func() time.Time { return invoiceTestNow }}
	ctx := context.Background()

	inv, err := svc.GetCreditCardInvoice(ctx, user, card.ID, "2026-12", 3, 50)
	if err != nil {
		t.Fatalf("GetCreditCardInvoice: %v", err)
	}
	if inv.Pagination.TotalItems != 101 || inv.Pagination.TotalPages != 3 {
		t.Fatalf("pagination = %+v, want total_items 101 e total_pages 3", inv.Pagination)
	}

	if _, err := svc.GetCreditCardInvoice(ctx, user, card.ID, "2026-12", 0, 50); err == nil {
		t.Fatal("page 0: err = nil, want ValidationError")
	} else if f := invoiceFieldErrors(t, err); f[0].Field != "page" {
		t.Fatalf("page 0: field = %q, want page", f[0].Field)
	}
	if _, err := svc.GetCreditCardInvoice(ctx, user, card.ID, "2026-12", 1, 101); err == nil {
		t.Fatal("page_size 101: err = nil, want ValidationError")
	} else if f := invoiceFieldErrors(t, err); f[0].Field != "page_size" {
		t.Fatalf("page_size 101: field = %q, want page_size", f[0].Field)
	}
}

func TestPayCreditCardInvoice(t *testing.T) {
	user := uuid.New()
	card := models.CreditCard{ID: uuid.New(), Name: "Visa", ClosingDay: 10, DueDay: 20}
	ctx := context.Background()

	t.Run("paid_date inexistente é rejeitado sem tocar no banco", func(t *testing.T) {
		fake := &fakeInvoiceCardStore{cards: []models.CreditCard{card}, affected: 1}
		svc := &CreditCardService{repo: fake, now: func() time.Time { return invoiceTestNow }}
		bad := "2027-02-30"
		_, err := svc.PayCreditCardInvoice(ctx, user, card.ID, "2026-12", &bad)
		if f := invoiceFieldErrors(t, err); f[0].Field != "paid_date" {
			t.Fatalf("field = %q, want paid_date", f[0].Field)
		}
		if fake.setCalled {
			t.Fatal("SetInvoicePaid chamado com paid_date inválido")
		}
	})

	t.Run("fatura sem parcelas retorna 422 no campo month", func(t *testing.T) {
		fake := &fakeInvoiceCardStore{cards: []models.CreditCard{card}, affected: 0}
		svc := &CreditCardService{repo: fake, now: func() time.Time { return invoiceTestNow }}
		_, err := svc.PayCreditCardInvoice(ctx, user, card.ID, "2027-06", nil)
		if f := invoiceFieldErrors(t, err); f[0].Field != "month" {
			t.Fatalf("field = %q, want month", f[0].Field)
		}
	})

	t.Run("cartão de outro usuário retorna not found", func(t *testing.T) {
		fake := &fakeInvoiceCardStore{}
		svc := &CreditCardService{repo: fake, now: func() time.Time { return invoiceTestNow }}
		_, err := svc.PayCreditCardInvoice(ctx, user, card.ID, "2026-12", nil)
		if !errors.Is(err, ErrCreditCardNotFound) {
			t.Fatalf("err = %v, want ErrCreditCardNotFound", err)
		}
	})

	t.Run("paid_date normaliza para o dia civil em 12:00 UTC", func(t *testing.T) {
		fake := &fakeInvoiceCardStore{cards: []models.CreditCard{card}, affected: 2}
		svc := &CreditCardService{repo: fake, now: func() time.Time { return invoiceTestNow }}
		day := "2026-12-15"
		if _, err := svc.PayCreditCardInvoice(ctx, user, card.ID, "2026-12", &day); err != nil {
			t.Fatalf("PayCreditCardInvoice: %v", err)
		}
		if fake.setPaid == nil || fake.setPaid.Format("2006-01-02 15:04") != "2026-12-15 12:00" {
			t.Fatalf("setPaid = %v, want 2026-12-15 12:00 UTC", fake.setPaid)
		}
	})
}
