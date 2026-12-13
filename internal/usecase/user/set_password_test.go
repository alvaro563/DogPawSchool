package user

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"dogpaw/internal/domain"
)

// --- Stubs: hasher / verifier fakes so tests never pay for bcrypt ---

type stubHasher struct {
	hash func(plain string) (string, error)
}

func (s *stubHasher) Hash(plain string) (string, error) {
	if s.hash != nil {
		return s.hash(plain)
	}
	return "hashed:" + plain, nil
}

type stubVerifier struct {
	verify func(hash, plain string) error
}

func (s *stubVerifier) Verify(hash, plain string) error {
	if s.verify != nil {
		return s.verify(hash, plain)
	}
	return errors.New("mismatch")
}

// --- Helpers ---

func setPasswordFixedNow() time.Time {
	return time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC)
}

// --- Input validation tests ---

func TestSetPasswordInput_Factory(t *testing.T) {
	t.Parallel()

	scenarios := []struct {
		name          string
		factory       func() (SetPasswordInput, error)
		expectedField string
	}{
		{
			name: "zero_user_id",
			factory: func() (SetPasswordInput, error) {
				return NewSetPasswordInput(0, "newpassword", nil)
			},
			expectedField: "user_id",
		},
		{
			name: "negative_user_id",
			factory: func() (SetPasswordInput, error) {
				return NewSetPasswordInput(-2, "newpassword", nil)
			},
			expectedField: "user_id",
		},
		{
			name: "short_new_password",
			factory: func() (SetPasswordInput, error) {
				return NewSetPasswordInput(42, "short", nil)
			},
			expectedField: "new_password",
		},
		{
			name: "long_new_password_over_bcrypt_limit",
			factory: func() (SetPasswordInput, error) {
				return NewSetPasswordInput(42, string(make([]byte, 73)), nil)
			},
			expectedField: "new_password",
		},
	}

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			_, err := scenario.factory()
			require.Error(t, err)
			var verr *ValidationError
			assert.True(t, errors.As(err, &verr))
			assert.Equal(t, scenario.expectedField, verr.Field)
		})
	}

	t.Run("valid_input_binds_now", func(t *testing.T) {
		t.Parallel()
		in, err := NewSetPasswordInput(42, "new-secure-password", func() time.Time { return setPasswordFixedNow() })
		require.NoError(t, err)
		assert.Equal(t, 42, in.UserID())
		assert.Equal(t, "new-secure-password", in.NewPassword())
		assert.Equal(t, setPasswordFixedNow(), in.Now())
	})

	t.Run("nil_now_defaults_to_time_now", func(t *testing.T) {
		t.Parallel()
		before := time.Now()
		in, err := NewSetPasswordInput(42, "new-secure-password", nil)
		require.NoError(t, err)
		assert.False(t, in.Now().Before(before), "now must be defaulted, not zero")
	})
}

func TestMustNewSetPasswordInput_panics_on_validation_error(t *testing.T) {
	t.Parallel()
	assert.Panics(t, func() {
		MustNewSetPasswordInput(0, "newpassword", nil)
	})
}

// --- Execute tests ---

func TestSetPassword_Success(t *testing.T) {
	t.Parallel()

	target := newTestUser(42)
	oldTokenVersion := target.TokenVersion()

	var updated *domain.User
	var updateCalled bool
	repo := &mockUserRepository{
		getByID: func(_ context.Context, id int) (*domain.User, error) {
			assert.Equal(t, 42, id)
			return target, nil
		},
		update: func(_ context.Context, u *domain.User) error {
			updateCalled = true
			updated = u
			assert.NotEqual(t, "hashed_pw_60chars_xxxxxxxxxxxxxxxxxxxxxxxxxxxx", u.Password(), "password hash must be replaced")
			assert.Equal(t, "hashed:new-secure-password", u.Password())
			assert.Equal(t, oldTokenVersion+1, u.TokenVersion(), "token_version must be bumped so outstanding JWTs die")
			assert.Equal(t, setPasswordFixedNow(), u.UpdatedAt(), "updatedAt must be bumped")
			return nil
		},
	}
	hasher := &stubHasher{hash: func(plain string) (string, error) {
		assert.Equal(t, "new-secure-password", plain)
		return "hashed:new-secure-password", nil
	}}

	uc := NewSetPasswordUseCase(repo, hasher, &stubVerifier{})
	out, err := uc.Execute(context.Background(), MustNewSetPasswordInput(42, "new-secure-password", func() time.Time { return setPasswordFixedNow() }))

	require.NoError(t, err)
	assert.Equal(t, 42, out.ID)
	assert.True(t, updateCalled)
	assert.Same(t, target, updated, "the same domain object must be passed to Update")
}

