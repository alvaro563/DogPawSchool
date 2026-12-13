package user

import (
	"context"
	"fmt"

	"dogpaw/internal/domain"
)

// ListUsersInput is the validated paginated request for listing every
// user (admin view). The pagination is already normalized by the
// factory.
type ListUsersInput struct {
	limit  int
	offset int
}

func (in ListUsersInput) Limit() int  { return in.limit }
func (in ListUsersInput) Offset() int { return in.offset }

// NewListUsersInput normalizes pagination. The error is always nil for
// pure-pagination inputs; it is returned to keep the factory signature
// uniform across the package.
func NewListUsersInput(limit, offset int) (ListUsersInput, error) {
	limit, offset = normalizePagination(limit, offset)
	return ListUsersInput{limit: limit, offset: offset}, nil
}

// MustNewListUsersInput panics on error. For tests.
func MustNewListUsersInput(limit, offset int) ListUsersInput {
	in, err := NewListUsersInput(limit, offset)
	if err != nil {
		panic(err)
	}
	return in
}

// ListUsersOutput carries the page of users.
type ListUsersOutput struct {
	Users []*domain.User
}

// ListUsersUseCase loads a paginated slice of users for the admin
// view. No filters are applied at the use case layer; the caller is
// expected to do further client-side filtering if needed.
type ListUsersUseCase struct {
	repo domain.UserRepository
}

func NewListUsersUseCase(repo domain.UserRepository) *ListUsersUseCase {
	return &ListUsersUseCase{repo: repo}
}

func (uc *ListUsersUseCase) Execute(ctx context.Context, input ListUsersInput) (ListUsersOutput, error) {
	users, err := uc.repo.ListAllPaged(ctx, input.Limit(), input.Offset())
	if err != nil {
		return ListUsersOutput{}, fmt.Errorf("list users: %w", err)
	}
	return ListUsersOutput{Users: users}, nil
}

// ListByIsActiveInput is the validated paginated request for listing
// users filtered by the is_active flag (admin view). Mirrors the
// dogs' ListByIsActive so the admin panel gets the same
// active/inactive split for both entities.
type ListByIsActiveInput struct {
	isActive bool
	limit    int
	offset   int
}

func (in ListByIsActiveInput) IsActive() bool { return in.isActive }
func (in ListByIsActiveInput) Limit() int     { return in.limit }
func (in ListByIsActiveInput) Offset() int    { return in.offset }

// NewListByIsActiveInput normalizes pagination. The error is always
// nil; it is returned to keep the factory signature uniform across
// the package.
func NewListByIsActiveInput(isActive bool, limit, offset int) (ListByIsActiveInput, error) {
	limit, offset = normalizePagination(limit, offset)
	return ListByIsActiveInput{isActive: isActive, limit: limit, offset: offset}, nil
}

// MustNewListByIsActiveInput panics on error. For tests.
func MustNewListByIsActiveInput(isActive bool, limit, offset int) ListByIsActiveInput {
	in, err := NewListByIsActiveInput(isActive, limit, offset)
	if err != nil {
		panic(err)
	}
	return in
}

// ListByIsActiveOutput carries the page of users.
type ListByIsActiveOutput struct {
	Users []*domain.User
}

// ListByIsActiveUseCase loads a paginated slice of users whose
// is_active matches the requested value. Backs the admin panel's
// split between the active Users screen and the inactive users
// screen.
type ListByIsActiveUseCase struct {
	repo domain.UserRepository
}

func NewListByIsActiveUseCase(repo domain.UserRepository) *ListByIsActiveUseCase {
	return &ListByIsActiveUseCase{repo: repo}
}

func (uc *ListByIsActiveUseCase) Execute(ctx context.Context, input ListByIsActiveInput) (ListByIsActiveOutput, error) {
	users, err := uc.repo.ListByIsActive(ctx, input.IsActive(), input.Limit(), input.Offset())
	if err != nil {
		return ListByIsActiveOutput{}, fmt.Errorf("list users by is_active: %w", err)
	}
	return ListByIsActiveOutput{Users: users}, nil
}
