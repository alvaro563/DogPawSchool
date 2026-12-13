import type { User } from '@/domain/entities/user';
import apiClient from '@/infrastructure/api/http-client';

interface UserListResponse {
  users: User[];
  limit: number;
  offset: number;
  count: number;
}

export async function fetchAllUsers(): Promise<User[]> {
  const data = await apiClient.get<UserListResponse>('/users', { limit: '200' });
  return data.users;
}

export async function fetchUserByID(id: number): Promise<User> {
  return apiClient.get<User>(`/users/${id}`);
}

export async function updateMe(patch: { name?: string; email?: string }): Promise<{ id: number }> {
  return apiClient.patch<{ id: number }>('/users/me', patch);
}

export async function deactivateUser(id: number): Promise<{ id: number; is_active: boolean }> {
  return apiClient.post<{ id: number; is_active: boolean }>(`/users/${id}/deactivate`);
}

export async function activateUser(id: number): Promise<{ id: number; is_active: boolean }> {
  return apiClient.post<{ id: number; is_active: boolean }>(`/users/${id}/activate`);
}

// fetchAllInactiveUsers lists every user with is_active=false. Used
// by the admin "Usuarios inactivos" screen; mirrors
// fetchAllInactiveDogs (the backend route is /users/is_active/:value
// in the admin Gin group, so no extra auth handling is needed).
export async function fetchAllInactiveUsers(): Promise<User[]> {
  const data = await apiClient.get<UserListResponse>('/users/is_active/false', { limit: '10000' });
  return data.users;
}

// Admin-only hard delete. The backend cascades (dogs, passes,
// invitations go with the user), so this is the destructive
// off-boarding path — the deactivate endpoint is the reversible one.
// 204 with no body on success.
export async function deleteUser(id: number): Promise<void> {
  return apiClient.delete<void>(`/users/${id}`);
}

// Admin-only: replaces another user's password without knowing the
// current one. The backend bumps the target's token_version, so their
// outstanding sessions die on their next request — nothing to refresh
// client-side. 400/404/409 are domain rejections the modal renders
// inline; a 401 here is a session problem of the ADMIN, so the
// http-client's default refresh-and-retry flow applies (no
// skipAuthRedirect).
export async function changeUserPassword(id: number, newPassword: string): Promise<{ id: number }> {
  return apiClient.patch<{ id: number }>(`/users/${id}/password`, {
    new_password: newPassword,
  });
}
