package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"dogpaw/internal/domain"
)

// userSelectClause is the 7-column projection reused by every read
// method. Keep the column order in lockstep with scanUser. The
// password column is included so we can reconstruct the full
// *domain.User aggregate; the handler is responsible for stripping it
// from the wire response.
const userSelectClause = `SELECT id, name, email, password, role, is_active, token_version
	FROM users`

// UserRepository is the postgres implementation of domain.UserRepository.
type UserRepository struct {
	db *sql.DB
}

func NewUserRepository(db *sql.DB) *UserRepository {
	return &UserRepository{db: db}
}

// Create inserts a new user. The database assigns the id via
// GENERATED ALWAYS AS IDENTITY. A unique violation on the email column
// is mapped to domain.ErrDuplicateEmail; any other postgres error is
// wrapped with context.
func (repo *UserRepository) Create(ctx context.Context, user *domain.User) (int, error) {
	const query = `
		INSERT INTO users (name, email, password, role, is_active, token_version)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id
	`
	var id int
	err := runner(ctx, repo.db).QueryRowContext(ctx, query,
		user.Name(), user.Email(), user.Password(), string(user.Role()), user.IsActive(), user.TokenVersion(),
	).Scan(&id)
	if err != nil {
		return 0, mapUserUniqueError(err, "create user")
	}
	return id, nil
}

// GetByID fetches a single user by id. Returns domain.ErrNotFound when
// no row matches.
func (repo *UserRepository) GetByID(ctx context.Context, id int) (*domain.User, error) {
	query := userSelectClause + ` WHERE id = $1`
	row := runner(ctx, repo.db).QueryRowContext(ctx, query, id)
	user, err := scanUser(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get user %d: %w", id, err)
	}
	return user, nil
}

// GetByIDs fetches multiple users by id in a single round-trip using
// WHERE id = ANY($1::int[]). Order of the returned slice is NOT
// guaranteed to match the input order — callers that need a stable
// index should build a map[ID]*User. An empty input returns an empty
// (non-nil) slice and skips the query, matching the pattern used by
// the dog and pass repositories. Ids that do not exist are silently
// dropped (the caller's responsibility to ensure the ids are valid).
func (repo *UserRepository) GetByIDs(ctx context.Context, ids []int) ([]*domain.User, error) {
	if len(ids) == 0 {
		return []*domain.User{}, nil
	}
	query := userSelectClause + ` WHERE id = ANY($1::int[]) ORDER BY id ASC`
	return repo.queryUsers(ctx, query, ids)
}

// GetByEmail fetches a single user by email. Case-insensitive: the
// email is lower-cased before the query (matching the functional
// UNIQUE index idx_users_email_lower created in migration 000017).
// Returns domain.ErrNotFound when no row matches.
func (repo *UserRepository) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	query := userSelectClause + ` WHERE lower(email) = $1`
	row := runner(ctx, repo.db).QueryRowContext(ctx, query, strings.ToLower(strings.TrimSpace(email)))
	user, err := scanUser(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get user by email: %w", err)
	}
	return user, nil
}

