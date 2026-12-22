// When a show's tickets next go on sale, as one line on its card (CF-B44,
// docs/specs/on-sale.md, "Site and app: the next one").

import { useEffect, useReducer } from 'react';
import type { Event } from '@/lib/types';

export type SaleLine = {
  // The moment the line stops being true, in epoch milliseconds.
  at: number;
  text: string;
};

// The earliest start later than now among the public sale and the presales, the
// public one on a tie; null when there is nothing to say. The values come from
// the network, so anything missing or malformed is skipped, never thrown on.
export function nextSale(event: Pick<Event, 'sales' | 'status'>, now: number): SaleLine | null {
  if (event.status === 'canceled' || event.status === 'postponed') return null;
  const sales = event.sales;
  if (!sales) return null;

  let at = Infinity;
  let label = '';
  const offer = (start: unknown, words: string) => {
    if (typeof start !== 'string') return;
    const t = Date.parse(start);
    // Strictly earlier, so the public sale, offered first, keeps a tie.
    if (t > now && t < at) {
      at = t;
      label = words;
    }
  };
  offer(sales.public_start, 'On sale ');
  if (Array.isArray(sales.presales)) {
    for (const p of sales.presales) {
      const name = typeof p?.name === 'string' ? p.name.trim() : '';
      offer(p?.start, `${name || 'Presale'}: `);
    }
  }
  if (at === Infinity) return null;
  return { at, text: label + formatSaleTime(at, sales.timezone, now) };
}

// "Fri, Jan 9, 10:00 AM EST", in the venue's zone and never the browser's; the
// year is added when it is not this year there. Put together from parts because
// the separators Intl chooses differ between browsers.
function formatSaleTime(at: number, timezone: unknown, now: number): string {
  const options: Intl.DateTimeFormatOptions = {
    weekday: 'short',
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
    timeZoneName: 'short',
  };
  let format: Intl.DateTimeFormat | null = null;
  if (typeof timezone === 'string' && timezone) {
    try {
      format = new Intl.DateTimeFormat('en-US', { ...options, timeZone: timezone });
    } catch {
      // A zone this browser does not know: UTC below.
    }
  }
  const utc = !format;
  const f = format ?? new Intl.DateTimeFormat('en-US', { ...options, timeZone: 'UTC' });
  const parts = (t: number) => {
    const out: Partial<Record<Intl.DateTimeFormatPartTypes, string>> = {};
    for (const p of f.formatToParts(t)) out[p.type] = p.value;
    return out;
  };
  const p = parts(at);
  const year = p.year === parts(now).year ? '' : `, ${p.year}`;
  const zone = utc ? 'UTC' : p.timeZoneName;
  return `${p.weekday}, ${p.month} ${p.day}${year}, ${p.hour}:${p.minute} ${p.dayPeriod} ${zone}`;
}

// One timer for the whole page: each card with an upcoming sale registers its
// moment here, and there is no timer when none has.
type Watcher = { at: number; passed: () => void };
const watchers = new Set<Watcher>();
let timer: ReturnType<typeof setTimeout> | undefined;

// Browsers overflow a longer delay (about 24.8 days) and fire at once. A timer
// cut to this finds nothing due and is set again.
const MAX_DELAY = 2 ** 31 - 1;

function schedule() {
  clearTimeout(timer);
  timer = undefined;
  let soonest = Infinity;
  for (const w of watchers) soonest = Math.min(soonest, w.at);
  if (soonest === Infinity) return;
  timer = setTimeout(flush, Math.min(Math.max(soonest - Date.now(), 0), MAX_DELAY));
}

function flush() {
  const now = Date.now();
  for (const w of watchers) {
    if (w.at <= now) {
      watchers.delete(w);
      w.passed();
    }
  }
  schedule();
}

// Timers do not count time the computer was asleep, so look again on return.
if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden && watchers.size > 0) flush();
  });
}

function watch(at: number, passed: () => void): () => void {
  const w = { at, passed };
  watchers.add(w);
  schedule();
  return () => {
    watchers.delete(w);
    schedule();
  };
}

// The line for an event, redrawn when its moment passes with the page open.
export function useSaleLine(event: Event): string | null {
  const [, redraw] = useReducer((n: number) => n + 1, 0);
  const next = nextSale(event, Date.now());
  const at = next?.at;
  useEffect(() => (at === undefined ? undefined : watch(at, redraw)), [at]);
  return next?.text ?? null;
}
