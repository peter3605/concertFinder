import { useState } from 'react';
import { Plus, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { formatRetry, mutatingFetch, NETWORK_ERROR_MESSAGE, statusMessage } from '@/lib/api';
import type { CitiesResponse, City } from '@/lib/types';

const MIN_RADIUS = 1;
const MAX_RADIUS = 500;
const DEFAULT_RADIUS = 25;

function clampRadius(v: number): number {
  if (!Number.isFinite(v) || v < MIN_RADIUS) return DEFAULT_RADIUS;
  return Math.min(MAX_RADIUS, Math.round(v));
}

// Words for each way adding a city can be refused. The 429 is the daily limit
// on different places, and its Retry-After says when it lifts.
async function addErrorMessage(r: Response): Promise<string> {
  if (r.status === 409) {
    const body = (await r.json().catch(() => ({}))) as { error?: string };
    if (body.error === 'too_many_cities') {
      return 'You already have two other cities. Remove one to add another.';
    }
  }
  if (r.status === 403) {
    const body = (await r.json().catch(() => ({}))) as { error?: string };
    if (body.error === 'cities_not_available') {
      return 'Other cities are not available for this account.';
    }
  }
  if (r.status === 429) {
    const secs = Number(r.headers.get('Retry-After'));
    const when = Number.isFinite(secs) && secs > 0 ? formatRetry(new Date(Date.now() + secs * 1000).toISOString()) : null;
    return when
      ? `You've used a lot of different locations today. You can add another city after ${when}.`
      : "You've used a lot of different locations today. Try again tomorrow.";
  }
  return statusMessage(r.status, {
    404: "We couldn't find that place. Try “City, State”.",
    502: 'Looking up that city failed. Try again in a moment.',
  });
}

// "Other cities": up to two more places beside the home city, for accounts
// that may have them. Renders nothing when they may not.
export function OtherCities({
  info,
  onChanged,
}: {
  info: CitiesResponse | null;
  // Called with the new list after an add or a delete, so the page can fix its
  // choice and refetch the feed.
  onChanged: (cities: City[]) => void;
}) {
  const [adding, setAdding] = useState(false);
  const [query, setQuery] = useState('');
  const [radius, setRadius] = useState(DEFAULT_RADIUS);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');

  if (!info || !info.available) return null;
  const cities = info.cities;
  const canAdd = cities.length < info.max;

  async function add() {
    if (!query.trim()) {
      setErr('Type a city to add.');
      return;
    }
    setBusy(true);
    setErr('');
    const miles = clampRadius(radius);
    setRadius(miles);
    try {
      const r = await mutatingFetch('/api/me/cities', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ query: query.trim(), radius_miles: miles }),
      });
      if (!r.ok) {
        setErr(await addErrorMessage(r));
        return;
      }
      const city = (await r.json()) as City;
      setAdding(false);
      setQuery('');
      onChanged([...cities, city]);
    } catch {
      setErr(NETWORK_ERROR_MESSAGE);
    } finally {
      setBusy(false);
    }
  }

  async function remove(id: string) {
    setBusy(true);
    setErr('');
    try {
      const r = await mutatingFetch(`/api/me/cities/${encodeURIComponent(id)}`, { method: 'DELETE' });
      // A 404 means it is already gone, which is what was asked for.
      if (!r.ok && r.status !== 404) {
        setErr(statusMessage(r.status));
        return;
      }
      onChanged(cities.filter((c) => c.id !== id));
    } catch {
      setErr(NETWORK_ERROR_MESSAGE);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card>
      <CardContent className="flex flex-col gap-3 p-4">
        <div className="text-sm font-medium">Other cities</div>
        {cities.length === 0 && !adding && (
          <p className="text-sm text-muted-foreground">
            Add up to {info.max} more cities to see their shows beside your home city's.
          </p>
        )}
        {cities.length > 0 && (
          <ul className="flex flex-col gap-2">
            {cities.map((c) => (
              <li key={c.id} className="flex items-center gap-3 text-sm">
                <div className="min-w-0 flex-1">
                  <span className="font-medium">Within {c.radius_miles} mi</span>{' '}
                  <span className="text-muted-foreground">of {c.label}</span>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={busy}
                  onClick={() => void remove(c.id)}
                  aria-label={`Remove ${c.label}`}
                >
                  <X className="h-4 w-4" />
                  Remove
                </Button>
              </li>
            ))}
          </ul>
        )}
        {canAdd && !adding && (
          <div>
            <Button variant="outline" size="sm" onClick={() => setAdding(true)}>
              <Plus className="h-4 w-4" />
              Add a city
            </Button>
          </div>
        )}
        {canAdd && adding && (
          <form
            className="flex flex-wrap items-end gap-3"
            onSubmit={(e) => {
              e.preventDefault();
              if (!busy) void add();
            }}
          >
            <div className="grid flex-1 gap-1.5">
              <Label htmlFor="city-query">City, state</Label>
              <Input
                id="city-query"
                type="text"
                placeholder="e.g. Chicago, IL"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                autoFocus
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="city-radius">Radius (mi)</Label>
              <Input
                id="city-radius"
                type="number"
                min={MIN_RADIUS}
                max={MAX_RADIUS}
                className="w-24"
                value={radius}
                onChange={(e) => setRadius(Number(e.target.value))}
              />
            </div>
            <Button type="submit" disabled={busy}>
              Add
            </Button>
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                setAdding(false);
                setErr('');
              }}
            >
              Cancel
            </Button>
          </form>
        )}
        {err && <span className="text-xs text-destructive">{err}</span>}
      </CardContent>
    </Card>
  );
}
