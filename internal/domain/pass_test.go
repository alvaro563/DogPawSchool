package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"dogpaw/internal/domain"
)

var fixedNow = time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

func newTestPass(t *testing.T, opts ...func(*domain.Pass)) *domain.Pass {
	t.Helper()
	now := fixedNow
	p, err := domain.NewPass(1, 10, 10, 100, domain.PassGeneric, 1, now, now, nil, false)
	if err != nil {
		t.Fatalf("newTestPass: %v", err)
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

func TestNewPass(t *testing.T) {
	t.Parallel()
	t.Run("happy_path", func(t *testing.T) {
		now := fixedNow
		exp := now.Add(30 * 24 * time.Hour)
		p, err := domain.NewPass(1, 10, 10, 100, domain.PassGeneric, 1, now, now, &exp, false)
		assert.NoError(t, err)
		assert.Equal(t, 10, p.RemainingSessions())
		assert.Equal(t, &exp, p.ExpiresAt())
	})

	t.Run("validation_errors", func(t *testing.T) {
		now := fixedNow
		tests := []struct {
			name      string
			id        int
			n         int
			remaining int
			price     int
			pt        domain.PassType
			userID    int
			now       time.Time
			expires   *time.Time
			wantInErr string
		}{
			{"negative_id", -1, 10, 10, 100, domain.PassGeneric, 1, now, nil, "id must not be negative"},
			{"zero_sessions", 1, 0, 0, 100, domain.PassGeneric, 1, now, nil, "numOfSessions must be greater than 0"},
			{"remaining_exceeds_total", 1, 5, 6, 100, domain.PassGeneric, 1, now, nil, "remainingSessions (6) must not exceed numOfSessions (5)"},
			{"negative_remaining", 1, 10, -1, 100, domain.PassGeneric, 1, now, nil, "remainingSessions must not be negative"},
			{"negative_price", 1, 10, 10, -1, domain.PassGeneric, 1, now, nil, "price must not be negative"},
			{"invalid_type", 1, 10, 10, 100, domain.PassType("INVALID"), 1, now, nil, "invalid passType"},
			{"zero_user_id", 1, 10, 10, 100, domain.PassGeneric, 0, now, nil, "userID must be greater than 0"},
			{"zero_time", 1, 10, 10, 100, domain.PassGeneric, 1, time.Time{}, nil, "createdAt must be a valid time"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := domain.NewPass(tt.id, tt.n, tt.remaining, tt.price, tt.pt, tt.userID, tt.now, tt.now, tt.expires, false)
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantInErr)
			})
		}
	})
}

func TestPass_IsExpired(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)
	creationTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		expiresAt *time.Time
		now       time.Time
		expected  bool
	}{
		{"nil_expiration_means_open_pass", nil, now, false},
		{"future_expiration_not_expired", ptrTime(now.Add(time.Hour)), now, false},
		{"past_expiration_is_expired", ptrTime(now.Add(-time.Hour)), now, true},
		{"expiration_exactly_at_now_is_not_expired", ptrTime(now), now, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := domain.NewPass(1, 10, 10, 100, domain.PassGeneric, 1, creationTime, creationTime, tt.expiresAt, false)
			assert.NoError(t, err)
			assert.Equal(t, tt.expected, p.IsExpired(tt.now))
		})
	}
}

func TestPass_IsExhausted(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		remaining int
		expected  bool
	}{
		{"zero_remaining_is_exhausted", 0, true},
		{"negative_remaining_is_exhausted", -1, true},
		{"one_remaining_is_not_exhausted", 1, false},
		{"many_remaining_is_not_exhausted", 50, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestPass(t)
			for i := 0; i < 10-tt.remaining; i++ {
				_, _ = p.ConsumeSession("consume", fixedNow)
			}
			assert.Equal(t, tt.expected, p.IsExhausted())
		})
	}
}

func TestPass_CanConsume(t *testing.T) {
	t.Parallel()
	p := newTestPass(t)
	assert.True(t, p.CanConsume(fixedNow))
	for i := 0; i < 10; i++ {
		_, _ = p.ConsumeSession("consume", fixedNow)
	}
	assert.False(t, p.CanConsume(fixedNow))
}

