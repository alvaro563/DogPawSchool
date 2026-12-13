package user

import (
	"context"
	"fmt"
	"time"

	"dogpaw/internal/domain"
)

// PasswordHasher turns a plaintext password into a storage-safe hash.
// Defined here (not imported from the auth package) because Go
// conventions place the interface where it is consumed: this package
// needs Hash only, and depending on auth's contract would drag the
// verifier along for every stub that implements it. Implemented by
// crypto.BcryptHasher (internal/crypto).
type PasswordHasher interface {
	Hash(plain string) (string, error)
}

// PasswordVerifier checks a plaintext password against a previously
// stored hash. SetPasswordUseCase uses it only to reject a "reset"
// that would leave the password unchanged. Implemented by
// crypto.BcryptHasher (internal/crypto).
type PasswordVerifier interface {
	Verify(hash, plain string) error
}

// SetPasswordInput is the validated command for an admin to replace
// another user's password. All fields are private: the only way to
// obtain a value is NewSetPasswordInput.
type SetPasswordInput struct {
	userID      int
	newPassword string
	now         time.Time
}

func (in SetPasswordInput) UserID() int         { return in.userID }
func (in SetPasswordInput) NewPassword() string { return in.newPassword }
func (in SetPasswordInput) Now() time.Time      { return in.now }

// NewSetPasswordInput validates the fields. The user id must be
// positive; the new password must be at least 8 characters (policy
// baseline) and at most 72 (bcrypt input limit). The bounds mirror
// auth.NewChangePasswordInput so both password endpoints reject the
// same values. A nil now provider defaults to time.Now.
func NewSetPasswordInput(userID int, newPassword string, now func() time.Time) (SetPasswordInput, error) {
	if userID <= 0 {
		return SetPasswordInput{}, &ValidationError{Field: "user_id"}
	}
	if len(newPassword) < 8 {
		return SetPasswordInput{}, &ValidationError{Field: "new_password"}
	}
	if len(newPassword) > 72 {
		return SetPasswordInput{}, &ValidationError{Field: "new_password"}
	}
	if now == nil {
		now = time.Now
	}
	return SetPasswordInput{
		userID:      userID,
		newPassword: newPassword,
		now:         now(),
	}, nil
}

// MustNewSetPasswordInput is like NewSetPasswordInput but panics on
// error. Intended for tests where inputs are known valid.
func MustNewSetPasswordInput(userID int, newPassword string, now func() time.Time) SetPasswordInput {
	in, err := NewSetPasswordInput(userID, newPassword, now)
	if err != nil {
		panic(err)
	}
	return in
}

// SetPasswordOutput carries the post-mutation user id. No tokens are
// emitted: unlike the self-service ChangePasswordUseCase (auth), the
// session user is the ADMIN, not the target — the admin's cookies
// must not be re-issued. The target user's outstanding tokens die on
// their next request via the token_version bump.
type SetPasswordOutput struct {
	ID int
}

// SetPasswordUseCase replaces a user's password on an admin's
// behalf. No old password is required: identity is established by the
// AdminRequired middleware, not by knowledge of the secret. The flow is:
//
//  1. Load the target user by ID.
//  2. Reject if the new password matches the stored hash (no-op reset).
//  3. Hash the new password.
//  4. Update the user's password and bump updatedAt + token_version.
//  5. Persist via repository.
//
// Inactive users are allowed: an admin may want to reset a password
// before reactivating the account, and is_active gates login anyway.
type SetPasswordUseCase struct {
	userRepo domain.UserRepository
	hasher   PasswordHasher
	verifier PasswordVerifier
}

func NewSetPasswordUseCase(
	userRepo domain.UserRepository,
	hasher PasswordHasher,
	verifier PasswordVerifier,
) *SetPasswordUseCase {
	return &SetPasswordUseCase{
		userRepo: userRepo,
		hasher:   hasher,
		verifier: verifier,
	}
}

func (uc *SetPasswordUseCase) Execute(ctx context.Context, input SetPasswordInput) (SetPasswordOutput, error) {
	user, err := uc.userRepo.GetByID(ctx, input.UserID())
	if err != nil {
		return SetPasswordOutput{}, fmt.Errorf("get user %d: %w", input.UserID(), err)
	}
	if user == nil {
		return SetPasswordOutput{}, ErrNotFound
	}

	// A successful verify means the "new" password already unlocks
	// the account: the reset would be a silent no-op. Rejected with
	// 409 so the admin knows to pick a different one.
	if err := uc.verifier.Verify(user.Password(), input.NewPassword()); err == nil {
		return SetPasswordOutput{}, ErrSamePassword
	}

	hashedPw, err := uc.hasher.Hash(input.NewPassword())
	if err != nil {
		return SetPasswordOutput{}, fmt.Errorf("hash new password: %w", err)
	}

	user.SetPassword(hashedPw)
	user.IncrementTokenVersion()
	user.MarkUpdated(input.Now())

	if err := uc.userRepo.Update(ctx, user); err != nil {
		return SetPasswordOutput{}, fmt.Errorf("update user %d: %w", input.UserID(), err)
	}
	return SetPasswordOutput{ID: user.ID()}, nil
}
