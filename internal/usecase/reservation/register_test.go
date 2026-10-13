package reservation

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"dogpaw/internal/domain"
)

func validRegisterInput() RegisterReservationInput {
	return MustNewRegisterReservationInput(1, 10, 20, 30, func() time.Time { return fixedNow })
}

// validFutureActivity returns an activity in the future, with room
// for at least one more booking. Anchored to fixedNow so the test
// is deterministic regardless of the wall clock.
func validFutureActivity(id int) *domain.Activity {
	return domain.MustNewActivity(id, "Paseo", "", "Central", domain.TypeRoute, 5, 1, fixedNow.Add(7*24*time.Hour), nil, nil)
}

// validDog returns a dog owned by the given user.
func validDog(id, userID int) *domain.Dog {
	dog, err := domain.NewDog(id, "Luna", "Labrador", "ES-"+strconv.Itoa(id), 24, domain.SexFemale, 22.5, userID)
	if err != nil {
		panic(err)
	}
	return dog
}

// validPass returns a pass owned by the given user with the given
// remaining sessions, no expiry. Anchored to fixedNow.
func validPass(id, userID, remaining int) *domain.Pass {
	now := fixedNow
	const initialSessions = 10
	pass := domain.MustNewPass(id, initialSessions, initialSessions, 1000, domain.PassGeneric, userID, now, now, nil, false)
	for i := 0; i < initialSessions-remaining; i++ {
		_, _ = pass.ConsumeSession("seed", now)
	}
	return pass
}

// newRegisterUseCase wires the use case with default no-op mocks for
// every dependency. Tests override only the fields they care about.
func newRegisterUseCase(
	activityRepo domain.ActivityRepository,
	dogRepo domain.DogRepository,
	passRepo domain.PassRepository,
	reservationRepo domain.ReservationRepository,
	transactor Transactor,
) *RegisterReservationUseCase {
	if transactor == nil {
		transactor = &stubTransactor{}
	}
	return NewRegisterReservationUseCase(transactor, activityRepo, dogRepo, passRepo, reservationRepo)
}

func TestNewRegisterReservationInput(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		userID int
		actID  int
		dogID  int
		passID int
		field  string
	}{
		{"zero_user_id", 0, 10, 20, 30, "user_id"},
		{"negative_user_id", -1, 10, 20, 30, "user_id"},
		{"zero_activity_id", 1, 0, 20, 30, "activity_id"},
		{"zero_dog_id", 1, 10, 0, 30, "dog_id"},
		{"zero_pass_id", 1, 10, 20, 0, "pass_id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewRegisterReservationInput(tt.userID, tt.actID, tt.dogID, tt.passID, func() time.Time { return fixedNow })
			assert.Error(t, err)
			var verr *ValidationError
			assert.True(t, errors.As(err, &verr))
			assert.Equal(t, tt.field, verr.Field)
		})
	}
}

func TestRegisterReservationUseCase_Success(t *testing.T) {
	t.Parallel()
	now := fixedNow
	userID := 1
	activity := validFutureActivity(10)
	dog := validDog(20, userID)
	pass := validPass(30, userID, 5)

	var capturedReservation *domain.Reservation
	activityRepo := &stubActivityRepository{
		getByID: func(_ context.Context, id int) (*domain.Activity, error) {
			assert.Equal(t, 10, id)
			return activity, nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(_ context.Context, id int) (*domain.Dog, error) {
			assert.Equal(t, 20, id)
			return dog, nil
		},
	}
	passRepo := &stubPassRepository{
		getByID: func(_ context.Context, id int) (*domain.Pass, error) {
			assert.Equal(t, 30, id)
			return pass, nil
		},
		update: func(_ context.Context, p *domain.Pass, _ time.Time) error {
			assert.Equal(t, 4, p.RemainingSessions(), "pass should be decremented by 1")
			return nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(_ context.Context, id int) ([]*domain.Reservation, error) {
			assert.Equal(t, 10, id)
			return nil, nil
		},
		create: func(_ context.Context, r *domain.Reservation) (int, error) {
			capturedReservation = r
			assert.Equal(t, 10, r.ActivityID())
			assert.Equal(t, 20, r.DogID())
			assert.Equal(t, 30, r.PassID())
			assert.Equal(t, domain.StatusConfirmed, r.Status())
			assert.False(t, r.CreatedAt().IsZero())
			return 99, nil
		},
	}

	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	output, err := uc.Execute(context.Background(), validRegisterInput())

	require.NoError(t, err)
	assert.Equal(t, 99, output.ID)
	require.NotNil(t, capturedReservation)
	assert.Equal(t, 0, capturedReservation.ID(), "in-memory reservation has id=0 before DB insert")
	assert.Equal(t, 10, capturedReservation.ActivityID())
	assert.Equal(t, 4, pass.RemainingSessions())
	assert.True(t, now.Before(pass.PendingMovements()[0].CreatedAt().Add(time.Second)),
		"movement createdAt should be ~now")
}

func TestRegisterReservationUseCase_ActivityNotFound(t *testing.T) {
	t.Parallel()
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return nil, domain.ErrNotFound
		},
	}
	uc := newRegisterUseCase(activityRepo, nil, nil, nil, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.ErrorIs(t, err, ErrInvalidActivity)
}

func TestRegisterReservationUseCase_ActivityInPast(t *testing.T) {
	t.Parallel()
	pastActivity := domain.MustNewActivity(10, "Paseo", "", "Central", domain.TypeRoute, 5, 1,
		fixedNow.Add(-24*time.Hour), nil, nil)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return pastActivity, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, nil, nil, nil, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.ErrorIs(t, err, ErrActivityInPast)
}

func TestRegisterReservationUseCase_ActivityFull(t *testing.T) {
	t.Parallel()
	activity := validFutureActivity(10)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	existing := []*domain.Reservation{
		mustNewReservation(1, 10, 100, 30, domain.StatusConfirmed, fixedNow),
		mustNewReservation(2, 10, 101, 30, domain.StatusConfirmed, fixedNow),
		mustNewReservation(3, 10, 102, 30, domain.StatusConfirmed, fixedNow),
		mustNewReservation(4, 10, 103, 30, domain.StatusConfirmed, fixedNow),
		mustNewReservation(5, 10, 104, 30, domain.StatusConfirmed, fixedNow),
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return existing, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, nil, nil, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.ErrorIs(t, err, ErrActivityFull)
}

func TestRegisterReservationUseCase_ActivityCancellationsFreeCapacity(t *testing.T) {
	t.Parallel()
	activity := validFutureActivity(10)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	existing := []*domain.Reservation{
		mustNewReservation(1, 10, 100, 30, domain.StatusConfirmed, fixedNow),
		mustNewReservation(2, 10, 101, 30, domain.StatusConfirmed, fixedNow),
		mustNewReservation(3, 10, 102, 30, domain.StatusConfirmed, fixedNow),
		mustNewReservation(4, 10, 103, 30, domain.StatusCancelledInTime, fixedNow),
		mustNewReservation(5, 10, 104, 30, domain.StatusCancelledLate, fixedNow),
	}
	dog := validDog(20, 1)
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return dog, nil
		},
	}
	pass := validPass(30, 1, 5)
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return pass, nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return existing, nil
		},
		create: func(context.Context, *domain.Reservation) (int, error) { return 99, nil },
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.NoError(t, err, "cancellations should free capacity (3 < 5)")
}

