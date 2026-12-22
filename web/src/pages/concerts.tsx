import { useEffect, useState } from 'react';
import { Link, Navigate, useLocation, useNavigate } from 'react-router-dom';
import { RefreshCw } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { FilterBar } from '@/components/filter-bar';
import { ConcertsList } from '@/components/concerts-list';
import { LocationBar } from '@/components/location-bar';
import { OtherCities } from '@/components/other-cities';
import { LocationPrompt } from '@/components/location-prompt';
import { SaveSubscribeHint } from '@/components/save-subscribe-hint';
import { ActionError } from '@/components/action-error';
import { useConcerts } from '@/hooks/use-concerts';
import { apiFetch, formatRetry, mutatingFetch, statusMessage } from '@/lib/api';
import { useAuth } from '@/lib/auth';
import { useDocumentTitle } from '@/lib/use-document-title';
import {
  EMPTY_FILTERS,
  hasActiveFilters,
  hasSpotify,
  type CitiesResponse,
  type City,
  type CitySelection,
  type FiltersState,
  type Location,
} from '@/lib/types';

export default function ConcertsPage() {
  useDocumentTitle('Concerts');
  const [filters, setFilters] = useState<FiltersState>(EMPTY_FILTERS);
  const [location, setLocation] = useState<Location | null>(null);
  // Whether GET /me/location has answered (or failed). The feed waits for it,
  // because it decides whether the feed may be read yet; see awaitingLocation.
  const [locationKnown, setLocationKnown] = useState(false);
  // The user chose "use the default city" at the first-run question.
  const [usingDefault, setUsingDefault] = useState(false);
  // Bumped when the user saves a new location, and when they ask for a manual
  // refresh. The concerts request has no location parameter — the server reads
  // it from the user's saved row — so the URL is unchanged and only an
  // explicit token can trigger the refetch.
  const [reloadVersion, setReloadVersion] = useState(0);
  // Bumped to open the location bar's city field — from the first-run prompt,
  // whether the user asks for it or the browser refuses the geolocation dialog.
  const [editLocationToken, setEditLocationToken] = useState(0);
  // GET /me/cities: whether this account may have extra cities, and which.
  // The feed waits for the answer (a failure counts as an answer: no cities),
  // so its first request already carries the right parameter.
  const [citiesInfo, setCitiesInfo] = useState<CitiesResponse | null>(null);
  const [citiesKnown, setCitiesKnown] = useState(false);
  const [selection, setSelection] = useState<CitySelection>('all');
  const [refreshBusy, setRefreshBusy] = useState(false);
  const [refreshError, setRefreshError] = useState<string | null>(null);
  const { auth } = useAuth();
  // Something onboarding has to say once the person is here (CF-B42).
  const notice = (useLocation().state as { notice?: string } | null)?.notice ?? null;
  const navigate = useNavigate();
  const spotify = auth.kind === 'signed_in' && hasSpotify(auth.me);
  // A brand-new Spotify account, on the fallback city, that has not yet said
  // where it is. The feed is not read until it does (or chooses the default
  // city), because GET /me/concerts is what enqueues a scan: a cold scan of
  // the fallback city reserves ~400 of the day's Ticketmaster permits for
  // results the user then replaces, and the scan for their real city is left
  // with too few to finish. Same rule as iOS's FeedModel.isAwaitingLocation.
  //
  // Narrow on purpose. first_run is set by the server only for an account
  // that has never had a scan, so an established user who never saved a
  // location loads as before; a failed location request leaves `location`
  // null, which loads too. Accounts without Spotify are left out: the
  // needs_picks answer that sends them to /welcome (which asks for a
  // location itself) only comes back from the feed request.
  const awaitingLocation =
    spotify && !!location?.is_default && !!location.first_run && !usingDefault;
  const feedEnabled = locationKnown && citiesKnown && !awaitingLocation;
  // Only an account that may use cities and has at least one asks with a city
  // parameter; everyone else sends exactly the request they always did. A
  // choice that names a city no longer in the list is "All".
  const cityList = citiesInfo?.available ? citiesInfo.cities : [];
  const withCities = cityList.length > 0;
  const effectiveSelection: CitySelection =
    selection === 'all' || selection === 'home' || cityList.some((c) => c.id === selection)
      ? selection
      : 'all';
  const cityParam = !withCities
    ? ''
    : effectiveSelection === 'all'
      ? 'cities=all'
      : `city=${encodeURIComponent(effectiveSelection)}`;
  // The chosen city was removed elsewhere: back to "All", and read the list again.
  function cityGone() {
    setSelection('all');
    void loadCities();
  }
  const { state, toggleSaved, toggleSubscribed, actionError, dismissActionError } = useConcerts(
    filters,
    { reloadToken: reloadVersion, enabled: feedEnabled, cityParam, onCityGone: cityGone },
  );
  const refreshing = state.kind === 'loaded' && state.data.refreshing;

  async function requestRefresh() {
    setRefreshBusy(true);
    setRefreshError(null);
    try {
      const r = await mutatingFetch(
        `/api/me/concerts/refresh${cityParam ? `?${cityParam}` : ''}`,
        { method: 'POST' },
      );
      if (r.status === 202) {
        // Refetch, which picks up refreshing:true and hands off to the hook's
        // existing bounded poll loop.
        setReloadVersion((v) => v + 1);
        return;
      }
      if (r.status === 429) {
        const body = (await r.json()) as { retry_after?: string; reason?: string };
        setRefreshError(refusalMessage(body.reason, body.retry_after));
        return;
      }
      if (r.status === 404 && cityParam.startsWith('city=')) {
        cityGone();
        return;
      }
      setRefreshError("Couldn't start a refresh. Try again.");
    } catch (e) {
      setRefreshError(e instanceof Error ? e.message : String(e));
    } finally {
      setRefreshBusy(false);
    }
  }

  // Location is fetched independently so the LocationBar can render even
  // if concerts are still loading.
  //
  // is_default means the user has no saved location and is looking at this
  // deployment's USER_LATITUDE/LONGITUDE fallback — a real city that is very
  // unlikely to be theirs. That used to fire the browser's geolocation dialog
  // here, unannounced. It doesn't any more: the browser remembers a denial per
  // origin and will not ask again, so an unexplained prompt spends the only
  // question we get. LocationPrompt asks first, in words, and offers the city
  // field beside it.
  useEffect(() => {
    let cancelled = false;

    (async () => {
      let loc: Location | null = null;
      try {
        const r = await apiFetch('/api/me/location');
        loc = r.ok ? ((await r.json()) as Location) : null;
      } catch {
        loc = null;
      }
      if (cancelled) return;
      setLocation(loc);
      setLocationKnown(true);
    })();

    return () => {
      cancelled = true;
    };
  }, []);

  // Reads the list; a failure counts as "no cities". Reused when a chosen city
  // turns out to be gone.
  async function loadCities() {
    let info: CitiesResponse | null = null;
    try {
      const r = await apiFetch('/api/me/cities');
      info = r.ok ? ((await r.json()) as CitiesResponse) : null;
    } catch {
      info = null;
    }
    setCitiesInfo(info);
    setCitiesKnown(true);
  }

  // A Spotify account never has extra cities, and the site already knows it,
  // so it does not ask.
  useEffect(() => {
    if (auth.kind === 'loading') return;
    if (spotify) {
      setCitiesKnown(true);
      return;
    }
    void loadCities();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [spotify, auth.kind]);

  // After an add or a remove: take the new list, put the choice back on "All"
  // if the chosen city is gone, and fetch the feed again.
  function onCitiesChanged(cities: City[]) {
    setCitiesInfo((prev) => (prev ? { ...prev, cities } : prev));
    setSelection((sel) =>
      sel === 'all' || sel === 'home' || cities.some((c) => c.id === sel) ? sel : 'all',
    );
    setReloadVersion((v) => v + 1);
  }

  function onLocationSaved(loc: Location) {
    setLocation(loc);
    setReloadVersion((v) => v + 1);
  }

  // Shared by the location bar and the first-run prompt's browser detection,
  // so both write a location the same way.
  async function saveLocation(body: {
    latitude: number;
    longitude: number;
    radius_miles: number;
  }): Promise<Location> {
    const r = await mutatingFetch('/api/me/location', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    // The status, not the body: a Go http.Error string reads as an internal
    // note and a proxy failure is HTML. Nothing renders this today (the
    // prompt writes its own copy for a failed detection), which is exactly
    // why it would be the one left behind.
    if (!r.ok) throw new Error(statusMessage(r.status));
    return (await r.json()) as Location;
  }

  // Nothing to scan (no Spotify identity, no picks) or no name yet: the
  // first-run steps cover both. The server queued no scan for needs_picks, so
  // staying here would show an empty list that never fills.
  if (
    (state.kind === 'loaded' && state.data.needs_picks) ||
    (auth.kind === 'signed_in' && !auth.me.display_name && !hasSpotify(auth.me))
  ) {
    return <Navigate to="/welcome" replace />;
  }

  return (
    <div className="flex flex-col gap-6">
      <div className="flex items-start justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">Upcoming concerts</h1>
          <p className="text-sm text-muted-foreground">
            {/* Says where the list comes from, so it must not name Spotify
                to an account that has never connected it. */}
            {spotify
              ? 'Built from your Spotify listening, plus any artists you pick in Settings. Refreshed daily.'
              : (
                <>
                  Built from the artists and genres you picked.{' '}
                  <Link to="/settings" className="text-primary hover:underline">
                    Change them
                  </Link>
                  .
                </>
              )}
          </p>
        </div>
        <Button
          variant="outline"
          size="sm"
          onClick={requestRefresh}
          // A refresh starts a scan, which is what the location question is
          // holding back.
          disabled={refreshBusy || refreshing || !feedEnabled}
          title="Check for new shows now"
        >
          <RefreshCw className={refreshing ? 'h-4 w-4 animate-spin' : 'h-4 w-4'} />
          {refreshing ? 'Refreshing…' : 'Refresh'}
        </Button>
      </div>
      {location?.is_default && (
        <LocationPrompt
          save={saveLocation}
          onLocated={onLocationSaved}
          onTypeCity={() => setEditLocationToken((v) => v + 1)}
          onUseDefault={awaitingLocation ? () => setUsingDefault(true) : undefined}
        />
      )}
      {location && (
        <LocationBar
          location={location}
          onSaved={onLocationSaved}
          openEditorToken={editLocationToken}
        />
      )}
      <OtherCities info={citiesInfo} onChanged={onCitiesChanged} />
      {withCities && (
        <div className="flex flex-wrap items-center gap-2" role="group" aria-label="Show concerts for">
          {[
            { id: 'all', label: 'All' },
            { id: 'home', label: location?.display_name ?? 'Home' },
            ...cityList.map((c) => ({ id: c.id, label: c.label })),
          ].map((o) => (
            <Button
              key={o.id}
              size="sm"
              variant={effectiveSelection === o.id ? 'default' : 'outline'}
              aria-pressed={effectiveSelection === o.id}
              onClick={() => setSelection(o.id)}
            >
              {o.label}
            </Button>
          ))}
        </div>
      )}
      <ActionError message={notice} onDismiss={() => navigate('.', { replace: true, state: null })} />
      <ActionError message={refreshError} onDismiss={() => setRefreshError(null)} />
      <ActionError message={actionError} onDismiss={dismissActionError} />
      {/* The bar and the list stay mounted across a filter change — the fetch
          marks them stale instead. Unmounting them dropped focus to <body> and
          scrolled to the top, so setting a date range cost a round trip
          between the two inputs. */}
      {state.kind === 'loaded' && (
        <FilterBar
          filters={filters}
          facets={state.data.facets.genres}
          venueFacets={state.data.facets.venues}
          onChange={setFilters}
        />
      )}
      {state.kind === 'loading' && !awaitingLocation && (
        <div className="text-sm text-muted-foreground">Loading…</div>
      )}
      {state.kind === 'error' && (
        <div className="rounded-md border border-destructive/40 bg-destructive/5 p-4 text-sm text-destructive">
          Error: {state.message}
        </div>
      )}
      {state.kind === 'loaded' && state.data.count > 0 && <SaveSubscribeHint />}
      {state.kind === 'loaded' && (
        <ConcertsList
          data={state.data}
          busy={state.stale}
          refreshStopped={state.pollStopped}
          onToggleSave={toggleSaved}
          onToggleSubscribe={toggleSubscribed}
          emptyAction={
            // Only when the list is empty on its own terms. With a filter on,
            // the thing to do is clear it, and the empty copy already says so.
            hasActiveFilters(filters) ? undefined : (
              <Button asChild size="sm">
                <Link to="/subscribe">Get alerts when an artist announces a show</Link>
              </Button>
            )
          }
        />
      )}
    </div>
  );
}

// A refusal is a wait, not a failure — say which wait it is. Quota exhaustion
// lasts until the daily ledger resets and no amount of clicking helps; the
// cooldown is a matter of minutes.
function refusalMessage(reason: string | undefined, retryAfter: string | undefined): string {
  const when = retryAfter ? formatRetry(retryAfter) : null;
  if (reason === 'quota_exhausted') {
    return when
      ? `You've used today's search allowance. More shows after ${when}.`
      : "You've used today's search allowance for now.";
  }
  return when
    ? `Just refreshed — you can check again after ${when}.`
    : 'Just refreshed. Try again in a few minutes.';
}
