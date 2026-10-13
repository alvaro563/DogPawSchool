package pass

import (
	"context"
	"errors"
	"fmt"
	"time"

	"dogpaw/internal/domain"
)

// AdjustPassSessionsInput is the validated command to manually
// move a pass's remaining-sessions counter by delta (positive or
// negative). Admin-only; the caller is responsible for enforcing
// authorization at the handler layer.
type AdjustPassSessionsInput struct {
	id    int
	delta int
}

func (in AdjustPassSessionsInput) ID() int    { return in.id }
func (in AdjustPassSessionsInput) Delta() int { return in.delta }

// NewAdjustPassSessionsInput validates id > 0 and a non-zero delta:
// a zero delta is a no-op that must not produce an audit movement.
// The counter bounds (0..numOfSessions) are enforced by the domain.
func NewAdjustPassSessionsInput(id, delta int) (AdjustPassSessionsInput, error) {
	if id <= 0 {
		return AdjustPassSessionsInput{}, &ValidationError{Field: "id"}
	}
	if delta == 0 {
		return AdjustPassSessionsInput{}, &ValidationError{Field: "delta"}
	}
	return AdjustPassSessionsInput{id: id, delta: delta}, nil
}

// MustNewAdjustPassSessionsInput panics on validation error. For tests.
func MustNewAdjustPassSessionsInput(id, delta int) AdjustPassSessionsInput {
	in, err := NewAdjustPassSessionsInput(id, delta)
	if err != nil {
		panic(err)
	}
	return in
}

// AdjustPassSessionsOutput carries the post-mutation pass. The full
// domain object is returned so the handler can serialize it
// directly.
type AdjustPassSessionsOutput struct {
	Pass *domain.Pass
}

// AdjustPassSessionsUseCase manually moves a pass's remaining
// sessions counter, appending an audit movement so the counter and
// the pass_movements log stay in lockstep. Implemented as a
// load-mutate-persist flow (like SetPassPaidUseCase) so the
// optimistic-lock guard and the movement flush share one
// transaction.
type AdjustPassSessionsUseCase struct {
	repo domain.PassRepository
}

func NewAdjustPassSessionsUseCase(repo domain.PassRepository) *AdjustPassSessionsUseCase {
	return &AdjustPassSessionsUseCase{repo: repo}
}

func (uc *AdjustPassSessionsUseCase) Execute(ctx context.Context, input AdjustPassSessionsInput) (AdjustPassSessionsOutput, error) {
	pass, err := uc.repo.GetByID(ctx, input.ID())
	if err != nil {
		return AdjustPassSessionsOutput{}, fmt.Errorf("get pass %d: %w", input.ID(), err)
	}
	if pass == nil {
		return AdjustPassSessionsOutput{}, ErrNotFound
	}

	if _, err := pass.AdjustSessions(input.Delta(), "ajuste manual", time.Now()); err != nil {
		var passValidationErr *domain.PassValidationError
		if errors.As(err, &passValidationErr) {
			return AdjustPassSessionsOutput{}, &ValidationError{Field: passValidationErr.Field}
		}
		return AdjustPassSessionsOutput{}, err
	}

	// Snapshot the pass updated_at for the SQL guard. AdjustSessions
	// does not touch updatedAt, so this value is unchanged from the
	// initial GetByID.
	passUpdatedAt := pass.UpdatedAt()

	if err := uc.repo.Update(ctx, pass, passUpdatedAt); err != nil {
		return AdjustPassSessionsOutput{}, fmt.Errorf("update pass %d: %w", input.ID(), err)
	}

	// Re-fetch to surface the post-update updatedAt (set by the DB
	// trigger on every UPDATE). Without this, the response would
	// carry the pre-update updatedAt from the in-memory pass.
	updatedPass, err := uc.repo.GetByID(ctx, input.ID())
	if err != nil {
		return AdjustPassSessionsOutput{}, fmt.Errorf("get updated pass %d: %w", input.ID(), err)
	}
	return AdjustPassSessionsOutput{Pass: updatedPass}, nil
}
