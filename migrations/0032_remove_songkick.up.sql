-- Songkick is gone as a source (CF-B40). It answered 401 to every production
-- request from 2026-11-25 and stopped accepting new API keys, so nothing calls
-- it any more.
--
-- Free the quota rows for the retired source. These are daily counters, so
-- there is nothing here worth keeping, and leaving them means rate.AllSources
-- no longer matches what the tables contain. The release before this one may
-- write a few more 'songkick' rows; the janitor removes them at 90 days.
DELETE FROM rate_ledger WHERE source = 'songkick';
DELETE FROM rate_ledger_account WHERE source = 'songkick';

-- NOTE: concerts.data blobs still contain ticket links with
-- "source":"songkick". They are left alone deliberately: they are valid URLs
-- to real shows and age out as the janitor prunes past events.
-- concerts.priorityOf keeps them sorting below Ticketmaster meanwhile.