// Update persists the mutable fields (name, email, password, is_active,
// token_version) of the user. Returns domain.ErrNotFound if no row
// matches the id; domain.ErrDuplicateEmail if the new email is already in
// use by another user.
func (repo *UserRepository) Update(ctx context.Context, user *domain.User) error {
	const query = `
		UPDATE users
		SET name = $1, email = $2, password = $3, is_active = $4, token_version = $5
		WHERE id = $6
	`
	queryResult, err := runner(ctx, repo.db).ExecContext(ctx, query,
		user.Name(), user.Email(), user.Password(), user.IsActive(), user.TokenVersion(), user.ID(),
	)
	if err != nil {
		return mapUserUniqueError(err, "update user")
	}
	rowsAffected, err := queryResult.RowsAffected()
	if err != nil {
		return fmt.Errorf("update user: rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListAll returns every user in the table, ordered by id ascending. No
// pagination — callers that need bounded result sets must use
// ListAllPaged. Intended for batch jobs and exports; not safe for
// unbounded user growth.
func (repo *UserRepository) ListAll(ctx context.Context) ([]*domain.User, error) {
	query := userSelectClause + ` ORDER BY id ASC`
	return repo.queryUsers(ctx, query)
}

// ListAllPaged returns a paginated slice of users, ordered by id
// ascending. Pagination normalization is the caller's responsibility
// (use case input factories already clamp it).
func (repo *UserRepository) ListAllPaged(ctx context.Context, limit, offset int) ([]*domain.User, error) {
	query := userSelectClause + ` ORDER BY id ASC LIMIT $1 OFFSET $2`
	return repo.queryUsers(ctx, query, limit, offset)
}

// ListByIsActive returns a paginated slice of users whose is_active
// matches the requested value, ordered by id ascending. Mirrors the
// dogs' ListByIsActive: backs the admin panel's split between the
// active Users screen and the inactive users screen. Returns a
// non-nil empty slice on no rows.
func (repo *UserRepository) ListByIsActive(ctx context.Context, isActive bool, limit, offset int) ([]*domain.User, error) {
	query := userSelectClause + ` WHERE is_active = $1 ORDER BY id ASC LIMIT $2 OFFSET $3`
	return repo.queryUsers(ctx, query, isActive, limit, offset)
}

// ListAllEmails returns the email of every user, ordered by id
// ascending. No pagination: intended for admin exports (e.g. bulk
// communications), not for unbounded user growth. Returns a non-nil
// empty slice on no rows.
func (repo *UserRepository) ListAllEmails(ctx context.Context) ([]string, error) {
	const query = `SELECT email FROM users ORDER BY id ASC`
	rows, err := runner(ctx, repo.db).QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query user emails: %w", err)
	}
	defer rows.Close()

	emails := make([]string, 0)
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			return nil, fmt.Errorf("scan user email: %w", err)
		}
		emails = append(emails, email)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows err: %w", err)
	}
	return emails, nil
}

// queryUsers is the shared row-iteration loop for ListAll and
// ListAllPaged. Returns a non-nil empty slice on no rows.
func (repo *UserRepository) queryUsers(ctx context.Context, query string, args ...any) ([]*domain.User, error) {
	rows, err := runner(ctx, repo.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query users: %w", err)
	}
	defer rows.Close()

	users := make([]*domain.User, 0)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows err: %w", err)
	}
	return users, nil
}

// Delete removes a user by id (hard delete — the off-boarding
// alternative to Deactivate's soft delete). ON DELETE CASCADE on
// dogs.user_id, passes.user_id and invitations.created_by removes
// the user's dependent rows; each dog's reservations and
// dog_incompatibilities cascade from the dog delete. Returns
// ErrNotFound if no user with the given id exists.
func (repo *UserRepository) Delete(ctx context.Context, id int) error {
	const query = `DELETE FROM users WHERE id = $1`
	queryResult, err := runner(ctx, repo.db).ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	rowsAffected, err := queryResult.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete user: rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// scanUser reads one user row. The column order MUST match
// userSelectClause. domain.NewUser always constructs a user with
// is_active=true and token_version=0, so the reconstruction
// setter is called only for the fields that can differ from the
// defaults: Deactivate when is_active=false, SetTokenVersion to
// restore the persisted counter.
func scanUser(row rowScanner) (*domain.User, error) {
	var (
		id                       int
		name, email, password    string
		role                     string
		isActive                 bool
		tokenVersion             int
	)
	if err := row.Scan(&id, &name, &email, &password, &role, &isActive, &tokenVersion); err != nil {
		return nil, err
	}
	user, err := domain.NewUser(id, name, email, password, domain.UserRole(role))
	if err != nil {
		return nil, fmt.Errorf("reconstruct user: %w", err)
	}
	if !isActive {
		user.Deactivate()
	}
	user.SetTokenVersion(tokenVersion)
	return user, nil
}

// mapUserUniqueError maps a postgres unique-violation (23505) on the
// users.email column to domain.ErrDuplicateEmail. Any other error is
// wrapped with the supplied operation label.
func mapUserUniqueError(err error, op string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgErrUniqueViolation {
		return domain.ErrDuplicateEmail
	}
	return fmt.Errorf("%s: %w", op, err)
}

// Compile-time assertion that *UserRepository satisfies the domain contract.
// If a method signature drifts, the build fails here instead of at runtime.
var _ domain.UserRepository = (*UserRepository)(nil)
