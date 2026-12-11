-- A replay reads only a doc's newest snapshot and the increments after it, so nothing older is ever read again.
DELETE FROM collab_updates WHERE seq < (
  SELECT MAX(s.seq) FROM collab_updates s WHERE s.doc_id = collab_updates.doc_id AND s.kind = 'snapshot'
);
