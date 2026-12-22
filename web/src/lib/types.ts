// Shared types across pages.

export type Me = {
  id: string;
  // Empty for an account that never signed in with Spotify (Apple or email).
  spotify_user_id: string;
  // Empty until onboarding asks, for an email account and for an Apple one
  // whose name was not shared.
  display_name: string;
  email?: string;
  digest_opt_in?: boolean;
  instant_notify_opt_in?: boolean;
  push_opt_in?: boolean;
  // Providers this account can sign in with: "apple", "email", "spotify".
  auth_methods?: string[];
};

// Whether anything this account sees can be Spotify-derived. Decides the
// "Powered by Spotify" attribution and which artist search to use, so it is
// the identity, never "has picks": a Spotify account with picks still shows
// Spotify-derived artists. spotify_user_id is what the server's own Spotify
// gate (AccessTokenFor) checks. A disconnected account keeps the ID, so it
// errs toward showing attribution, which is the harmless direction.
export function hasSpotify(me: Me): boolean {
  return me.spotify_user_id !== '';
}

// Whether an alert that is on has nowhere to go: neither email alerts nor
// push. The weekly digest does not carry alerts.
export function needsAlertChannel(me: Me): boolean {
  return !me.instant_notify_opt_in && !me.push_opt_in;
}

// A name to show for the account. The Spotify ID was the old fallback and is
// empty for everyone who signed in another way.
export function accountName(me: Me): string {
  return me.display_name || me.spotify_user_id || me.email || 'Your account';
}

// GET /api/me/picks and /api/me/genres. Every name here is Ticketmaster's.
export type ArtistPick = {
  attraction_id: string;
  name: string;
  genre?: string;
  // The bell: a subscription to "tm:<attraction_id>".
  alerts: boolean;
};
export type GenrePick = { genre_id: string; name: string };
export type PickSearchResult = {
  attraction_id: string;
  name: string;
  genre?: string;
  image_url?: string;
  upcoming: number;
  // The name matches the query under folding: the likely answer.
  exact: boolean;
};
export type TMGenre = { id: string; name: string };

export type TicketLink = { source: string; url: string };
// `id` is a Spotify artist ID. It is absent on /api/discover, whose acts are
// Ticketmaster's lineup for a show rather than anyone's listening — the server
// leaves it empty on purpose rather than putting a Ticketmaster attraction ID
// in a field every other caller reads as Spotify's. Subscribing needs it, so
// the control is disabled without one.
export type Artist = { id?: string; name: string; genres?: string[] };

export type Concert = {
  artist: Artist;
  date: string;
  venue: string;
  city: string;
  state?: string;
  country?: string;
  links: TicketLink[];
  dedup_key: string;
  saved?: boolean;
  subscribed?: boolean;
};

// One of the user's artists on a bill. Saving and subscribing stay per
// artist even though the artists share a card, so each act keeps the
// dedup_key that save/unsave posts back.
export type Act = {
  artist: Artist;
  dedup_key: string;
  saved?: boolean;
  subscribed?: boolean;
  // One short line naming the strongest signal that put this artist in the
  // feed ("You follow them", "#7 in your top artists"). Optional in both
  // directions: the server omits it for artists it has nothing honest to say
  // about, and every act on a profile computed by an older build arrives
  // without one, so a missing reason renders nothing rather than a placeholder.
  reason?: string;
  // Inferred from position in Ticketmaster's attraction list, which is not
  // documented as billing order — see internal/concerts/billing.go. Absent
  // means unknown, which is the honest answer for everything the Phase 2
  // fallback chain finds, and must not be rendered as "support".
  billing?: 'headliner' | 'support';
  // Ticketmaster's word for the show: absent means normal. Typed as string
  // because a value this build does not know must arrive without breaking
  // anything; see showStatusLabel.
  status?: string;
  // Saved shows only: the venue day ("2006-01-02") the person first saved, when
  // the show has moved since.
  rescheduled_from?: string;
};

// When a show's tickets go on sale (CF-B44). Times are UTC instants; past ones
// are sent too, so the client decides what is next (see nextSale).
export type Sales = {
  public_start?: string;
  // A presale whose name the server dropped arrives without one.
  presales?: { name?: string; start: string; end?: string }[];
  // The venue's IANA zone, for showing the times.
  timezone?: string;
};

