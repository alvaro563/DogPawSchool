package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"

	"dogpaw/internal/domain"
)

// Not-found and duplicate sentinels alias the domain-level persistence
// errors so callers match them via errors.Is(err, domain.ErrX) without
// importing this package.
var (
	// ErrReservationNotFound is returned by GetByID/Update when no row
	// matches the id.
	ErrReservationNotFound = domain.ErrNotFound

	// ErrDuplicateReservation is returned by Create when the
	// UNIQUE (activity_id, dog_id) constraint is violated. This
	// enforces the "one dog per activity" business rule at the DB
	// level: the same dog cannot be booked twice into the same
	// activity, even if the first booking was later cancelled.
	ErrDuplicateReservation = domain.ErrDuplicateReservation
)

var (
	// ErrInvalidReservationActivity is returned by Create when the
	// activity_id foreign key does not resolve to an existing activity.
	ErrInvalidReservationActivity = errors.New("postgres: reservation activity_id does not exist")

	// ErrInvalidReservationDog is returned by Create when the dog_id
	// foreign key does not resolve to an existing dog.
	ErrInvalidReservationDog = errors.New("postgres: reservation dog_id does not exist")

	// ErrInvalidReservationPass is returned by Create when the pass_id
	// foreign key does not resolve to an existing pass.
	ErrInvalidReservationPass = errors.New("postgres: reservation pass_id does not exist")
)

// reservationSelectClause is the 6-column projection reused by every
// read method. The updated_at column is intentionally omitted because
// the domain entity does not expose it yet. Keep the column order in
// lockstep with scanReservation.
const reservationSelectClause = `SELECT id, activity_id, dog_id, pass_id, status, created_at
	FROM reservations`

type ReservationRepository struct {
	db *sql.DB
}

func NewReservationRepository(db *sql.DB) *ReservationRepository {
	return &ReservationRepository{db: db}
}

// Create inserts a new reservation in StatusConfirmed (the domain
// constructor forces that initial state; this method never lets a
// different status through). Returns the assigned id. Foreign-key
// violations on activity_id, dog_id, and pass_id are mapped to
// dedicated sentinels; the UNIQUE (activity_id, dog_id) constraint
// is mapped to ErrDuplicateReservation so the use case can surface a
// 409.
func (repo *ReservationRepository) Create(ctx context.Context, reservation *domain.Reservation) (int, error) {
	const query = `
		INSERT INTO reservations (activity_id, dog_id, pass_id, status, created_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`
	var newReservationID int64
	err := runner(ctx, repo.db).QueryRowContext(ctx, query,
		reservation.ActivityID(), reservation.DogID(), reservation.PassID(),
		string(reservation.Status()), reservation.CreatedAt(),
	).Scan(&newReservationID)
	if err != nil {
		return 0, mapReservationCreateError(err)
	}
	return int(newReservationID), nil
}

// GetByID fetches a single reservation by id. Returns
// ErrReservationNotFound when no row matches.
func (repo *ReservationRepository) GetByID(ctx context.Context, id int) (*domain.Reservation, error) {
	query := reservationSelectClause + ` WHERE id = $1`
	row := runner(ctx, repo.db).QueryRowContext(ctx, query, id)
	reservation, err := scanReservation(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrReservationNotFound
		}
		return nil, err
	}
	return reservation, nil
}

// GetByIDForUpdate fetches a single reservation by id and locks the
// row with FOR UPDATE until the transaction commits. Returns
// ErrReservationNotFound when no row matches.
//
// Callers that intend to transition the reservation's status MUST
// use this method instead of GetByID to prevent concurrent state
// transitions (e.g. double-click on cancel, parallel confirm +
// reject). The lock is released at the end of the surrounding
// transaction; if the caller is NOT inside one, the lock has no
// scope and the call behaves like GetByID.
func (repo *ReservationRepository) GetByIDForUpdate(ctx context.Context, id int) (*domain.Reservation, error) {
	query := reservationSelectClause + ` WHERE id = $1 FOR UPDATE`
	row := runner(ctx, repo.db).QueryRowContext(ctx, query, id)
	reservation, err := scanReservation(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrReservationNotFound
		}
		return nil, err
	}
	return reservation, nil
}

