package domain

import (
	"context"
	"fmt"
	"time"
)

// PassType distinguishes the two kinds of prepaid session packs.
type PassType string

const (
	PassGeneric PassType = "GENERICO"
	PassSpecial PassType = "ESPECIFICO"
)

// IsValid reports whether the value is a recognized PassType.
func (passType PassType) IsValid() bool {
	switch passType {
	case PassGeneric, PassSpecial:
		return true
	}
	return false
}

// PassMovement is the append-only audit entry of a session consume (-1)
// or refund (+1). Movements are never loaded back into the aggregate:
// Pass only carries the ones recorded during the current unit of work
// (see Pass.pendingMovements), which the repository flushes on Update.
// The full history is a read-only projection queried directly from the
// pass_movements table.
type PassMovement struct {
	id        int
	passID    int
	amount    int
	reason    string
	createdAt time.Time
}

// NewPassMovement creates a PassMovement. amount must be non-zero (it's
// either -1 for consume or +1 for refund).
func NewPassMovement(id, passID, amount int, reason string, createdAt time.Time) (*PassMovement, error) {
	if id < 0 {
		return nil, fmt.Errorf("pass movement: id must not be negative")
	}
	if passID <= 0 {
		return nil, fmt.Errorf("pass movement: passID must be greater than 0")
	}
	if amount == 0 {
		return nil, fmt.Errorf("pass movement: amount must not be zero")
	}
	if reason == "" {
		return nil, fmt.Errorf("pass movement: reason must not be empty")
	}
	if createdAt.IsZero() {
		return nil, fmt.Errorf("pass movement: createdAt must be a valid time")
	}
	return &PassMovement{
		id:        id,
		passID:    passID,
		amount:    amount,
		reason:    reason,
		createdAt: createdAt,
	}, nil
}

func (movement *PassMovement) ID() int              { return movement.id }
func (movement *PassMovement) PassID() int          { return movement.passID }
func (movement *PassMovement) Amount() int          { return movement.amount }
func (movement *PassMovement) Reason() string       { return movement.reason }
func (movement *PassMovement) CreatedAt() time.Time { return movement.createdAt }

// Pass is a prepaid session pack owned by a User. A Pass starts with
// remainingSessions == numOfSessions and is decremented as the user
// consumes sessions (or incremented on refund). The createdAt and
// updatedAt timestamps are both maintained automatically: createdAt
// is set on first persist, updatedAt is bumped by a DB trigger on
// every UPDATE.
type Pass struct {
	id                int
	numOfSessions     int
	remainingSessions int
	price             int
	passType          PassType
	createdAt         time.Time
	updatedAt         time.Time
	expiresAt         *time.Time
	userID            int
	isPaid            bool

	// pendingMovements holds the audit entries produced by
	// ConsumeSession / RefundSession during the current unit of work.
	// It is NOT the pass history: a Pass loaded from the repository
	// always starts with an empty slice. PassRepository.Update
	// persists these alongside the new remainingSessions in one
	// transaction, which is what keeps the audit log and the counter
	// from drifting apart.
	pendingMovements []PassMovement
}

// NewPass creates a Pass. The caller must pass the current
// remainingSessions explicitly: for a brand-new pass, pass the same
// value as numOfSessions; for a pass loaded from the DB, pass the
// value that the DB currently holds (the repository is the only
// caller in the latter case). The invariant
// remainingSessions <= numOfSessions is enforced here so a buggy
// caller cannot put the aggregate into an inconsistent state.
func NewPass(id, numOfSessions, remainingSessions, price int, passType PassType, userID int, createdAt, updatedAt time.Time, expiresAt *time.Time, isPaid bool) (*Pass, error) {
	if id < 0 {
		return nil, fmt.Errorf("pass: id must not be negative")
	}
	if numOfSessions <= 0 {
		return nil, fmt.Errorf("pass: numOfSessions must be greater than 0")
	}
	if remainingSessions < 0 {
		return nil, fmt.Errorf("pass: remainingSessions must not be negative")
	}
	if remainingSessions > numOfSessions {
		return nil, fmt.Errorf("pass: remainingSessions (%d) must not exceed numOfSessions (%d)", remainingSessions, numOfSessions)
	}
	if price < 0 {
		return nil, fmt.Errorf("pass: price must not be negative")
	}
	if !passType.IsValid() {
		return nil, fmt.Errorf("pass: invalid passType %q", passType)
	}
	if userID <= 0 {
		return nil, fmt.Errorf("pass: userID must be greater than 0")
	}
	if createdAt.IsZero() {
		return nil, fmt.Errorf("pass: createdAt must be a valid time")
	}
	if updatedAt.IsZero() {
		return nil, fmt.Errorf("pass: updatedAt must be a valid time")
	}
	return &Pass{
		id:                id,
		numOfSessions:     numOfSessions,
		remainingSessions: remainingSessions,
		price:             price,
		passType:          passType,
		createdAt:         createdAt,
		updatedAt:         updatedAt,
		expiresAt:         expiresAt,
		userID:            userID,
		isPaid:            isPaid,
	}, nil
}