// noListActivity returns a non-nil mockReservationRepository that
// answers ListByActivity with an empty list. Used by tests that
// expect to fail at a check BEFORE the activity list (e.g., dog
// ownership); we still need a non-nil repo so the use case does
// not panic on a nil method call.
func noListActivity() *mockReservationRepository {
	return &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return nil, nil
		},
	}
}

func TestRegisterReservationUseCase_DogNotFound(t *testing.T) {
	t.Parallel()
	activity := validFutureActivity(10)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return nil, domain.ErrNotFound
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, nil, noListActivity(), nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.ErrorIs(t, err, ErrInvalidDog)
}

func TestRegisterReservationUseCase_DogNotOwnedByUser(t *testing.T) {
	t.Parallel()
	activity := validFutureActivity(10)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	dog := validDog(20, 99)
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return dog, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, nil, noListActivity(), nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.ErrorIs(t, err, ErrInvalidDog, "should not leak dog ownership")
}

func TestRegisterReservationUseCase_PassNotFound(t *testing.T) {
	t.Parallel()
	activity := validFutureActivity(10)
	dog := validDog(20, 1)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return dog, nil
		},
	}
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return nil, domain.ErrNotFound
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, noListActivity(), nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.ErrorIs(t, err, ErrInvalidPass)
}

func TestRegisterReservationUseCase_PassNotOwnedByUser(t *testing.T) {
	t.Parallel()
	activity := validFutureActivity(10)
	dog := validDog(20, 1)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return dog, nil
		},
	}
	pass := validPass(30, 99, 5)
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return pass, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, noListActivity(), nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.ErrorIs(t, err, ErrInvalidPass, "should not leak pass ownership")
}

func TestRegisterReservationUseCase_PassExhausted(t *testing.T) {
	t.Parallel()
	activity := validFutureActivity(10)
	dog := validDog(20, 1)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return dog, nil
		},
	}
	pass := validPass(30, 1, 0)
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return pass, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, noListActivity(), nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.ErrorIs(t, err, ErrPassExhausted)
}

func TestRegisterReservationUseCase_PassExpired(t *testing.T) {
	t.Parallel()
	activity := validFutureActivity(10)
	dog := validDog(20, 1)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return dog, nil
		},
	}
	now := fixedNow
	expiry := now.Add(-24 * time.Hour)
	pass := domain.MustNewPass(30, 5, 5, 1000, domain.PassGeneric, 1, now.Add(-48*time.Hour), now.Add(-48*time.Hour), &expiry, false)
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return pass, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, noListActivity(), nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.ErrorIs(t, err, ErrPassExpired)
}

func TestRegisterReservationUseCase_DuplicateReservation(t *testing.T) {
	t.Parallel()
	// Since the partial unique index uniq_reservation_dog_active was
	// introduced in 000016, this error is no longer reachable via the
	// cancel-then-rebook flow: only a true concurrent race between
	// two simultaneous INSERTs can trip it (one wins, the other
	// gets domain.ErrDuplicateReservation from the repo). This test
	// keeps the sentinel-translation branch honest as a backstop.
	activity := validFutureActivity(10)
	dog := validDog(20, 1)
	pass := validPass(30, 1, 5)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return dog, nil
		},
	}
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return pass, nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) { return nil, nil },
		create: func(context.Context, *domain.Reservation) (int, error) {
			return 0, domain.ErrDuplicateReservation
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.ErrorIs(t, err, ErrDuplicateReservationForDog)
}