// Update writes the reservation's new status AND enforces the
// expected current status as a SQL guard. The WHERE clause pins the
// row's status to `expectedStatus` so a concurrent state transition
// (cancel-then-forgive, confirm-then-reject, double-click on cancel,
// etc.) makes RowsAffected return 0; we then surface
// domain.ErrReservationStateChanged instead of silently overwriting
// the other caller's transition.
//
// Callers MUST capture the status they observed at read time and
// pass it unchanged here — typically:
//
//	originalStatus := reservation.Status()
//	// ... mutate in memory ...
//	if err := reservationRepo.Update(ctx, reservation, originalStatus); err != nil {
//	    return ErrReservationStateChanged (or wrap and re-raise)
//	}
//
// The only field that changes over a reservation's lifetime is its
// status (e.g., Confirmed → CancelledLate → Forgiven), so this
// update is narrow on purpose.
func (repo *ReservationRepository) Update(ctx context.Context, reservation *domain.Reservation, expectedStatus domain.ReservationStatus) error {
	const query = `
		UPDATE reservations
		SET status = $1
		WHERE id = $2 AND status = $3
	`
	queryResult, err := runner(ctx, repo.db).ExecContext(ctx, query,
		string(reservation.Status()), reservation.ID(), string(expectedStatus),
	)
	if err != nil {
		return fmt.Errorf("update reservation: %w", err)
	}
	rowsAffected, err := queryResult.RowsAffected()
	if err != nil {
		return fmt.Errorf("update reservation: rows affected: %w", err)
	}
	if rowsAffected == 0 {
		// Either the row no longer exists or its status has drifted
		// from `expectedStatus`. Disambiguate with a follow-up read:
		// - missing row → ErrReservationNotFound (the original
		//   contract).
		// - status drifted → ErrReservationStateChanged (the new
		//   contract; another caller won the state-transition race).
		return repo.classifyUpdateMiss(ctx, reservation.ID(), expectedStatus)
	}
	return nil
}

// classifyUpdateMiss runs a single-row existence + status check after
// an Update returned 0 rowsAffected. It lets the caller distinguish
// "row vanished" from "status drifted" without leaking the
// rowsAffected == 0 ambiguity to every use case.
//
// The cost is a second round-trip on the unhappy path only. The
// happy path (rowsAffected == 1) never reaches here.
func (repo *ReservationRepository) classifyUpdateMiss(ctx context.Context, id int, expectedStatus domain.ReservationStatus) error {
	var status string
	err := runner(ctx, repo.db).QueryRowContext(ctx,
		`SELECT status FROM reservations WHERE id = $1`, id,
	).Scan(&status)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrReservationNotFound
		}
		return fmt.Errorf("classify reservation update miss: %w", err)
	}
	return domain.ErrReservationStateChanged
}

// ListByActivity returns every reservation for the given activity,
// regardless of status. The RegisterReservationUseCase filters for
// CONFIRMED in Go when computing the remaining capacity; this keeps
// the query simple and lets the same method serve future reporting
// use cases (e.g., "all bookings for this activity, including
// cancellations").
func (repo *ReservationRepository) ListByActivity(ctx context.Context, activityID int) ([]*domain.Reservation, error) {
	query := reservationSelectClause + `
		WHERE activity_id = $1
		ORDER BY created_at ASC`
	rows, err := runner(ctx, repo.db).QueryContext(ctx, query, activityID)
	if err != nil {
		return nil, fmt.Errorf("query reservations by activity: %w", err)
	}
	defer rows.Close()

	reservations := make([]*domain.Reservation, 0)
	for rows.Next() {
		reservation, err := scanReservation(rows)
		if err != nil {
			return nil, fmt.Errorf("scan reservation: %w", err)
		}
		reservations = append(reservations, reservation)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows err: %w", err)
	}
	return reservations, nil
}

// ListByDog returns every reservation for the given dog, ordered
// most recent first. Used for "my bookings" views.
func (repo *ReservationRepository) ListByDog(ctx context.Context, dogID int) ([]*domain.Reservation, error) {
	query := reservationSelectClause + `
		WHERE dog_id = $1
		ORDER BY created_at DESC`
	rows, err := runner(ctx, repo.db).QueryContext(ctx, query, dogID)
	if err != nil {
		return nil, fmt.Errorf("query reservations by dog: %w", err)
	}
	defer rows.Close()

	reservations := make([]*domain.Reservation, 0)
	for rows.Next() {
		reservation, err := scanReservation(rows)
		if err != nil {
			return nil, fmt.Errorf("scan reservation: %w", err)
		}
		reservations = append(reservations, reservation)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows err: %w", err)
	}
	return reservations, nil
}

