package dog

import (
	"context"

	"dogpaw/internal/domain"
)

type mockDogRepository struct {
	create                func(ctx context.Context, dog *domain.Dog) (int, error)
	update                func(ctx context.Context, dog *domain.Dog) error
	getByID               func(ctx context.Context, id int) (*domain.Dog, error)
	getByIDForUpdate      func(ctx context.Context, id int) (*domain.Dog, error)
	getByIDs              func(ctx context.Context, ids []int) ([]*domain.Dog, error)
	listByOwner           func(ctx context.Context, userID, limit, offset int) ([]*domain.Dog, error)
	listAll               func(ctx context.Context, activeOnly bool, limit, offset int) ([]*domain.Dog, error)
	listByIncompatibility func(ctx context.Context, incompatibilityID, limit, offset int) ([]*domain.Dog, error)
	listByBreed           func(ctx context.Context, breed string, limit, offset int) ([]*domain.Dog, error)
	listBySex             func(ctx context.Context, sex domain.Sex, limit, offset int) ([]*domain.Dog, error)
	listByNeutered        func(ctx context.Context, neutered bool, limit, offset int) ([]*domain.Dog, error)
	listByHeat            func(ctx context.Context, heat bool, limit, offset int) ([]*domain.Dog, error)
	listByIsActive        func(ctx context.Context, isActive bool, limit, offset int) ([]*domain.Dog, error)
	listByAgeBracket      func(ctx context.Context, bracket domain.AgeBracket, limit, offset int) ([]*domain.Dog, error)
	listBySizeBracket     func(ctx context.Context, bracket domain.SizeBracket, limit, offset int) ([]*domain.Dog, error)
	delete                func(ctx context.Context, id int) error
}

func (m *mockDogRepository) Create(ctx context.Context, dog *domain.Dog) (int, error) {
	if m.create != nil {
		return m.create(ctx, dog)
	}
	return 0, nil
}

func (m *mockDogRepository) Update(ctx context.Context, dog *domain.Dog) error {
	if m.update != nil {
		return m.update(ctx, dog)
	}
	return nil
}

func (m *mockDogRepository) GetByID(ctx context.Context, id int) (*domain.Dog, error) {
	if m.getByID != nil {
		return m.getByID(ctx, id)
	}
	return nil, nil
}

func (m *mockDogRepository) GetByIDForUpdate(ctx context.Context, id int) (*domain.Dog, error) {
	if m.getByIDForUpdate != nil {
		return m.getByIDForUpdate(ctx, id)
	}
	if m.getByID != nil {
		return m.getByID(ctx, id)
	}
	return nil, nil
}

func (m *mockDogRepository) GetByIDs(ctx context.Context, ids []int) ([]*domain.Dog, error) {
	if m.getByIDs != nil {
		return m.getByIDs(ctx, ids)
	}
	return nil, nil
}

func (m *mockDogRepository) ListByOwner(ctx context.Context, userID, limit, offset int) ([]*domain.Dog, error) {
	if m.listByOwner != nil {
		return m.listByOwner(ctx, userID, limit, offset)
	}
	return nil, nil
}

func (m *mockDogRepository) ListAll(ctx context.Context, activeOnly bool, limit, offset int) ([]*domain.Dog, error) {
	if m.listAll != nil {
		return m.listAll(ctx, activeOnly, limit, offset)
	}
	return nil, nil
}

func (m *mockDogRepository) ListByIncompatibility(ctx context.Context, incompatibilityID, limit, offset int) ([]*domain.Dog, error) {
	if m.listByIncompatibility != nil {
		return m.listByIncompatibility(ctx, incompatibilityID, limit, offset)
	}
	return nil, nil
}

func (m *mockDogRepository) ListByBreed(ctx context.Context, breed string, limit, offset int) ([]*domain.Dog, error) {
	if m.listByBreed != nil {
		return m.listByBreed(ctx, breed, limit, offset)
	}
	return nil, nil
}

func (m *mockDogRepository) ListBySex(ctx context.Context, sex domain.Sex, limit, offset int) ([]*domain.Dog, error) {
	if m.listBySex != nil {
		return m.listBySex(ctx, sex, limit, offset)
	}
	return nil, nil
}

