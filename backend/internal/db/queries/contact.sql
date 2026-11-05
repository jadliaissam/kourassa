-- Counts n more contact emails for day, unless that would pass max: no
-- row then (the cap is reached). Atomic: concurrent messages never pass it.
-- The caller checks n <= max (a first insert is not checked here).
-- name: CountContactEmails :one
-- scope-exempt: not tenant data (the landing page's contact form, no org)
INSERT INTO contact_daily AS c (day, emails) VALUES (@day::date, @n::integer)
ON CONFLICT (day) DO UPDATE SET emails = c.emails + excluded.emails
WHERE c.emails + excluded.emails <= @max::integer
RETURNING emails;