// ListByPass returns every reservation paid from the given pass,
// ordered most recent first. Used for the pass audit view.
func (repo *ReservationRepository) ListByPass(ctx context.Context, passID int) ([]*domain.Reservation, error) {
	query := reservationSelectClause + `
		WHERE pass_id = $1
		ORDER BY created_at DESC`
	rows, err := runner(ctx, repo.db).QueryContext(ctx, query, passID)
	if err != nil {
		return nil, fmt.Errorf("query reservations by pass: %w", err)
	}
	defer rows.Close()

	reservations := make([]*domain.Reservation, 0)
	for rows.Next() {
		reservation, err := scanReservation(rows)
		if err != nil {
			return nil, fmt.Errorf("scan reservation: %w", err)
		}
		reservations = append(reservations, reservation)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows err: %w", err)
	}
	return reservations, nil
}

// reservationScanner is the minimal interface satisfied by both
// *sql.Row and *sql.Rows. Used by scanReservation to share the
// column ordering across all read methods.
type reservationScanner interface {
	Scan(dest ...any) error
}

// scanReservation reads one reservation row. The column order MUST
// match reservationSelectClause. The reconstruction uses
// NewReservationWithStatus so the resulting domain object reflects
// whatever status the row currently holds (it is not always
// StatusConfirmed; later states such as CANCELLED_LATE and FORGIVEN
// are valid).
func scanReservation(row reservationScanner) (*domain.Reservation, error) {
	var (
		reservationID int
		activityID    int
		dogID         int
		passID        int
		status        string
		createdAt     time.Time
	)
	if err := row.Scan(
		&reservationID, &activityID, &dogID, &passID, &status, &createdAt,
	); err != nil {
		return nil, err
	}
	return domain.NewReservationWithStatus(
		reservationID, activityID, dogID, passID,
		domain.ReservationStatus(status), createdAt,
	)
}

func mapReservationCreateError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case pgErrForeignKeyViolation:
			// We can't tell from the SQLSTATE alone which FK was
			// violated, so the use case is responsible for
			// checking activity/dog/pass existence BEFORE the
			// insert. This branch is a safety net for race
			// conditions (e.g., the dog is deleted between the
			// GetByID and the Create). We default to the most
			// likely cause in a Create flow: the activity was
			// deleted. The handler maps any of these three to a
			// 400 invalid_<x>_id; the specific mapping for a
			// race condition is best-effort.
			return mapReservationForeignKeyError(pgErr)
		case pgErrUniqueViolation:
			return ErrDuplicateReservation
		case pgErrCheckViolation:
			return fmt.Errorf("create reservation: %w", err)
		}
	}
	return fmt.Errorf("create reservation: %w", err)
}

// mapReservationForeignKeyError attempts to disambiguate which FK
// triggered the violation. pgErr.ColumnName or pgErr.ConstraintName
// is not reliably populated for FK errors in Postgres, so we fall
// back to the FK order: activity_id, dog_id, pass_id. The
// reservations table has FKs in that order (see migration
// 000001_initial_schema.up.sql), so the first constraint that
// matches wins. If none match, the FK error is returned as-is so
// the use case can still see it.
func mapReservationForeignKeyError(pgErr *pgconn.PgError) error {
	switch pgErr.ConstraintName {
	case "fk_reservations_activity":
		return ErrInvalidReservationActivity
	case "fk_reservations_dog":
		return ErrInvalidReservationDog
	case "fk_reservations_pass":
		return ErrInvalidReservationPass
	}
	return fmt.Errorf("create reservation (FK): %w", pgErr)
}

// ============================================================================
// View methods (read paths) — return denormalized *domain.ReservationView
// ============================================================================
//
// The 6 view methods all use a single 3-table JOIN
// (reservations × activities × dogs × passes) and the same
// scanReservationView function. The 16-column projection is kept
// stable; if you change it you must update both the SELECT clauses
// and the scanReservationView function in lockstep.

