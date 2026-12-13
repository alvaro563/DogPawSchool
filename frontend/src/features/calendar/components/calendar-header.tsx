import { ChevronLeft, ChevronRight } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import type { ViewMode } from '@/features/calendar/hooks/use-calendar';
import { TYPE_LEGEND } from '@/features/calendar/utils/activity-type-colors';

interface CalendarHeaderProps {
  currentDate: Date;
  viewMode: ViewMode;
  onViewChange: (mode: ViewMode) => void;
  onPrev: () => void;
  onNext: () => void;
  onToday: () => void;
}

const views: { key: ViewMode; label: string }[] = [
  { key: 'day', label: 'Día' },
  { key: 'week', label: 'Semana' },
  { key: 'month', label: 'Mes' },
];

export function CalendarHeader({
  currentDate,
  viewMode,
  onViewChange,
  onPrev,
  onNext,
  onToday,
}: CalendarHeaderProps) {
  const title = currentDate.toLocaleDateString('es-ES', {
    month: 'long',
    year: 'numeric',
  });

  return (
    <div className="flex flex-col gap-3 border-b border-border px-4 py-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={onToday}>
            Hoy
          </Button>
          <div className="flex items-center gap-1">
            <Button variant="ghost" size="icon-xs" onClick={onPrev}>
              <ChevronLeft className="h-4 w-4" />
            </Button>
            <Button variant="ghost" size="icon-xs" onClick={onNext}>
              <ChevronRight className="h-4 w-4" />
            </Button>
          </div>
          <h2 className="text-base font-semibold capitalize sm:text-lg">{title}</h2>
        </div>

        <div className="flex items-center rounded-lg border border-border p-0.5">
          {views.map((v) => (
            <button
              key={v.key}
              onClick={() => onViewChange(v.key)}
              className={cn(
                'rounded-md px-3 py-1.5 text-xs font-medium transition-colors sm:text-sm',
                viewMode === v.key
                  ? 'bg-primary text-primary-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {v.label}
            </button>
          ))}
        </div>
      </div>

      {/* Type color legend: dots mirror ActivityCard's left border
          (single source of truth:
          utils/activity-type-colors.ts). Dots-only on mobile — the
          label travels in the title tooltip — and dots + labels
          from sm up. Right-aligned so it sits under the view buttons
          on desktop. */}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 sm:justify-end">
        {TYPE_LEGEND.map(({ type, label, dot }) => (
          <span
            key={type}
            title={label}
            className="flex items-center gap-1.5 text-xs text-muted-foreground"
          >
            <span className={cn('h-2 w-2 rounded-full', dot)} />
            <span className="hidden sm:inline">{label}</span>
          </span>
        ))}
      </div>
    </div>
  );
}