func (m *mockDogRepository) ListByNeutered(ctx context.Context, neutered bool, limit, offset int) ([]*domain.Dog, error) {
	if m.listByNeutered != nil {
		return m.listByNeutered(ctx, neutered, limit, offset)
	}
	return nil, nil
}

func (m *mockDogRepository) ListByHeat(ctx context.Context, heat bool, limit, offset int) ([]*domain.Dog, error) {
	if m.listByHeat != nil {
		return m.listByHeat(ctx, heat, limit, offset)
	}
	return nil, nil
}

func (m *mockDogRepository) ListByIsActive(ctx context.Context, isActive bool, limit, offset int) ([]*domain.Dog, error) {
	if m.listByIsActive != nil {
		return m.listByIsActive(ctx, isActive, limit, offset)
	}
	return nil, nil
}

func (m *mockDogRepository) ListByAgeBracket(ctx context.Context, bracket domain.AgeBracket, limit, offset int) ([]*domain.Dog, error) {
	if m.listByAgeBracket != nil {
		return m.listByAgeBracket(ctx, bracket, limit, offset)
	}
	return nil, nil
}

func (m *mockDogRepository) ListBySizeBracket(ctx context.Context, bracket domain.SizeBracket, limit, offset int) ([]*domain.Dog, error) {
	if m.listBySizeBracket != nil {
		return m.listBySizeBracket(ctx, bracket, limit, offset)
	}
	return nil, nil
}

func (m *mockDogRepository) Delete(ctx context.Context, id int) error {
	if m.delete != nil {
		return m.delete(ctx, id)
	}
	return nil
}

// stubTransactor is a fake Transactor for dog use case tests. By
// default it invokes the closure synchronously without a real DB
// transaction; tests can swap fn to inject behaviour.
type stubTransactor struct {
	fn func(ctx context.Context, fn func(ctx context.Context) error) error
}

func (s *stubTransactor) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if s.fn != nil {
		return s.fn(ctx, fn)
	}
	return fn(ctx)
}

type mockUserRepository struct {
	getByID func(ctx context.Context, id int) (*domain.User, error)
}

func (m *mockUserRepository) GetByID(ctx context.Context, id int) (*domain.User, error) {
	if m.getByID != nil {
		return m.getByID(ctx, id)
	}
	return nil, nil
}

func (m *mockUserRepository) GetByIDs(_ context.Context, _ []int) ([]*domain.User, error) {
	return nil, nil
}
func (m *mockUserRepository) GetByEmail(_ context.Context, _ string) (*domain.User, error) {
	return nil, nil
}
func (m *mockUserRepository) Create(_ context.Context, _ *domain.User) (int, error) {
	return 0, nil
}
func (m *mockUserRepository) Update(_ context.Context, _ *domain.User) error { return nil }
func (m *mockUserRepository) Delete(_ context.Context, _ int) error          { return nil }
func (m *mockUserRepository) ListAll(_ context.Context) ([]*domain.User, error) {
	return nil, nil
}
func (m *mockUserRepository) ListAllPaged(_ context.Context, _, _ int) ([]*domain.User, error) {
	return nil, nil
}
func (m *mockUserRepository) ListByIsActive(_ context.Context, _ bool, _, _ int) ([]*domain.User, error) {
	return nil, nil
}
func (m *mockUserRepository) ListAllEmails(_ context.Context) ([]string, error) {
	return nil, nil
}

func validIncompatibility() *domain.Incompatibility {
	i, err := domain.NewTriggerIncompatibility(1, "Reactivo a machos enteros", domain.IncompatibilityLevelAbsoluta, "MACHO_ENTERO")
	if err != nil {
		panic(err)
	}
	return i
}

func newIncompatibility(id int, nombre string, tipo domain.IncompatibilityLevel) *domain.Incompatibility {
	i, err := domain.NewTriggerIncompatibility(id, nombre, tipo, "MACHO_ENTERO")
	if err != nil {
		panic(err)
	}
	return i
}