// reservationViewSelectClause is the joined projection reused by
// every read-view method. Keep the column order in lockstep with
// scanReservationView. The clause includes the full SELECT for
// reservations, activities, dogs, AND passes; the caller is
// responsible for appending the WHERE / ORDER BY / LIMIT / OFFSET
// plus the JOIN ON passes (the FROM/JOIN dogs is already included
// here so callers only need `JOIN passes p ON p.id = r.pass_id
// WHERE ...`).
//
// The dog projection includes the real age_in_months, sex, and
// weight_kg columns so the reconstructed domain.Dog is a faithful
// aggregate: its derived methods (AgeBracket, SizeBracket,
// IsIntactMale) return correct values instead of placeholders.
const reservationViewSelectClause = `SELECT
		r.id, r.status, r.created_at,
		a.id, a.name, a.description, a.activity_type, a.max_capacity, a.location, a.duration_in_hours, a.date, a.closed, a.dog_id,
		d.id, d.user_id, d.name, d.breed, d.passport, d.age_in_months, d.sex, d.weight_kg,
		p.id, p.num_of_sessions, p.remaining_sessions, p.price,
		p.pass_type, p.created_at, p.updated_at, p.expires_at, p.user_id
	FROM reservations r
	JOIN activities a ON a.id = r.activity_id
	JOIN dogs d ON d.id = r.dog_id`

// GetView returns the denormalized view for a single reservation id.
// Returns ErrReservationNotFound when no row matches.
func (repo *ReservationRepository) GetView(ctx context.Context, id int) (*domain.ReservationView, error) {
	query := reservationViewSelectClause + " JOIN passes p ON p.id = r.pass_id WHERE r.id = $1"
	return queryOneReservationView(ctx, runner(ctx, repo.db), query, id)
}

// ListByUserView returns the views of every reservation whose dog
// belongs to userID, with optional filters on status and
// created_at. status, from, to are nullable: pass nil to skip that
// filter. limit / offset must be normalized by the caller.
func (repo *ReservationRepository) ListByUserView(
	ctx context.Context,
	userID int,
	status *domain.ReservationStatus,
	from, to *time.Time,
	limit, offset int,
) ([]*domain.ReservationView, error) {
	query := reservationViewSelectClause + `
		JOIN passes p ON p.id = r.pass_id
		WHERE d.user_id = $1
		  AND ($2::reservation_status IS NULL OR r.status = $2)
		  AND ($3::timestamptz IS NULL OR r.created_at >= $3)
		  AND ($4::timestamptz IS NULL OR r.created_at <  $4)
		ORDER BY r.created_at DESC
		LIMIT $5 OFFSET $6`
	return queryReservationViews(ctx, runner(ctx, repo.db), query, userID, nullableStatus(status), nullableTime(from), nullableTime(to), limit, offset)
}

// ListByUserUpcomingView returns the views of every CONFIRMED
// reservation whose activity date is at or after the current time,
// ordered by activity date ASC. limit / offset are normalized by the
// caller.
func (repo *ReservationRepository) ListByUserUpcomingView(ctx context.Context, userID, limit, offset int) ([]*domain.ReservationView, error) {
	query := reservationViewSelectClause + `
		JOIN passes p ON p.id = r.pass_id
		WHERE d.user_id = $1
		  AND r.status = $2
		  AND a.date >= NOW()
		ORDER BY a.date ASC
		LIMIT $3 OFFSET $4`
	return queryReservationViews(ctx, runner(ctx, repo.db), query, userID, string(domain.StatusConfirmed), limit, offset)
}

// ListByDogView returns every reservation for a given dog, most
// recent first.
func (repo *ReservationRepository) ListByDogView(ctx context.Context, dogID, limit, offset int) ([]*domain.ReservationView, error) {
	query := reservationViewSelectClause + `
		JOIN passes p ON p.id = r.pass_id
		WHERE r.dog_id = $1
		ORDER BY r.created_at DESC
		LIMIT $2 OFFSET $3`
	return queryReservationViews(ctx, runner(ctx, repo.db), query, dogID, limit, offset)
}

// ListByPassView returns every reservation paid from a given pass,
// most recent first.
func (repo *ReservationRepository) ListByPassView(ctx context.Context, passID, limit, offset int) ([]*domain.ReservationView, error) {
	query := reservationViewSelectClause + `
		JOIN passes p ON p.id = r.pass_id
		WHERE r.pass_id = $1
		ORDER BY r.created_at DESC
		LIMIT $2 OFFSET $3`
	return queryReservationViews(ctx, runner(ctx, repo.db), query, passID, limit, offset)
}

