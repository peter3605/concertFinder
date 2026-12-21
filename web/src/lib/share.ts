import type { Event } from '@/lib/types';

// Sharing a show (CF-B45a, docs/specs/share-page.md). The link is the show's
// event_key under this site's own address: nothing about who shared it.
export function showUrl(event: Pick<Event, 'event_key'>): string {
  return `${window.location.origin}/shows/${event.event_key}`;
}

// What the share sheet carries as its title: the promoter's title, else
// "Concert at <venue>". Never an artist. The acts on a client's card are the
// ones its owner follows, in the spelling their profile gave, and an app puts
// this title in the message (CFI-1, CFI-5).
export function showTitle(event: Pick<Event, 'name' | 'venue'>): string {
  return event.name ? event.name : `Concert at ${event.venue}`;
}

// The share button's own accessible name: the card's heading (the artist on a
// one-act card, the venue on a bill) and the day, so two nights at one venue
// read differently. It stays on this person's own screen, so it may name an act;
// showTitle above, which leaves the device, may not.
export function shareButtonLabel(heading: string, day: string): string {
  return `Share ${heading}, ${day}`;
}

// shared: the system share sheet took it. copied: no share sheet, link is on the
// clipboard. cancelled: the person closed the sheet, which is not an error.
// manual: nothing worked, show the link to copy by hand.
export type ShareResult = 'shared' | 'copied' | 'cancelled' | 'manual';

export async function shareShow(event: Event): Promise<ShareResult> {
  const url = showUrl(event);
  if (typeof navigator.share === 'function') {
    try {
      await navigator.share({ title: showTitle(event), url });
      return 'shared';
    } catch (e) {
      if (e instanceof DOMException && e.name === 'AbortError') return 'cancelled';
      // Any other failure of the sheet falls back to copying.
    }
  }
  try {
    await navigator.clipboard.writeText(url);
    return 'copied';
  } catch {
    return 'manual';
  }
}
