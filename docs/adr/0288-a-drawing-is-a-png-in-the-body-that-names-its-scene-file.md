# A drawing is a PNG in the body that names its scene file

Teams sketch flows during design talks and paste photos of the whiteboard into docs. A photo can't be edited later,
and Mermaid covers diagrams, not free drawing.

Decision: the `/` menu's **Drawing** opens an Excalidraw whiteboard in a dialog. Save uploads two attachments to the
doc or ticket, the scene as JSON and a PNG of it, and writes the PNG into the body as an image whose title names the
scene: `![Drawing](/api/attachments/<png> "drawing:/api/attachments/<scene>")`.

- **An image, not a new block.** Every reader of the markdown, the read-only body, a published page, the phone app and
  an agent's `doc_get`, already shows an image, so none of them needed a change. Only the editor reads the title: a
  person who can edit the body gets **Edit drawing**, which reopens the scene. A new node type was rejected: each
  surface would need to learn it, and one that didn't would show nothing.
- **Agents read both files** with `attachment_get`, the PNG as an image and the scene as text, and can write a drawing
  back with `attachment_create` and a body edit in the same shape. `doc_get` needs no new field: the body names both
  paths.
- **Saving never edits a file.** Each Save uploads a new PNG and scene and points the image at them, so the doc's
  versions keep each earlier drawing and a restore brings it back. Permissions, trash and deletion are the doc's or
  ticket's own, through its attachments.
- **Size** is the attachment cap, 10 MB a file; a scene with pasted photos past it is refused on Save and the board stays
  open. Each save adds two such files as database blobs, with no per-doc total, removed only when the doc is deleted
  for good.
- **The title is never a URL.** The editor accepts a scene only as an exact `/api/attachments/<id>` path and fetches it
  by that id, and offers Edit drawing only when the image and the scene are both files of this doc that a member
  uploaded, so a planted or mailed title opens nothing. The shared API client refuses absolute URLs, so no request it
  makes can carry the session off the instance.
- **A scene is cleaned on open and on save.** Frames and embeds are dropped (they run or load outside pages), embeds
  are refused outright, and only inline raster images are kept; a scene past 20,000 shapes is refused with a message.
- **The library is loaded only to draw.** Excalidraw (MIT, no key, no watermark) sits in its own chunk behind the
  dialog, so a page that only shows a drawing never downloads it; a test counts its loads. Its fonts are copied into
  the build and served by the instance, so drawing makes no request to a CDN. Its text-to-diagram feature, file open and export
  menu are off: Save is the one way out.
- **One person draws at a time.** Two editors saving the same drawing each write their own files; the later Save's image
  wins in the body. Live co-editing of one drawing, a shape library and pinch zoom on the phone come later. A create
  form's body, which holds files until the doc exists, offers Drawing but asks to create the doc first.
