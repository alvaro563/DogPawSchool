package user

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewDeleteUserInput(t *testing.T) {
	t.Parallel()
	t.Run("zero_id", func(t *testing.T) {
		t.Parallel()
		_, err := NewDeleteUserInput(0)
		require.Error(t, err)
		var verr *ValidationError
		assert.True(t, errors.As(err, &verr), "expected *ValidationError, got %T", err)
		assert.Equal(t, "id", verr.Field)
	})
	t.Run("negative_id", func(t *testing.T) {
		t.Parallel()
		_, err := NewDeleteUserInput(-5)
		require.Error(t, err)
		var verr *ValidationError
		assert.True(t, errors.As(err, &verr))
		assert.Equal(t, "id", verr.Field)
	})
}

func TestDeleteUserUseCase_Execute(t *testing.T) {
	t.Parallel()
	t.Run("happy_path", func(t *testing.T) {
		t.Parallel()
		var capturedID int
		repo := &mockUserRepository{
			delete: func(_ context.Context, id int) error {
				capturedID = id
				return nil
			},
		}
		uc := NewDeleteUserUseCase(repo)
		out, err := uc.Execute(context.Background(), MustNewDeleteUserInput(42))
		require.NoError(t, err)
		assert.Equal(t, DeleteUserOutput{}, out)
		assert.Equal(t, 42, capturedID)
	})

	t.Run("not_found_passes_through", func(t *testing.T) {
		t.Parallel()
		repo := &mockUserRepository{
			delete: func(_ context.Context, _ int) error {
				return ErrNotFound
			},
		}
		uc := NewDeleteUserUseCase(repo)
		_, err := uc.Execute(context.Background(), MustNewDeleteUserInput(9999))
		assert.ErrorIs(t, err, ErrNotFound, "the repo's ErrNotFound must reach the handler so it maps to 404")
	})

	t.Run("repo_error_is_wrapped", func(t *testing.T) {
		t.Parallel()
		repoErr := errors.New("connection lost")
		repo := &mockUserRepository{
			delete: func(_ context.Context, _ int) error {
				return repoErr
			},
		}
		uc := NewDeleteUserUseCase(repo)
		_, err := uc.Execute(context.Background(), MustNewDeleteUserInput(1))
		require.Error(t, err)
		assert.True(t, errors.Is(err, repoErr))
		assert.Contains(t, err.Error(), "delete user:")
	})
}
