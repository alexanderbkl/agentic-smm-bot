-- Acquisition attribution for self-serve growth.
--
-- /start payloads already reach the bot (t.me/<bot>?start=lp_<channel>) but
-- were only written to the process log, so a cohort could never be joined to
-- the product funnel after the fact. Persisting the sanitized payload on the
-- user row makes "which announcement produced signups that activated?"
-- answerable with a single SQL query.
ALTER TABLE users ADD COLUMN acquisition_source text NOT NULL DEFAULT '';