// One show, carrying every artist from the user's profile playing it. A
// festival the user matched six artists at is a single Event — previously
// it was six Concert rows filling most of a screen for one night out.
export type Event = {
  event_key: string;
  // Earliest act's set time; acts within a festival start at different
  // times, so this is for sorting and month grouping, not a claim about
  // when a particular act plays.
  date: string;
  venue: string;
  city: string;
  state?: string;
  country?: string;
  acts: Act[];
  links: TicketLink[];
  // The promoter's title for the night — a festival or a package tour. The
  // server omits it when it would only repeat an act's name, which is what
  // Ticketmaster calls an ordinary club show.
  name?: string;
  // Ticketmaster's own classification, not a guess from the name. Sparse:
  // absent means "not marked", not "definitely not a festival".
  is_festival?: boolean;
  // The most alive status among the acts, absent when any act is normal. An act
  // that differs shows its own label.
  status?: string;
  rescheduled_from?: string;
  // Absent when nothing is known about the on-sale.
  sales?: Sales;
  // Only on a feed asked for with cities: which of the cities read found this
  // show ("home" or a city id).
  city_ids?: string[];
};

// An extra city (GET/POST /api/me/cities). The home city is not one of these.
export type City = {
  id: string;
  label: string;
  latitude: number;
  longitude: number;
  radius_miles: number;
};

export type CitiesResponse = { available: boolean; max: number; cities: City[] };

// What the feed is showing when the account has extra cities: everything, the
// home city ('home'), or one city by id.
export type CitySelection = 'all' | 'home' | string;

export type Location = {
  latitude: number;
  longitude: number;
  radius_miles: number;
  display_name?: string;
  // True when the server served the deployment-wide USER_LATITUDE/LONGITUDE
  // fallback because the user has no saved location. Absent once they have one.
  is_default?: boolean;
  // Only beside is_default, and only when this account has never had a scan
  // anywhere: a new account rather than an established one that never saved
  // a location. The feed asks for a city before its first request on this,
  // because that request is what starts a scan.
  first_run?: boolean;
};

export type Facet = { value: string; count: number };

export type ConcertsResponse = {
  location: Location;
  // Number of events — one per card. Not a count of artist matches, which
  // would report a festival as six.
  count: number;
  events: Event[];
  facets: { genres: Facet[]; venues: Facet[] };
  computed_at?: string;
  refreshing: boolean;
  // False when the scan behind these results didn't cover every artist.
  // Lets the UI distinguish a quiet area from a truncated scan.
  complete: boolean;
  // Set when the shortfall was the daily upstream quota, which resets at
  // this time. Absent when another scan could help sooner.
  retry_after?: string;
  // Set when the user's genre picks are a capped listing: genre shows are
  // complete before this venue-local day ("2006-01-02") and absent after it.
  genre_horizon?: string;
  // An account with no Spotify identity and no artist or genre picks: there
  // is nothing to scan, so no scan was queued. Onboarding handles it.
  needs_picks?: boolean;
  // With cities=all or city=<id>: one entry per scan behind the response.
  cities?: {
    id: string;
    computed_at?: string;
    refreshing: boolean;
    complete: boolean;
    retry_after?: string;
    label?: string;
  }[];
};

// GET /api/discover — the signed-out "popular shows near you" list. Same
// Event shape as the feed so the card is reused, but deliberately none of the
// per-user parts: no facets, no computed_at, no refreshing/complete, and acts
// with no id, no saved and no subscribed. This response knows nothing about
// who is asking, and the UI built on it must not imply otherwise.
export type DiscoverResponse = {
  location: Location;
  count: number;
  events: Event[];
};

export type Weekday = 'all' | 'weekday' | 'weekend';

export type FiltersState = {
  genre: string;
  // Venue name as shown in the facet list. The server compares it under the
  // same normalization it uses to build those facets, so differences in
  // case or punctuation between sources don't matter.
  venue: string;
  dateFrom: string;
  dateTo: string;
  weekday: Weekday;
};

// Shared starting point so every page agrees on "no filters applied".
export const EMPTY_FILTERS: FiltersState = {
  genre: '',
  venue: '',
  dateFrom: '',
  dateTo: '',
  weekday: 'all',
};

// Whether the user is looking at a deliberately narrowed list. The empty
// state's wording and the Clear filters button both hinge on this, and an
// empty list is the moment they must agree — telling someone "Nothing saved
// yet" while a genre pill is still lit is the one answer that is false.
export function hasActiveFilters(f: FiltersState): boolean {
  return (
    f.genre !== '' || f.venue !== '' || f.dateFrom !== '' || f.dateTo !== '' || f.weekday !== 'all'
  );
}

export const SOURCE_LABELS: Record<string, string> = {
  ticketmaster: 'Ticketmaster',
  official: 'Official site',
  songkick: 'Songkick',
  // No longer produced, but rows written before Bandsintown was removed still
  // carry these links. Keeping the label means they render as a name rather
  // than a raw slug for the few days it takes the janitor and nightly scans
  // to age them out.
  bandsintown: 'Bandsintown',
};