func TestPass_ConsumeSession(t *testing.T) {
	t.Parallel()
	t.Run("happy_path", func(t *testing.T) {
		p := newTestPass(t)
		now := fixedNow
		mov, err := p.ConsumeSession("Booking Route", now)
		assert.NoError(t, err)
		assert.Equal(t, -1, mov.Amount())
		assert.Equal(t, "Booking Route", mov.Reason())
		assert.Equal(t, 9, p.RemainingSessions())
		assert.Len(t, p.PendingMovements(), 1)
	})

	t.Run("empty_reason_returns_error", func(t *testing.T) {
		p := newTestPass(t)
		_, err := p.ConsumeSession("", fixedNow)
		assert.Error(t, err)
	})

	t.Run("exhausted_returns_error", func(t *testing.T) {
		p := newTestPass(t)
		for i := 0; i < 10; i++ {
			_, _ = p.ConsumeSession("consume", fixedNow)
		}
		_, err := p.ConsumeSession("one more", fixedNow)
		assert.Error(t, err)
	})
}

func TestPass_CanRefund_RefundSession(t *testing.T) {
	t.Parallel()
	t.Run("cannot_refund_when_full", func(t *testing.T) {
		p := newTestPass(t)
		assert.False(t, p.CanRefund())
		_, err := p.RefundSession("refund", fixedNow)
		assert.Error(t, err)
	})

	t.Run("can_refund_after_consume", func(t *testing.T) {
		p := newTestPass(t)
		_, _ = p.ConsumeSession("consume", fixedNow)
		assert.True(t, p.CanRefund())
		mov, err := p.RefundSession("Cancellation in time", fixedNow)
		assert.NoError(t, err)
		assert.Equal(t, 1, mov.Amount())
		assert.Equal(t, 10, p.RemainingSessions())
	})

	t.Run("empty_reason_returns_error", func(t *testing.T) {
		p := newTestPass(t)
		_, _ = p.ConsumeSession("consume", fixedNow)
		_, err := p.RefundSession("", fixedNow)
		assert.Error(t, err)
	})

	t.Run("refund_works_on_expired_pass_admin_override", func(t *testing.T) {
		// Document the admin-override policy: an admin can refund an
		// expired pass (e.g., when the school cancels the activity).
		// This is enforced at the use case layer, NOT at the entity
		// layer, so the entity's RefundSession does not refuse.
		creationTime := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		expiry := time.Date(2020, 12, 31, 0, 0, 0, 0, time.UTC)
		now := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC) // after expiry
		p := domain.MustNewPass(1, 10, 10, 100, domain.PassGeneric, 1, creationTime, creationTime, &expiry, false)
		assert.True(t, p.IsExpired(now), "pass should be expired at this point in time")
		_, _ = p.ConsumeSession("consume", creationTime)
		mov, err := p.RefundSession("Admin override: activity cancelled", now)
		assert.NoError(t, err, "RefundSession should NOT check IsExpired (admin override)")
		assert.Equal(t, 1, mov.Amount())
		assert.Equal(t, 10, p.RemainingSessions())
	})
}

