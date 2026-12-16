package service

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/database"
)

// ErrWalletInsufficient is returned by ApplyWalletEntry when a delta would
// make available or frozen balance negative.
var ErrWalletInsufficient = errors.New("wallet balance would become negative")

// WalletEntryInput describes a single atomic wallet mutation + ledger entry.
type WalletEntryInput struct {
	UserID         string
	Type           string // grant | freeze | settle | refund | adjust
	AvailableDelta int64
	FrozenDelta    int64
	ReferenceType  string
	ReferenceID    string
	IdempotencyKey *string
	Note           string
	CreatedBy      *string
}

type walletRow struct {
	Available int64
	Frozen    int64
}

func ensureWallet(ctx context.Context, q database.DBTX, userID string) error {
	_, err := q.Exec(ctx,
		`INSERT INTO wallets (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, userID)
	return err
}

// lockWalletRow ensures the wallet exists and locks its row FOR UPDATE. Must be
// called inside a transaction.
func lockWalletRow(ctx context.Context, tx pgx.Tx, userID string) (walletRow, error) {
	if err := ensureWallet(ctx, tx, userID); err != nil {
		return walletRow{}, err
	}
	var w walletRow
	err := tx.QueryRow(ctx,
		`SELECT available_micros, frozen_micros FROM wallets WHERE user_id = $1 FOR UPDATE`, userID).
		Scan(&w.Available, &w.Frozen)
	return w, err
}

// ApplyWalletEntry locks the wallet row FOR UPDATE, applies the deltas, updates
// the wallet and inserts the immutable ledger entry — all inside the caller's
// transaction. If either balance would become negative it returns
// ErrWalletInsufficient without modifying anything.
func ApplyWalletEntry(ctx context.Context, tx pgx.Tx, in WalletEntryInput) (Wallet, LedgerEntry, error) {
	w, err := lockWalletRow(ctx, tx, in.UserID)
	if err != nil {
		return Wallet{}, LedgerEntry{}, err
	}
	newAvailable := w.Available + in.AvailableDelta
	newFrozen := w.Frozen + in.FrozenDelta
	if newAvailable < 0 || newFrozen < 0 {
		return Wallet{}, LedgerEntry{}, ErrWalletInsufficient
	}
	if _, err := tx.Exec(ctx,
		`UPDATE wallets SET available_micros = $2, frozen_micros = $3, updated_at = now() WHERE user_id = $1`,
		in.UserID, newAvailable, newFrozen); err != nil {
		return Wallet{}, LedgerEntry{}, err
	}
	var entry LedgerEntry
	var idem *string
	if in.IdempotencyKey != nil && *in.IdempotencyKey != "" {
		idem = in.IdempotencyKey
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO ledger_entries
			(user_id, type, available_delta_micros, frozen_delta_micros,
			 balance_after_available, balance_after_frozen,
			 reference_type, reference_id, idempotency_key, note, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING id::text, type, available_delta_micros, frozen_delta_micros,
		          balance_after_available, balance_after_frozen,
		          reference_type, reference_id, note, created_at`,
		in.UserID, in.Type, in.AvailableDelta, in.FrozenDelta,
		newAvailable, newFrozen, in.ReferenceType, in.ReferenceID, idem, in.Note, in.CreatedBy).
		Scan(&entry.ID, &entry.Type, &entry.AvailableDeltaMicros, &entry.FrozenDeltaMicros,
			&entry.BalanceAfterAvailable, &entry.BalanceAfterFrozen,
			&entry.ReferenceType, &entry.ReferenceID, &entry.Note, &entry.CreatedAt)
	if err != nil {
		return Wallet{}, LedgerEntry{}, err
	}
	entry.CreatedAt = utc(entry.CreatedAt)
	return Wallet{AvailableMicros: newAvailable, FrozenMicros: newFrozen, Currency: "USD"}, entry, nil
}

// GetWallet returns the user's current wallet, creating a zero wallet if the
// row is missing.
func (s *Service) GetWallet(ctx context.Context, userID string) (Wallet, error) {
	if err := ensureWallet(ctx, s.Pool, userID); err != nil {
		return Wallet{}, err
	}
	var w Wallet
	err := s.Pool.QueryRow(ctx,
		`SELECT available_micros, frozen_micros FROM wallets WHERE user_id = $1`, userID).
		Scan(&w.AvailableMicros, &w.FrozenMicros)
	if err != nil {
		return Wallet{}, err
	}
	w.Currency = "USD"
	return w, nil
}

