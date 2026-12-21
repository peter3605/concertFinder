// What a show's status reads as on a card (CF-B43, docs/specs/show-status.md).

const WORDS: Record<string, string> = {
  canceled: 'Canceled',
  postponed: 'Postponed',
  rescheduled: 'Rescheduled',
};

// "2027-03-04" as "Mar 4". The value is a venue day, not an instant: parsing it
// with Date("2027-03-04") reads midnight UTC and shows the day before to anyone
// west of Greenwich, so the parts are put together as a local date instead.
export function formatVenueDay(day: string): string | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  if (!m) return null;
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  if (Number.isNaN(d.getTime())) return null;
  return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

// The label for an event or act, or null when there is nothing to say. A status
// this build does not know shows nothing, and so does a missing one.
export function showStatusLabel(x: { status?: string; rescheduled_from?: string }): string | null {
  const word = x.status ? WORDS[x.status] : undefined;
  if (!word) return null;
  if (x.status === 'rescheduled' && x.rescheduled_from) {
    const day = formatVenueDay(x.rescheduled_from);
    if (day) return `Rescheduled from ${day}`;
  }
  return word;
}
