import { useMemo, useState } from 'react';
import { useNavigate } from '@tanstack/react-router';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { KeyRound, UserX } from 'lucide-react';
import type { User } from '@/domain/entities/user';
import { fetchAllUsers, deactivateUser } from '@/infrastructure/repositories/user-repository.impl';
import { useAuth } from '@/features/auth/hooks/use-auth';
import { ChangePasswordModal } from '@/features/admin/components/change-password-modal';
import { DeleteUserButton } from '@/features/admin/components/delete-user-button';
import { LoadingSpinner } from '@/components/shared/loading-spinner';
import { useToast } from '@/features/ui/hooks/toast-context';

// UsersManagementPage lists ACTIVE users only. Deactivated users live
// in /admin/users/inactive (mirroring the dogs' active/inactive
// split), reachable through the dashed "Ver usuarios inactivos"
// button at the bottom. Reversible off-boarding is Deactivate; the
// red Eliminar button is the destructive path (the backend cascades
// the user's dogs, passes and reservations away with the row).
export function UsersManagementPage() {
  const queryClient = useQueryClient();
  const toast = useToast();
  const navigate = useNavigate();
  const { user } = useAuth();

  // User whose password the admin is currently replacing (null =
  // modal hidden). Owned here, not by the global admin-modal context:
  // that one drives the dashboard quick actions, while this modal is
  // scoped to a row of this table.
  const [passwordTarget, setPasswordTarget] = useState<User | null>(null);

  const { data: allUsers = [], isLoading } = useQuery({
    queryKey: ['all-users'],
    queryFn: fetchAllUsers,
  });

  // The 'all-users' cache is shared with other screens (e.g. the
  // inactive dogs page resolves owner names from it), so the query
  // keeps fetching every user and the active-only view is a derived
  // value here.
  const users = useMemo(() => allUsers.filter((u) => u.is_active), [allUsers]);

  const deactivateMutation = useMutation({
    mutationFn: (id: number) => deactivateUser(id),
    onSuccess: (_data, id) => {
      queryClient.invalidateQueries({ queryKey: ['all-users'] });
      queryClient.invalidateQueries({ queryKey: ['inactive-users'] });
      const target = users.find((u) => u.id === id);
      const name = target?.name ?? `Usuario #${id}`;
      toast.success('Usuario desactivado', `${name} ya no puede iniciar sesión. Ahora aparece en Usuarios inactivos.`);
    },
  });

  if (isLoading) return <div className="flex items-center justify-center py-20"><LoadingSpinner size="lg" /></div>;

  return (
    <div className="px-4 py-6 sm:px-6 lg:px-8">
      <div className="mb-6">
        <h1 className="text-2xl font-bold tracking-tight">Usuarios</h1>
        <p className="mt-1 text-sm text-muted-foreground">
          {users.length} usuarios activos
        </p>
      </div>

      <div className="overflow-hidden rounded-xl border border-border">
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border bg-muted/50">
                <th className="px-4 py-3 text-left font-medium text-muted-foreground">Nombre</th>
                <th className="px-4 py-3 text-left font-medium text-muted-foreground hidden sm:table-cell">Email</th>
                <th className="px-4 py-3 text-left font-medium text-muted-foreground">Rol</th>
                <th className="px-4 py-3 text-right font-medium text-muted-foreground">Acción</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {users.map((u) => (
                <tr key={u.id}>
                  <td className="px-4 py-3 font-medium">{u.name}</td>
                  <td className="px-4 py-3 text-muted-foreground hidden sm:table-cell">{u.email}</td>
                  <td className="px-4 py-3">
                    <span className={
                      u.role === 'ADMIN'
                        ? 'inline-flex rounded-md bg-sky-100 px-2 py-0.5 text-xs font-medium text-sky-700 dark:bg-sky-900/30 dark:text-sky-300'
                        : 'inline-flex rounded-md bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground'
                    }>
                      {u.role}
                    </span>
                  </td>
                  <td className="px-4 py-3 text-right">
                    <div className="flex items-center justify-end gap-1">
                      {/* The admin never resets their OWN password from
                          this table: resetting others is identity-free
                          (the admin session is the proof), while the
                          own-account flow must prove identity with the
                          current password — that self-service flow
                          lives in Profile. The own row is ADMIN too,
                          so its Acción cell ends up empty: everything
                          about your own account is managed from
                          Profile. */}
                      {u.id !== user?.id && (
                        <button
                          onClick={() => setPasswordTarget(u)}
                          className="rounded-md px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                          title={`Cambiar la contraseña de ${u.name}`}
                        >
                          <KeyRound className="mr-1 inline h-3 w-3" />
                          Contraseña
                        </button>
                      )}
                      {u.role !== 'ADMIN' && (
                        <button
                          onClick={() => { if (confirm(`¿Desactivar a ${u.name}?`)) deactivateMutation.mutate(u.id); }}
                          disabled={deactivateMutation.isPending}
                          className="rounded-md px-2 py-1 text-xs font-medium text-amber-600 transition-colors hover:bg-amber-50 dark:hover:bg-amber-950/20 disabled:opacity-50"
                        >
                          Desactivar
                        </button>
                      )}
                      <DeleteUserButton user={u} />
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      {!isLoading && users.length > 0 && (
        <div className="mt-4">
          <button
            onClick={() => navigate({ to: '/admin/users/inactive' })}
            className="flex w-full items-center justify-center gap-2 rounded-lg border border-dashed border-border p-4 text-sm font-medium text-muted-foreground transition-colors hover:bg-muted/30 hover:text-foreground"
          >
            <UserX className="h-4 w-4" />
            Ver usuarios inactivos
          </button>
        </div>
      )}

      <ChangePasswordModal target={passwordTarget} onClose={() => setPasswordTarget(null)} />
    </div>
  );
}