// ListLedger returns the user's ledger entries, newest first.
func (s *Service) ListLedger(ctx context.Context, userID string, page Page) (Paginated[LedgerEntry], error) {
	out := Paginated[LedgerEntry]{Items: make([]LedgerEntry, 0), Page: page.Page, PageSize: page.PageSize}
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM ledger_entries WHERE user_id = $1`, userID).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, type, available_delta_micros, frozen_delta_micros,
		       balance_after_available, balance_after_frozen,
		       reference_type, reference_id, note, created_at
		FROM ledger_entries
		WHERE user_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2 OFFSET $3`, userID, page.PageSize, page.Offset())
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var e LedgerEntry
		if err := rows.Scan(&e.ID, &e.Type, &e.AvailableDeltaMicros, &e.FrozenDeltaMicros,
			&e.BalanceAfterAvailable, &e.BalanceAfterFrozen,
			&e.ReferenceType, &e.ReferenceID, &e.Note, &e.CreatedAt); err != nil {
			return out, err
		}
		e.CreatedAt = utc(e.CreatedAt)
		out.Items = append(out.Items, e)
	}
	return out, rows.Err()
}

// CreditsRequest is the payload of POST /internal/users/:id/credits.
type CreditsRequest struct {
	AmountMicros   int64
	Kind           string // grant | adjust
	Note           string
	IdempotencyKey string
	ActorID        string
}

func scanLedgerEntry(row pgx.Row) (LedgerEntry, error) {
	var e LedgerEntry
	err := row.Scan(&e.ID, &e.Type, &e.AvailableDeltaMicros, &e.FrozenDeltaMicros,
		&e.BalanceAfterAvailable, &e.BalanceAfterFrozen,
		&e.ReferenceType, &e.ReferenceID, &e.Note, &e.CreatedAt)
	if err != nil {
		return LedgerEntry{}, err
	}
	e.CreatedAt = utc(e.CreatedAt)
	return e, nil
}

const ledgerSelectColumns = `id::text, type, available_delta_micros, frozen_delta_micros,
	balance_after_available, balance_after_frozen, reference_type, reference_id, note, created_at`