// MustNewPass is like NewPass but panics on error. Intended for
// tests and seed data where the inputs are known to be valid.
func MustNewPass(id, numOfSessions, remainingSessions, price int, passType PassType, userID int, createdAt, updatedAt time.Time, expiresAt *time.Time, isPaid bool) *Pass {
	pass, err := NewPass(id, numOfSessions, remainingSessions, price, passType, userID, createdAt, updatedAt, expiresAt, isPaid)
	if err != nil {
		panic(err)
	}
	return pass
}

func (pass *Pass) ID() int                { return pass.id }
func (pass *Pass) NumOfSessions() int     { return pass.numOfSessions }
func (pass *Pass) RemainingSessions() int { return pass.remainingSessions }
func (pass *Pass) Price() int             { return pass.price }
func (pass *Pass) Type() PassType         { return pass.passType }
func (pass *Pass) CreatedAt() time.Time   { return pass.createdAt }
func (pass *Pass) UpdatedAt() time.Time   { return pass.updatedAt }
func (pass *Pass) ExpiresAt() *time.Time  { return pass.expiresAt }
func (pass *Pass) UserID() int            { return pass.userID }
func (pass *Pass) IsPaid() bool           { return pass.isPaid }

// PendingMovements returns a defensive copy of the movements recorded
// during the current unit of work and not yet persisted. The repository
// reads this on Update; callers must not treat it as the pass history.
func (pass *Pass) PendingMovements() []PassMovement {
	out := make([]PassMovement, len(pass.pendingMovements))
	copy(out, pass.pendingMovements)
	return out
}

// ClearPendingMovements drops the pending movements. The repository
// calls it after flushing them so a second Update cannot insert the
// same audit rows twice.
func (pass *Pass) ClearPendingMovements() {
	pass.pendingMovements = nil
}

// PassPatch is a partial update: only the non-nil fields are mutated.
// See ApplyPatch for per-field validation. The non-modifiable fields
// (id, numOfSessions, remainingSessions, userID, createdAt) are
// deliberately excluded from the patch — changing them would either
// break the audit-log invariant (sum of movements must match the
// pass state) or be a different operation (e.g., re-assigning
// ownership).
type PassPatch struct {
	Price     *int
	PassType  *PassType
	ExpiresAt *time.Time
	IsPaid    *bool
}

// PassValidationError is returned by ApplyPatch when a supplied
// value is invalid.
type PassValidationError struct {
	Field string
}

func (validationError *PassValidationError) Error() string {
	return fmt.Sprintf("pass: invalid value for %s", validationError.Field)
}

// ApplyPatch mutates the pass in place with the fields present in
// the patch. An empty patch is a no-op. Only the editable fields
// (price, pass_type, expires_at, is_paid) are accepted.
func (pass *Pass) ApplyPatch(patch PassPatch) error {
	if patch.Price != nil {
		if *patch.Price < 0 {
			return &PassValidationError{Field: "price"}
		}
		pass.price = *patch.Price
	}
	if patch.PassType != nil {
		if !patch.PassType.IsValid() {
			return &PassValidationError{Field: "pass_type"}
		}
		pass.passType = *patch.PassType
	}
	if patch.ExpiresAt != nil {
		if patch.ExpiresAt.IsZero() {
			return &PassValidationError{Field: "expires_at"}
		}
		pass.expiresAt = patch.ExpiresAt
	}
	if patch.IsPaid != nil {
		pass.isPaid = *patch.IsPaid
	}
	return nil
}

// IsExpired reports whether the pass has expired relative to now.
// A pass with no expiry is never expired.
func (pass *Pass) IsExpired(now time.Time) bool {
	return pass.expiresAt != nil && now.After(*pass.expiresAt)
}

// IsExhausted reports whether the pass has no remaining sessions.
func (pass *Pass) IsExhausted() bool {
	return pass.remainingSessions <= 0
}

// CanConsume reports whether the pass is currently usable: not exhausted
// and not expired.
func (pass *Pass) CanConsume(now time.Time) bool {
	return !pass.IsExhausted() && !pass.IsExpired(now)
}

// ConsumeSession decrements remainingSessions by 1 and appends a
// movement (amount=-1) to the audit log. Returns the created movement.
// Errors if the pass is exhausted, expired, or reason is empty.
func (pass *Pass) ConsumeSession(reason string, now time.Time) (PassMovement, error) {
	if reason == "" {
		return PassMovement{}, fmt.Errorf("pass: reason must not be empty")
	}
	if pass.IsExhausted() {
		return PassMovement{}, fmt.Errorf("pass: cannot consume, already exhausted")
	}
	if pass.IsExpired(now) {
		return PassMovement{}, fmt.Errorf("pass: cannot consume, expired")
	}
	movement := PassMovement{
		passID:    pass.id,
		amount:    -1,
		reason:    reason,
		createdAt: now,
	}
	pass.pendingMovements = append(pass.pendingMovements, movement)
	pass.remainingSessions--
	return movement, nil
}