func TestPass_AdjustSessions(t *testing.T) {
	t.Parallel()

	t.Run("decrement_by_one", func(t *testing.T) {
		p := newTestPass(t)
		mov, err := p.AdjustSessions(-1, "ajuste manual", fixedNow)
		assert.NoError(t, err)
		assert.Equal(t, -1, mov.Amount())
		assert.Equal(t, "ajuste manual", mov.Reason())
		assert.Equal(t, fixedNow, mov.CreatedAt())
		assert.Equal(t, 9, p.RemainingSessions())
		assert.Len(t, p.PendingMovements(), 1)
	})

	t.Run("increment_restores_session", func(t *testing.T) {
		p := newTestPass(t)
		_, _ = p.ConsumeSession("consume", fixedNow)
		mov, err := p.AdjustSessions(1, "ajuste manual", fixedNow)
		assert.NoError(t, err)
		assert.Equal(t, 1, mov.Amount())
		assert.Equal(t, 10, p.RemainingSessions())
		assert.Len(t, p.PendingMovements(), 2)
	})

	t.Run("below_zero_returns_error", func(t *testing.T) {
		p := newTestPass(t)
		_, err := p.AdjustSessions(-11, "ajuste manual", fixedNow)
		assert.Error(t, err)
		var verr *domain.PassValidationError
		assert.ErrorAs(t, err, &verr)
		assert.Equal(t, "remaining_sessions", verr.Field)
		assert.Equal(t, 10, p.RemainingSessions())
		assert.Empty(t, p.PendingMovements())
	})

	t.Run("above_total_returns_error", func(t *testing.T) {
		p := newTestPass(t)
		_, err := p.AdjustSessions(1, "ajuste manual", fixedNow)
		assert.Error(t, err)
		var verr *domain.PassValidationError
		assert.ErrorAs(t, err, &verr)
		assert.Equal(t, "remaining_sessions", verr.Field)
		assert.Equal(t, 10, p.RemainingSessions())
		assert.Empty(t, p.PendingMovements())
	})

	t.Run("zero_delta_returns_error", func(t *testing.T) {
		p := newTestPass(t)
		_, err := p.AdjustSessions(0, "ajuste manual", fixedNow)
		assert.Error(t, err)
		var verr *domain.PassValidationError
		assert.ErrorAs(t, err, &verr)
		assert.Equal(t, "delta", verr.Field)
		assert.Empty(t, p.PendingMovements())
	})

	t.Run("empty_reason_returns_error", func(t *testing.T) {
		p := newTestPass(t)
		_, err := p.AdjustSessions(1, "", fixedNow)
		assert.Error(t, err)
		assert.Empty(t, p.PendingMovements())
	})

	t.Run("works_on_expired_pass_admin_override", func(t *testing.T) {
		creationTime := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		expiry := time.Date(2020, 12, 31, 0, 0, 0, 0, time.UTC)
		now := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC) // after expiry
		p := domain.MustNewPass(1, 10, 10, 100, domain.PassGeneric, 1, creationTime, creationTime, &expiry, false)
		assert.True(t, p.IsExpired(now))
		_, _ = p.ConsumeSession("consume", creationTime)
		mov, err := p.AdjustSessions(1, "ajuste manual", now)
		assert.NoError(t, err, "AdjustSessions should NOT check IsExpired (admin override)")
		assert.Equal(t, 1, mov.Amount())
		assert.Equal(t, 10, p.RemainingSessions())
	})
}

func TestNewPassMovement(t *testing.T) {
	t.Parallel()
	now := fixedNow
	t.Run("happy_path", func(t *testing.T) {
		m, err := domain.NewPassMovement(1, 1, -1, "Booking", now)
		assert.NoError(t, err)
		assert.Equal(t, 1, m.ID())
		assert.Equal(t, 1, m.PassID())
		assert.Equal(t, -1, m.Amount())
		assert.Equal(t, "Booking", m.Reason())
		assert.Equal(t, now, m.CreatedAt())
	})

	t.Run("validation_errors", func(t *testing.T) {
		tests := []struct {
			name      string
			id        int
			passID    int
			amount    int
			reason    string
			now       time.Time
			wantInErr string
		}{
			{"negative_id", -1, 1, -1, "r", now, "id must not be negative"},
			{"zero_passID", 1, 0, -1, "r", now, "passID must be greater than 0"},
			{"zero_amount", 1, 1, 0, "r", now, "amount must not be zero"},
			{"empty_reason", 1, 1, -1, "", now, "reason must not be empty"},
			{"zero_time", 1, 1, -1, "r", time.Time{}, "createdAt must be a valid time"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := domain.NewPassMovement(tt.id, tt.passID, tt.amount, tt.reason, tt.now)
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantInErr)
			})
		}
	})
}

func TestPassType_IsValid(t *testing.T) {
	t.Parallel()
	assert.True(t, domain.PassGeneric.IsValid())
	assert.True(t, domain.PassSpecial.IsValid())
	assert.False(t, domain.PassType("").IsValid())
	assert.False(t, domain.PassType("OTHER").IsValid())
}

func ptrTime(t time.Time) *time.Time {
	return &t
}