func TestRegisterReservationUseCase_TransactorRollsBackOnRepoError(t *testing.T) {
	t.Parallel()
	activity := validFutureActivity(10)
	dog := validDog(20, 1)
	pass := validPass(30, 1, 5)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return dog, nil
		},
	}
	// PassRepository.Update now persists the counter and the audit
	// movement together, so a failed audit insert surfaces as a failed
	// Update. No reservation may be created afterwards.
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return pass, nil
		},
		update: func(_ context.Context, _ *domain.Pass, _ time.Time) error {
			return errors.New("add pass movement: movement insert failed")
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) { return nil, nil },
		create: func(context.Context, *domain.Reservation) (int, error) {
			t.Fatal("reservation Create should not be called after the pass Update fails")
			return 0, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "movement insert failed")
}

func TestRegisterReservationUseCase_ActivityRepoErrorIsWrapped(t *testing.T) {
	t.Parallel()
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return nil, errors.New("db connection lost")
		},
	}
	uc := newRegisterUseCase(activityRepo, nil, nil, nil, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "get activity")
	assert.Contains(t, err.Error(), "db connection lost")
}

// mustTrigger builds a TRIGGER pointing at a target trait code.
func mustTrigger(id int, name string, level domain.IncompatibilityLevel, target string) *domain.Incompatibility {
	trigger, err := domain.NewTriggerIncompatibility(id, name, level, target)
	if err != nil {
		panic(err)
	}
	return trigger
}

// mustTrait builds a TRAIT identified by its code.
func mustTrait(id int, code, name string, level domain.IncompatibilityLevel) *domain.Incompatibility {
	trait, err := domain.NewTraitIncompatibility(id, code, name, level)
	if err != nil {
		panic(err)
	}
	return trait
}

// dogWithTrigger returns a dog carrying the given trigger.
func dogWithTrigger(id, userID int, trigger *domain.Incompatibility) *domain.Dog {
	dog := validDog(id, userID)
	_, _ = dog.AddIncompatibility(trigger)
	return dog
}

// dogWithTrait returns a dog presenting the given trait.
func dogWithTrait(id, userID int, trait *domain.Incompatibility) *domain.Dog {
	dog := validDog(id, userID)
	_, _ = dog.AddTrait(trait)
	return dog
}

// registerFlowStubs returns the repos for a valid register flow where
// one existing confirmed reservation (dog 21) already holds a slot and
// other is the dog that holds it.
func registerFlowStubs(t *testing.T, dog, other *domain.Dog) (
	*stubActivityRepository, *stubDogRepository, *stubPassRepository, *mockReservationRepository,
) {
	t.Helper()
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return validFutureActivity(10), nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return dog, nil
		},
		getByIDs: func(_ context.Context, ids []int) ([]*domain.Dog, error) {
			assert.Equal(t, []int{21}, ids, "slot holders must be loaded for the compatibility check")
			return []*domain.Dog{other}, nil
		},
	}
	pass := validPass(30, 1, 5)
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return pass, nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return []*domain.Reservation{
				mustNewReservation(1, 10, 21, 30, domain.StatusConfirmed, fixedNow),
			}, nil
		},
	}
	return activityRepo, dogRepo, passRepo, reservationRepo
}

func TestRegisterReservationUseCase_AbsoluteConflictBlocks(t *testing.T) {
	t.Parallel()
	candidate := dogWithTrigger(20, 1, mustTrigger(1, "Reactivo a machos enteros", domain.IncompatibilityLevelAbsoluta, "MACHO_ENTERO"))
	other := dogWithTrait(21, 1, mustTrait(2, "MACHO_ENTERO", "Macho entero (no castrado)", domain.IncompatibilityLevelBaja))
	activityRepo, dogRepo, passRepo, reservationRepo := registerFlowStubs(t, candidate, other)
	var createCalled bool
	reservationRepo.create = func(context.Context, *domain.Reservation) (int, error) {
		createCalled = true
		t.Fatal("reservation Create must not be called when an ABSOLUTA conflict blocks")
		return 0, nil
	}
	var passUpdated bool
	passRepo.update = func(_ context.Context, _ *domain.Pass, _ time.Time) error {
		passUpdated = true
		return nil
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	require.Error(t, err)
	var incompatErr *IncompatibleDogsError
	assert.True(t, errors.As(err, &incompatErr), "expected IncompatibleDogsError, got %T", err)
	assert.Len(t, incompatErr.Conflicts, 1)
	assert.False(t, createCalled, "no reservation may be created")
	assert.False(t, passUpdated, "the pass session must not be consumed when the booking is blocked")
}

func TestRegisterReservationUseCase_MediumConflictCreatesPending(t *testing.T) {
	t.Parallel()
	candidate := dogWithTrigger(20, 1, mustTrigger(1, "Reactivo a machos enteros", domain.IncompatibilityLevelMedia, "MACHO_ENTERO"))
	other := dogWithTrait(21, 1, mustTrait(2, "MACHO_ENTERO", "Macho entero (no castrado)", domain.IncompatibilityLevelBaja))
	activityRepo, dogRepo, passRepo, reservationRepo := registerFlowStubs(t, candidate, other)
	var capturedStatus domain.ReservationStatus
	reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
		capturedStatus = r.Status()
		return 99, nil
	}
	var passUpdated bool
	passRepo.update = func(_ context.Context, _ *domain.Pass, _ time.Time) error {
		passUpdated = true
		return nil
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	output, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusPendingToConfirm, output.Status, "a MEDIA conflict holds the slot pending")
	assert.Equal(t, domain.StatusPendingToConfirm, capturedStatus)
	assert.True(t, passUpdated, "the pass session is still consumed: the slot is held")
}