// ListByActivityView returns every reservation for a given
// activity, ordered by created_at ASC (chronological order is the
// most useful for a class roster).
func (repo *ReservationRepository) ListByActivityView(ctx context.Context, activityID, limit, offset int) ([]*domain.ReservationView, error) {
	query := reservationViewSelectClause + `
		JOIN passes p ON p.id = r.pass_id
		WHERE r.activity_id = $1
		ORDER BY r.created_at ASC
		LIMIT $2 OFFSET $3`
	return queryReservationViews(ctx, runner(ctx, repo.db), query, activityID, limit, offset)
}

// queryOneReservationView runs a single-row query and returns a
// *domain.ReservationView. The query must return all 16 columns of
// reservationViewSelectClause plus 4 pass columns. Used by GetView.
func queryOneReservationView(ctx context.Context, runner dbRunner, query string, args ...any) (*domain.ReservationView, error) {
	rows, err := runner.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query reservation view: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("rows err: %w", err)
		}
		return nil, ErrReservationNotFound
	}
	return scanReservationView(rows)
}

// queryReservationViews runs a multi-row query and returns the slice
// of *domain.ReservationView. The query must return all columns
// required by scanReservationView.
func queryReservationViews(ctx context.Context, runner dbRunner, query string, args ...any) ([]*domain.ReservationView, error) {
	rows, err := runner.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query reservation views: %w", err)
	}
	defer rows.Close()

	views := make([]*domain.ReservationView, 0)
	for rows.Next() {
		view, err := scanReservationView(rows)
		if err != nil {
			return nil, fmt.Errorf("scan reservation view: %w", err)
		}
		views = append(views, view)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows err: %w", err)
	}
	return views, nil
}

// nullableStatus converts a *ReservationStatus to the string form
// expected by the optional-filter SQL pattern ($N::text IS NULL OR
// r.status = $N). nil → nil.
func nullableStatus(status *domain.ReservationStatus) any {
	if status == nil {
		return nil
	}
	return string(*status)
}

// nullableTime converts a *time.Time to the form expected by the
// optional-filter SQL pattern ($N::timestamptz IS NULL OR ...).
// nil → nil.
func nullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

// scanReservationView reads one full joined row. The column order
// MUST match reservationViewSelectClause plus the pass columns that
// each calling query appends.
//
// The reconstruction strategy is the most direct one: read into
// local variables, build the bare aggregates (Reservation, Activity,
// Dog, Pass) via their constructors, and then assemble them into a
// ReservationView via NewReservationView. If any constructor
// refuses the values, we return the error so a buggy JOIN is
// surfaced immediately.
func scanReservationView(row reservationScanner) (*domain.ReservationView, error) {
	var (
		// reservation (3 cols)
		reservationID int
		status        string
		createdAt     time.Time

		// activity (10 cols)
		activityID          int
		activityName        string
		activityDescription string
		activityType        string
		maxCapacity         int
		activityLocation    string
		durationInHours     int
		activityDate        time.Time
		activityClosed      bool
		activityDogID       sql.NullInt64

		// dog (8 cols)
		dogID        int
		dogUserID    int
		dogName      string
		dogBreed     string
		passport     string
		dogAgeMonths int
		dogSex       string
		dogWeightKg  float64

		// pass (5 cols)
		passID            int
		numOfSessions     int
		remainingSessions int
		price             int
		passType          string
		passCreatedAt     time.Time
		passUpdatedAt     time.Time
		passExpiresAt     sql.NullTime
		passUserID        int
	)
	if err := row.Scan(
		&reservationID, &status, &createdAt,
		&activityID, &activityName, &activityDescription, &activityType, &maxCapacity, &activityLocation, &durationInHours, &activityDate, &activityClosed, &activityDogID,
		&dogID, &dogUserID, &dogName, &dogBreed, &passport, &dogAgeMonths, &dogSex, &dogWeightKg,
		&passID, &numOfSessions, &remainingSessions, &price,
		&passType, &passCreatedAt, &passUpdatedAt, &passExpiresAt, &passUserID,
	); err != nil {
		return nil, err
	}

	reservation, err := domain.NewReservationWithStatus(
		reservationID, activityID, dogID, passID,
		domain.ReservationStatus(status), createdAt,
	)
	if err != nil {
		return nil, fmt.Errorf("reconstruct reservation: %w", err)
	}
	var activityDogIDPtr *int
	if activityDogID.Valid {
		activityDogIDPtr = new(int)
		*activityDogIDPtr = int(activityDogID.Int64)
	}
	activity, err := domain.ReconstituteActivity(
		activityID, activityName, activityDescription, activityLocation,
		domain.ActivityType(activityType), maxCapacity, durationInHours, activityDate, activityClosed,
		activityDogIDPtr,
		nil) // size_target — not denormalised in reservations; the activity view reconstructs it if needed.
	if err != nil {
		return nil, fmt.Errorf("reconstruct activity: %w", err)
	}
	dog, err := domain.NewDog(
		dogID, dogName, dogBreed, passport,
		dogAgeMonths, domain.Sex(dogSex), dogWeightKg, dogUserID,
	)
	if err != nil {
		return nil, fmt.Errorf("reconstruct dog: %w", err)
	}
	var passExpiresAtPtr *time.Time
	if passExpiresAt.Valid {
		passExpiresAtPtr = &passExpiresAt.Time
	}
	pass, err := domain.NewPass(
		passID, numOfSessions, remainingSessions, price, domain.PassType(passType),
		passUserID, passCreatedAt, passUpdatedAt, passExpiresAtPtr, false,
	)
	if err != nil {
		return nil, fmt.Errorf("reconstruct pass: %w", err)
	}
	return domain.NewReservationView(reservation, activity, dog, pass)
}

