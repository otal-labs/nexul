-- rewrites rows: drops and makes again the two triggers that keep search in step with an edit; no ticket or doc changes.
-- Both wrote a ticket's or doc's whole text to the index again on any change of its row, so moving 4,000 cards took three
-- times as long as it had to. Now only a changed title or text does.
DROP TRIGGER tickets_fts_au;
CREATE TRIGGER tickets_fts_au AFTER UPDATE OF title, body ON tickets WHEN old.title <> new.title OR old.body <> new.body BEGIN
    INSERT INTO tickets_fts(tickets_fts, rowid, title, body) VALUES ('delete', old.rowid, old.title, old.body);
    INSERT INTO tickets_fts(rowid, title, body) VALUES (new.rowid, new.title, new.body);
END;
DROP TRIGGER docs_fts_au;
CREATE TRIGGER docs_fts_au AFTER UPDATE OF title, body_md ON docs WHEN old.title <> new.title OR old.body_md <> new.body_md BEGIN
    INSERT INTO docs_fts(docs_fts, rowid, title, body_md) VALUES ('delete', old.rowid, old.title, old.body_md);
    INSERT INTO docs_fts(rowid, title, body_md) VALUES (new.rowid, new.title, new.body_md);
END;

-- A second index of only the tickets, docs and notes that hold Chinese, Japanese or Korean (ADR 0600), whose text it takes
-- through has_cjk and cjk_spaced, two functions of the server's own. It keeps no copy of the text.
CREATE VIRTUAL TABLE tickets_fts_cjk USING fts5(title, body, content='', contentless_delete=1);
CREATE TRIGGER tickets_fts_cjk_ai AFTER INSERT ON tickets BEGIN
    INSERT INTO tickets_fts_cjk(rowid, title, body) SELECT new.rowid, cjk_spaced(new.title), cjk_spaced(new.body)
    WHERE has_cjk(new.title) OR has_cjk(new.body);
END;
CREATE TRIGGER tickets_fts_cjk_ad AFTER DELETE ON tickets BEGIN
    DELETE FROM tickets_fts_cjk WHERE rowid = old.rowid;
END;
CREATE TRIGGER tickets_fts_cjk_au AFTER UPDATE OF title, body ON tickets WHEN old.title <> new.title OR old.body <> new.body BEGIN
    DELETE FROM tickets_fts_cjk WHERE rowid = old.rowid;
    INSERT INTO tickets_fts_cjk(rowid, title, body) SELECT new.rowid, cjk_spaced(new.title), cjk_spaced(new.body)
    WHERE has_cjk(new.title) OR has_cjk(new.body);
END;

CREATE VIRTUAL TABLE docs_fts_cjk USING fts5(title, body_md, content='', contentless_delete=1);
CREATE TRIGGER docs_fts_cjk_ai AFTER INSERT ON docs BEGIN
    INSERT INTO docs_fts_cjk(rowid, title, body_md) SELECT new.rowid, cjk_spaced(new.title), cjk_spaced(new.body_md)
    WHERE has_cjk(new.title) OR has_cjk(new.body_md);
END;
CREATE TRIGGER docs_fts_cjk_ad AFTER DELETE ON docs BEGIN
    DELETE FROM docs_fts_cjk WHERE rowid = old.rowid;
END;
CREATE TRIGGER docs_fts_cjk_au AFTER UPDATE OF title, body_md ON docs WHEN old.title <> new.title OR old.body_md <> new.body_md BEGIN
    DELETE FROM docs_fts_cjk WHERE rowid = old.rowid;
    INSERT INTO docs_fts_cjk(rowid, title, body_md) SELECT new.rowid, cjk_spaced(new.title), cjk_spaced(new.body_md)
    WHERE has_cjk(new.title) OR has_cjk(new.body_md);
END;

-- A note is a file a message in a ticket's thread carries, by the file's rowid here; its ticket is read from its thread, so
-- a merge has nothing to retag.
CREATE VIRTUAL TABLE ticket_notes_fts_cjk USING fts5(body, content='', contentless_delete=1);
CREATE TRIGGER ticket_notes_fts_cjk_message_ai AFTER INSERT ON messages WHEN new.attachment_id IS NOT NULL AND new.deleted_at IS NULL BEGIN
    DELETE FROM ticket_notes_fts_cjk WHERE rowid = (SELECT rowid FROM attachments WHERE id = new.attachment_id);
    INSERT INTO ticket_notes_fts_cjk(rowid, body) SELECT a.rowid, cjk_spaced(CAST(a.data AS TEXT)) FROM attachments a JOIN conversations c ON c.id = new.conversation_id
    WHERE a.id = new.attachment_id AND c.ticket_id IS NOT NULL AND has_cjk(CAST(a.data AS TEXT));
END;
CREATE TRIGGER ticket_notes_fts_cjk_file_au AFTER UPDATE OF data ON attachments WHEN new.conversation_id IS NOT NULL BEGIN
    DELETE FROM ticket_notes_fts_cjk WHERE rowid = old.rowid;
    INSERT INTO ticket_notes_fts_cjk(rowid, body) SELECT new.rowid, cjk_spaced(CAST(new.data AS TEXT))
    WHERE has_cjk(CAST(new.data AS TEXT)) AND EXISTS (SELECT 1 FROM ticket_notes_fts WHERE attachment_id = new.id);
END;
CREATE TRIGGER ticket_notes_fts_cjk_file_ad AFTER DELETE ON attachments WHEN old.conversation_id IS NOT NULL BEGIN
    DELETE FROM ticket_notes_fts_cjk WHERE rowid = old.rowid;
END;

INSERT INTO tickets_fts_cjk(rowid, title, body) SELECT rowid, cjk_spaced(title), cjk_spaced(body) FROM tickets
WHERE has_cjk(title) OR has_cjk(body);
INSERT INTO docs_fts_cjk(rowid, title, body_md) SELECT rowid, cjk_spaced(title), cjk_spaced(body_md) FROM docs
WHERE has_cjk(title) OR has_cjk(body_md);
INSERT INTO ticket_notes_fts_cjk(rowid, body) SELECT a.rowid, cjk_spaced(n.body) FROM ticket_notes_fts n JOIN attachments a ON a.id = n.attachment_id
WHERE has_cjk(n.body) GROUP BY a.rowid;