// ApplyCredits performs an idempotent manual grant or adjustment.
//
// Rules:
//   - kind must be "grant" or "adjust";
//   - grant amount must be > 0; adjust amount must be non-zero and must not
//     make available balance negative (422 INSUFFICIENT_FUNDS_FOR_ADJUST);
//   - idempotency_key is required; a repeated key returns the original entry
//     with replayed=true and does not modify the wallet again.
func (s *Service) ApplyCredits(ctx context.Context, userID string, req CreditsRequest) (Wallet, LedgerEntry, bool, error) {
	if _, err := s.GetUser(ctx, userID); err != nil {
		return Wallet{}, LedgerEntry{}, false, err
	}
	switch req.Kind {
	case "grant":
		if req.AmountMicros <= 0 {
			return Wallet{}, LedgerEntry{}, false, apperr.Validation("grant amount_micros must be greater than 0")
		}
	case "adjust":
		if req.AmountMicros == 0 {
			return Wallet{}, LedgerEntry{}, false, apperr.Validation("adjust amount_micros must be non-zero")
		}
	default:
		return Wallet{}, LedgerEntry{}, false, apperr.Validation("kind must be grant or adjust")
	}
	req.IdempotencyKey = trimSpace(req.IdempotencyKey)
	if req.IdempotencyKey == "" {
		return Wallet{}, LedgerEntry{}, false, apperr.Validation("idempotency_key is required")
	}

	var actorID *string
	if id := trimSpace(req.ActorID); id != "" {
		var exists bool
		if err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id::text = $1)`, id).Scan(&exists); err != nil {
			return Wallet{}, LedgerEntry{}, false, err
		}
		if !exists {
			return Wallet{}, LedgerEntry{}, false, apperr.Validation("actor_id does not reference an existing user")
		}
		actorID = &id
	}

	lookupExisting := func() (Wallet, LedgerEntry, bool, error) {
		entry, err := scanLedgerEntry(s.Pool.QueryRow(ctx,
			`SELECT `+ledgerSelectColumns+` FROM ledger_entries WHERE idempotency_key = $1`, req.IdempotencyKey))
		if errors.Is(err, pgx.ErrNoRows) {
			return Wallet{}, LedgerEntry{}, false, nil
		}
		if err != nil {
			return Wallet{}, LedgerEntry{}, false, err
		}
		// The idempotency key belongs to a different user: reject rather than
		// leaking another user's ledger entry.
		var entryUser string
		if err := s.Pool.QueryRow(ctx,
			`SELECT user_id::text FROM ledger_entries WHERE idempotency_key = $1`, req.IdempotencyKey).Scan(&entryUser); err != nil {
			return Wallet{}, LedgerEntry{}, false, err
		}
		if entryUser != userID {
			return Wallet{}, LedgerEntry{}, false, apperr.Conflict("IDEMPOTENCY_CONFLICT", "This idempotency key was already used for another account")
		}
		wallet, err := s.GetWallet(ctx, userID)
		if err != nil {
			return Wallet{}, LedgerEntry{}, false, err
		}
		return wallet, entry, true, nil
	}

	// Fast path: replay of an existing key.
	if w, e, found, err := lookupExisting(); err != nil || found {
		return w, e, found, err
	}

	var (
		wallet   Wallet
		entry    LedgerEntry
		replayed bool
		negErr   = apperr.InsufficientFundsForAdjust()
	)
	err := database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		w, err := lockWalletRow(ctx, tx, userID)
		if err != nil {
			return err
		}
		// Re-check inside the transaction (serialized by the wallet row lock).
		existing, err := scanLedgerEntry(tx.QueryRow(ctx,
			`SELECT `+ledgerSelectColumns+` FROM ledger_entries WHERE idempotency_key = $1`, req.IdempotencyKey))
		if err == nil {
			wallet = Wallet{AvailableMicros: w.Available, FrozenMicros: w.Frozen, Currency: "USD"}
			entry = existing
			replayed = true
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if req.Kind == "adjust" && w.Available+req.AmountMicros < 0 {
			return negErr
		}
		var availDelta, frozenDelta int64
		if req.Kind == "grant" {
			availDelta = req.AmountMicros
		} else {
			availDelta = req.AmountMicros
		}
		newAvailable := w.Available + availDelta
		newFrozen := w.Frozen + frozenDelta
		if newAvailable < 0 || newFrozen < 0 {
			return negErr
		}
		if _, err := tx.Exec(ctx,
			`UPDATE wallets SET available_micros = $2, frozen_micros = $3, updated_at = now() WHERE user_id = $1`,
			userID, newAvailable, newFrozen); err != nil {
			return err
		}
		key := req.IdempotencyKey
		err = tx.QueryRow(ctx, `
			INSERT INTO ledger_entries
				(user_id, type, available_delta_micros, frozen_delta_micros,
				 balance_after_available, balance_after_frozen,
				 reference_type, reference_id, idempotency_key, note, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,'manual','',$7,$8,$9)
			RETURNING id::text, type, available_delta_micros, frozen_delta_micros,
			          balance_after_available, balance_after_frozen,
			          reference_type, reference_id, note, created_at`,
			userID, req.Kind, availDelta, frozenDelta, newAvailable, newFrozen,
			key, req.Note, actorID).
			Scan(&entry.ID, &entry.Type, &entry.AvailableDeltaMicros, &entry.FrozenDeltaMicros,
				&entry.BalanceAfterAvailable, &entry.BalanceAfterFrozen,
				&entry.ReferenceType, &entry.ReferenceID, &entry.Note, &entry.CreatedAt)
		if err != nil {
			return err
		}
		entry.CreatedAt = utc(entry.CreatedAt)
		wallet = Wallet{AvailableMicros: newAvailable, FrozenMicros: newFrozen, Currency: "USD"}
		return nil
	})
	if err != nil {
		// Handle a race where another request inserted the same idempotency key
		// between our lookup and the wallet lock.
		if database.IsUniqueViolation(err, "ledger_entries_idem_uidx") {
			if w, e, found, lerr := lookupExisting(); lerr != nil {
				return Wallet{}, LedgerEntry{}, false, lerr
			} else if found {
				return w, e, true, nil
			}
		}
		return Wallet{}, LedgerEntry{}, false, err
	}
	return wallet, entry, replayed, nil
}