// An inactive user's password can be reset: the admin may want to
// prepare the account before reactivating it, and is_active gates
// login anyway.
func TestSetPassword_InactiveUserIsAllowed(t *testing.T) {
	t.Parallel()

	target := newTestUser(42)
	target.Deactivate()

	var updateCalled bool
	repo := &mockUserRepository{
		getByID: func(_ context.Context, _ int) (*domain.User, error) { return target, nil },
		update:  func(_ context.Context, _ *domain.User) error { updateCalled = true; return nil },
	}
	uc := NewSetPasswordUseCase(repo, &stubHasher{}, &stubVerifier{})

	_, err := uc.Execute(context.Background(), MustNewSetPasswordInput(42, "new-secure-password", func() time.Time { return setPasswordFixedNow() }))
	require.NoError(t, err)
	assert.True(t, updateCalled, "an inactive target must not block the reset")
}

func TestSetPassword_SamePassword(t *testing.T) {
	t.Parallel()

	repo := &mockUserRepository{
		getByID: func(_ context.Context, _ int) (*domain.User, error) { return newTestUser(42), nil },
	}
	verifier := &stubVerifier{verify: func(_, _ string) error { return nil }}
	var updateCalled bool
	repo.update = func(_ context.Context, _ *domain.User) error { updateCalled = true; return nil }
	uc := NewSetPasswordUseCase(repo, &stubHasher{}, verifier)

	_, err := uc.Execute(context.Background(), MustNewSetPasswordInput(42, "already-current-pw", func() time.Time { return setPasswordFixedNow() }))

	assert.ErrorIs(t, err, ErrSamePassword)
	assert.False(t, updateCalled, "a no-op reset must not reach the repository")
}

func TestSetPassword_NotFound(t *testing.T) {
	t.Parallel()

	repo := &mockUserRepository{
		getByID: func(_ context.Context, _ int) (*domain.User, error) { return nil, nil },
	}
	uc := NewSetPasswordUseCase(repo, &stubHasher{}, &stubVerifier{})

	_, err := uc.Execute(context.Background(), MustNewSetPasswordInput(99, "new-secure-password", func() time.Time { return setPasswordFixedNow() }))
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestSetPassword_RepoErrorOnGetIsWrapped(t *testing.T) {
	t.Parallel()

	repoErr := errors.New("db timeout")
	repo := &mockUserRepository{
		getByID: func(_ context.Context, _ int) (*domain.User, error) { return nil, repoErr },
	}
	uc := NewSetPasswordUseCase(repo, &stubHasher{}, &stubVerifier{})

	_, err := uc.Execute(context.Background(), MustNewSetPasswordInput(42, "new-secure-password", func() time.Time { return setPasswordFixedNow() }))
	require.Error(t, err)
	assert.True(t, errors.Is(err, repoErr))
	assert.Contains(t, err.Error(), "get user 42:")
}

func TestSetPassword_HasherFailureIsWrapped(t *testing.T) {
	t.Parallel()

	hashErr := errors.New("bcrypt unavailable")
	repo := &mockUserRepository{
		getByID: func(_ context.Context, _ int) (*domain.User, error) { return newTestUser(42), nil },
	}
	hasher := &stubHasher{hash: func(string) (string, error) { return "", hashErr }}
	uc := NewSetPasswordUseCase(repo, hasher, &stubVerifier{})

	_, err := uc.Execute(context.Background(), MustNewSetPasswordInput(42, "new-secure-password", func() time.Time { return setPasswordFixedNow() }))
	require.Error(t, err)
	assert.True(t, errors.Is(err, hashErr))
	assert.Contains(t, err.Error(), "hash new password")
}

func TestSetPassword_RepoErrorOnUpdateIsWrapped(t *testing.T) {
	t.Parallel()

	updateErr := errors.New("connection refused")
	repo := &mockUserRepository{
		getByID: func(_ context.Context, _ int) (*domain.User, error) { return newTestUser(42), nil },
		update:  func(_ context.Context, _ *domain.User) error { return updateErr },
	}
	uc := NewSetPasswordUseCase(repo, &stubHasher{}, &stubVerifier{})

	_, err := uc.Execute(context.Background(), MustNewSetPasswordInput(42, "new-secure-password", func() time.Time { return setPasswordFixedNow() }))
	require.Error(t, err)
	assert.True(t, errors.Is(err, updateErr))
	assert.Contains(t, err.Error(), "update user 42:")
}
