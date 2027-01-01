package models

import "github.com/google/uuid"

type CreditCardImportLine struct {
	Line          int         `json:"line"`
	Status        string      `json:"status"`
	TransactionID *uuid.UUID  `json:"transaction_id,omitempty"`
	Candidates    []uuid.UUID `json:"candidates"`
	Message       string      `json:"message,omitempty"`
}

type CreditCardImportResult struct {
	DryRun       bool                   `json:"dry_run"`
	Transactions []Transaction          `json:"transactions"`
	Lines        []CreditCardImportLine `json:"lines"`
	HasConflicts bool                   `json:"has_conflicts"`
}

// CreditCardImportLookup descreve os dados necessários à busca de candidatas.
type CreditCardImportLookup struct {
	Transaction   Transaction
	Installment   int
	AmountCents   int64
	PurchaseID    string
	TransactionID *uuid.UUID
}

type CreditCardImportMatch struct {
	Transaction Transaction
	PurchaseID  string
}

type CreditCardImportWrite struct {
	Transaction Transaction
	PurchaseID  string
	Create      bool
	Update      bool
	Link        bool
}
