-- The session a connect code was made on, whose sign-out ends the code; '' for an Owner's link, which no device made. NULL is a code
-- from before this column, which any sign-out of its person still ends.
ALTER TABLE connect_codes ADD COLUMN session_id TEXT;
