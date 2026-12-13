import type { ActivityType } from '@/domain/entities/activity';

// Type-based colors for the calendar's activity cards.
//
// Three visual lanes coexist on a card, each owned by ONE fact:
//
//   border    = activity TYPE (TYPE_BORDER_COLORS below)
//   bg + chip = the user's RESERVATION state (booked / pending)
//   opacity   = FULL or CLOSED activity (dims the whole card)
//
// The border used to encode the reservation state (red=full,
// sky=booked, amber=pending, faint primary otherwise), so every
// unbooked activity looked the same regardless of type. The type now
// owns the border; the reservation state keeps its background tint
// and the "Reservado"/"Pendiente" chips, and full/closed keep the
// opacity dim — the only signal dropped is the redundant red "full"
// border (opacity + the "Completo" chip already said it).
//
// Palette (pastel, dark-mode adjusted): socialization keeps the
// historic calendar blue; EXTRA uses yellow because amber (pending)
// leans orange and the two must stay distinguishable at a glance.
export const TYPE_BORDER_COLORS: Record<ActivityType, string> = {
  SOCIALIZATION_GROUP: 'border-l-[3px] border-l-sky-400 dark:border-l-sky-500',
  ROUTE: 'border-l-[3px] border-l-pink-400 dark:border-l-pink-500',
  EXTRA: 'border-l-[3px] border-l-yellow-300 dark:border-l-yellow-400',
  INDIVIDUAL_CLASS: 'border-l-[3px] border-l-violet-400 dark:border-l-violet-500',
};

// Fallback for an unknown type from the API (new backend enum, stale
// cache…): the historic faint-blue default so a card never renders
// unstyled.
export const DEFAULT_TYPE_BORDER = 'border-l-[3px] border-l-primary/40';

// Legend rendered by CalendarHeader. The dot hues MUST mirror
// TYPE_BORDER_COLORS (border-l-X ↔ bg-X, dark: variants included):
// kept as a parallel literal instead of string surgery so both maps
// stay readable and greppable.
export const TYPE_LEGEND: { type: ActivityType; label: string; dot: string }[] = [
  { type: 'SOCIALIZATION_GROUP', label: 'Socialización', dot: 'bg-sky-400 dark:bg-sky-500' },
  { type: 'ROUTE', label: 'Ruta', dot: 'bg-pink-400 dark:bg-pink-500' },
  { type: 'EXTRA', label: 'Extra', dot: 'bg-yellow-300 dark:bg-yellow-400' },
  { type: 'INDIVIDUAL_CLASS', label: 'Individual', dot: 'bg-violet-400 dark:bg-violet-500' },
];