// CountHeldSlotsBatch returns a map from activityID to the number of
// slot-holding reservations (CONFIRMED or PENDING_TO_CONFIRM). Only
// the given activity IDs are queried; activities with zero held slots
// are not present in the map. Used by the activity handler to compute
// available_spots in list responses.
func (repo *ReservationRepository) CountHeldSlotsBatch(ctx context.Context, activityIDs []int) (map[int]int, error) {
	if len(activityIDs) == 0 {
		return map[int]int{}, nil
	}
	query := `SELECT activity_id, COUNT(*)
		FROM reservations
		WHERE activity_id = ANY($1)
		  AND status IN ('CONFIRMED', 'PENDING_TO_CONFIRM')
		GROUP BY activity_id`
	rows, err := runner(ctx, repo.db).QueryContext(ctx, query, activityIDs)
	if err != nil {
		return nil, fmt.Errorf("count held slots batch: %w", err)
	}
	defer rows.Close()
	result := make(map[int]int, len(activityIDs))
	for rows.Next() {
		var activityID, count int
		if err := rows.Scan(&activityID, &count); err != nil {
			return nil, fmt.Errorf("scan held slots count: %w", err)
		}
		result[activityID] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows err: %w", err)
	}
	return result, nil
}

// ListAllView returns the views of every reservation in the system,
// ordered by created_at DESC. When status is non-nil, only reservations
// with that status are returned. Used by the admin global reservation
// list endpoint and the "Canceladas tarde" view.
func (repo *ReservationRepository) ListAllView(ctx context.Context, limit, offset int, status *domain.ReservationStatus) ([]*domain.ReservationView, error) {
	query := reservationViewSelectClause + `
		JOIN passes p ON p.id = r.pass_id
		WHERE ($3::reservation_status IS NULL OR r.status = $3)
		ORDER BY r.created_at DESC
		LIMIT $1 OFFSET $2`
	statusArg := (*string)(nil)
	if status != nil {
		s := string(*status)
		statusArg = &s
	}
	return queryReservationViews(ctx, runner(ctx, repo.db), query, limit, offset, statusArg)
}

// ListPendingView returns the views of every reservation in
// StatusPendingToConfirm, ordered by created_at ASC (oldest first
// — the order in which the admin should triage them). Used by the
// admin "pending to approve" page.
func (repo *ReservationRepository) ListPendingView(ctx context.Context, limit, offset int) ([]*domain.ReservationView, error) {
	query := reservationViewSelectClause + `
		JOIN passes p ON p.id = r.pass_id
		WHERE r.status = 'PENDING_TO_CONFIRM'
		ORDER BY r.created_at ASC
		LIMIT $1 OFFSET $2`
	return queryReservationViews(ctx, runner(ctx, repo.db), query, limit, offset)
}

// ListAllUpcomingView returns the views of every CONFIRMED reservation
// whose activity date is at or after the current time, ordered by
// activity date ASC.
func (repo *ReservationRepository) ListAllUpcomingView(ctx context.Context, limit, offset int) ([]*domain.ReservationView, error) {
	query := reservationViewSelectClause + `
		JOIN passes p ON p.id = r.pass_id
		WHERE r.status = $1
		  AND a.date >= NOW()
		ORDER BY a.date ASC
		LIMIT $2 OFFSET $3`
	return queryReservationViews(ctx, runner(ctx, repo.db), query, string(domain.StatusConfirmed), limit, offset)
}

