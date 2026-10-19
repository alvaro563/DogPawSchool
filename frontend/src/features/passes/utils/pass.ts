import type { Pass } from '@/domain/entities/pass';

// isPassExpired mirrors the backend's domain.Pass.IsExpired()
// (internal/domain/pass.go:241): a pass with no expiry never expires;
// otherwise it expires the instant now is past expires_at. The
// backend rejects expired passes on every booking path with
// ErrPassExpired — even under admin override — so any UI that lets
// the user pick a pass to book with must hide them.
export function isPassExpired(pass: Pass, now: Date = new Date()): boolean {
  return !!pass.expires_at && new Date(pass.expires_at) < now;
}

// isPassBookable reports whether the pass can back a new reservation:
// at least one session left AND not expired. This is the single
// source of truth for the pass selectors on the booking surfaces
// (activity detail sheet + sidebar "Reservar otro perro").
export function isPassBookable(pass: Pass, now: Date = new Date()): boolean {
  return pass.remaining_sessions > 0 && !isPassExpired(pass, now);
}