func TestPass_ApplyPatch(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)
	newExpiry := time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC)
	originalExpiry := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)

	t.Run("empty_patch_is_noop", func(t *testing.T) {
		pass := domain.MustNewPass(1, 10, 10, 100, domain.PassGeneric, 1, now, now, &originalExpiry, false)
		err := pass.ApplyPatch(domain.PassPatch{})
		assert.NoError(t, err)
		assert.Equal(t, 100, pass.Price())
		assert.Equal(t, domain.PassGeneric, pass.Type())
		assert.Equal(t, &originalExpiry, pass.ExpiresAt())
	})

	t.Run("applies_all_editable_fields", func(t *testing.T) {
		pass := domain.MustNewPass(1, 10, 10, 100, domain.PassGeneric, 1, now, now, &originalExpiry, false)
		newPrice := 15000
		newType := domain.PassSpecial
		patch := domain.PassPatch{
			Price:     &newPrice,
			PassType:  &newType,
			ExpiresAt: &newExpiry,
		}
		err := pass.ApplyPatch(patch)
		assert.NoError(t, err)
		assert.Equal(t, 15000, pass.Price())
		assert.Equal(t, domain.PassSpecial, pass.Type())
		assert.Equal(t, &newExpiry, pass.ExpiresAt())
	})

	t.Run("non_editable_fields_unchanged", func(t *testing.T) {
		pass := domain.MustNewPass(42, 10, 10, 100, domain.PassGeneric, 7, now, now, nil, false)
		newPrice := 999
		patch := domain.PassPatch{Price: &newPrice}
		err := pass.ApplyPatch(patch)
		assert.NoError(t, err)
		// Editable field changed.
		assert.Equal(t, 999, pass.Price())
		// Non-editable fields must not change.
		assert.Equal(t, 42, pass.ID())
		assert.Equal(t, 10, pass.NumOfSessions())
		assert.Equal(t, 10, pass.RemainingSessions())
		assert.Equal(t, 7, pass.UserID())
		assert.Equal(t, now, pass.CreatedAt())
	})

	t.Run("validation_errors", func(t *testing.T) {
		pass := domain.MustNewPass(1, 10, 10, 100, domain.PassGeneric, 1, now, now, nil, false)
		negativePrice := -1
		invalidType := domain.PassType("INVALID")
		zeroTime := time.Time{}
		validPrice := 200

		tests := []struct {
			name      string
			patch     domain.PassPatch
			wantField string
		}{
			{"negative_price", domain.PassPatch{Price: &negativePrice}, "price"},
			{"invalid_type", domain.PassPatch{PassType: &invalidType}, "pass_type"},
			{"zero_expires_at", domain.PassPatch{ExpiresAt: &zeroTime}, "expires_at"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				err := pass.ApplyPatch(tt.patch)
				assert.Error(t, err)
				var validationErr *domain.PassValidationError
				assert.True(t, errors.As(err, &validationErr))
				assert.Equal(t, tt.wantField, validationErr.Field)
			})
		}

		// Pass should not have been mutated by any failed patch.
		assert.Equal(t, 100, pass.Price())
		assert.Equal(t, domain.PassGeneric, pass.Type())
		assert.Nil(t, pass.ExpiresAt())

		// A valid patch applied after a failed one should still work.
		err := pass.ApplyPatch(domain.PassPatch{Price: &validPrice})
		assert.NoError(t, err)
		assert.Equal(t, 200, pass.Price())
	})

	t.Run("zero_price_is_allowed", func(t *testing.T) {
		pass := domain.MustNewPass(1, 10, 10, 100, domain.PassGeneric, 1, now, now, nil, false)
		zeroPrice := 0
		err := pass.ApplyPatch(domain.PassPatch{Price: &zeroPrice})
		assert.NoError(t, err)
		assert.Equal(t, 0, pass.Price(), "free pass (price=0) is allowed")
	})
}

func TestMustNewPass(t *testing.T) {
	t.Parallel()
	t.Run("happy_path", func(t *testing.T) {
		now := fixedNow
		pass := domain.MustNewPass(1, 10, 10, 100, domain.PassGeneric, 1, now, now, nil, false)
		assert.NotNil(t, pass)
		assert.Equal(t, 1, pass.ID())
		assert.Equal(t, 10, pass.NumOfSessions())
		assert.Equal(t, 10, pass.RemainingSessions())
		assert.Equal(t, 100, pass.Price())
		assert.Equal(t, domain.PassGeneric, pass.Type())
		assert.Equal(t, 1, pass.UserID())
	})

	t.Run("panics_on_invalid_input", func(t *testing.T) {
		now := fixedNow
		assert.Panics(t, func() {
			domain.MustNewPass(1, 0, 0, 100, domain.PassGeneric, 1, now, now, nil, false)
		})
	})
}