func TestRegisterReservationUseCase_BajaConflictAlsoPending(t *testing.T) {
	t.Parallel()
	candidate := dogWithTrigger(20, 1, mustTrigger(1, "Reactivo a machos enteros", domain.IncompatibilityLevelBaja, "MACHO_ENTERO"))
	other := dogWithTrait(21, 1, mustTrait(2, "MACHO_ENTERO", "Macho entero (no castrado)", domain.IncompatibilityLevelBaja))
	activityRepo, dogRepo, passRepo, reservationRepo := registerFlowStubs(t, candidate, other)
	reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
		assert.Equal(t, domain.StatusPendingToConfirm, r.Status())
		return 99, nil
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	output, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusPendingToConfirm, output.Status)
}

func TestRegisterReservationUseCase_NoConflictStaysConfirmed(t *testing.T) {
	t.Parallel()
	// The candidate carries a trigger, but the dog holding the slot
	// presents no matching trait, so the evaluation finds no conflict.
	candidate := dogWithTrigger(20, 1, mustTrigger(1, "Reactivo a machos enteros", domain.IncompatibilityLevelMedia, "MACHO_ENTERO"))
	other := validDog(21, 1)
	activityRepo, dogRepo, passRepo, reservationRepo := registerFlowStubs(t, candidate, other)
	reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
		assert.Equal(t, domain.StatusConfirmed, r.Status())
		return 99, nil
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	output, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusConfirmed, output.Status)
}

// ── Pre-flight integrity checks (closed activity, inactive dog, individual
//    class foreign dog). These three checks all fire BEFORE any pass
//    movement is persisted, so a rejected request leaves no trace in the
//    pass ledger. They are also the audit-trail sentinels: a future
//    refactor that adds an adminOverride carve-out to any of them would
//    re-open the seat-stealing hole described in the security audit. ──

// validIndividualActivityForDog builds a future INDIVIDUAL_CLASS
// activity targeting the given dog. Capacity is 1 — the seat can be
// held by exactly one booking. Use ReconstituteActivity (the only
// constructor that accepts a dog id on INDIVIDUAL_CLASS without
// panicking) to keep the construction site concise.
func validIndividualActivityForDog(id, targetDogID int) *domain.Activity {
	act, err := domain.ReconstituteActivity(
		id, "1:1 con " + strconv.Itoa(targetDogID), "", "Escuela",
		domain.TypeIndividual, 1, 1, fixedNow.Add(7*24*time.Hour), false,
		&targetDogID, nil,
	)
	if err != nil {
		panic(err)
	}
	return act
}

// validClosedFutureActivity builds a future activity that has been
// marked closed (the only state mutation the registration flow is
// concerned with). Used to drive the closed-activity branch of
// runInTx.
func validClosedFutureActivity(id int) *domain.Activity {
	act, err := domain.ReconstituteActivity(
		id, "Cerrada", "", "Escuela",
		domain.TypeRoute, 5, 1, fixedNow.Add(7*24*time.Hour), true, nil, nil,
	)
	if err != nil {
		panic(err)
	}
	return act
}

// TestRegisterReservationUseCase_ActivityClosedBlocksBooking verifies
// that a closed activity is not bookable even when the requester
// owns a valid dog and pass and the seat is still free. The check
// runs BEFORE the capacity check so a closed activity with empty
// capacity stays closed.
func TestRegisterReservationUseCase_ActivityClosedBlocksBooking(t *testing.T) {
	t.Parallel()
	candidate := validDog(20, 1)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return validClosedFutureActivity(10), nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return candidate, nil
		},
	}
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return validPass(30, 1, 5), nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return nil, nil
		},
	}
	// Guard rails: the pass must NOT have been decremented and the
	// reservation must NOT have been written.
	var passUpdated, reservationCreated bool
	passRepo.update = func(_ context.Context, _ *domain.Pass, _ time.Time) error {
		passUpdated = true
		return nil
	}
	reservationRepo.create = func(context.Context, *domain.Reservation) (int, error) {
		reservationCreated = true
		return 0, nil
	}

	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrActivityClosed)
	assert.False(t, passUpdated, "closed-activity rejection must not consume a pass session")
	assert.False(t, reservationCreated, "closed-activity rejection must not write a reservation row")
}

// TestRegisterReservationUseCase_IndividualClassForeignDogBlocked is
// the regression test for the seat-stealing bug: a non-admin user
// who knows (or guesses) another user's individual class id must
// not be able to burn the slot or consume a pass session.
func TestRegisterReservationUseCase_IndividualClassForeignDogBlocked(t *testing.T) {
	t.Parallel()
	// The individual class targets dog 25 (a different dog, owned by
	// user 99). The requester is user 1 with their own dog 20.
	candidate := validDog(20, 1)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return validIndividualActivityForDog(10, 25), nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return candidate, nil
		},
	}
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return validPass(30, 1, 5), nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return nil, nil
		},
	}
	var passUpdated, reservationCreated bool
	passRepo.update = func(_ context.Context, _ *domain.Pass, _ time.Time) error {
		passUpdated = true
		return nil
	}
	reservationRepo.create = func(context.Context, *domain.Reservation) (int, error) {
		reservationCreated = true
		return 0, nil
	}

	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrIndividualClassDogMismatch)
	assert.False(t, passUpdated, "foreign-dog rejection must not consume a pass session")
	assert.False(t, reservationCreated, "foreign-dog rejection must not write a reservation row")
}

