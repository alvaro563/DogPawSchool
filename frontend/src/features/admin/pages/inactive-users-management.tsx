import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { ArrowLeft, Users, UserCheck } from 'lucide-react';
import { fetchAllInactiveUsers, activateUser } from '@/infrastructure/repositories/user-repository.impl';
import { DeleteUserButton } from '@/features/admin/components/delete-user-button';
import { LoadingSpinner } from '@/components/shared/loading-spinner';
import { useToast } from '@/features/ui/hooks/toast-context';

// InactiveUsersManagementPage: lists users with is_active=false. Same
// split as the dogs' InactiveDogsManagementPage — the active list
// hides deactivated users, and this screen is where they can be
// reactivated. Reached via the "Ver usuarios inactivos" button at the
// bottom of the active list.
export function InactiveUsersManagementPage() {
  const queryClient = useQueryClient();
  const toast = useToast();
  const navigate = useNavigate();

  const { data: users = [], isLoading } = useQuery({
    queryKey: ['inactive-users'],
    queryFn: fetchAllInactiveUsers,
  });

  const activateMutation = useMutation({
    mutationFn: (id: number) => activateUser(id),
    onSuccess: (_data, id) => {
      // The user rejoins the active cohort: refresh both screens'
      // caches so neither shows a stale row.
      queryClient.invalidateQueries({ queryKey: ['all-users'] });
      queryClient.invalidateQueries({ queryKey: ['inactive-users'] });
      const target = users.find((u) => u.id === id);
      const name = target?.name ?? `Usuario #${id}`;
      toast.success('Usuario activado', `${name} vuelve a la lista de usuarios activos y ya puede iniciar sesión.`);
    },
  });

  return (
    <div className="space-y-6 px-4 py-6 sm:px-6 lg:px-8">
      <div>
        <button
          onClick={() => navigate({ to: '/admin/users' })}
          className="mb-1 inline-flex items-center gap-1 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground"
        >
          <ArrowLeft className="h-3 w-3" />
          Volver a usuarios activos
        </button>
        <h1 className="text-2xl font-bold tracking-tight">
          Usuarios inactivos
          {!isLoading && (
            <span className="ml-2 text-lg font-normal text-muted-foreground">({users.length})</span>
          )}
        </h1>
      </div>

      {isLoading ? (
        <div className="flex items-center justify-center py-20">
          <LoadingSpinner size="lg" />
        </div>
      ) : users.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 py-20 text-center">
          <div className="flex h-16 w-16 items-center justify-center rounded-2xl bg-muted">
            <Users className="h-8 w-8 text-muted-foreground" strokeWidth={1.5} />
          </div>
          <p className="text-lg font-semibold">Sin usuarios inactivos</p>
          <p className="text-sm text-muted-foreground">
            Los usuarios desactivados aparecerán aquí para poder reactivarlos.
          </p>
        </div>
      ) : (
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
                  <tr key={u.id} className="opacity-60">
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
                        <button
                          onClick={() => { if (confirm(`¿Reactivar a ${u.name}?`)) activateMutation.mutate(u.id); }}
                          disabled={activateMutation.isPending}
                          className="rounded-md px-2 py-1 text-xs font-medium text-emerald-600 transition-colors hover:bg-emerald-50 dark:hover:bg-emerald-950/20 disabled:opacity-50"
                        >
                          <UserCheck className="mr-1 inline h-3 w-3" />
                          Activar
                        </button>
                        <DeleteUserButton user={u} />
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
