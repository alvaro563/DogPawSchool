import { useState, type FormEvent } from 'react';
import { useMutation } from '@tanstack/react-query';
import { AlertCircle, Eye, EyeOff, KeyRound, ShieldAlert } from 'lucide-react';
import type { User } from '@/domain/entities/user';
import { changeUserPassword } from '@/infrastructure/repositories/user-repository.impl';
import { LoadingSpinner } from '@/components/shared/loading-spinner';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { useToast } from '@/features/ui/hooks/toast-context';

// Password length bounds. Mirrored from the backend
// (internal/usecase/user/set_password.go): 8 to 72 chars, where 72 is
// the bcrypt input limit. Keeping the bounds in lockstep lets the
// form reject obviously-wrong input before a roundtrip.
const MIN_PASSWORD_LEN = 8;
const MAX_PASSWORD_LEN = 72;

// parseError translates a PATCH /users/:id/password ApiError into a
// user-facing Spanish string. Unlike the profile's change-password
// form, a 401 here is never a domain rejection (the admin doesn't
// supply the old password), so only validation/same-password/not-found
// need inline messages.
function parseError(err: unknown, name: string): string {
  const apiErr = err as { body?: { error?: string; field?: string; details?: string } };
  const b = apiErr?.body;
  switch (b?.error) {
    case 'same_password':
      return 'La nueva contraseña no puede ser igual a la actual.';
    case 'not_found':
      return 'El usuario ya no existe. Refresca la lista.';
    case 'validation':
      if (b.field === 'new_password') {
        return `La nueva contraseña debe tener entre ${MIN_PASSWORD_LEN} y ${MAX_PASSWORD_LEN} caracteres.`;
      }
      return b.details ?? 'Datos inválidos.';
    default:
      return `No se pudo cambiar la contraseña de ${name}. Inténtalo de nuevo.`;
  }
}

interface ChangePasswordModalProps {
  // Target user whose password the admin is replacing. Null hides
  // the Sheet — the parent (UsersManagementPage) owns the selection.
  target: User | null;
  onClose: () => void;
}

// ChangePasswordModal lets an ADMIN replace another user's password
// from the Users screen. No "current password" field exists: identity
// is proven by the admin's session, not by knowledge of the target's
// secret. On success the target's sessions are invalidated server-
// side (token_version bump) — the admin's own session is untouched,
// so no logout/redirect happens here, unlike the profile's
// self-service form.
export function ChangePasswordModal({ target, onClose }: ChangePasswordModalProps) {
  const toast = useToast();

  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [showPasswords, setShowPasswords] = useState(false);
  const [error, setError] = useState('');

  const open = target !== null;

  const mutation = useMutation({
    mutationFn: () => changeUserPassword(target!.id, newPassword),
    onSuccess: (_data, _vars) => {
      toast.success(
        'Contraseña actualizada',
        `Las sesiones abiertas de ${target!.name} se han cerrado. Comunícale la nueva contraseña.`,
      );
      handleClose();
    },
    onError: (err: unknown) => {
      setError(parseError(err, target?.name ?? 'este usuario'));
    },
  });

  // Reset before closing so a re-open (same or another user) starts
  // with a clean form; mirrors RegisterClientModal's handleClose.
  function handleClose() {
    setNewPassword('');
    setConfirmPassword('');
    setShowPasswords(false);
    setError('');
    mutation.reset();
    onClose();
  }

  function validateClient(): string {
    if (!newPassword) return 'Introduce la nueva contraseña.';
    if (newPassword.length < MIN_PASSWORD_LEN || newPassword.length > MAX_PASSWORD_LEN) {
      return `La nueva contraseña debe tener entre ${MIN_PASSWORD_LEN} y ${MAX_PASSWORD_LEN} caracteres.`;
    }
    if (newPassword !== confirmPassword) {
      return 'La nueva contraseña y su confirmación no coinciden.';
    }
    return '';
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!target) return;
    const v = validateClient();
    if (v) {
      setError(v);
      return;
    }
    setError('');
    mutation.mutate();
  }

  return (
    <Sheet open={open} onOpenChange={(o) => { if (!o) handleClose(); }}>
      <SheetContent side="right" className="w-full overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>Cambiar contraseña</SheetTitle>
        </SheetHeader>

        {target && (
          <form onSubmit={handleSubmit} className="mt-4 space-y-4 px-4" noValidate>
            <div className="flex items-center gap-2 rounded-md bg-muted/50 p-3 text-sm">
              <KeyRound className="h-4 w-4 flex-shrink-0 text-muted-foreground" />
              <span>
                <span className="font-medium">{target.name}</span>
                <span className="text-muted-foreground"> · {target.email}</span>
              </span>
            </div>

            <div className="flex items-start gap-2 rounded-md bg-amber-100/60 p-3 text-xs text-amber-800 dark:bg-amber-950/30 dark:text-amber-300">
              <ShieldAlert className="mt-0.5 h-4 w-4 flex-shrink-0" />
              <span>
                La sesión del admin no se ve afectada, pero todas las sesiones abiertas de este
                usuario se cerrarán y deberá iniciar sesión con la nueva contraseña.
              </span>
            </div>

            <div className="space-y-1.5">
              <label className="text-xs font-medium" htmlFor="new_password">
                Nueva contraseña
              </label>
              <input
                id="new_password"
                name="new_password"
                type={showPasswords ? 'text' : 'password'}
                autoComplete="new-password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                disabled={mutation.isPending}
                minLength={MIN_PASSWORD_LEN}
                maxLength={MAX_PASSWORD_LEN}
                className="w-full rounded-lg border border-input bg-transparent px-2.5 py-2 text-sm"
                required
              />
              <p className="text-[10px] text-muted-foreground">
                Entre {MIN_PASSWORD_LEN} y {MAX_PASSWORD_LEN} caracteres. No puede ser igual a la actual.
              </p>
            </div>

            <div className="space-y-1.5">
              <label className="text-xs font-medium" htmlFor="confirm_password">
                Repetir nueva contraseña
              </label>
              <input
                id="confirm_password"
                name="confirm_password"
                type={showPasswords ? 'text' : 'password'}
                autoComplete="new-password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                disabled={mutation.isPending}
                minLength={MIN_PASSWORD_LEN}
                maxLength={MAX_PASSWORD_LEN}
                className="w-full rounded-lg border border-input bg-transparent px-2.5 py-2 text-sm"
                required
              />
            </div>

            <label className="flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
              <input
                type="checkbox"
                checked={showPasswords}
                onChange={(e) => setShowPasswords(e.target.checked)}
                className="h-3.5 w-3.5"
              />
              Mostrar contraseñas
              {showPasswords ? <Eye className="h-3 w-3" /> : <EyeOff className="h-3 w-3" />}
            </label>

            {error && (
              <div className="flex items-start gap-2 rounded-md bg-destructive/10 p-3 text-sm text-destructive">
                <AlertCircle className="mt-0.5 h-4 w-4 flex-shrink-0" />
                {error}
              </div>
            )}

            <div className="flex items-center gap-2">
              <Button type="submit" size="sm" disabled={mutation.isPending}>
                {mutation.isPending ? (
                  <LoadingSpinner size="sm" className="border-t-background" />
                ) : (
                  'Guardar contraseña'
                )}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={handleClose}
                disabled={mutation.isPending}
              >
                Cancelar
              </Button>
            </div>
          </form>
        )}
      </SheetContent>
    </Sheet>
  );
}