// TestRegisterReservationUseCase_IndividualClassOwnDogSucceeds is the
// positive control for the previous test: a request whose dog
// matches the individual class's target dog books normally. Without
// this case, a wrong-direction regression (the check firing for the
// matching dog too) would not be caught.
func TestRegisterReservationUseCase_IndividualClassOwnDogSucceeds(t *testing.T) {
	t.Parallel()
	candidate := validDog(20, 1)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			// The activity targets dog 20 — same id as the candidate.
			return validIndividualActivityForDog(10, 20), nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return candidate, nil
		},
	}
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return validPass(30, 1, 5), nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return nil, nil
		},
		create: func(_ context.Context, r *domain.Reservation) (int, error) {
			assert.Equal(t, domain.StatusConfirmed, r.Status())
			return 99, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	out, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusConfirmed, out.Status)
}

// TestRegisterReservationUseCase_InactiveDogBlocked verifies that a
// soft-deleted dog cannot be booked. Inactive dogs must not appear
// on any booking; re-activation is a separate dog-management
// operation.
func TestRegisterReservationUseCase_InactiveDogBlocked(t *testing.T) {
	t.Parallel()
	candidate := validDog(20, 1)
	candidate.Deactivate() // simulate a soft-deleted dog

	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return validFutureActivity(10), nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return candidate, nil
		},
	}
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return validPass(30, 1, 5), nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return nil, nil
		},
	}
	var passUpdated, reservationCreated bool
	passRepo.update = func(_ context.Context, _ *domain.Pass, _ time.Time) error {
		passUpdated = true
		return nil
	}
	reservationRepo.create = func(context.Context, *domain.Reservation) (int, error) {
		reservationCreated = true
		return 0, nil
	}

	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrDogNotActive)
	assert.False(t, passUpdated, "inactive-dog rejection must not consume a pass session")
	assert.False(t, reservationCreated, "inactive-dog rejection must not write a reservation row")
}

// newDogWithSex builds a dog with a specific sex and neutered state.
// User ID is required for ownership.
func newDogWithSex(t *testing.T, id, userID int, sex domain.Sex, neutered bool) *domain.Dog {
	t.Helper()
	d, err := domain.NewDog(id, "Luna", "Mixed", "ES-SN-"+strconv.Itoa(id), 24, sex, 10.0, userID)
	require.NoError(t, err)
	if neutered {
		d.SetNeutered(true)
	}
	return d
}

// sexNeuteredFlowStubs wires a register flow with a single existing
// slot holder (the "other" dog). The candidate is loaded via GetByID.
// Returns the same shape as registerFlowStubs but with no trigger
// machinery (the candidate has no triggers).
func sexNeuteredFlowStubs(candidate, other *domain.Dog) (
	*stubActivityRepository, *stubDogRepository, *stubPassRepository, *mockReservationRepository,
) {
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return validFutureActivity(10), nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return candidate, nil
		},
		getByIDs: func(_ context.Context, ids []int) ([]*domain.Dog, error) {
			return []*domain.Dog{other}, nil
		},
	}
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return validPass(30, 1, 5), nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return []*domain.Reservation{
				mustNewReservation(1, 10, other.ID(), 30, domain.StatusConfirmed, fixedNow),
			}, nil
		},
	}
	return activityRepo, dogRepo, passRepo, reservationRepo
}

func TestRegisterReservationUseCase_SexNeutered_IntactVsIntact_Pending(t *testing.T) {
	t.Parallel()
	// Policy: two intact males no longer block the booking; the
	// reservation is held at StatusPendingToConfirm with the
	// intact_vs_intact reason so an admin decides.
	candidate := newDogWithSex(t, 20, 1, domain.SexMale, false)
	other := newDogWithSex(t, 21, 99, domain.SexMale, false)
	activityRepo, dogRepo, passRepo, reservationRepo := sexNeuteredFlowStubs(candidate, other)
	var captured domain.ReservationStatus
	reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
		captured = r.Status()
		return 99, nil
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	out, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusPendingToConfirm, captured)
	assert.Equal(t, domain.StatusPendingToConfirm, out.Status)
	require.Len(t, out.PendingReasons, 1)
	assert.Equal(t, SexNeuteredReasonPrefix+domain.ReasonIntactVsIntact, out.PendingReasons[0].Code)
	assert.Equal(t, []int{20, 21}, out.PendingReasons[0].DogIDs)
}

func TestRegisterReservationUseCase_SexNeutered_IntactVsCastrated_Pending(t *testing.T) {
	t.Parallel()
	candidate := newDogWithSex(t, 20, 1, domain.SexMale, false)
	other := newDogWithSex(t, 21, 99, domain.SexMale, true)
	activityRepo, dogRepo, passRepo, reservationRepo := sexNeuteredFlowStubs(candidate, other)
	var captured domain.ReservationStatus
	reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
		captured = r.Status()
		return 99, nil
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	out, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusPendingToConfirm, captured)
	assert.Equal(t, domain.StatusPendingToConfirm, out.Status)
	require.Len(t, out.PendingReasons, 1)
	assert.Equal(t, SexNeuteredReasonPrefix+domain.ReasonIntactVsCastrated, out.PendingReasons[0].Code)
	assert.Equal(t, []int{20, 21}, out.PendingReasons[0].DogIDs)
}

