/** A link's address to copy: the server's, made absolute on this origin when the instance has no address yet. */
export const shareLinkAddress = (url: string) => new URL(url, window.location.origin).toString();
