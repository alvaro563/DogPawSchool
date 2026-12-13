import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Trash2 } from 'lucide-react';
import type { User } from '@/domain/entities/user';
import { deleteUser } from '@/infrastructure/repositories/user-repository.impl';
import { useToast } from '@/features/ui/hooks/toast-context';

interface DeleteUserButtonProps {
  user: User;
}

// DeleteUserButton renders the destructive "Eliminar" action for a
// user row (hard delete: the backend's ON DELETE CASCADE removes the
// user's dogs, passes and invitations with the row). Self-contained
// like CancelReservationButton: it owns the confirm dialog, the
// mutation, the toasts and the cache invalidation, so both the active
// users screen and the inactive users screen share one identical
// flow. The confirm hint mentions Desactivar only for active users —
// on an inactive row that reversible path is already behind us.
//
// UI policy: ADMIN accounts never show the button — the same guard
// the active screen applies to Desactivar/Activar, which also stops
// an admin from deleting their own row. The backend endpoint does
// not check the role; this guard lives here so the rule exists in
// exactly one place.
export function DeleteUserButton({ user }: DeleteUserButtonProps) {
  const queryClient = useQueryClient();
  const toast = useToast();

  const mutation = useMutation({
    mutationFn: () => deleteUser(user.id),
    onSuccess: () => {
      // Wide invalidation: both screens' caches must refetch —
      // 'all-users' is also shared by other pages (e.g. the inactive
      // dogs screen resolves owner names from it). Cheap: queries
      // only re-run if mounted.
      queryClient.invalidateQueries({ queryKey: ['all-users'] });
      queryClient.invalidateQueries({ queryKey: ['inactive-users'] });
      toast.success('Usuario eliminado', `${user.name} y sus datos asociados se han borrado.`);
    },
    onError: (err: unknown) => {
      const apiErr = err as { body?: { error?: string } };
      if (apiErr?.body?.error === 'not_found') {
        toast.error('El usuario ya no existe', 'Refresca la lista; puede que otro admin lo haya borrado antes.');
        return;
      }
      toast.error('No se pudo eliminar', 'Inténtalo de nuevo en unos momentos.');
    },
  });

  if (user.role === 'ADMIN') return null;

  function handleClick() {
    const reversibleHint = user.is_active
      ? ' Si solo quieres que no pueda iniciar sesión, usa Desactivar.'
      : '';
    const ok = confirm(
      `¿Eliminar a ${user.name}?\n\nSe borrarán también sus perros, bonos, reservas e invitaciones creadas. Esta acción no se puede deshacer.${reversibleHint}`,
    );
    if (!ok) return;
    mutation.mutate();
  }

  return (
    <button
      onClick={handleClick}
      disabled={mutation.isPending}
      className="rounded-md px-2 py-1 text-xs font-medium text-red-600 transition-colors hover:bg-red-50 dark:hover:bg-red-950/20 disabled:opacity-50"
    >
      <Trash2 className="mr-1 inline h-3 w-3" />
      Eliminar
    </button>
  );
}