func TestRegisterReservationUseCase_SexNeutered_CastratedVsCastrated_Pending(t *testing.T) {
	t.Parallel()
	candidate := newDogWithSex(t, 20, 1, domain.SexMale, true)
	other := newDogWithSex(t, 21, 99, domain.SexMale, true)
	activityRepo, dogRepo, passRepo, reservationRepo := sexNeuteredFlowStubs(candidate, other)
	reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
		assert.Equal(t, domain.StatusPendingToConfirm, r.Status())
		return 99, nil
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	out, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	require.Len(t, out.PendingReasons, 1)
	assert.Equal(t, SexNeuteredReasonPrefix+domain.ReasonCastratedVsCastrated, out.PendingReasons[0].Code)
}

func TestRegisterReservationUseCase_SexNeutered_FemaleNotAffected(t *testing.T) {
	t.Parallel()
	candidate := newDogWithSex(t, 20, 1, domain.SexFemale, false)
	other := newDogWithSex(t, 21, 99, domain.SexMale, false)
	activityRepo, dogRepo, passRepo, reservationRepo := sexNeuteredFlowStubs(candidate, other)
	reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
		assert.Equal(t, domain.StatusConfirmed, r.Status())
		return 99, nil
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	out, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusConfirmed, out.Status)
	assert.Empty(t, out.PendingReasons)
}

func TestRegisterReservationUseCase_SexNeutered_EmptyExisting_Confirmed(t *testing.T) {
	t.Parallel()
	candidate := newDogWithSex(t, 20, 1, domain.SexMale, false)
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return validFutureActivity(10), nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return candidate, nil
		},
		getByIDs: func(_ context.Context, ids []int) ([]*domain.Dog, error) {
			assert.Empty(t, ids, "no slot holders means GetByIDs returns empty slice")
			return []*domain.Dog{}, nil
		},
	}
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return validPass(30, 1, 5), nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return []*domain.Reservation{}, nil
		},
		create: func(_ context.Context, r *domain.Reservation) (int, error) {
			assert.Equal(t, domain.StatusConfirmed, r.Status())
			return 99, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	out, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusConfirmed, out.Status)
	assert.Empty(t, out.PendingReasons)
}

func TestRegisterReservationUseCase_SexNeutered_BidirectionalSymmetric(t *testing.T) {
	t.Parallel()
	// Two perspectives on the same pair (A,B) and (B,A) must produce
	// the same Reason() and the same Status, because the rule is
	// unconditional on the pair. We verify by swapping which dog is
	// the candidate and observing that the symmetric conflict produces
	// the same pending outcome.
	dogA := newDogWithSex(t, 20, 1, domain.SexMale, false)
	dogB := newDogWithSex(t, 21, 99, domain.SexMale, false)

	t.Run("A_candidate_B_existing_pending", func(t *testing.T) {
		activityRepo, dogRepo, passRepo, reservationRepo := sexNeuteredFlowStubs(dogA, dogB)
		var captured domain.ReservationStatus
		reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
			captured = r.Status()
			return 99, nil
		}
		uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
		out, err := uc.Execute(context.Background(), validRegisterInput())
		require.NoError(t, err)
		assert.Equal(t, domain.StatusPendingToConfirm, captured)
		assert.Equal(t, domain.StatusPendingToConfirm, out.Status)
		require.Len(t, out.PendingReasons, 1)
		assert.Equal(t, SexNeuteredReasonPrefix+domain.ReasonIntactVsIntact, out.PendingReasons[0].Code)
		assert.Equal(t, []int{20, 21}, out.PendingReasons[0].DogIDs)
	})

	t.Run("B_candidate_A_existing_pending", func(t *testing.T) {
		// Swap: B is the candidate, A is the existing slot holder.
		activityRepo := &stubActivityRepository{
			getByID: func(context.Context, int) (*domain.Activity, error) {
				return validFutureActivity(10), nil
			},
		}
		dogRepo := &stubDogRepository{
			getByID: func(context.Context, int) (*domain.Dog, error) {
				return dogB, nil
			},
			getByIDs: func(_ context.Context, ids []int) ([]*domain.Dog, error) {
				return []*domain.Dog{dogA}, nil
			},
		}
		passRepo := &stubPassRepository{
			getByID: func(context.Context, int) (*domain.Pass, error) {
				return validPass(30, 99, 5), nil
			},
		}
		reservationRepo := &mockReservationRepository{
			listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
				return []*domain.Reservation{
					mustNewReservation(1, 10, dogA.ID(), 30, domain.StatusConfirmed, fixedNow),
				}, nil
			},
		}
		var captured domain.ReservationStatus
		reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
			captured = r.Status()
			return 99, nil
		}
		in := MustNewRegisterReservationInput(99, 10, 21, 30, func() time.Time { return fixedNow })
		uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
		out, err := uc.Execute(context.Background(), in)
		require.NoError(t, err)
		assert.Equal(t, domain.StatusPendingToConfirm, captured)
		assert.Equal(t, domain.StatusPendingToConfirm, out.Status)
		require.Len(t, out.PendingReasons, 1)
		assert.Equal(t, SexNeuteredReasonPrefix+domain.ReasonIntactVsIntact, out.PendingReasons[0].Code)
		assert.Equal(t, []int{21, 20}, out.PendingReasons[0].DogIDs)
	})
}

func TestRegisterReservationUseCase_HasSpecialCondition_CreatesPending(t *testing.T) {
	t.Parallel()
	candidate := validDog(20, 1)
	trueVal := true
	require.NoError(t, candidate.ApplyPatch(domain.DogPatch{HasSpecialCondition: &trueVal}))
	other := validDog(21, 99)
	activityRepo, dogRepo, passRepo, reservationRepo := sexNeuteredFlowStubs(candidate, other)
	reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
		assert.Equal(t, domain.StatusPendingToConfirm, r.Status())
		return 99, nil
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	out, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusPendingToConfirm, out.Status)
	require.Len(t, out.PendingReasons, 1)
	assert.Equal(t, domain.ReasonHasSpecialCondition, out.PendingReasons[0].Code)
	assert.Equal(t, []int{20}, out.PendingReasons[0].DogIDs)
}

