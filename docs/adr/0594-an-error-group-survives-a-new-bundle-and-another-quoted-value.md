# An error group survives a new bundle and another quoted value

Amends ADR 0226.

ADR 0226 groups an exception by its type and top frame, with the file as sent. A web build puts a content hash in each file's
name, so `index-DxK3f9Qa.js` became `index-B7tPz2Lm.js` with the next deploy and the same error opened a new group and a new
ticket. The group somebody had resolved never saw its event again, so it could not regress (ADR 0237). Messages had the same
fault: `user "alice" not found` and `user "bob" not found` were two groups.

Decision: the fingerprint leaves out what a build or a value changes. The title, the culprit, the stored event and the file
that ownership matches (ADR 0276) stay as sent, since a person reads them.

- **A bundle's content hash goes.** Only in a file ending in `.js`, `.mjs`, `.cjs` or `.css`: the last part of its name after a
  `-` or a `.`, of 8 characters or more. A module that carries the file's name loses it too.
- **What counts as a hash.** Lower-case hex holding a digit; exactly 8 capitals and digits; or a mix with capitals that doesn't
  read as words. Lower-case words, camel case, versions, dates and locales are names: `cart-checkout.js`,
  `cart-CheckoutForm.js`, `jquery-3.7.1.min.js`.
- **A file named by its hash alone keeps its name.** Without the hash, every such file would be one, and many unrelated errors
  share a type and a function like `onClick`. So each changed file still opens a new group per build. By default Nuxt 4.7 names
  every script that way, SvelteKit 3.7 its shared chunks and Next.js 16.5 (Turbopack) nearly all of them. Nuxt's client build
  takes other names in its settings and `next build --webpack` puts names in; SvelteKit fixes its own.
- **In doubt it is a name.** A hash that reads as words splits a group, as every hash did before; merging two files would
  hide an error behind another. Of random hashes of 8 characters about 9% are missed in base64url and 3% in hex. A lower-case
  hash that isn't hex is always missed.
- **What can still merge.** Two files that differ only in 8 capitals (`strings-JAPANESE.js`), in a short odd name
  (`x-I18nKeys.js`) or in camel case with an acronym (`api-getUserID.js`), and chunks a bundler gave one name, such as
  `chunk-` or `dist-` and a hash. They share a group only when the exception's type and the function are the same as well.
  Taking acronyms for words would let 12 to 16% of base64url hashes through instead of 9%.
- **A bundle's query is masked** as `?[redacted]`, which is what a full URL's query already became on arrival. Dropping it would
  have restarted the groups of every site that loads its scripts with one.
- **A message also loses its URLs, email addresses and quoted values**, in that order, before ids and numbers. Quotes are double
  quotes, backticks, and single quotes around a run without a space, so the apostrophe in `doesn't` opens nothing.
- **Quoted text stays where it is the message.** That is in a message holding an object (`{"code":"E_DISK"}`, also after a word),
  or with no word outside its quotes. Masked, every error an app logs as JSON would be one group. A name or a word inside such
  a message splits it, as before.
- **Clipped text as before.** All of it runs on the text already cut to size, in linear time. A hash or a closing quote beyond
  the cut is not seen, so such an error still splits.

Stored groups are not migrated: a group keeps only its newest event, and the fingerprints of the older ones can't be told from it.
A fingerprint with none of these parts in it is byte for byte what it was, and a test pins that. An error whose file has a
hash or a query sent without its host, or whose message has a URL, an address or a quoted value, starts over once: after the
upgrade its next event opens one more group and one more ticket, within the 20 new groups an hour of ADR 0226, past
which the SDK holds its events back. The new group's **since** names the deploy live at that moment, not the one that brought
the error. The old group stops counting and leaves after 30 days. If it was resolved it doesn't
regress, and if it was archived the new one is open.

Left out: source maps, so a minified function name that changes with the build still splits a group; and grouping by more than
the top frame.

Rejected: asking for a build setting that keeps names stable, which the browser's cache needs hashed; and cutting whatever follows
the last `-`, which makes `cart-checkout.js` and `cart-payment.js` one file.

Decided 2026-12-24.
