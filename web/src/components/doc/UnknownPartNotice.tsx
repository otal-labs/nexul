// Said over a text that opens only to read, to whoever could otherwise edit it. The server answers an agent's edit with the same words
// (richtext/edit.go).
export const UnknownPartNotice = () => (
  <p role="status" className="mb-4 text-sm text-muted-foreground">
    This version of Nexul can't edit this text: a part of it comes from a newer version or another program.
  </p>
);
