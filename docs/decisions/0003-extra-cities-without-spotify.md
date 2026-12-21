# 0003: Extra cities only for accounts without Spotify

Date: 2026-12-21. Story: CF-B47. Status: decided by the loop; Peter may reverse it (work/BLOCKED.md).

## Context
`RATE_CAP_TM_PER_USER_DAILY` is 700: a cold scan of a Spotify profile (200 artists x 2 = 400) plus one same-day location
change (~200) plus headroom. Each extra city costs one events call per artist, ~200 for a Spotify profile. Two extra
cities (~400) do not fit beside a cold scan, and one does only by spending the location-change allowance. Caps are not
ours to raise. An account with picks costs ~1 call per artist pick per city (at most 30) plus up to ~15 for genre picks (5 genres x 3
pages), so two extra cities cost at most ~90.

## Decision
An account with a Spotify identity (`spotify_user_id` set, connected or not) gets no extra cities: the API says
`available: false`, refuses to add one, and ignores any it already has (not scanned, not read, not in the digest).
Every other account may add two.

## Consequences
Spotify users keep one city, as today. If Peter raises the cap or wants one extra city for Spotify accounts, the rule
is one function (`citiesAvailable`) and the API already reports it.
