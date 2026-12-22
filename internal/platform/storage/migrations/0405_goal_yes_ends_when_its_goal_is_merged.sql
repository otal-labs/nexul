-- rewrites rows: none when it runs; its trigger deletes only from goal_run_pieces, as the ones of 0306 do.
-- A merge moves a goal's sub-tickets to the ticket it goes into, and an un-merge back, by changing their parent link rather
-- than deleting it. A yes was to the piece in the goal it stood in, so either ends it (ADR 0344).
CREATE TRIGGER goal_run_pieces_moved AFTER UPDATE OF target_id ON ticket_links WHEN OLD.kind = 'parent' AND NEW.target_id IS NOT OLD.target_id BEGIN
    DELETE FROM goal_run_pieces WHERE ticket_id = OLD.ticket_id;
END;