// CanRefund reports whether the pass has any consumed sessions to refund.
func (pass *Pass) CanRefund() bool {
	return pass.remainingSessions < pass.numOfSessions
}

// RefundSession increments remainingSessions by 1 and appends a
// movement (amount=+1) to the audit log. Returns the created movement.
// Errors if there is nothing to refund or the reason is empty.
//
// This method intentionally does NOT check pass.IsExpired. The policy
// "no refund on expired pass" is enforced at the use case layer
// (owner-side refunds). Admin-side refunds (e.g., activity
// cancellation) can and should override this rule. ConsumeSession
// still checks expiry because consuming a session on an expired pass
// is never a valid operation.
func (pass *Pass) RefundSession(reason string, now time.Time) (PassMovement, error) {
	if reason == "" {
		return PassMovement{}, fmt.Errorf("pass: reason must not be empty")
	}
	if !pass.CanRefund() {
		return PassMovement{}, fmt.Errorf("pass: cannot refund, no sessions to refund")
	}
	movement := PassMovement{
		passID:    pass.id,
		amount:    1,
		reason:    reason,
		createdAt: now,
	}
	pass.pendingMovements = append(pass.pendingMovements, movement)
	pass.remainingSessions++
	return movement, nil
}

// AdjustSessions moves remainingSessions by delta (positive or
// negative) and appends a movement (amount=delta) to the audit log.
// Returns the created movement. This is the sanctioned way for an
// administrator to change the counter by hand (e.g., a courtesy
// adjustment for a client): the counter and the pass_movements log
// can never drift because both change together in the same
// repository transaction.
//
// Errors if delta is zero, if the resulting counter would fall
// below zero or exceed numOfSessions, or if reason is empty. Unlike
// ConsumeSession, expiry is irrelevant: an admin may restore
// sessions on an expired pass, mirroring the RefundSession
// admin-override policy.
func (pass *Pass) AdjustSessions(delta int, reason string, now time.Time) (PassMovement, error) {
	if delta == 0 {
		return PassMovement{}, &PassValidationError{Field: "delta"}
	}
	if reason == "" {
		return PassMovement{}, fmt.Errorf("pass: reason must not be empty")
	}
	adjusted := pass.remainingSessions + delta
	if adjusted < 0 || adjusted > pass.numOfSessions {
		return PassMovement{}, &PassValidationError{Field: "remaining_sessions"}
	}
	movement := PassMovement{
		passID:    pass.id,
		amount:    delta,
		reason:    reason,
		createdAt: now,
	}
	pass.pendingMovements = append(pass.pendingMovements, movement)
	pass.remainingSessions = adjusted
	return movement, nil
}

// PassRepository is the persistence contract for Pass (and its
// PassMovement children). Implemented by
// internal/repository/postgres.
type PassRepository interface {
	Create(ctx context.Context, pass *Pass) (int, error)

	// Update writes the pass row and flushes its pending movements in
	// a single transaction, then clears them from the aggregate.
	// Persisting both together is deliberate: it is the only thing
	// stopping remaining_sessions and the pass_movements audit log
	// from drifting apart when a caller forgets one of the two.
	//
	// `expectedUpdatedAt` is an optimistic-lock guard: the row's
	// `updated_at` column must match this value at write time. When
	// the row's timestamp has drifted (because another caller
	// mutated the pass between our read and our write), RowsAffected
	// is 0 and the call returns ErrPassStateChanged. Use cases
	// capture the snapshot right after the load and pass it
	// unchanged. For brand-new passes with no prior read (e.g.
	// Create flows), pass time.Time{} (zero value) to skip the
	// guard: a zero `updated_at` column only exists on a row we just
	// INSERTed via Create, so the check `updated_at = '0001-01-01
	// 00:00:00+00:00'` would not match a concurrent insert unless
	// the caller explicitly wants that. In practice Create callers
	// never call Update — the guard is for the post-load path.
	Update(ctx context.Context, pass *Pass, expectedUpdatedAt time.Time) error

	GetByID(ctx context.Context, id int) (*Pass, error)
	GetByIDForUpdate(ctx context.Context, id int) (*Pass, error)
	ListAll(ctx context.Context, limit, offset int) ([]*Pass, error)
	ListByOwner(ctx context.Context, userID, limit, offset int) ([]*Pass, error)
	ListByPaid(ctx context.Context, isPaid bool, limit, offset int) ([]*Pass, error)
}