func TestRegisterReservationUseCase_HasSpecialCondition_WithSexPending_BothReasons(t *testing.T) {
	t.Parallel()
	candidate := validDog(20, 1)
	trueVal := true
	require.NoError(t, candidate.ApplyPatch(domain.DogPatch{HasSpecialCondition: &trueVal}))
	// Candidate must be MALE for the sex/neutered check to apply.
	candidateMale, err := domain.NewDog(20, "Luna", "Labrador", "ES-HSC-M", 24, domain.SexMale, 10.0, 1)
	require.NoError(t, err)
	require.NoError(t, candidateMale.ApplyPatch(domain.DogPatch{HasSpecialCondition: &trueVal}))

	other := newDogWithSex(t, 21, 99, domain.SexMale, true)
	activityRepo, dogRepo, passRepo, reservationRepo := sexNeuteredFlowStubs(candidateMale, other)
	reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
		assert.Equal(t, domain.StatusPendingToConfirm, r.Status())
		return 99, nil
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	out, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusPendingToConfirm, out.Status)
	// Both reasons must be present, in evaluation order: sex first
	// (because the sex check runs before the special-condition flag).
	require.Len(t, out.PendingReasons, 2)
	assert.Equal(t, SexNeuteredReasonPrefix+domain.ReasonIntactVsCastrated, out.PendingReasons[0].Code)
	assert.Equal(t, domain.ReasonHasSpecialCondition, out.PendingReasons[1].Code)
}

func TestRegisterReservationUseCase_SizeMismatchBlocks(t *testing.T) {
	t.Parallel()
	userID := 1 // matches validRegisterInput() (userID=1)
	dogID := 20
	activityID := 10

	// Activity targets MINI bracket.
	mini := domain.SizeBracketMini
	activity, err := domain.NewActivity(activityID, "Paseo Minis", "", "Parque",
		domain.TypeRoute, 5, 1, fixedNow.Add(7*24*time.Hour), nil, &mini)
	require.NoError(t, err)

	// Dog is in the MEDIUM bracket — must be rejected with ErrDogSizeMismatch.
	dog := validDog(15.0, userID) // 15 kg → MEDIUM

	activityRepo := &stubActivityRepository{
		getByID: func(_ context.Context, id int) (*domain.Activity, error) {
			assert.Equal(t, activityID, id)
			return activity, nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(_ context.Context, id int) (*domain.Dog, error) {
			assert.Equal(t, dogID, id)
			return dog, nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(_ context.Context, _ int) ([]*domain.Reservation, error) {
			return nil, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, nil, reservationRepo, nil)
	in := validRegisterInput()
	// validRegisterInput uses default activityID=10, dogID=20.
	_, err = uc.Execute(context.Background(), in)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrDogSizeMismatch)
}

func TestRegisterReservationUseCase_AdminOverrideBypassesSizeMismatch(t *testing.T) {
	t.Parallel()
	userID := 7
	dogID := 20
	activityID := 10

	mini := domain.SizeBracketMini
	activity, err := domain.NewActivity(activityID, "Paseo Minis", "", "Parque",
		domain.TypeRoute, 5, 1, fixedNow.Add(7*24*time.Hour), nil, &mini)
	require.NoError(t, err)

	// MEDIUM dog — would normally be rejected; admin override should let it through.
	dog := validDog(15.0, userID)

	activityRepo := &stubActivityRepository{
		getByID: func(_ context.Context, id int) (*domain.Activity, error) {
			return activity, nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(_ context.Context, id int) (*domain.Dog, error) {
			return dog, nil
		},
	}
	passRepo := &stubPassRepository{
		getByID: func(_ context.Context, id int) (*domain.Pass, error) {
			return validPass(30, userID, 5), nil
		},
		update: func(_ context.Context, _ *domain.Pass, _ time.Time) error { return nil },
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(_ context.Context, _ int) ([]*domain.Reservation, error) {
			return nil, nil
		},
		create: func(_ context.Context, _ *domain.Reservation) (int, error) { return 99, nil },
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	in, err := NewRegisterReservationInput(userID, activityID, dogID, 30, func() time.Time { return fixedNow })
	require.NoError(t, err)
	in.adminOverride = true
	output, err := uc.Execute(context.Background(), in)
	require.NoError(t, err)
	assert.Equal(t, 99, output.ID)
}

func TestRegisterReservationUseCase_BidirectionalConflict(t *testing.T) {
	t.Parallel()
	// The candidate carries a trigger on MACHO_ENTERO and the existing
	// dog presents that trait AND carries a trigger on ALTA_ENERGIA for
	// which the candidate presents the trait. Both directions fire.
	candidate := dogWithTrigger(20, 1, mustTrigger(1, "Reactivo a machos enteros", domain.IncompatibilityLevelMedia, "MACHO_ENTERO"))
	_, _ = candidate.AddTrait(mustTrait(3, "ALTA_ENERGIA", "Alta energía", domain.IncompatibilityLevelBaja))

	other := dogWithTrait(21, 1, mustTrait(2, "MACHO_ENTERO", "Macho entero (no castrado)", domain.IncompatibilityLevelBaja))
	_, _ = other.AddIncompatibility(mustTrigger(4, "Reactivo a alta energía", domain.IncompatibilityLevelMedia, "ALTA_ENERGIA"))

	activityRepo, dogRepo, passRepo, reservationRepo := registerFlowStubs(t, candidate, other)
	var capturedStatus domain.ReservationStatus
	reservationRepo.create = func(_ context.Context, r *domain.Reservation) (int, error) {
		capturedStatus = r.Status()
		return 99, nil
	}
	passRepo.update = func(_ context.Context, _ *domain.Pass, _ time.Time) error { return nil }

	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	output, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusPendingToConfirm, output.Status)
	assert.Equal(t, domain.StatusPendingToConfirm, capturedStatus)
}

func TestRegisterReservationUseCase_MixedSeverityAbsoluteWins(t *testing.T) {
	t.Parallel()
	// One direction fires ABSOLUTA, the other fires MEDIA. The ABSOLUTA
	// must block the booking regardless of the MEDIA conflict.
	candidate := dogWithTrigger(20, 1, mustTrigger(1, "Reactivo a machos enteros", domain.IncompatibilityLevelAbsoluta, "MACHO_ENTERO"))
	_, _ = candidate.AddTrait(mustTrait(3, "ALTA_ENERGIA", "Alta energía", domain.IncompatibilityLevelBaja))

	other := dogWithTrait(21, 1, mustTrait(2, "MACHO_ENTERO", "Macho entero (no castrado)", domain.IncompatibilityLevelBaja))
	_, _ = other.AddIncompatibility(mustTrigger(4, "Reactivo a alta energía", domain.IncompatibilityLevelMedia, "ALTA_ENERGIA"))

	activityRepo, dogRepo, passRepo, reservationRepo := registerFlowStubs(t, candidate, other)
	var createCalled bool
	reservationRepo.create = func(context.Context, *domain.Reservation) (int, error) {
		createCalled = true
		t.Fatal("reservation Create must not be called on ABSOLUTA conflict")
		return 0, nil
	}
	passRepo.update = func(_ context.Context, _ *domain.Pass, _ time.Time) error { return nil }
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	require.Error(t, err)
	var incompatErr *IncompatibleDogsError
	require.True(t, errors.As(err, &incompatErr), "expected IncompatibleDogsError, got %T", err)
	assert.GreaterOrEqual(t, len(incompatErr.Conflicts), 2, "both directions must fire")
	assert.False(t, createCalled, "no reservation may be created")
}

func TestRegisterReservationUseCase_GetByIDsErrorWrapped(t *testing.T) {
	t.Parallel()
	activityRepo, dogRepo, passRepo, reservationRepo := registerFlowStubs(t, validDog(20, 1), validDog(21, 1))
	dogRepo.getByIDs = func(context.Context, []int) ([]*domain.Dog, error) {
		return nil, errors.New("db connection lost")
	}
	passRepo.update = func(_ context.Context, _ *domain.Pass, _ time.Time) error { return nil }
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "get dogs holding a slot")
	assert.Contains(t, err.Error(), "db connection lost")
}

func TestRegisterReservationUseCase_ListByActivityErrorWrapped(t *testing.T) {
	t.Parallel()
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return validFutureActivity(10), nil
		},
	}
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return validDog(20, 1), nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return nil, errors.New("query timeout")
		},
	}
	pass := validPass(30, 1, 5)
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) { return pass, nil },
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	_, err := uc.Execute(context.Background(), validRegisterInput())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list reservations for activity")
	assert.Contains(t, err.Error(), "query timeout")
}

