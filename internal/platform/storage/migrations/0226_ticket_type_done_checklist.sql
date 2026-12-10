-- A ticket type's definition of done, one line per item, copied into each new ticket of the type; every existing type has none.
ALTER TABLE ticket_types ADD COLUMN done_checklist TEXT NOT NULL DEFAULT '';
