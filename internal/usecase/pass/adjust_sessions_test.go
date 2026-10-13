package pass

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"dogpaw/internal/domain"
)

func newTestPassWithRemaining(id, remaining int) *domain.Pass {
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)
	return domain.MustNewPass(id, 10, remaining, 100, domain.PassGeneric, 1, now, now, nil, false)
}

func TestAdjustPassSessionsUseCase_Success_Grant(t *testing.T) {
	t.Parallel()
	original := newTestPassWithRemaining(1, 9)
	var saved *domain.Pass
	repo := &mockPassRepository{
		getByID: func(ctx context.Context, id int) (*domain.Pass, error) {
			return original, nil
		},
		update: func(ctx context.Context, pass *domain.Pass, _ time.Time) error {
			saved = pass
			return nil
		},
	}
	uc := NewAdjustPassSessionsUseCase(repo)
	in := MustNewAdjustPassSessionsInput(1, 1)
	output, err := uc.Execute(context.Background(), in)
	assert.NoError(t, err)
	assert.NotNil(t, output.Pass)
	assert.Equal(t, 10, output.Pass.RemainingSessions())
	assert.NotNil(t, saved)
	assert.Equal(t, 10, saved.RemainingSessions())
	assert.Len(t, saved.PendingMovements(), 1)
	assert.Equal(t, 1, saved.PendingMovements()[0].Amount())
	assert.Equal(t, "ajuste manual", saved.PendingMovements()[0].Reason())
}

func TestAdjustPassSessionsUseCase_Success_TakeAway(t *testing.T) {
	t.Parallel()
	original := newTestPassWithRemaining(1, 10)
	var saved *domain.Pass
	repo := &mockPassRepository{
		getByID: func(ctx context.Context, id int) (*domain.Pass, error) {
			return original, nil
		},
		update: func(ctx context.Context, pass *domain.Pass, _ time.Time) error {
			saved = pass
			return nil
		},
	}
	uc := NewAdjustPassSessionsUseCase(repo)
	in := MustNewAdjustPassSessionsInput(1, -1)
	output, err := uc.Execute(context.Background(), in)
	assert.NoError(t, err)
	assert.Equal(t, 9, output.Pass.RemainingSessions())
	assert.NotNil(t, saved)
	assert.Equal(t, 9, saved.RemainingSessions())
	assert.Len(t, saved.PendingMovements(), 1)
	assert.Equal(t, -1, saved.PendingMovements()[0].Amount())
}

func TestAdjustPassSessionsUseCase_DomainRange_ValidationError(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		remaining int
		delta     int
	}{
		{"below_zero", 0, -1},
		{"above_total", 10, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := newTestPassWithRemaining(1, tc.remaining)
			repo := &mockPassRepository{
				getByID: func(ctx context.Context, id int) (*domain.Pass, error) {
					return original, nil
				},
				update: func(_ context.Context, _ *domain.Pass, _ time.Time) error {
					t.Fatal("update must not be called when the range check fails")
					return nil
				},
			}
			uc := NewAdjustPassSessionsUseCase(repo)
			_, err := uc.Execute(context.Background(), MustNewAdjustPassSessionsInput(1, tc.delta))
			assertValidationError(t, err, "remaining_sessions")
		})
	}
}

func TestAdjustPassSessionsUseCase_NotFound(t *testing.T) {
	t.Parallel()
	repo := &mockPassRepository{
		getByID: func(ctx context.Context, id int) (*domain.Pass, error) {
			return nil, nil
		},
		update: func(_ context.Context, _ *domain.Pass, _ time.Time) error {
			t.Fatal("update should not be called when pass is missing")
			return nil
		},
	}
	uc := NewAdjustPassSessionsUseCase(repo)
	_, err := uc.Execute(context.Background(), MustNewAdjustPassSessionsInput(99, 1))
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestAdjustPassSessionsUseCase_RepoError_OnGet(t *testing.T) {
	t.Parallel()
	repo := &mockPassRepository{
		getByID: func(ctx context.Context, id int) (*domain.Pass, error) {
			return nil, sentinelErr
		},
	}
	uc := NewAdjustPassSessionsUseCase(repo)
	_, err := uc.Execute(context.Background(), MustNewAdjustPassSessionsInput(1, 1))
	assert.Error(t, err)
	assert.ErrorIs(t, err, sentinelErr)
	assert.Contains(t, err.Error(), "get pass 1")
}

func TestAdjustPassSessionsUseCase_RepoError_OnUpdate(t *testing.T) {
	t.Parallel()
	repo := &mockPassRepository{
		getByID: func(ctx context.Context, id int) (*domain.Pass, error) {
			return newTestPassWithRemaining(1, 10), nil
		},
		update: func(ctx context.Context, pass *domain.Pass, _ time.Time) error {
			return sentinelErr
		},
	}
	uc := NewAdjustPassSessionsUseCase(repo)
	_, err := uc.Execute(context.Background(), MustNewAdjustPassSessionsInput(1, -1))
	assert.Error(t, err)
	assert.ErrorIs(t, err, sentinelErr)
	assert.Contains(t, err.Error(), "update pass 1")
}

func TestAdjustPassSessionsUseCase_RepoError_OnGetUpdated(t *testing.T) {
	t.Parallel()
	callCount := 0
	repo := &mockPassRepository{
		getByID: func(ctx context.Context, id int) (*domain.Pass, error) {
			callCount++
			if callCount == 1 {
				return newTestPassWithRemaining(1, 10), nil
			}
			return nil, sentinelErr
		},
		update: func(ctx context.Context, pass *domain.Pass, _ time.Time) error {
			return nil
		},
	}
	uc := NewAdjustPassSessionsUseCase(repo)
	_, err := uc.Execute(context.Background(), MustNewAdjustPassSessionsInput(1, -1))
	assert.Error(t, err)
	assert.ErrorIs(t, err, sentinelErr)
	assert.Contains(t, err.Error(), "get updated pass 1")
}

func TestNewAdjustPassSessionsInput_InvalidID(t *testing.T) {
	t.Parallel()
	for _, id := range []int{0, -1} {
		_, err := NewAdjustPassSessionsInput(id, 1)
		assertValidationError(t, err, "id")
	}
}

func TestNewAdjustPassSessionsInput_ZeroDelta(t *testing.T) {
	t.Parallel()
	_, err := NewAdjustPassSessionsInput(1, 0)
	assertValidationError(t, err, "delta")
}