func TestRegisterReservationUseCase_PendingReservationAlsoHoldsSlot(t *testing.T) {
	t.Parallel()
	// A PENDING_TO_CONFIRM reservation occupies its slot for the capacity
	// check AND its dog is loaded for the compatibility check.
	activityRepo := &stubActivityRepository{
		getByID: func(context.Context, int) (*domain.Activity, error) {
			return validFutureActivity(10), nil
		},
	}
	candidate := dogWithTrigger(20, 1, mustTrigger(1, "Reactivo a machos enteros", domain.IncompatibilityLevelMedia, "MACHO_ENTERO"))
	other := dogWithTrait(21, 1, mustTrait(2, "MACHO_ENTERO", "Macho entero (no castrado)", domain.IncompatibilityLevelBaja))
	dogRepo := &stubDogRepository{
		getByID: func(context.Context, int) (*domain.Dog, error) {
			return candidate, nil
		},
		getByIDs: func(_ context.Context, ids []int) ([]*domain.Dog, error) {
			assert.Equal(t, []int{21}, ids)
			return []*domain.Dog{other}, nil
		},
	}
	pass := validPass(30, 1, 5)
	passRepo := &stubPassRepository{
		getByID: func(context.Context, int) (*domain.Pass, error) {
			return pass, nil
		},
	}
	reservationRepo := &mockReservationRepository{
		listByActivity: func(context.Context, int) ([]*domain.Reservation, error) {
			return []*domain.Reservation{
				mustNewReservation(1, 10, 21, 30, domain.StatusPendingToConfirm, fixedNow),
			}, nil
		},
		create: func(_ context.Context, r *domain.Reservation) (int, error) {
			assert.Equal(t, domain.StatusPendingToConfirm, r.Status())
			return 99, nil
		},
	}
	uc := newRegisterUseCase(activityRepo, dogRepo, passRepo, reservationRepo, nil)
	output, err := uc.Execute(context.Background(), validRegisterInput())
	require.NoError(t, err)
	assert.Equal(t, domain.StatusPendingToConfirm, output.Status)
}
