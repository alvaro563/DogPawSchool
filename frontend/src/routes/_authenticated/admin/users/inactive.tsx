import { createFileRoute } from '@tanstack/react-router';
import { InactiveUsersManagementPage } from '@/features/admin/pages/inactive-users-management';

export const Route = createFileRoute('/_authenticated/admin/users/inactive')({
  component: InactiveUsersManagementPage,
});