// ListAttendanceReport returns the flat read-model projection of every
// COMPLETED reservation whose activity date is in [from, to]. Both
// bounds are optional (pass nil to skip that side). The "to" bound is
// INCLUSIVE on purpose so that a single-day export with from == to
// returns that day's rows. Status is hard-coded to COMPLETED; this is
// the only status that the admin attendance report cares about.
//
// Performance rationale: range scan on idx_activities_date (already
// present in migration 000001_initial_schema.up.sql), then PK lookups
// on reservations (joined on activity_id) and dogs (joined on dog_id).
// No new index is required.
func (repo *ReservationRepository) ListAttendanceReport(
	ctx context.Context,
	from, to *time.Time,
	limit, offset int,
) ([]*domain.AttendanceReportEntry, error) {
	const q = `
		SELECT r.id, a.id, a.name, a.date, d.id, d.name, d.passport
		FROM reservations r
		JOIN activities a ON a.id = r.activity_id
		JOIN dogs      d ON d.id = r.dog_id
		WHERE r.status = 'COMPLETED'
		  AND ($1::timestamptz IS NULL OR a.date >= $1)
		  AND ($2::timestamptz IS NULL OR a.date <= $2)
		ORDER BY a.date DESC, a.name, d.name
		LIMIT $3 OFFSET $4`

	rows, err := runner(ctx, repo.db).QueryContext(ctx, q,
		nullableTime(from), nullableTime(to), limit, offset)
	if err != nil {
		return nil, fmt.Errorf("query attendance report: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.AttendanceReportEntry, 0, limit)
	for rows.Next() {
		var e domain.AttendanceReportEntry
		if err := rows.Scan(
			&e.ReservationID,
			&e.ActivityID,
			&e.ActivityName,
			&e.ActivityDate,
			&e.DogID,
			&e.DogName,
			&e.DogPassport,
		); err != nil {
			return nil, fmt.Errorf("scan attendance report: %w", err)
		}
		out = append(out, &e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows err: %w", err)
	}
	return out, nil
}

// SavePendingReasons persists the audit trail rows for a reservation
// that was escalated to StatusPendingToConfirm. Each reason becomes
// one row; the input slice's ordinal position becomes the row's
// `ordinal` column so evaluation order is preserved.
//
// The slice is REPLACED, not appended: any rows that previously
// existed for the same reservation_id are deleted first. This makes
// the call idempotent on retry and safe to call from any context.
//
// When called inside an existing Transactor.WithinTx transaction,
// the call joins that transaction rather than opening its own: the
// caller is responsible for the outer commit/rollback. When called
// without a transaction, the method opens its own and commits when
// every row is written.
//
// An empty reasons slice deletes any pre-existing rows for the
// reservation and returns nil — this matches the "no reasons" state
// used by the read APIs to omit the field on the wire.
func (repo *ReservationRepository) SavePendingReasons(ctx context.Context, reservationID int, reasons []domain.PendingReason) error {
	if reservationID <= 0 {
		return fmt.Errorf("save pending reasons: reservation_id must be positive, got %d", reservationID)
	}

	if TxFrom(ctx) == nil {
		return repo.savePendingReasonsStandalone(ctx, reservationID, reasons)
	}

	// Inside a caller-owned transaction. Do not commit/rollback; the
	// caller decides. All operations share the same tx so a failure
	// here surfaces up and rolls the whole booking back.
	if _, err := runner(ctx, repo.db).ExecContext(ctx,
		`DELETE FROM reservation_pending_reasons WHERE reservation_id = $1`,
		reservationID); err != nil {
		return fmt.Errorf("delete existing pending reasons for reservation %d: %w", reservationID, err)
	}
	for i, r := range reasons {
		if err := repo.insertPendingReason(ctx, reservationID, i, r); err != nil {
			return err
		}
	}
	return nil
}

// savePendingReasonsStandalone is the non-transactional path. It
// opens its own short-lived transaction, writes the rows, and
// commits when every row succeeds.
func (repo *ReservationRepository) savePendingReasonsStandalone(ctx context.Context, reservationID int, reasons []domain.PendingReason) error {
	tx, err := repo.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx for save pending reasons: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	txCtx := withTx(ctx, tx)
	if _, err := tx.ExecContext(txCtx,
		`DELETE FROM reservation_pending_reasons WHERE reservation_id = $1`,
		reservationID); err != nil {
		return fmt.Errorf("delete existing pending reasons for reservation %d: %w", reservationID, err)
	}
	for i, r := range reasons {
		if err := repo.insertPendingReason(txCtx, reservationID, i, r); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit pending reasons save: %w", err)
	}
	return nil
}

// insertPendingReason writes one row. Errors are wrapped with the
// ordinal + reservation id so the caller can pinpoint the bad row.
func (repo *ReservationRepository) insertPendingReason(ctx context.Context, reservationID int, ordinal int, r domain.PendingReason) error {
	if r.Code == "" {
		return fmt.Errorf("save pending reasons: empty reason code at ordinal %d", ordinal)
	}
	dogIDs := r.DogIDs
	if dogIDs == nil {
		dogIDs = []int{}
	}
	if _, err := runner(ctx, repo.db).ExecContext(ctx,
		`INSERT INTO reservation_pending_reasons (reservation_id, ordinal, reason_code, dog_ids)
		 VALUES ($1, $2, $3, $4)`,
		reservationID, ordinal, r.Code, pq.Array(dogIDs)); err != nil {
		return fmt.Errorf("insert pending reason %d for reservation %d: %w", ordinal, reservationID, err)
	}
	return nil
}

// ListPendingReasonsByReservation returns the reason rows for one
// reservation in original ordinal order. Returns (nil, nil) when the
// reservation has no reasons.
func (repo *ReservationRepository) ListPendingReasonsByReservation(ctx context.Context, reservationID int) ([]domain.PendingReason, error) {
	rows, err := runner(ctx, repo.db).QueryContext(ctx,
		`SELECT reason_code, dog_ids
		 FROM reservation_pending_reasons
		 WHERE reservation_id = $1
		 ORDER BY ordinal ASC`,
		reservationID)
	if err != nil {
		return nil, fmt.Errorf("list pending reasons for reservation %d: %w", reservationID, err)
	}
	defer rows.Close()

	out := make([]domain.PendingReason, 0)
	for rows.Next() {
		var (
			code   string
			dogIDs pq.Int64Array
		)
		if err := rows.Scan(&code, &dogIDs); err != nil {
			return nil, fmt.Errorf("scan pending reason: %w", err)
		}
		out = append(out, domain.PendingReason{Code: code, DogIDs: int64ArrayToInts(dogIDs)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows err: %w", err)
	}
	return out, nil
}

// ListPendingReasonsByResolutions is the batched variant used by the
// admin list endpoints. One SQL query returns every reason for every
// reservation in the input; the returned map is keyed by reservation
// id and value is the reason slice in ordinal order. Reservations
// without reasons are absent from the map (callers must treat a
// missing key as an empty slice).
func (repo *ReservationRepository) ListPendingReasonsByReservations(ctx context.Context, reservationIDs []int) (map[int][]domain.PendingReason, error) {
	out := make(map[int][]domain.PendingReason)
	if len(reservationIDs) == 0 {
		return out, nil
	}

	rows, err := runner(ctx, repo.db).QueryContext(ctx,
		`SELECT reservation_id, reason_code, dog_ids
		 FROM reservation_pending_reasons
		 WHERE reservation_id = ANY($1)
		 ORDER BY reservation_id ASC, ordinal ASC`,
		pq.Array(reservationIDs))
	if err != nil {
		return nil, fmt.Errorf("list pending reasons batch: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			reservationID int
			code          string
			dogIDs        pq.Int64Array
		)
		if err := rows.Scan(&reservationID, &code, &dogIDs); err != nil {
			return nil, fmt.Errorf("scan pending reason batch: %w", err)
		}
		out[reservationID] = append(out[reservationID], domain.PendingReason{Code: code, DogIDs: int64ArrayToInts(dogIDs)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows err: %w", err)
	}
	return out, nil
}

// int64ArrayToInts converts the libpq array scanner result into the
// plain []int slice the domain layer expects. Keeps BIGINT[] typed as
// pq.Int64Array end-to-end until the boundary.
func int64ArrayToInts(a pq.Int64Array) []int {
	if len(a) == 0 {
		return nil
	}
	out := make([]int, len(a))
	for i, v := range a {
		out[i] = int(v)
	}
	return out
}

var _ domain.ReservationRepository = (*ReservationRepository)(nil)
