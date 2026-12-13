package user

import (
	"context"
	"fmt"

	"dogpaw/internal/domain"
)

// DeleteUserInput is the validated command to hard-delete a user.
// Only NewDeleteUserInput can construct one.
type DeleteUserInput struct {
	id int
}

func (in DeleteUserInput) ID() int { return in.id }

// NewDeleteUserInput validates id > 0.
func NewDeleteUserInput(id int) (DeleteUserInput, error) {
	if id <= 0 {
		return DeleteUserInput{}, &ValidationError{Field: "id"}
	}
	return DeleteUserInput{id: id}, nil
}

// MustNewDeleteUserInput panics on validation error. For tests.
func MustNewDeleteUserInput(id int) DeleteUserInput {
	in, err := NewDeleteUserInput(id)
	if err != nil {
		panic(err)
	}
	return in
}

// DeleteUserOutput is empty: a successful delete returns no payload.
type DeleteUserOutput struct{}

// DeleteUserUseCase removes a user row by id (hard delete — the
// off-boarding alternative to Deactivate, which only flips
// is_active). Associated rows are removed by the database's ON
// DELETE CASCADE foreign keys, per the schema's "clean user
// deletion semantics": dogs.user_id, passes.user_id and
// invitations.created_by cascade directly, and each dog's
// reservations / dog_incompatibilities cascade from the dog delete.
type DeleteUserUseCase struct {
	repo domain.UserRepository
}

func NewDeleteUserUseCase(repo domain.UserRepository) *DeleteUserUseCase {
	return &DeleteUserUseCase{repo: repo}
}

func (uc *DeleteUserUseCase) Execute(ctx context.Context, input DeleteUserInput) (DeleteUserOutput, error) {
	if err := uc.repo.Delete(ctx, input.ID()); err != nil {
		return DeleteUserOutput{}, fmt.Errorf("delete user: %w", err)
	}
	return DeleteUserOutput{}, nil
}
