| A board card's person is reassigned from the card: a click on its avatar opens the person picker, and an unset person shows a default face (2026-11-03) | Assigning meant opening every ticket and its rail, one at a time, across a board. Against dragging a face from the developer stack onto a card: dnd-kit already owns pressing a card, and a second drag on the same surface gave no keyboard path. The face picks the role the card shows (the tester in a testing-stage column, else the developer), so it edits the person the card says acts next |
| A board card's right-click menu edits the rail's properties in place: Open ticket and Copy link, then Status, Developer, Tester, Due date, Labels, Category and Type as submenus naming their value muted before the chevron, then Delete (2026-11-24) | Changing a field meant opening the ticket. Against a flat list of actions that each open a popover beside the card: a submenu is the menu anatomy every right-click here already uses and the keyboard walks it; against submenus without their values: the value answers "what is it now" before the hover. Picks show a trailing check; labels stay open so several toggle in one visit |
# Design language: glass over a light field

This file is the visual spec of record for all three surfaces: the web app in
`web/`, the public site in `website/` and the phone app in `native/`. They
speak one language. The token values live in `web/src/index.css`,
`website/src/styles/tokens.css` and `native/src/global.css`; the three carry
the same token names (the phone spells them `--color-*`, with values of its own, ADR 0613),
and a change to the web's or the site's is made to the other in the same change. The server's
public pages (docs site, feedback board, intake form and its widget, status
page) draw from `internal/platform/publicweb/tokens.css`, the roles they use
copied from `web/src/index.css` with the dark ones under
`prefers-color-scheme`; its test fails when one differs. When a screen and this file disagree, the screen is the
defect.

Read the shared core before any visual change, then your surface's section.
The shared core holds for every surface unless a surface section names an
adaptation and its reason. The component grammar (F1 to F7) is in
`practices/react-guide.md`, the phone's mechanics in `practices/native.md`,
and the site's build in the contributing page `website.md`.

## Contents

- [Shared core](#shared-core)
  - [Direction](#direction)
  - [Tokens](#tokens)
  - [The accent](#the-accent)
  - [Focus](#focus)
  - [Status](#status)
  - [Type](#type)
  - [Shape and depth](#shape-and-depth)
  - [Motion](#motion)
  - [Icons over words](#icons-over-words)
  - [Do and don't](#do-and-dont)
  - [Decision ledger](#decision-ledger)
- [Web app](#web-app)
  - [What the web app adapts](#what-the-web-app-adapts)
  - [Canvas (topology)](#canvas-topology)
  - [Pattern spec](#pattern-spec)
  - [Web decisions](#web-decisions)
  - [Motion baseline](#motion-baseline)
  - [Motion locks: board, chat and ticket](#motion-locks-board-chat-and-ticket)
  - [Motion locks: lists, states and feedback](#motion-locks-lists-states-and-feedback)
  - [Motion locks: overlays](#motion-locks-overlays)
  - [Motion locks: navigation](#motion-locks-navigation)
  - [Motion locks: settings sections](#motion-locks-settings-sections)
- [Public site](#public-site)
  - [What the site adapts](#what-the-site-adapts)
  - [Site tokens and type](#site-tokens-and-type)
  - [Site chrome](#site-chrome)
  - [Docs pages](#docs-pages)
  - [Home page](#home-page)
  - [Changelog](#changelog)
  - [Site motion](#site-motion)
  - [Pages for people with no account](#pages-for-people-with-no-account)
- [Phone app](#phone-app)
  - [What the phone adapts](#what-the-phone-adapts)
  - [Phone tokens and type](#phone-tokens-and-type)
  - [Phone surfaces](#phone-surfaces)
  - [Phone lists and chat](#phone-lists-and-chat)
  - [Phone motion](#phone-motion)

## Shared core

### Direction

Content floats over a still light field. The canvas is near-black in dark mode
and a soft grey in light mode, and behind everything sits a still, soft light
field drawn from the palette: a tint of the brand top right and bottom left, so a
palette never shows a hue that is not its own.
Content sits on raised surfaces, a step lighter than the canvas with a hairline
ring: opaque panels in the web app, and on the site's reading pages the
canvas itself (the phone's wells have no ring, see [Phone app](#phone-app)). One ember accent
marks what you act on and where you are: the primary action, the active nav
item, selection, your own messages, checked controls and progress. Focus is
ink, not the ember. Status keeps its own hues as a dot or icon beside plain
text. Technical data (ids, repositories, targets, counts, timestamps) is set
in a monospace face, and titles in a soft serif. Dense where the work is
dense, calm everywhere else.

Light mode is its own soft-grey identity with a pastel field and white
panels, not an inversion. Dark is the web app's default; the site and the
phone follow the system until the person picks a mode.

### Tokens

Themed surfaces use tokens only, never a hard-coded palette class or a
one-off hex. The full set (surfaces, status hues, shadows, shapes, curves) is
in the three token files; this table holds the roles.

| Token | Dark | Light | Role | Surface differences |
|---|---|---|---|---|
| `background` | `oklch(0.13 0.005 265)` | `oklch(0.95 0.004 265)` | canvas, behind the light field | |
| `surface-2` | `oklch(0.155 0.005 265)` | `oklch(0.965 0.004 265)` | wells inside a panel: board columns, logs, code, the topology field | phone: the log screens |
| `well-shade` | `oklch(0 0 0 / 0.45)` | `foreground` at 7% | the board's column well, laid over the panel as a shade so it separates in every palette; a palette with a black panel (Brutalism) sets it lighter, white at 2.5% | web only |
| `edge-shade` | `oklch(0 0 0 / 0.35)` | `oklch(0.2 0.02 265 / 0.1)` | the 10px gradient a sticky grid column (the Access grids' names, a pinned People column) casts on what scrolls under it | web only |
| `scrollbar` / `scrollbar-hover` | `foreground` at 18% / 34% | `foreground` at 22% / 40% | a scroller's thumb at rest and under the pointer | web and site; the site's console sets its own, `console-scrollbar` / `console-scrollbar-hover`, white at 18% / 34% |
| `media` | `oklch(0.16 0 0)` | `oklch(0.16 0 0)` | behind a camera feed or a shared screen, and the name chip over one (at 80%): it frames media, not the theme, so it stays near-black in every palette and mode | web only |
| `panel` | `card` 60% into `background` | `card` | the panel, painted opaque as `panel-opaque`; `--panel-opacity` (85%) sets its mix | not on the phone |
| `card-tray` | `muted` 30% into `card` | same | a card's footer where it must be opaque: a stuck settings footer, which the body scrolls under | web only |
| `panel-opaque` | `panel` at `--panel-opacity` over `background` | same | the fill of every panel, and of a band rows scroll under inside one (a list's pinned group row, a record's pinned crumbs) | web only |
| `card` | `oklch(0.21 0.005 265)` | white | cards and nodes, a step lighter than their panel: in every dark palette at least 0.029 of OKLCH lightness above the panel as it renders | |
| `popover` | `oklch(0.225 0.006 265)` | white | menus, dialogs, sheets | |
| `foreground` | `oklch(0.97 0.003 265)` | `oklch(0.2 0.01 265)` | primary text | |
| `muted-foreground` | `oklch(0.71 0.01 265)` | `oklch(0.465 0.01 265)` | secondary text, meta lines; 6:1 or better on every surface | |
| `accent` | white at 7% | ink at 6% | the hover lift, reads on any surface; never the current row, whose fill is `brand` at a fixed tint (see [the accent](#the-accent)) | phone: the press tint |
| `primary` | `foreground` | `foreground` | strong ink for emphasis (`text-primary`); not the action colour | site: Fumadocs' `fd-primary` is this ink |
| `brand` | `oklch(0.68 0.2 35)` | `oklch(0.565 0.19 35)` | the ember accent, held to [its roles](#the-accent) | |
| `brand-foreground` | `oklch(0.16 0.03 35)` | white | ink on `brand`, 6.2:1 dark and 5:1 light | |
| `brand-tint` | `brand` at 16% | `brand` at 12% | your own chat bubble, under ink: the one bubble in the stream reads as yours without shouting over it | web mixes it from `brand` per palette; site: the same mix, as the docs' current row and the phone menu's; phone: under a question that waits for the viewer, precomputed |
| `success` | `#4ade80` | `#15803d` | health, success, and open pull requests | |
| `warning` | `#fbbf24` | `#8a6100` | in-flight states, as text and icons | |
| `warning-mark` | `#fbbf24` | `#a07800` | a `warning` dot or fill; 3.5:1 on every light surface, enough for a mark, and a clear amber beside the `brand` ember where `warning` reads as a darker orange at dot size | site: none, it has no status dot |
| `info` | `#5cc8f5` | `#0369a1` | open and informational states | |
| `merged` | `#a371f7` | `#8250df` | merged pull requests only | |
| `destructive` | `#f26074` | `#c41945` | errors, danger zone, closed pull requests; crimson, 20° off the `brand` ember's hue | web: a palette whose card would hold it under 4.5:1, or whose accent sits on its hue, sets its own (Clay dark, Brutalism) |
| `destructive-fill` | `oklch(0.55 0.2 15)` | `#a80f39` | the fill behind a destructive button's white label, deeper than the text hue so it never reads as the ember | site: none, it has no destructive button |
| `border` / `input` | white at 8% / 12% | ink at 10% / 16% | hairlines, the same on every surface | |
| `ring` | `brand` | `brand` | canvas selection | site: none, Fumadocs' `fd-ring` is `focus`; phone: none |
| `focus` | `foreground` at 80% | `foreground` at 80% | the one focus indicator, see [Focus](#focus) | phone: a colour token, `--color-focus` |
| `panel-ring` / `panel-highlight` | white at 7% / 5% | ink at 8% / white at 90% | a panel's hairline and its inner top edge | web and site only |
| `field-warm` / `field-mid` / `field-low` | warm: `brand`'s hue, L 0.5, 70% chroma, 40% alpha; mid: `card` at 55%; low: `brand`'s hue, L 0.45, 50% chroma, 30% alpha | warm: `brand`'s hue, L 0.93, 50% chroma, 40% alpha; mid: `card` at 55%; low: `brand`'s hue, L 0.93, 40% chroma, 28% alpha | the light field's glows, each a relative colour or a mix of palette tokens, never a literal hue; a grey brand adds no stain. The still field behind the app draws warm and low only: `field-mid` lit the middle, under the panels, whose flat fill turned its falloff into a disc, so it stays for the showcase surfaces' live field | web only; the site ships the one palette, with `field-warm`, `field-pink` and `field-cool` at fixed values; the phone has no field |
| `shadow-elevated` | `0 4px 8px` black at 40%, `0 16px 36px` black at 45% | `0 2px 4px`, `0 12px 28px` in `oklch(0.2 0.02 265)` at 8% / 12% | a lifted surface: a dragged board card, a hovered draggable card | phone: `shadow-float` instead |
| `shape-sm` to `shape-2xl` | 4, 6, 8, 12, 16px | same | the radius scale behind `rounded-sm` to `rounded-2xl`, see [Shape and depth](#shape-and-depth) | phone: `--radius-*` directly; web: Brutalism zeroes every step |
| `radius-gap` | 12px less `shape-xl`, never below 0 | same | what a pane's scroller adds back as padding where a square palette leaves its radius inset at 0, so content sits at one height in every palette | web only |
| `console` / `console-edge` / `console-ink` / `console-control` | `#0b0b0b` / `#232323` / `#d4d4d4` / `#a3a3a3` | same | the docs' code blocks and the web's terminal: the console fill, its hairline, its text and its copy button, dark in both modes and every palette | site and web (the web's terminal window draws its title, prompt and actions in `console-control`); the site's token hues are in `website/src/lib/shiki-mono.ts` |
| `font-display` | Fraunces Variable | same | titles and showcase headlines, through `type-display` | site: the same family name over one pinned file; phone: `Inter Display`, a static cut of Inter; see [Type](#type) |
| `font-sans` | Inter Variable | same | everything else: UI, body, card and section headings | phone: `Inter`, one embedded family with its weights |
| `font-mono` | JetBrains Mono Variable | same | technical data | phone: `JetBrains Mono`, one embedded family with its weights |

How each surface spells the names: the web app defines bare names
(`--background`) and exposes them to Tailwind through `@theme inline`; the site
uses the same bare names, writes each colour once with `light-dark()`, and maps
Fumadocs' `--color-fd-*` onto them; the phone defines `--color-*` directly for
Uniwind, because it reads every colour through `useCSSVariable`. Palettes,
which retheme the surface, text and accent roles (and `destructive` where the
default would fail on them), exist only in the web app;
the site shows the default palette, and the phone one of its own.

A token that a design needs and this table lacks is added to the token file of
every surface that uses it and to this table in the same change. A one-off
class is drift.

### The accent

`brand`, the ember, marks what you act on and where you are, on every surface:

| Role | Web app | Site | Phone |
|---|---|---|---|
| Primary action | the primary button | the home page's copy button, the 404's Open the docs | a screen's one main button; the send button, once there is text |
| Active nav | the sidebar's and section nav's 2px edge | the header's current page edge, the docs sidebar and phone menu edge | none: a lighter pill in ink |
| Selection | the current row's tint (`brand` at 12%, 16% in dark), selected rows, the chosen access level, an unsaved Access grid cell, canvas selection (`ring`), text selection (`brand` at 32%) | text selection (`brand` at 32%) | the drop target a held card is over, the check of the current choice in a sheet |
| Your own messages | the chat bubble, as `brand-tint` under ink | | none: a quiet bubble |
| Checked controls | checkbox, switch (not the Access grids' cells, which are ink; see Access grid) | | checkbox, radio, switch |
| Progress | progress fills, the loader's dot | | pull to refresh |
| Prose links | `brand` text | ink text with a `brand` underline (see [Docs pages](#docs-pages)) | |

An unchecked checkbox or radio draws its edge in `muted-foreground`, which
holds 3:1 on every palette; `input` is a field's border and too faint for a
control whose edge is all there is of it. For the same reason an off switch's
track in light is `muted-foreground`, not a share of ink: ink at 30% sat near
2:1 and read as disabled (`themeContrast.test.ts` holds it at 3:1). A disabled
checkbox keeps its box at full strength on a `muted` fill, its tick on
`muted-foreground` when checked, never a lower opacity, and its row says why
in words beside it, never only on hover.

The current row. Every list that marks the current item (the sidebar and its
channels, the section navs, the Docs, Memories and Inbox list panes, the
access panel's targets, a note rail) draws it one way, from `brand` and never
from `accent`: a fill of `brand` at 12% (16% in dark), the label in ink
(`text-foreground`) at weight 500, never `brand` and never `brand-foreground`,
and a 2px `brand` edge inset 8px from the row's top and bottom
(`CurrentRowEdge`). The recipe lives in `web/src/components/CurrentRow.tsx`, and
a sliding block (`ActiveIndicator`) takes it there; a list never carries its own
copy. The row's hover stays the `accent` lift, so hover and current read
differently. `accent` is a per-palette role and swung from invisible to a solid
block across the twelve palettes; `brand` at a fixed share is a quiet tint in
all of them, and ink on it holds 4.5:1 (`themeContrast.test.ts`).

Why one accent and only those roles: an accent everywhere stops meaning
"here", and it competes with status colour; held to action and selection it
reads as the product's voice while a red, amber or green dot still reads as
state (ADR 0133).

Never the accent on anything else in the chrome: headings, icons at rest,
borders, chips, badges, a hover. Never a second accent hue, and never a chip
tinted with the accent. Text on `brand` is `brand-foreground`: white on the
bright dark-mode ember is 3:1, dark ink holds 6:1 there, and the deeper
light-mode ember holds 5:1 with white.

### Focus

One indicator everywhere: a 2px `focus` outline (ink at 80%), 2px out, 1px on
a field, which keeps its border; a component's own ring utility is cleared on
focus, so the web app writes none: lint fails on `focus-visible:ring-*` and
`focus-visible:outline-*`, and a control that shows focus another way takes
`quiet-focus`, a full-width row in a scrolling list `inset-focus`. Errors keep
`destructive` on the border and message, so a focused field in error is an
ink ring around a red border.

Focus is not the accent: the ember sits a few degrees from the destructive
coral, and an ember ring on a field read as a field in error. Ink at 80% reads
as focus on every palette and keeps 3:1 on every surface.

### Status

Status is a coloured dot or icon in its own hue (`success`, `warning`,
`info`, `merged`, `destructive`) beside plain text, never a filled or
tinted-background chip: readable in both themes, and it keeps status from
competing with the accent. A ticket's type follows the same rule: its icon in
the type hue leads and the name stays `muted-foreground` (`NoFillBadge` with an
icon; a chip on the phone's ticket screen, which alone shows it there; the web board card shows the icon alone, named by its tooltip), so on a
card the type is never a filled shape beside the palette's accent. A label is a neutral chip: a
`rounded-full` hairline pill at `foreground` 4% with `muted-foreground` text,
its own hue only on a 6px leading dot (`LabelChip` on the web, drawn once for
the ticket rail and the board's label filter, and without its pill on the
board card, where a row of pills outweighed the title; the phone
shows it on the ticket alone, as a chip in the quiet fill). A destructive button is white on `destructive-fill`.

A disabled button keeps its shape but loses its fill and shadow and takes
`muted-foreground` text (6:1 or better), never a lower opacity: a half-faded
label sits near 3.5:1 on a settings tray. On the web a filled button keeps its shape as a
`border` hairline drawn inside its edge, with no tint under the label: ink at
6% held it at 5.9:1 on a card. The web app's `Button`
does this once for every variant, and lint rejects a `disabled:opacity-` class passed to it. The phone's `Button` takes the `card` fill when disabled, and its lint rejects any `opacity-` class passed to one. A button that is busy keeps its own fill and
text: its spinner already says it is working, and grey would read as not allowed. On the phone that state is `aria-busy` on the `Button`, which blocks presses without the disabled look.

A live status (a runner, an execution log, a health dot) reuses the one
`status-pulse` keyframe; there is no second pulse, and a status that is not
live (a roadmap item) stays still.

### Type

Three families, all bundled locally, no CDN: a font request to a third party
is a render-blocking dependency the product does not control. No script face,
and no fourth family.

- Fraunces is the display face of the web app and the site (the phone's is Inter Display, see
  [Phone tokens and type](#phone-tokens-and-type)), and only that: page, screen and record
  titles (except the board's, a work surface titled in the sans), empty-state headlines, and the headlines of the showcase screens
  (the web app's signed-out, onboarding and error pages) and the site's
  landing pages.
  Never under 20px, where the soft serif turns muddy.
  Its settings are weight 560, `"SOFT" 50, "WONK" 1` (soft terminals, the
  irregular alternates), optical sizing on, `-0.025em` tracking, `1.12`
  leading, set by the `type-display` utility on the web and the site.
- Inter for everything else: UI, body, card and section headings, dialog
  titles. Headings use tight tracking (`-0.022em`) and `text-wrap: balance`.
- JetBrains Mono for technical data: ids, repositories, targets, counts,
  timestamps, code, terminal output. Use `.technical` or `font-mono`.

The web app and the site load Fraunces the way each platform renders it best, at the same
axis settings:

| Surface | File | Axes |
|---|---|---|
| Web app | `@fontsource-variable/fraunces`, its `full` build: the variable file that carries the SOFT and WONK axes | set at runtime by `type-display`: weight 560, `font-variation-settings: "SOFT" 50, "WONK" 1`, `font-optical-sizing: auto` |
| Site | one pinned subset, `fraunces-display-latin.woff2` (34KB against the package's 121KB), preloaded | weight 560, SOFT 50 and WONK 1 pinned into the file, optical sizing kept; any other weight renders at 560 |

The web app's sizes are one named scale, set in `@theme` in
`web/src/index.css`, and the phone's are the same steps in
`native/src/global.css` plus its own (in [Phone tokens and
type](#phone-tokens-and-type)); a size the table lacks is added to it and to
the theme of each surface that uses it, never written as `text-[13px]`, and
lint fails on an arbitrary `text-[Npx]` or `text-[Nrem]` in both apps, and on
`font-[NNN]` on the web. Text never goes under 11px, except initials in a mark
under 24px.

| Utility | Size / leading | Use |
|---|---|---|
| `text-initial` | 10 / 10px | initials and the "+N" in an avatar or mark under 24px, nothing else |
| `text-micro` | 11 / 16px | group labels and microheaders (uppercase mono), a card's eyebrow and meta, kbd hints, canvas edge labels |
| `text-xs` | 12 / 16px | meta lines, hints, descriptions, mono timestamps |
| `text-row` | 13 / 20px | list rows, card and row titles, sidebar rows, the turn feed |
| `text-sm` | 14 / 20px | body, labels, menu rows, a record's names |
| `text-base` | 16 / 24px | settings and pane titles, rich-text `h3` |
| `text-xl`, `text-2xl` | 20, 24px | the page title past 100 and 50 characters |
| `text-empty-headline` | 26px | an empty state's Fraunces headline |
| `text-title` | 28px | a page title |
| `text-headline` | 32px | a showcase screen's headline (sign-in, setup, wizards) |

The display steps carry no leading of their own; `type-display` sets 1.12.
`font-book` is weight 450, a board card's title, where 500 read as bold.

Title sizes are per surface: the web app in [What the web app
adapts](#what-the-web-app-adapts), the site in [Site tokens and
type](#site-tokens-and-type), the phone in [Phone tokens and
type](#phone-tokens-and-type).

### Shape and depth

- Radius: one scale of five steps. 4px for small inner shapes, rows inside a
  menu and segmented thumbs (`rounded-sm`), 6px for controls (`rounded-md`),
  8px for cards and menus (`rounded-lg`), 12px for panels, dialogs and sheets
  (`rounded-xl`), 16px for the largest floating surfaces (`rounded-2xl`); full
  pills (`rounded-full`) only for badges, chips, and avatars. No radius off the
  scale: an inner corner takes the step below its container. Never a pill
  button or input; a pill reads as a tag, not a control.
- Depth: a card is a step lighter (`bg-card`) than what it sits on, with the
  hairline `border`; a well is a step darker (`bg-surface-2`). The contained
  shadows `shadow-card`, `shadow-elevated`, `shadow-overlay` stay for cards,
  popovers and dialogs. No border where the surface step already separates,
  and no box inside a box: never a panel inside a panel, never a card inside a
  card.
- People without a photo get one flat avatar fill
  (`client-core/avatarFill.ts`, shared by the web and the phone): one of 12
  evenly spaced hues picked by the login, at a fixed `oklch` lightness 0.5 and
  chroma 0.11, with white initials that clear 4.5:1 on every hue, your own
  profile's preview included; under 24px it shows one initial at 10px. Never a
  gradient or a second hue: the one accent is `brand`. A project's mark and
  the phone's tiles use the same fill.
- An avatar stack overlaps each face by 4px (`-space-x-1`), so an initial is
  never cut, and rings every face in a 2px ring of the surface it sits on. Its
  "+N" is a disc the size of the avatars, in the same ring: `avatar-more`, a
  solid `muted-foreground` fill with `card` ink in the mono face.
- One scrollbar in every scroller: a 6px rounded thumb in `scrollbar` (and
  `scrollbar-hover` under the pointer) in a clear 10px track, with no arrow
  buttons. A sideways tab row hides it (`scrollbar-none`) behind its fade.

### Motion

Fast and fluid, never slow. This is the baseline every surface shares; the web
app's [Motion baseline](#motion-baseline) holds the numbers for each primitive,
and the site and the phone reuse them unless their section names a change.

- Duration: 150 to 250ms for anything small, up to 400ms only for the few
  moments that carry a gesture or a page. Exits run about 20% faster than
  entrances. A moment that runs longer is a named lock with its reason.
- Only `transform` (`translate`, `scale`) and `opacity` move; a box that has
  to change size snaps in one layout step and its content does the moving.
- Paired elements (overlay and dialog, drawer and backdrop, filter bar and
  result list) share identical duration and easing, or the pair reads as two
  events.

Curves, the same numbers on every surface:

| Curve | Value | For |
|---|---|---|
| `--ease-out` | `cubic-bezier(0.16, 1, 0.3, 1)` | everything that enters |
| `--ease-standard` | `cubic-bezier(0.25, 0.1, 0.25, 1)` | state changes: hover, colour, a status |
| `--ease-spring` | a bounce-free spring written as a `linear()` curve, paired with 200ms | anything that slides from one place to another |
| `--ease-spring-pop` | the one small-bounce spring (0.2), written as `linear()`, paired with 350ms | a mark that pops in: the checkbox mark, the check of a copy, a save or a picked tile, a finished deploy step |
| `--ease-drawer` | `cubic-bezier(0.32, 0.72, 0, 1)` | the website's menu sheet, 300ms in |

Never `ease-in`, never from `scale(0)`. The web app keeps them in
`web/src/index.css` and, for JavaScript motion, `web/src/lib/motion.ts`; the
site in `website/src/styles/tokens.css`; the phone in `native/src/lib/motion.ts`
(`ease.out`, `ease.standard`).

- Keyboard-instant. Frequency decides: keyboard moves (Enter, Space, arrows)
  and dozens-an-hour actions get no decoration. A page reached with a key, or
  with back and forward, does not replay its entrance; a highlight moved by
  the arrows jumps instead of sliding; an overlay opened or closed from a key
  shows and goes in the same frame.
- Interruptible. Motion runs on transitions, not keyframes, wherever it can be
  reversed, so an overlay reopened mid-close turns back from where it is and a
  sliding highlight plays back from wherever it was. A click never waits on
  motion, and a closing overlay never takes a click.
- Reduced motion is gentler, not none. What tells the reader something
  arrived keeps a 150ms fade instead; nothing travels, scales or loops. A
  movement the act needs stays: a dropped card still glides to its slot, a
  drag still tracks the finger.
- Nothing moves behind a blur. The light field is still: gradients or one
  static image, no filter, no animation. Behind backdrop blur any motion
  re-blurs every panel each frame, which held 50ms idle frames under a 4x CPU
  throttle while the field drifted; nothing may animate behind the panels,
  and there is no ambient motion. The web app's live field on its showcase
  surfaces replaces the frame instead of sitting behind it. A header that text
  scrolls under is opaque, not frosted.
- A motion decision is made by building live variants on the real surface
  with seeded data, recording them at 1x and 0.25x with frame strips, and
  judging them against this baseline. The lock records the pick, the numbers,
  and every rejected variant with why it lost.

### Icons over words

A well-known destination or tool is an icon: GitHub, theme, search, menu. The
product's own places (Docs, Board, Changelog) stay words, because no
icon says what they are. An icon-only control carries an `aria-label` and a
tooltip of the same words. In a list of words, such as a menu, an icon gets
its word beside it: an icon alone would be the one row nobody can read, and a
phone has no tooltip. A filled brand mark sits 2px smaller than the stroked
icons beside it, or it reads heavier. Stroked icons draw at 1.75 on the web
app and the site, set once (`LucideProvider` in `web/src/App.tsx`, one
`.lucide[stroke-width="2"]` rule in `website/src/styles/tokens.css`); an icon
that sets its own `strokeWidth`, like the bold checks at 3, keeps it. The phone
keeps the library's 2: its icons are glyphs of a font built from the library's
own, at that weight.

### Do and don't

Do: float content on raised surfaces over the still field; keep the accent to
action, active nav, selection, own messages, checked controls and progress;
status as a coloured dot or icon next to plain text; mono for technical data;
hairline rings that read on any surface; dense but controlled spacing; check
both modes, which are each designed, not inverted.

Don't: the accent on anything else in the chrome (headings, icons at rest,
borders, chips, badges); a second accent hue; a panel inside a panel, or a
border where a surface step already separates; tint a chip with the accent; a
filled or tinted-background chip for status or for a label (a type is an icon in its
hue beside plain text, `NoFillBadge`); the
serif anywhere but a title or a showcase, landing or empty-state headline;
script type; pill buttons or inputs; heavy shadows for co-planar depth; a
second ambient animation or anything animating layout behind the panels;
backdrop blur on the phone; scroll-triggered reveals or parallax.

### Decision ledger

The decisions every surface inherits. Each surface section records its own.

| Decision | Why |
|---|---|
| One design language for `web/`, `website/` and `native/`, specified here (2026-10-09); the phone keeps its names, meanings and status hues with values, type and structure of its own (2026-12-30, ADR 0613) | A person moving from the site to the app to the phone meets one product; one spec means a decision is made once. The web's look at a phone's width read as a settings app once the phone had sixty screens |
| Glass over a light field, dark first (ADR 0133) | The monochrome console read flat after every page was cleaned up; floating panels over a soft light field give depth and a recognisable look without decorating the content |
| One ember accent, held to action, active nav, selection, own messages, checked controls and progress | Used everywhere an accent stops meaning "here" and fights status colour; held to these roles it is the product's voice |
| Panels opaque, no backdrop blur (2026-11-02); a dialog solid `popover` | At 85% the 20px blur re-sampled the page under every panel on each scroll and drag frame and showed almost nothing; the opaque mix reads the same and keeps body and muted text at least 6:1. Blur stays on the dialog scrim and on sign-in's card over the live field (`panel-frosted`) |
| Disabled text is `muted-foreground`, not half opacity | At 50% opacity a disabled label sat near 3.5:1 on a light tray, where Save for an unchanged form read as missing; muted ink holds 6:1 and the loss of fill and shadow still says it is off |
| Light `muted-foreground` at 0.465 | 0.48 held 5.65:1 on the canvas, under the 6:1 the token promises; 0.465 clears it on every light surface |
| Light mode as its own identity | A soft grey canvas, pastel field and white panels read intentional; an inversion of the dark look did not |
| The current row is `brand` at 12% (16% in dark) with an ink label and the 2px `brand` edge, in every list and palette (2026-10-26) | `accent` is also the hover colour and is set per palette, so the current row was near-invisible in some palettes (light green, deep purple, console, tiesen, zen), a saturated block in others (indigo clean dark, ember, ocean, grove light), white on yellow at 1.7:1 in Brutalism, and brand-on-brand text where a palette tints its accent label. Rejected: a per-palette `accent` fill (the spread above), `brand` label text (low contrast on a brand tint) and a solid `brand` fill (read as a button) |
| Ink on the dark accent, white on the light accent | White on the bright dark-mode ember is 3:1; dark ink holds 6:1 there, and the deeper light-mode ember holds 5:1 with white |
| Status as icon or dot plus text, never a tinted chip | Readable in both themes and keeps status from competing with the accent; tinted fills washed out once several hues appeared together |
| Fraunces for titles over Inter and JetBrains Mono | A serif display face over a neutral sans is contrast, not resemblance: the titles get a voice no other developer tool has while every control, row and number stays in the precise technical pair. Soft and a little wonky (SOFT 50, WONK 1) at 560, because a sharp high-contrast serif read as editorial and a thin one vanished at 21px |
| One radius scale, 4/6/8/12/16px: 6px controls, 8px cards, 12px panels | Soft but precise, and one step apart, so a corner inside a corner stays concentric without one-off values; pills stay badge-only so controls and tags never look alike. Rejected: 7px controls and 9px cards (menu rows and logos drifted onto off-scale 5px and 10px corners) |
| Terminal-window motif, neutral glow | Code, log, and hero surfaces read as consoles |
| Focus as one ink outline, not the ember | The ember is a few degrees from the destructive coral: an autofocused field in the project wizard read as a validation error before anything was typed. Ink at 80% reads as focus on every palette and keeps 3:1 on every surface |
| Overlays on transitions, instant from a key | Keyframes restart when an overlay reopens mid-close; a transition turns back from where it is. Opened tens of times an hour, a menu or dialog driven from the keyboard must not wait on motion |
| One flat low-chroma fill per person without a photo | One of 12 hues per login, at a chroma that reads as a colour at 20px, still tells people apart at a glance where one grey circle for everyone did not. Against the seeded multi-hue gradient (the loudest colour on a chat or board in every palette, and a blue-violet or green one competed with the brand beside it) |
| Brutalism's hairlines at 20% ink, its fields solid (2026-10-28) | Against solid ink on every `border`: every card and every label chip on the board drew a full-black outline, so a board of twenty cards was forty black rectangles and the chips outweighed the titles; the palette keeps its zero radius, its red and its solid field edges, which is where hard ink earns its place |
| Brutalism's one red, labelled in white, in both modes (2026-10-30) | Dark drew black on pure sRGB red: 5.25:1 on paper, but at label size the thin strokes blurred into maroon and the primary read lowest in the sweep. The light red with white holds 4.83:1 and reads clean on the black canvas. Rejected: a lighter, coral red under black (no longer the palette's red) |
| Stroked icons draw at 1.75 (web and site) | Beside 13 to 14px Inter in dense chrome (the sidebar, menus, the ticket rail, toolbars) a 2px stroke carries more weight than the text it labels; 1.75 sits level with it. Rejected: the library's 2 |

## Web app

The web app in `web/` is the language's fullest form: every token, the
opaque panels, palettes, and the pattern layer below. It is built at 768px
first and verified at 768, 1024 and 1440px; phones are served by the phone
app.

### What the web app adapts

Panels. Every page's content lives in a raised, opaque panel that floats 8px
from the canvas edges and from its neighbours; the sidebar sits straight on
the canvas with no surface of its own. Cards inside a panel are a step lighter
with the same hairline ring. The panel is the `panel` utility in `index.css`,
applied once by the layout. A single page gets one panel for its whole content
(`.app-frame` in `Layout.tsx`); a page built from panes marks its root
`data-pane-layout`, which turns the frame off, and gives each pane its own
`panel` with an 8px (`gap-2`) gutter (a tab under a page's own header, Access's
Roles and people, keeps the frame and draws its panes as cards instead); the open record's pane clips its shadow
at its left edge, which otherwise reached past the gutter and drew a strip
down the list's edge. Never a panel inside a panel.

Palettes. Appearance settings (`web/src/lib/themePalettes.ts`) override the
surface and text roles; a palette's `primary` becomes its `brand` (and so the
field's warm glow) unless it names a brand of its own, and its panels follow
its `card`. The default palette is labelled Nexul (id `console`). Brutalism's
zero radius applies to panels too, and its field edge is the same hard ink as
its panel edge; its hairlines (`border`, on cards and chips) are ink at 20%,
while its fields keep the solid ink edge. Every palette's field edge stays at least 1.1:1 against its
card, so a field never vanishes. In every dark palette a card sits at least 0.029
of OKLCH lightness above the panel it is drawn on, the panel taken as it renders
(its `card` mix over the canvas at `--panel-opacity`), so cards read as raised on
the page and never dissolve into it; light palettes keep a white or near-white
card and separate it by the ring and shadow. Every palette holds 4.5:1 for its text
roles, the label on its accent, and a highlighted row's ink on its `accent`
lift, on each surface they sit on, in both modes
(`web/src/lib/themeContrast.test.ts`); the default palette's secondary text
holds 6:1. An instance's imported VS Code theme (ADR 0187, `ee/branding`) is
the one palette that is not in `themePalettes.ts`: the server derives it from
the theme's canvas, text, accent and error colours on the same ladder, moves
any colour that would fail those pairs until it holds, and the web app paints
it in place of a person's own palette in its mode. An instance accent alone
changes only `brand` (and the label on it) on the default palette. An
instance's custom CSS (ADR 0188) sits after all of this with no contrast floor;
it may rely only on the selectors in `ee/branding/guide.go`, so renaming one of
those hooks fails `TestStableSelectors_StayInTheWebSource`.

Touch. A tablet or a phone browser gets the same layout, with what a finger
needs, and it is all keyed to `pointer: coarse`, never to width. Every control
keeps its drawn size but takes a 44px hit area through an invisible `::before`
(the `ui/` controls by their `data-slot`, a hand-built one by `hit-area`; a
`Button` carries `hit-area` too, since a Radix trigger wrapping it with
`asChild` replaces its `data-slot`). A hit area clipped by its parent's
overflow, or crossing a neighbour's, does not count: a link that truncates
truncates a span inside it, a horizontal tab list is drawn 48px tall, rows
stacked without a gap are drawn 48px tall, and neighbours sit far enough apart
that their areas never cross (16px beside a 28px avatar).
A text field can't hold a `::before`, so it is drawn 44px tall instead, a
textarea that grows from one line included; a group that borders a borderless
input is drawn 46px, so its border sits outside the input's 44px.
A control that waits for a hover shows always on touch: at `opacity-0` it still
takes the tap, so a finger on the label beside it removed the label.
A field set under 16px reads at 16px, or iOS zooms the page on focus. There
is no grey tap flash and no double-tap zoom, the page never bounces, and the
shell keeps clear of the notch (`safe-area`). The status bar takes the
canvas colour of the mode and palette (`theme-color`, kept in step by
`applyThemePalette`). A touch screen shows no `title`, so a fact never lives
only in one: it is words on the screen, or a tap opens it in a popover. A
count that stands for hidden items ("+2", "3 of 8 down") is `OverflowCount`
(`web/src/components/OverflowCount.tsx`): a button named by the items that
lists them in a popover on a tap or a click, and lint fails a DOM `title`
or a `TooltipContent` that joins a list, directly or through a variable,
and a hand-written `+{a - b}` outside `OverflowCount`, and a hand-built
`<button>` or `role="button"` drawn under 44px (`size-` or `h-` 3 to 10, at
any breakpoint, written in place or in a constant or helper of the same file)
without an unconditional `hit-area`, a `pointer-coarse:` size of 11 or more
on each axis drawn small, or a `data-slot` from the coarse list
(`touch/small-button-hit-area`). Every UI change is
checked once in a touch context and once in light mode, as the web line of
[AGENTS.md](../AGENTS.md#judgment-the-checks-cant-make) says.

Prose links. The web app's prose links are `brand` text: on the page
panel they hold contrast. The site, whose text sits on the canvas, uses
ink with a `brand` underline instead.

Titles. A page title is Fraunces at 28px, 24px past 50 characters and 20px
past 100 (`pageTitleClassFor`), and holds three lines (`ClampedTitle`): past
them its last line fades out at the end and a muted "Show full title" opens
the rest; editing the title opens it too. A headline takes
`displayTitleClass` and its own size, never under 20px. Fraunces is bundled
as its `full` build, the one that carries the SOFT and WONK axes; Inter and
JetBrains Mono as their `@fontsource-variable` files. A title in a script
Fraunces lacks (Japanese, Arabic) falls back to the system serif for that
script; the 1.12 leading, looser than the 1.08 a Latin serif wants, is what
keeps two lines of Japanese from touching.

Motion, beyond the shared core:

- Panels and the sidebar never move. On a route change only the content
  inside the panels arrives.
- `transition-property` defaults to `none` (base layer), so a bare
  `duration-*` class never turns into `transition: all`; a transition names
  its properties.
- Sidebar collapse: the width swaps in one layout step, never a width
  animation, and since the rail keeps every icon where it was, only the
  labels change. Opening wipes them in from the rail's edge (`revealSidebar`,
  a clip-path over 220ms `--ease-out`); closing snaps. The sidebar starts as
  the icon rail below 1280px, so a list pane and its open record both keep their width.
- The one exception to the still field is the live field of a showcase
  surface (Pattern spec), which replaces the frame instead of sitting behind
  it and runs only on the signed-out home and sign-in.
- Reduced motion: the global block in `index.css` flattens every CSS
  transition and keyframe to its end state; what tells the reader something
  arrived keeps a 150ms fade instead (page and list entrances, chat arrivals,
  the send, the done wash), and nothing travels, scales or loops.

### Canvas (topology)

The canvas is the page: it fills the panel edge to edge as a `surface-2`
field with a faint `muted-foreground` dot pattern, and one bar across its top
is the page's header: the title in Fraunces at 20px, then the counts in
tabular figures (the Services lane's cards, so a gateway is not counted twice,
the failed and stopped ones each after their status dot, hostnames), then the
zoom (−, the percentage, +), Fit, the two lane chevrons (each named by the lane
it pans to and disabled while there is no lane that way, so nothing shifts),
Lock, Arrange in lanes and "+ External" as the outline button, a hairline
divider between the zoom tools, the lane chevrons, and Lock and Arrange, so the
row reads as three groups. The failed and
stopped counts are buttons: each press centres the next service in that state
at a zoom that reads. The bar folds by its own width: under 64rem it keeps
only the failed and stopped counts and Lock and Arrange fold into a "…" menu,
and under 42rem the lane chevrons fold too. There is no floating control strip, no minimap (at the canvas's
size it covered a fifth of the map and showed grey blocks) and no library
attribution.

Every card is a `canvas-card`: the card colour with the panel's hairline ring
and lit top edge, no blur (nodes move on every pan), lifting 2px on hover and
outlined in `ring` when selected. Connection handles show only on hover. A
service card is 288px wide: the name on its own line (wrapping after a
hyphen, never truncated), under it the status as a dot and word with the
strategy in mono at the right, then the machine in mono under a rule. Status
colours only the status: running and healthy are both `success`, as on the stack page, and stopped is `warning`.

Traffic reads left to right in lanes, each kind in its own column under a mono
microheader over its leftmost card: Hostnames, Gateways, Services, then the
nodes Nexul does not run. A gateway card is 360px: a 28px `surface-2` tile
with a shield, its kind in plain words ("Cloudflare tunnel", "Reverse proxy")
over the container's name, the status trailing; one mono row per route,
`→ service:port` with the bracketed `(address:port)` right-aligned in tabular
figures, each row with its own hidden handle on both sides; and a mono footer
of its machine and networks. Hostname pills are derived, never stored or
dragged: each is a `rounded-full` pill (the one on the canvas) left-aligned
in one column whose right edge is one lane gap left of its gateway (the widest
pill sets it), level with the row it enters, so the wire in
is a straight line and the pills read as a column of row labels; a pill grows
to its hostname up to 320px, then wraps after a dot, and its row grows to stay
level. A hostname whose gateway is not on the canvas joins the same column,
level with its service, and its wire carries the port. Services stack in their
network boxes (`foreground` at 3.5% over an opaque `surface-2`, so the dot grid
stops at the box, with a hairline ring and the large radius; the mono
`network · <name>` microheader with the member count at its right, the name
untracked and moving whole to a second line before it breaks after a hyphen or
underscore, and under
it the machine when every member runs on it, which their cards then leave out) in
the order the gateway rows reach them, on one left edge (a member dropped
within 12px of the box's column is drawn on it, and a box within 48px of the
lane's leftmost box is drawn on that edge), so the wires out fan without crossing;
a service on no network takes its place in that order without a box. A drawn
node is a 240px card under an "outside Nexul" microheader, so it never reads
as a deployed service.

Route wires are bare 1.5px bezier curves in `muted-foreground`; a failed or
stopped service colours its whole path back to the hostname (`destructive` or
`warning`): a dot leads the pill, and both wires and the row's arrow take the
hue. Hand-drawn relations are smoothstep lines, one stroke per kind (depends
on dashed with an arrow, connects to dotted, mounts solid), labelled in mono
on a knockout of the field. Hovering a card lights every route it is on, end to
end, and the relations that touch it, and dims everything else to 35% over
150ms.

The canvas opens at a zoom that reads: it fits the widest run of whole lanes
from the left at 0.8 to 1, top-aligned to the lanes in view and zoomed out to
the pane's height down to the same floor, never cutting a lane mid-card. The
header row sits over the highest lane in view, and panning to a lane brings its
top into view. A fade over an edge says the
drawing continues, and on the header row the next lane's name with an arrow
("Services →", "← Hostnames") sits at that edge and pans there. A saved camera is restored
only at the pane width it was saved at. Nothing truncates and nothing
overlaps: an arrangement whose cards, pills or boxes come within 12px of each
other (pills stacked at their rows' pitch excepted) is laid out in lanes
again, and so, once, is a canvas arranged by an older layout.

### Pattern spec

The pattern layer above the tokens: list and table treatment, filter bars,
detail headers, empty and loading states, and the multi-step forms. New
surfaces implement against it rather than inventing a shape per page.

List and row. A row is a `border-b border-border` hairline division, not a
bordered card. Cards are reserved for units that are draggable or clickable as
a whole (the kanban `TicketCard`). Row hover is a
`bg-accent` background lift only, no shadow, no scale; lift and scale are
reserved for draggable cards. The primary field sits left in normal weight;
secondary and meta fields trail right in `muted-foreground`, and in mono with
`tabular-nums` whenever the value is a count, amount, id, or timestamp. Status
renders per the shared Status rule, in a fixed-width column when it leads the
row, so the field after it never shifts between Success and Failure. A page
that needs bulk actions uses a left
checkbox column; no page invents its own selection affordance.

List pane. A page that edits one record beside its siblings (Docs, Memories)
is the app sidebar, a list, and the open record. From 1024px the list is
dragged wider or narrower by a handle on its right border (220 to 560px,
double-click resets to the 360px default, one width shared by every page,
kept in the browser), but never so wide that the open record drops below
32rem. The list heads with its title and a mono count, a ghost `+` icon button, and a
search field led by the search mark, its placeholder "Search" (`ListPaneHeader`; a list nobody creates in or searches, the
Inbox, leaves the last two out). Rows are about 56px with 12px sides and no dividers (a row with nothing to preview takes the one-line 32px row), the row's
own padding and its hover lift separate them: a 13px normal-weight title in
`foreground` over a muted one-line preview, mono meta trailing right. A
title wraps to two lines at most, the full text in its tooltip, and sets its
own direction so an Arabic title reads right to left. A
row whose record already shows its details when open (Docs) is one line at
32px: a 14px state slot under the folder icon holding the doc's one mark (a play waiting or running, then questions closed, then the lock) that is
empty at rest, the title truncated with its full text in the tooltip, then the
mono time the list is sorted by ("14m", "20 Oct"). The
selected row is the current row (`brand` tint, medium-weight ink label, 2px `brand` edge), so it alone is heavy; a hover is
`bg-accent` lift, never a boxed border; both fills round at 6px with 2px between rows so a hovered row never
runs into the current one, and while the row has keyboard focus its edge steps
4px in so the focus ring stays whole. A row the list scrolls to keeps clear of
the bottom fade. A row's actions are its right-click menu,
opened at the pointer while the row holds `bg-accent`, never a `…` button beside
it (Lock, Clone, then Permissions… with a shield between two separators for
whoever may manage the record's access, then Delete in destructive), each item
hidden without its permission and the browser's own menu back when none is left;
Docs adds Pin first, which needs no permission and lifts the doc into a leading
Pinned group kept in the browser, and Move to folder after Lock, a submenu of the
project's folders in tree order, each named by its path ("Clients / Acme"), with the current one checked. A submenu portals out of its
parent menu, which scrolls and would clip it.
Group labels are 11px uppercase mono, their mono count trailing in the rows' meta column so it never reads as part of the label, with no rule under them or after the group. Before a row is picked, the open pane says
so with the compact orbit around the list's own icon (the one its sidebar
link uses), "Select a doc", a muted count of what the list holds ("27 docs
in Atlas Platform"), and, where the command palette finds these records,
its shortcut ("Ctrl K to search"); `ListDetailPlaceholder` is the
reference. A list whose pane makes records (Memories) gives the placeholder
its primary New action, which turns it into the full `EmptyState` (the 26px
Fraunces headline over the count, the action, then the shortcut), and hides
the list's `+` beside it. Docs instead opens on its overview (`DocsOverview`), read from the
set the list shows (live docs, or archived ones while that view is on) and
filtered by the list's search: a page header titled "Docs" in the display face over a muted line of the folder count and the last
edit (mono only as a relative figure, "14m ago"; a date stays in the line's sans), with the pane's one primary `New doc` at its right, the list's `+` hidden beside it, a "Needs attention"
group of the docs a play is writing or waiting on (waiting first, at most
five), and the rest of the newest twenty under Edited today, Edited in the
last 7 days and Edited earlier as its group labels, so their times read as
edits beside the list's creation dates; a search reads "Matching" and its count, the archived view "Archived", each one flat set. Each overview row
is the state slot, the title in 13px medium on the baseline of its mono time,
and one muted line: the folder and either the run's state or "created by" and the creator and
the doc's first line, its blocks apart by " · ", with pasted record ids left
out (`readableSnippet`) and the line held to a 42rem measure. An empty project's overview is the `EmptyState` with
`New doc`; the list then shows its header alone. Docs groups its rows by
folder below Pinned, the default folder first and the rest in creation order, each folder's own folders nested under its row above its docs and stepped in 20px a level, so a chevron sits under its parent's folder icon:
a folder row is a chevron, a muted lucide `Folder` (`FolderOpen` while open),
the folder's own name in 12px medium sans, sentence case, and a muted mono
count of every doc in it and inside it in the rows' time column, and it toggles on
click, collapsed folders kept per browser and project. On hover and focus a
`+` (new doc in that folder, never on the default folder, which the header's
`+` already fills) takes the count's place; where the device can't hover, the
`+` always shows beside the count. A right-click, or a touch held still, opens New doc,
New folder (one inside it), Move to folder (Top level, then every folder outside its own subtree; never on the default
folder), Rename, then Delete (never on the default folder), whose confirm says the folders inside go with it and where
its docs move. A doc row or a folder row (never the default folder) also drags, by mouse or by a touch
held and then moved, onto another folder's row to move there: the held row dims to half, a small card with its icon and name hangs below and right of the
pointer so the row under it stays readable, and a folder row that can take it shows a 1px inset `ring`; a folder never
drops into itself or a folder inside it, and the keyboard's way is Move to folder. Doc rows start their state slot under the folder icon, and an empty folder is
its header alone, its count reading 0. A search shows matching docs inside their folders, hides the
folders with no match in or inside them, and opens collapsed ones while it runs. The header
puts a ghost menu button before them that names the sort and the view ("Created",
"Archived · Edited"), holding Sort by and Show archived, and a ghost
`FolderPlus` (New folder) beside the `+`, for writers only. Below 1024px the
list is the page, so the docs a play holds lead it under "Needs attention". No
folder carries a color. Below 1024px one pane
shows at a time. The list and the open record each scroll inside a panel
that stays still and, while more lies below, fade over their last 40px (`scroll-edge`, driven by their own scroll), with bottom
padding that clears the fade at the end, so content never meets a panel's
rounded edge on one flat line. Once scrolled, the top fades over 24px too,
growing with the first 24px of scroll so the first row at rest is never
washed out. The open record's scroller sits inset by the panel's radius top
and bottom, and the list's at the bottom, so no scrollbar runs under the
rounded corners. Every list scroller keeps a stable scrollbar gutter on both
edges, and so does each band of `ListPaneHeader`, so the `+` and the search
field end on the rows' edge and the current row's tint sits as far from the
panel's left edge as from its right. A meta on the title's line (`metaOnTitleLine`)
sets inline in that line, so a mono count sits on the title's baseline. In a grouped list (Docs, Memories) the group row you
are scrolled into stays pinned at the top on `panel-opaque`, 36px tall, and
the top fade runs under it instead of over it (`sticky-group-head`).
`ListDetailLayout` and `ListPaneRow` in
`web/src/components/listpane/` are the reference.

Plays. The Agent page is not a list pane: a header, then one tab per play type, and the tab's plays as one tree on the page. The header is "Agent" in the display face with, at its right, an outline Limits button (a gauge, the word, and muted tabular "12 of 200 this month", "Loop breaker on" or "No limits", in `warning` once the month's cap is reached; it opens a form dialog with the two limits, each empty for none, and is locked without `workspaces:write`), an outline Computers button (a status dot, the word, and muted "2 of 4 ready", the finished computers ready of all, then a chevron) that opens the Computers dialog, then the primary New ticket play, New doc play, New stack play or New interview play, following the tab. The tabs are line tabs, Ticket plays, Doc plays, Stack plays and Interview plays, each with its mono count and each a path segment (`/agent/ticket`), so a link lands on one; there are no filter tabs. A tab with no plays is the `EmptyState` with its New button. The tree is a hairline-divided list under a muted header row (Play · auto plays, then Runs · 7d, Last run and On); below 1024px only Last run stays beside the switch. A play is a row led by a chevron that turns when it opens: its name at 14px medium over a muted 12px line clamped to two lines, where its button shows ("Button on tickets in In progress", "Button on docs", "On the Interview page", "No button, runs on stack events") and its description, its runs in 7 days (mono, muted at zero), its last run ("Today", "Yesterday", "20 Oct", or a dash) and its enabled switch, which saves at once. Under it, indented a step with an elbow connector, one row per auto play: a chevron, a bolt and the auto play as a sentence at 13px ("When it enters In progress, developer is Sam", a stack's moment keeping its own words, a schedule its schedule in words), in ink while on and muted while off, then a pill for each computer it would run on, its name in mono and its state from `computerReadiness` (a `success` dot when ready, a muted dot and the reason when online but not ready, a hollow ring and "· seen 3h" offline, a `warning-mark` ring and "· seen 15d" unseen for a week), a "One at a time" chip when it waits its turn, then its own switch, named by the sentence. When the person is only known at run time one muted pill says whose computers they are ("The mover's computers", "The developer's computers", "The tester's computers"); a person auto play with nobody picked shows a dashed "Runs as not set" pill and its switch is held off until someone is; a fixed person other than the viewer reads "Sam's computers". An auto play that no computer takes reads "No computer takes it". A muted 28px "+ Add auto play" closes a play's block, its plus under the bolt, shown while the play is open, hovered or holds focus, or has no auto plays; an interview play has neither auto plays nor that row. Rows unfold in place, never in a dialog, a sheet or a page of their own: one row is open at a time, kept in `?open=` so it is linkable, and it takes the current-row recipe (the `brand` tint and its edge, which runs down an open play's whole branch) while its editor sits directly under it, the play's above its auto plays, as one indented `surface-2` panel: fields as label rows (an 8rem muted label column, controls sized to their content up to 20rem, stacked below 36rem) and a footer that sticks to the screen's bottom over a 24px fade, Delete (and History on a play) at the left, Cancel and Save at the right. A play's editor has Name, Button shows in (a ticket play), Description, Instructions, Works in, Projects (a select over the projects its button shows in) and Needs; History opens the versions dialog. An auto play's editor is flat: When, Only if ("No conditions", or a row per condition, then "+ Add a condition · all must match", with a match select once there are several; a nested group an older auto play already has keeps its editor), Runs as (with "Run as me" first among the people), On computers, Priority ("+ Add a priority rule" beside it), Repeat (Any time, or once an hour, day or week per subject), Overlap ("Can overlap" or "One at a time") and Memories. On computers is a select (Any computer, Labelled, Not labelled, Only these, the last only while it runs as a fixed person) beside a multi-value picker of labels, or of computers by name, with "Right now that's" and the same pills under it, the computers the rule leaves out struck through; until Runs as names someone it reads "Set Runs as first". A right-click on a play opens Edit, Clone, History, Permissions… and Delete, as on any row. The old links (`/agent/plays/<id>`, `/agent/computers/<id>`, `/agent/projects/<id>`) redirect to the tab with `?open=` or to the Computers dialog's `?computers=`. `AgentPage`, `PlayTreeRow`, `AutoPlayTreeRow`, `PlayEditor` and `AutoPlayEditor` are the reference.

Inbox. One row per doc or ticket however many notifications it has: the
title, over a meta line saying what happened ("created · 2 updates",
"mentioned you · 2 status changes") with the newest time
trailing the title's line in mono, unread while any of them is; a play run's
row reads its outcome from the title's words and says nothing under it. Rows hover and select like the
list pane's, with no dividers. The header is `ListPaneHeader` without New or
search: the unread count in mono, hidden at zero, Mark all read as a ghost
check-check icon while anything is unread, then an Unread | All segmented
control at the right edge, kept per browser, All by default. Unread lists the
rows still unread and the open one, which stays put after opening marks it
read; with nothing unread it says "Nothing unread". Docs outside their project's
default folder sit under a folder row built from the same `FolderToggle` as
the Docs pane's, its meta the number of docs, expanded until collapsed and
kept per browser; inside it a title drops a leading folder name, and its rows
take no indent. A ticket's play runs join its row. Every other notification
is its own row, and all of them
interleave by newest activity under day microheaders (Today, Yesterday, Last
7 days, Earlier, by calendar day; a group with nothing is left out), pinned
like the list pane's groups. The list keeps the list pane's width from the
start, so picking a row opens the record beside it without moving the list;
until then the open pane holds a `ListDetailPlaceholder` ("Select a
notification"), empty while there is nothing to pick.

Board. One grid. The header carries the project's identity: its 32px mark,
the name in the display face (`pageTitleClassFor`), and a mono 12px meta line
under it — "12 of 55 tickets · 8 people", the tickets on show and the people
on them. On the header's right edge, centred on that block, sits the stage bar
(`BoardStageProgress`): 240 × 8, one rounded segment per stage in its stage
mark's colour, 2px apart, each as wide as its share with a 4px floor; a stage
showing nothing keeps a 4px sliver at 25%, Backlog sits at 50%, Done at full
strength, and the bar is hidden when the board shows no tickets. There is no
legend — the stage row under it names and counts every stage — and no
breadcrumb.

Toolbar. Its own row 12px under the header, never sharing it: a search field,
Filter, the people facepile, Mine to test, Playing, then Create alone at the
right edge; 36px controls, one row from 768. Setting a filter drops a chip row
8px beneath it, Clear all last, so the controls never reflow. Below 900 the
toggles go icon-only with their names in tooltips; below 768 Create is a 36px
icon.

Board width. The header, toolbar and grid share one box —
`min(panel − 32px, max(the tracks at their 280px ceiling, 45.625rem))` —
centred in the panel: the chrome never scrolls with the grid, and it is told
the board's scrollbar width so Create and the last track end on one pixel. The
Board is the one page that does not take `Container`'s measure; its width
comes from its tracks, and a very wide screen leaves panel either side rather
than stretching every card.

The board scrolls on its own, both ways, under the header row. Its stage row
(`BoardStageHeader`) is drawn once and pinned at the top of that scroll: each
stage's mark, its name in 13px semibold, its count across every lane, and its
`+`; the name and count are the stage's drag handle for reordering. Done
starts folded to a "Done 10 ›" control at the end of the stage row (mark,
name, count, chevron) with no well under it in any lane; the control opens it
and takes drops while a card is held, a fold button in its header closes it, and the choice is
kept per browser, because finished work is counted, not read, on a board kept
open all day. Every lane's row and the stage row share one grid template
(`boardGridTemplate`): `minmax(180px, 280px)` for each open stage and 7.5rem
for folded Done, so a stage is one column down the whole board and no card
grows past 280; past the panel's width the board scrolls sideways and never
squeezes a title, the right edge fading only while there is more board, and
below 1024 its right edge fades over 0.75rem, short enough that a cut
column's titles stay readable, and the bottom fades into the panel's edge.
The scrollbar sits in the page's right padding, beside the columns, with its
space always kept, so opening or collapsing a lane never moves a column.
A card dropped on the stage row lands in that stage in its own lane.

A swimlane is a 32px band across every stage column, folded ones included,
pinned under the stage row while its lane scrolls: a chevron, the lane name
in 14px semibold truncating with its full name in a tooltip, and the lane's
run marks (spinner and count, the waiting mark) in muted 12px. Its right end
carries the lane's progress — a 96 × 4 line, `success` over `muted`, then
"4/11 done" in mono 12px tabular on a 200px reservation — held at the board's
visible right edge so it never scrolls away with the last stage, and the
band's sticky offset is the stage row's exact height. Each
stage's well (`well-shade`: ink at 7% in light, black at 45% in dark, a shade
rather than a colour so it reads in every palette; a black panel takes a lighter
well instead) fills each lane's cell, as tall as the lane, with the radius of a
card, so a card dropped anywhere below a cell's last card lands in that cell and
every band sits between rounded wells. An empty cell takes half of it
(`well-shade/50`) — a place to land, not a slab — on the same footprint, so the
columns never move. A cell
mounts its first 10 cards and a "Show 10 more of N" row mounts the next. While
a card is held, an empty cell and the folded Done cell show a card-tall
dashed slot as the place to land.

A card is three rows. An eyebrow in 11px mono leads: the key, then at its end
the run marks, the thread mark and the 16px avatar of whoever acts next, all
centred on the key's cap height. For a viewer who can write the ticket the avatar is a button (a 24px hit area, a `muted-foreground` ring at 40% on hover and while open) that opens the person picker for that role under a microheader naming it, the current person checked; with no one set it is the default face, a `muted-foreground` disc at 20% holding a user glyph in `muted-foreground`. The run timer shows one unit ("45s", "16m",
"2h"); on a narrow card the thread mark gives way first, then the timer, and
the spinner stays. Once the turn ends, work it left running in the harness (a
command, a monitor, a subagent) takes the run marks' place as a muted spinner
and "Waiting 1m", timed from when that work started; muted, not the run's
`warning`, so a card waiting on its own work never reads as a run, and the
spinner holds still under reduced motion. The title takes the
card's full width under it, in 13px (`text-row`) at weight 450 (`font-book`; 500 read as bold at that
size on a dark card), at most three lines. A blocked card adds "Blocked by" and
the key on a line of its own. Last comes the type as its icon (in the colour
the owner set on the type, else a bug in its fuchsia and every other type muted)
and at most two labels, each an 18px pill in its
own hue (the hue at 15% under its 800 ink, 300 in dark, 900 for lime and
amber; 6:1 or better on the card; an owner's own hex at 15% under the hex mixed
65% into `foreground`, ADR 0176), any more as a "+N" that lists them when pressed (`OverflowCount`). Labels
after the first drop out whole; a first label too long for the line truncates,
its full name in its tooltip. The card pads 8px
top and bottom and 10px at the sides, `card` with the card shadow and its
hairline, so the board reads as three surfaces: panel, well, card.

Filter bar. A horizontal row of pill controls directly under the page header:
a search field, then filter pills (`h-9 rounded-md border border-border
bg-card px-3 text-sm`, with a chevron if it opens a popover), an `×`-removable
chip per active filter, and an optional saved-view or sort control trailing
right. The board's bar is 32px controls: a 15rem text filter ("Filter tickets", so
it never reads as a second copy of the sidebar's Search) leads, then the
Filter menu, the developer filter as a stack of three 28px avatars and a "+N"
that lists the rest, and the toggles (Mine to test, Playing), ghost in muted
ink until on; below 1280 Playing is icon-only (named by its tooltip) while
Mine to test keeps its label, and the search field narrows to 160px to hold
them, wrapping inside their group when the board is narrow; the labelled Create button alone holds the right edge. `BoardFilterBar` and `FilterChipRow` in `web/src/components/board/` are
the reference; every list page converges on this shape. A filter popover is a
`bg-popover` panel with a checkable row list (icon, label, checkmark) anchored
below its trigger.

Page header. Every page opens with `PageHeader`: a breadcrumb of the
ancestors (`PageBreadcrumb`, the UI sans at `text-xs`, each ancestor a muted link that turns ink and underlined under the pointer, a crumb that is not a link (a folder) in ink, since a crumb is a name, not an id; every palette keeps the two a 1.5:1 step apart; the
middle crumbs shrink and truncate first so the last stays readable), then the title left-aligned in the display face at 28px
(`pageTitleClassFor`, which steps a long title down to 24 or 20px; never
centered, an editable title takes the same class, and `ClampedTitle` holds
either to three lines), its actions top-aligned on the right,
one muted meta line 8px under the title (status as a dot plus text, counts,
who and when), and a `border-b border-border` hairline closing the header.
A mark that names the record (the board's project mark) goes in the
`leading` slot, centred on the title and meta pair. Breadcrumbs replace back links everywhere; no page renders "← Back to …" or
an arrow icon to leave. A workspace page leads with the workspace crumb
(`useWorkspaceCrumb`), a project page adds the project (`useProjectCrumb`).
A list pane (Docs, Memories, Inbox) keeps its pane title bar instead of a page
header, and the open record beside it takes the page header with crumbs back
to its list and folder (Docs › Runbooks), no workspace crumb. A doc's header
is three lines with no closing hairline (`actionsOn="crumbs"`): the
breadcrumb with the actions on its right, pinned to the top of the record's
scroll on `panel-opaque` so the actions never scroll away, with a 16px fade
under it once scrolled (`sticky-crumbs`, whose fade rests unseen on a doc too
short to scroll, so it never washes the title). A locked doc's mark (the lock and
"Locked", muted mono) leads the actions; Unlock lives in the `…` menu, since a word
and a button side by side read as a stutter. Plays, watch, thread and the `…` menu
sit at the right of the breadcrumb, wrapping under it rather than cutting it or
running past the pane, and the view switch (Doc | Tickets N | Questions) sits at the
right end of the meta line under the title, so the crumbs and actions keep one row; the "On this page" button keeps its place, unseen, off the
doc view, so nothing in the row shifts as the view changes. The `…` menu holds the
doc's actions only, each with its icon (Create ticket from this doc, Report a problem, History,
Permissions…, Lock or Unlock, Move to folder, Archive or Restore), the same size however many
tickets the doc has. The title follows with the pane's full width, and
the meta line (up to three 24px faces, the live dot and its word, live or
offline, then the mono date; a lone green dot read as a second status). Watch is always the open eye with its count, ink while you
watch and muted while you don't. The body sits straight on the page panel
(no fill, ring or shadow, no side margin), 24px under the meta line, in a
42rem reading measure that starts at the title's left edge. Once the doc's
content is 50rem wide (a 35rem body, the 2rem gap and the rail) the table of
contents is a 13rem rail pinned to the right, its top level with the body,
once the body has two headings: one line per entry with the heading in its
tooltip, indented from the doc's top level, and the section in view (the
first before any scroll) in ink with the 2px `brand` edge. Narrower, the
rail is not drawn and an "On this page" icon in the actions opens the same
outline in a popover. A memory's body sits on the panel the same way, under
the same three-line header: the `Memories` crumb and the folder, with Save (shown
only once something has changed) and a `…` menu (Clone to…, then Delete) on its right; the title; and a settings
line in place of the meta line: the folder as a ghost menu (Main or Footer,
each with its one-line meaning), the Always included switch with its word, and
the mono "updated · N versions". The interview and the decisions log show a
14px lock and their state ("Always included", "Not sent every turn") instead
of the switch, with their reason as a visible muted line under it, never only
a tooltip. Above the body, the "When to use" microheader over the rule in a
`surface-2` well with a 2px rule in `foreground` at 25% on its left, square on
that side, growing with the text. Attachments and the newest five versions sit
in the 13rem right rail from a 50rem pane and under the body below it, on the
body's measure; no tabs. A version is one 32px hairline row: the mono `vN`,
who saved it (muted "No author recorded" when no one is), and its mono time
right-aligned, "current" in its place on the newest. In the list a row is the
title with its mono date on the title's first line (`metaOnTitleLine`) over
one preview line, so every row keeps two lines; a memory sent in every turn
(always included, or the interview) leads that line with "Always included" in
ink, and the switch lives on the record only.

Rich text (`.prose-rich` in `index.css`), the doc and ticket bodies alike:
16px at 1.75 (quoted in a chat bubble 14px, in a rail 12px, both at 1.6), headings in Inter 600 at 22, 20 and 16px for `h1` to `h3` (the
28px serif page title stays the top of the hierarchy, and no heading is
smaller than the text it opens), closer to their text than to the paragraph
above (1.9em over, 0.45em under) and balanced, paragraphs `text-wrap: pretty`,
muted list markers. A task item (`- [ ]` and `- [x]` in markdown, stored and
served unchanged) is the checkbox rule at 16px on the item's first line with
no bullet: the `input` hairline unticked, a `brand` fill with a
`brand-foreground` mark ticked, ink focus ring, and the text at full contrast
either way. Only an editable body toggles it; a read-only body and a rendered
reply show the state and ignore the pointer. Tables are ruled data, not boxed
cells: a hairline under each row, a muted 13px header over a stronger rule,
tabular figures. In an editable body a column resizes from its right
edge and a row from its bottom edge: the pointer turns to the resize cursor, a
2px `ring` line marks the column edge as it moves, and a row shows a `ring`
guide line while dragged and takes its height on release, as a spreadsheet
does. On a touch screen the caret's cell carries a grip on each of those two
edges, a 4 by 20px `ring` bar inside a 44px hit area, and a finger drags it the
same way; a swipe anywhere else still scrolls. From the keyboard, Alt Shift
Right and Left widen and narrow the caret's column by 16px, and Alt Shift Down
and Up make its row taller and shorter. A sized column drops the 6rem floor; a
row's height is its minimum. Images take the large radius, a black or white 10% outline
drawn inside, and the card shadow. A code block is a `surface-2` well at
13px in both modes, its language picker the well's header row and its syntax
hues set per mode to hold 4.5:1 on the well; inline code is the same
`surface-2` as a borderless tint at 0.85em, so a line of it still reads as
text, never a row of outlines. The body's last block keeps no
bottom margin and the editor has no minimum height, so a short or empty body
ends where its text does; the gutter `+` shows only while the body has focus. A
blockquote is a 2px rule in `foreground` at 25%.

Page width. `Container` is `max-w-7xl` for lists and grids (Runners,
Automations, Topology) and the records they open (Stack, Deploy, Automation),
so the content's edge holds from a list to its record. Settings (Configuration,
Your settings, Project settings) take `size="page"`: the same box and left edge,
with each child held to `max-w-5xl` from that edge, so the title and the section
nav stay put moving from Access to Configuration; every page pads `py-8` inside its panel. A page taller than its
panel fades over its last 40px at the panel's bottom edge rather than stopping
on a flat line. Pages built
from panes (Docs, Memories, Inbox, Ticket) run the full width with no
Container, one panel per pane; Chat is one conversation panel.

Microheader. The one small uppercase label is `microheaderClass`
(`font-mono text-micro font-medium tracking-[0.12em] uppercase
text-muted-foreground`): facts, group labels, rail sections, column heads.
No other size, weight, or tracking for an uppercase label.

Menu. Every menu, custom on a popover, a dropdown or a right-click, is one anatomy: a
`glass-menu` panel (the panel recipe's ring and lit edge on solid `popover`,
since with no scrim under it the page would read through, and the elevated
shadow) at 8px with 4px padding; rows of at least 32px in `text-sm` with
`px-2 gap-2.5` on a 4px corner, concentric in the panel's 8px, a muted 16px
icon column, the label, then a trailing mono hint (`DropdownMenuShortcut`)
or a check (`menuItemClass` in `web/src/components/MenuItem.tsx`); groups
split by an edge-to-edge hairline (`MenuSeparator`) and headed by a
microheader (`DropdownMenuLabel`). The highlighted row is `bg-accent`, never
an outline. A destructive row is `destructive` text and icon over a
`destructive` 10% hover, after a rule, last. Selects, popovers and hover
cards take the same panel. The sidebar's nav rows keep their own height at
the same `text-sm`.

Dialog. A `glass-popover` panel (solid `popover`, so no page
text reads through it or its fields) at 12px over a
scrim in the canvas colour, not black, at the Appearance slider's opacity
with a 4px blur, so a light page dims to a soft wash instead of grey. Up to
`100dvh - 4rem` tall and 32rem wide by default; it is a header (the 16px
semibold title, a muted line, a 28px ghost close top right, with the 44px touch hit area (`hit-area`) that a header action beside it keeps 8px clear of on touch), a body that
scrolls on its own (`DialogBody`), and a footer: Cancel then the primary
action on the right, on a tray (`surface-2` 60% into `popover`, a hairline
above) that stays in view. A dialog that stacks its fields without a body
scrolls as one with the footer pinned. A form dialog wider than its fields
(New automation's scope rows) takes 36rem rather than truncating them.

No side sheets. Dense content over the page (a run's log, a meeting, a
machine's commands) opens in a dialog, sized to what it holds, never in a panel
pinned to the screen's edge.

Tooltip. A small `glass-menu` label (`text-xs`, `px-2 py-1`, 6px) for an
icon-only control; the first waits 500ms, the next shows at once
(`TooltipProvider` in `App.tsx`).

Toast. The menus' solid surface at 8px, the status hue on the icon only, the action
in `brand`; bottom right, stacked by the library.

Detail page header. The page header above, with the record's mono id chip
and status in the meta line. Only a page with a genuine single-record view gets this header. In-context
inspection that does not warrant leaving a list opens a right-anchored drawer
instead, or a centered dialog when the record is a short form of its own (the
Team's person dialog, its body scrolling between a fixed header and footer); a
page that works as a full detail view is not forced into a drawer.

Calendar. A page of its own, not a list pane: the title and New meeting over
one toolbar row of previous, next and Today as outline buttons, the period's
name, and a Month | Week segmented control at the right, every control 32px;
the header drops its hairline here, and the view fills the rest of the panel.
The month is a hairline grid of seven equal columns, a week to a row; the rows share the panel's
height above a floor that fits a cell's head and its lines, so nothing clips
and a short screen scrolls. A cell holds four lines in a five-week month and
three in a six-week one, a number taken from the week count, never measured, so a 768px-tall panel shows every week.
Its head is the day number in 13px mono (today in a 24px ink disc, never the
accent, and today's whole cell tinted `foreground` at 4%) and, at the
right, what had no line, counted by kind in mono (`+1 due · +3`, the total
alone under 880px), a button that opens that day's week. Days of the
neighbouring months mute their text on the same surface, and the grid ends in 8px
corners. A period with nothing in it says so in the toolbar after its name
("Nothing scheduled", the period named beside it), muted and truncated before the toolbar wraps, so Month | Week stays on its line at 768. Due tickets lead as outlined
boxes (4px, `foreground` at 4%, a hairline ring, the calendar-clock icon and
the title, the key in the tooltip), giving lines to the meetings while they
need them; a meeting is one 20px line, its zero-padded start in mono on a lead
track so every title starts on one edge. Under 880px of grid a meeting's time gives
way to a 6px muted dot (the time in its tooltip) and the box drops its icon.
The week is seven days, each a heading of its number and weekday over its
entries on shared tracks: a 120px lead (the zero-padded range, a `warning` dot
before one that starts inside an earlier meeting, `+1` after one that runs
past midnight; a due ticket's icon and "Due"), the title capped at 40rem with a
due ticket's key after it in mono, and from 1100px of grid the meeting's place
and how many are coming, muted, at the right; an empty day says "Nothing
scheduled". A cancelled meeting is muted, its title struck through, and opens
like any other. A meeting opens in a dialog at 28rem, its address
`?meeting=<id>&slot=<occurrence>` so a notice can link to it: title and time in
the header, facts, the people grouped Coming, Declined and No reply, the notes
held to eight lines behind Show all, and what the viewer can do at the foot
(Cancel meeting, never a bare Cancel beside the dialog's close). The grid stands
while the next period loads, so stepping never swaps it for a spinner. New
meeting and Edit are one form dialog at 36rem.

Ticket page. The page runs the full width beside the sidebar, with no centred
cap, as one full-height panel. Its header spans the panel, so a long title
reads across it, and stays put while the rest scrolls. Its meta line is the
ticket's standing in the board card's marks, the same on every tab: the key in
mono, the status dot and word, whoever acts next as the card picks them (the
tester in a testing-stage column, else the developer) as a 16px avatar and
name, one `⦸ KEY` per blocker still open, one pull request mark per linked PR,
then the presence bar; it is read only, and the rail edits. Under the header a
line tab row holds Ticket and Thread, each tab past the first at its own path
segment, and Notes once the ticket has a note. From a 52rem panel the 21rem
rail (24rem from 68rem, which takes the gutter the body's measure leaves and
gives linked titles room) sits beside the tabs behind a hairline rule that runs down from the
header's rule, so it never floats, on Ticket and Thread alike;
narrower, the rail folds behind a Details row above the tab row, closed by
default, so the body starts under the header. On Ticket and Notes everything
under the header scrolls as one page, the rail and open Details with it, so
the wheel moves the ticket wherever the pointer sits; Thread scrolls its own
stream above the composer, so beside it the rail scrolls on its own, and open
Details takes the height the tabs leave above 10rem. Notes is laid out as Ticket: the
picked note open on the left at the body's measure, headed as its dialog is,
and a Notes rail of rows (file, time, the summary clamped to two lines) with
the picked one on the active edge, in place of the ticket's rail; the newest
opens first. Ticket holds the body, open on the panel with no card and held to
a 68ch measure (a card around it only framed the empty editing space), then
what is going on on the ticket, at the column's full width and each behind a
hairline with its microheader (`TicketWorkSection`): a split goal's
sub-tickets with their runs (ten rows, then "Show N more"; from 42rem a piece's
run sits on its row, narrower under it), the pipeline and the attempts. Each is
there only when it has something to show, the pipeline also when the viewer may
start one. While a gate waits on the viewer the Ticket tab carries the update
dot, so Thread says so too. Then, once the ticket has a thread, its three latest lines behind a hairline: a
`Thread` microheader with an "Open thread" link, and one line each (a 20px
avatar, the name, a mono time, the text muted and truncated; a system line has
no avatar or name; a question or secret request says what it asks). Thread
fills the rest of the column with the composer at its foot. A ticket opened
inside another page (the Inbox split view) fills its detail pane with the same
tabs. The rail is a run of sections, each a mono uppercase microheader with its
one action trailing as a ghost `+`, compact rows, and a muted one-line sentence
when empty ("No bugs reported."), ordered by what decides where the ticket
stands: Properties (Status, Type, then Developer, Tester, Due, Priority, Labels
wrapping inline, Category, Release and the project's own fields), Links (each
group shows five rows and the rest behind a muted "Show N more"; sub-tickets are
one line, "Sub-tickets · 1 of 7 done", their list being under the body), Development, Reviews, Testing, Plays, then
Attachments, Bugs and Trail. Two or more properties without a value fold behind one
row, "8 empty properties" (`PropertyFold`), closed at first; it opens them right
after itself, so Tab goes on into them, and the browser remembers it per person for
every ticket. One emptied while the ticket is open stays in sight, and one filled in
where it stands does not move. Last a muted mono foot line, "created 17 Aug by
<reporter>". A play is one line, its full prompt in the tooltip, ending in its
latest run's state icon and mono time. Plays is stage-bound, so it is
absent, not empty, when no play applies to the ticket's stage, unless an auto play waits there:
a tripped loop breaker comes first, a `warning` octagon-pause over "<play> stopped by its loop breaker" and a muted "<why> · runs you start still go", with its one ghost action, Reset, for the ticket's developer or an `autoplays:write` holder; a queued run is an `info` clock over "<person> · <why it waits>" with its one ghost action, Cancel; its person also reads each of their computers' reasons in the why,
for that person only. What an auto play already did is an event line in the Thread
at its time: a small icon in a circle under the avatar column, the play's name in medium weight, the rest muted, a mono
time, and an outline "Run it" on a didn't-run. Links leads with the Source group
when the ticket has one: a muted file icon and the doc's title as a link. A linked ticket is its
status icon, its mono key and its title, muted and truncated to one line; hovering or focusing it opens a hover
card with the title, two clamped lines of description, and the status, and a
remove `×` shows on the row's hover and focus. `TicketPageBody` is the
reference.

Empty and loading state. `EmptyState` is the orbit mark (the muted icon on a
card-coloured disc, ringed by two thin orbits stroked from `muted-foreground`
to `brand`, a brand dot top right and a muted one bottom left),
then a Fraunces headline at 26px, one plain muted line, and the action. No
border around it: an empty page reads as a first-run screen, not a
placeholder box. The `compact` size (list panes, sub-sections) keeps the same
mark at 56px with a 14px Inter title, because Fraunces never goes under 20px.
The mark is SVG on every surface and still once it has arrived (its entrance
is in the Motion baseline); the live field never runs inside a panel. `NoDataDisplay` passes an `icon` through for the glyph that names the
page. Loading is the same orbit at 16px, the ember dot circling a faint ring
(1.2s a turn, still under reduced motion), plus a label, held back 300ms. It
stays for app boot and content whose shape is unknown; a page whose layout is
known loads in its own shape instead (`LoadingPlaceholder` and `PlaceholderBar`:
`muted` bars at 40% on the real layout's containers, pulsing, still under reduced
motion, held back the same 300ms, the content taking their place without the
hand-off's rise): `TicketSkeleton`, `DocSkeleton`,
`InboxListSkeleton`, `ChatTranscriptSkeleton` and `BoardSkeleton`. A row that
opens one of those pages prefetches it once the pointer rests on it for 150ms or
it takes focus (`useHoverPrefetch`), so most opens show no loader. `EmptyState` is for a whole empty page; an empty list inside
a card is a single `EmptyRow` sentence where the rows would be, `flush` when it
sits in a card body and lines up with the text around it.

Workspace home. A signed-in member with a role opens a workspace on their own
work in the project the sidebar shows, never a pitch: the page header (the
workspace's name, then as facts the project, how many open tickets wait on them
and how many inbox rows are unread, left out at zero), then a column of Your tickets and
Recently edited docs beside a column of Inbox and Plays running from 1024px, stacked below it,
so a workspace with few tickets still fills both columns. Each section is a
microheader with a muted link to the full list (Open board, Open docs, Open inbox) and at
most eight, six, six and five rows: a ticket row is the overview row of Docs with
the status mark in its slot (a status without an icon takes its stage's: dashed for backlog), the key in mono and the status under the title (except backlog, which the dashed mark already says, so eight backlog rows don't repeat it),
in stage order (in progress, review, testing, backlog) and newest first; a doc
row is the Docs page's own recent row (`DocRecentRow`), the live docs the member can open, newest edit first, from
the docs list the web app already loads, and the section shows only to a docs reader; the
inbox rows are the inbox's own `NotificationItem`, unread first, then the latest read, so a quiet inbox still shows what happened; what a section leaves out is a muted link with its count and an arrow ("9 more on the board"); a run is its ticket with a
`status-pulse` `info` dot, or a still `warning-mark` one while it waits for an
answer. "Waits on you" is the board card's person (the tester while testing,
else the developer). Each section loads in its own row shape and says it is
empty in one `EmptyRow` sentence; a workspace with no project shows
`NoProjectsState`, with New project, in their place. `WorkspaceOverview` in
`web/src/components/home/` is the reference.

Error page. The not-found and crash screen (`ErrorScreen`) is the empty state at
the showcase size: the orbit mark around `Unplug` (a crash, `CircleAlert`) with
its entrance, the 32px headline, the console lines in 12px mono with the code
in ink (red beside the ember action read as a second accent), then the actions, set a little above centre. No eyebrow and no
illustration: a drawn scene was a second art style beside the orbit.

Showcase surfaces. The signed-out pages (home, sign in, invitation), the
wizard frames and the error page sit on `ShowcaseSurface`: the light field,
live where a page opts in, the same brand tint top right, card lift between and brand tint bottom left,
drifting slowly through a flow field with a little grain (`ShowcaseField`,
built on the shaders library and coloured from the tokens at runtime, so a
palette retints it). Signed out it fills the screen; signed in it takes the
frame's place as one opaque rounded surface (`data-pane-layout`), so nothing
moves behind a backdrop blur. The live layer repaints every frame for as long
as the page is open (about half a CPU core in a headless measurement, against
under 1% for the still), so it runs only where people land, the signed-out
home and sign-in, opted into with `live`; the invitation, the wizards and the
error page show the still, which every caller gets by default. Home, sign-in
and invitation are at full strength; the wizards and the error page are
`quiet`, at about half, so form text sits on near-plain canvas. The still,
the light field's own three radial gradients under a fine mid-grey grain
(overlay, so the tone stays put; a quiet glow spans about three levels per
channel and banded into rings without it), is the container background: it
shows while the shader compiles, without WebGPU, and as the whole
reduced-motion variant (the shader is never mounted then); the live layer
fades in over 700ms once ready, and pauses with the browser's animation
frames in a hidden tab and offscreen. The sign-in and invitation cards are a
`panel-frosted` at 72%, the app's one frosted panel; over sign-in's live field that is the one place a blur sits
over motion, for a single small card. Headlines on these surfaces
are Fraunces. Never on an everyday screen, never behind a panel.

Signed-out frame. Sign-in, the invitation and first-run setup share one frame
(`SignedOutFrame`): the 20px mark and the instance's host in 12px mono in the
top-left corner, 24px in (32px across from 1024px), and the screen under it in
one 448px column: the card centred for
sign-in and the invitation, and setup's forms straight on the quiet field at
one height on every step, so a step or tab that grows never moves the header. Each opens with the same header
(`SignedOutHeader`): the 32px Fraunces title and one muted line, setup's
`Step N of 3` with three 24px segments (brand for done and current) above the
title. A refusal is one `InlineNotice` (a `destructive` hairline at 40%, the
icon on the title's cap height, a 13px semibold title over a muted line) above
what it concerns, never a centred error well; a field's own error stays under
the field. Every button is 40px and full width, and a stack of provider
buttons pins each mark 16px from the edge so the marks share one x
(`ProviderButton`). An invitation lists each workspace, its project count once
signed in, and a card of its roles, each led by a role mark, with what each
allows, and fits a 900px screen at its worst case without scrolling. A command or an address to paste
elsewhere is a `CommandRow` with its copy button, never inline code in a
sentence.

Stat and summary row. Three or four values in a single row above a list, in
the same `surface-2` well as a stack's live status, split by hairlines,
microheader label above a 20px mono value, color-coded only when the metric is
inherently positive or negative (health counts). Only a page with a fleet or
health rollup worth reading at a glance gets one; a page with nothing to
summarise does not invent one.

Runners. The header's meta line is the fleet's health, each clause led by its mark and set in the UI sans with tabular figures: `● 6 of 11 online`, `● 4 busy` (the one `status-pulse`), `○ 5 offline`, a dashed ring and `1 unused code`, a muted dot and `4 waiting`; a clause whose count is zero is left out. While a job waits, a Waiting for a runner list sits under the header: one 40px row per job on the runner list's tracks: its queue place in mono and the job where a runner's name sits, the kind where its version trails, and where it says what it is doing, why it waits in plain words (`no runner online`, `all runners busy`, `next in line`) on its machine in mono, then how long it has waited and, where the cell is 22rem wide, who started it, wrapping rather than cut; three rows below 44rem and five from there, then Show N more. Then every machine is one list with no column head (a mono version and a state in words name themselves), per machine a band of `well-shade` over `card`, pinned to the top while its rows scroll (a muted server mark where a runner row has its dot, so the dots on the page are runners alone and agree with the header's count, in `warning` while only some runners are connected; a server-off mark on the No machine band; the name in 14px semibold, never cut; the state in muted words, "online", "4 of 6 online · 1 unused code", "offline · seen 3d ago"; a mono facts line with the hostname and the editable stack root; trailing, a chevron that folds the machine to its band and then shows how many rows it hides (a machine whose runners are all offline starts folded), who the machine's rules reach in words as a muted ghost button for whoever manages it, and the `⋯` with Add runner… (left out while the machine has no rows, whose empty row offers it, so the page's primary Add runner is the one button by that name), Import, Commands… for a holder of Run commands, Permissions… and Delete). Commands… opens a dialog titled "Commands on <machine>": the machine's switch, Run commands from Nexul, over one muted line naming `--allow-shell` in mono; while it is on and the picked runner reports its own switch off, a bordered note with a `warning` mark names the command that turns it on there (`sudo nexul shell on <runner>` in mono) in place of Open terminal; while it is on, a command field in mono (behind a runner select in mono when the machine has several) with an outline Run; then the newest ten commands as the computer row's command rows, each naming its runner in mono and who ran it, opening its output in the log dialog over it. Under each band its runners as one-line 40px rows on tracks the whole list shares, stepped in so each name sits under the band's name: the mono name, cut by measured width so the ellipsis touches the last dash segments (10 characters at most), the whole name in a tooltip; what it is doing, set right against the version so a short `idle` and the version read as one group (a pulsing 8px `info` dot before the job in the UI sans cut on whole words, then muted how long it has run and, where the cell is 22rem wide, who started it, a `success` dot and `idle`, or a hollow ring and `offline · seen 6h ago`, worded as the band words it and the only place a runner's last seen shows; the row's one dot always sits beside the word it answers); the version in mono, starting 16px after what it is doing, in a fixed column before the `⋯`, with a muted `↑` and the release it moves to in the tooltip when it is behind; a `⋯` with Remove runner. A code made for the machine and not used yet is a row there too, a dashed hollow dot and `unused code · until 11:47`, Revoke in its `⋯`; runners and codes no machine holds come last, under a No machine band two lines tall like the others. A status phrase is set in one face, its figures tabular; mono is kept for values that stand alone (names, versions, queue places, paths). Every row sets its texts on one baseline and its dots on the text's cap height. `FleetFeed`, `MachineBand` and `FleetRunnerRow` in `web/src/components/runner/` are the
reference.

Wizard frame. Every wizard (Welcome, the project wizard and its import door,
the owner onboarding, DNS setup) is one frame on the quiet showcase surface,
`WizardShell`: a rail column on `surface-2` (13rem, 15rem from a 56rem
container) holding the logo and the way out ("Finish later" where progress
resumes, "Exit" where it does not, "Skip for now" on DNS, none on the owner
onboarding) above the rail, and beside it the step in a `max-w-[40rem]`
column that scrolls on its own, with the action bar pinned under it: a 64px
band with a top hairline whose content sits on the step column's tracks, Back
on its left edge, then a ghost "Skip for now" and the primary ending on its
right edge. A step's footer (`WizardFooter`) portals into that bar, so a long
step never pushes its primary out of view; a submit button there carries
`form={id}`, since the portal takes it out of its form, and a primary that
another flow renders too wraps in `InWizardBar`, which moves it into the bar
only inside a wizard. The rail (`WizardRail`) is the flow's only progress
widget: a microheader naming the flow, the object's name in mono (two lines
at most), and "N of M done" over its top-level steps, where the open step
counts by what its run recorded and Done counts on its own screen. Then one
`WizardRailRow` per step: a 20px node (current: the brand ring with its dot;
done: a `success` check; skipped and later: a dashed ring with a dash; to do:
a hollow ring; locked: a fainter ring) over a connector that runs node edge to
node edge, the label, and under it an 11px mono caps line on every row, `Step
04 · Now` (its ordinal and the word) on the current one, its ordinal (`05`, `5.2` for a sub-step) on one
to do, otherwise the mark's word (Done, Skipped, Later, Locked). A row is a
button only where its flow can open that step: every Welcome and project step,
every unlocked DNS rung, no owner or import step (a later owner step needs the
owner made, a later import stage needs the discovery). A step opens with
`WizardStepHeader`, a Fraunces title at 2rem that asks the step's question
over one muted line. Lists and choices inside a step are a card per row
(`WizardCardList`, `wizardCardClass`, `wizardOptionClass`): `bg-card` at 60%
with a hairline border, the whole card the control, `bg-accent` on hover,
a picked choice ringed in the brand; a list that navigates ends each card in
a chevron, and a level reads as a mono chip. `WizardShell` is the reference.

Setup stepper. A multi-step setup inside the instance setup flow is a vertical rail
of `DnsStep` rungs (hollow dot upcoming, filled dot active, check done), with
content straight on the canvas, never a card inside a card. One rung is open
at a time; a finished rung collapses to a one-line summary with a `Change`
ghost button. Choices are radio rows with hairline dividers
(`EntryPathChoice`); a form shows its two or three real decisions and folds
the rest under an `AdvancedFields` disclosure with defaults; a mono preview
line reads the form back (`app.example.com → http://web:80`). Motion is rail
led: the finished rung's rail draws down (260ms `--ease-out`, `scaleY` from
the top), then the next body rises in (200ms, 4px, with a 180ms delay only
when it follows a drawn rail). `SetupDomainStep` is the reference. The DNS
setup after first run (`/wizard/onboarding/dns`) is a wizard instead: its
rungs (Path, Tunnel once that path is picked, Hostname, Go live) are rail
rows, one rung on screen at a time; a finished rung opens to its summary in a
card, and only the path's Change starts over (`DnsSetupWizard`).

Project wizard. The `/wizard/project/<step>` flow sits in the wizard frame.
The rail's microheader names the door ("New project", "Project setup", "New service", "Attach repository") over
the project's name once there is one, then one row per step (Name, People, Repository, Deploy,
Service, Environment when the scan found keys, Domain, Branches, Finish).
A row shows what the project records for its step (ADR 0143), Deploy reading
Later when setup skipped the service. In the setup door the steps after Deploy are its sub-steps, indented one step, shown only
while Deploy or one of them is open or a service exists, the main connector running past them; the rail
is an `EnterList` with the rise arrival: it cascades in once, and sub-steps that appear when Deploy opens rise 8px over
200ms; rejected were no motion (the rows jumped in under Deploy with nothing saying where they came from) and the pop
arrival (a 0.97 scale is invisible on 14px text and read as a plain fade). The add-a-service and attach doors have no Name,
People or Deploy, and show only what that run passed, never the project's recorded marks. A step is the step header
and its body, which slides 8px in the direction of travel over 180ms; there is no door title, step heading or step
description. Every step ends in the frame's bar: Back (the first step of a door leaves the wizard, every other returns
to the row above it), a ghost "Skip for now" where the step allows it, then the primary, which says what happens
("Continue", "Create & deploy", "Save & deploy", "Expose", "Finish"). A step opened before its groundwork says so in
one muted line with a "Go to <step>" primary; a step that already made something shows it with Continue. People is a
card per role with its checkbox. Repository asks two things in order, each a small heading over its
control: "Deploys from", then "Tests live in" with a segmented "The same repository | A separate one". A repository
either answer already holds is a card (`bg-card`, hairline border, the provider mark in a `surface-2` tile, the name over
one muted line) with an outline Change that opens the search under it and turns into Cancel. In the setup door picking
only names the repository; Continue attaches it and goes to Deploy, and a project with none takes the ghost "No
repository yet". Deploy reads the attached repository itself, on any device, and offers two choice cards:
"Deploy now" over a mono line of the repository, branch and what the scan found, and
"Later". Skipping Service, or a step after it with no service, is Later: the deploy steps are marked skipped and the
wizard goes to Finish, which folds Repository and the deploy steps into one Deploy row while the project has no service
and lists Docs, Board and Invite people under "Where to next" as hairline rows that finish setup on the way out. The URL
step is the whole navigation state. The import door (`/wizard/project/import`) is three stages on the same frame:
Source (the machine and the project the adopted stacks join, Discover off until both are chosen), Adopt (each compose
project, lone container and gateway as a card, ticked by default, "Import N"), Done. The template door
(`/wizard/project/template`), opened by the ghost "Start from a template" on the add door's Repository step, is two stages:
Template (a card per template, ending in a chevron) and Settings (the form over a two-column facts grid, "Create & deploy").

Welcome wizard. `/wizard/welcome?step=<key>` sits in the wizard frame, the
rail a `WELCOME` microheader over "N of M done" and one row per step, each a
button. The step slides 8px over 180ms like the project wizard's and ends in
the frame's bar. A step done before it opened shows what it found in a
`bg-card` row with Continue alone; one done while open settles its live check
and unlocks Continue. Your projects is a card per project that opens its
board, the person's level as a chip and the areas only when they differ. The
finish view rises over 200ms: "N things left for later" (or "You're set up"),
one hairline row per step not done with an Open, then "Go to <workspace>".
The owner onboarding (`/wizard/onboarding/owner`) is the same frame with a
"Get started" rail of Profile, Workspace and Tools that moves only through
its bar.

Stack detail page. An ops view first: the daily jobs (is it healthy, what
runs, what was deployed when, what it prints) get the page's full width, and
configuration sits behind one Settings tab. The header keeps the detail-page
shape (breadcrumb of the workspace and project, title, actions top right),
and its meta line sits under the title row at the page's full width rather than
in the column the actions leave; it says what the stack is, in mono: the slug, the runner, the
strategy with its compose file's name (the whole path in the tooltip), the
repository with its branch (or the network when no repository is attached), and
a run stack's image. Each fact carries the dot before it and shortens on its
own, so a wrap never leaves a dot at a line's end. The actions are the page's
one primary, **Deploy** (`brand`, a rocket), then the per-person Watching
toggle (an outline button with an eye), then the row menu. Deploy opens a
popover with the stack's one way to deploy (a build stack: the ref field and
Build & deploy; a run stack with no repository: the image and Redeploy) and,
under a hairline, the last healthy image with Rollback; a stack with no way to
deploy and nothing to roll back to shows Deploy in its disabled look with the
reason in its tooltip, still reachable by keyboard.

Under the header, line tabs on a hairline (below). Under the tabs on Overview, Deploys and Logs is one live status strip
(`StackLiveHero`; Settings leaves it out, so its forms start under the tabs, and the tab row sits at one height on every tab), a `surface-2`
well with a microheader over each value: Health, Last deploy, Requests and
Hostnames, four equal columns from a 48rem strip and two by two below. Health is "No
issues" behind a `success` dot over one mono line, "3 of 3 up", or one line per problem
behind a dot in its status hue: an open outage is `destructive` ("api down",
or "3 of 8 down", which lists the names when pressed), an error rate over its rule is
`warning` ("5xx 7.2% · last 5 min" in the line's own weight, then the time it
began in muted mono), and a recovery within the hour reads `success` ("5xx
recovered"). When the runner's newest observation of the stack is over an hour
old, a clean Health reads "No recent report" behind a `muted-foreground` dot instead of "No issues", over the count with its age ("3 of 3 up · observed 14d ago"), or under a problem a muted "last observed 17d ago" closes Health. Last deploy is the
newest attempt's `HealthDot` and outcome in deploy words (Succeeded, Failed,
Running or Pending; never "Healthy", which is how a service is doing), a
running one with its elapsed time ("Running · 27m"), over that attempt's own
facts in muted mono on one line (its age and who started it, by name, "Oscar via MCP" when an agent
acted for them, never an account id; a running one only who), then
the image that runs now, always marked "live" so it never reads as the
attempt's: the tag by its last path segment, cut in the middle so the tag stays
whole, the full reference in its tooltip. Requests is the hour's mono total
("70,448 / h") over the 5xx share naming its window ("5xx 1.6% · hour"), "Not
counted" while the error-rate rule is off. Hostnames is the first as a link
with an arrow, cut in the middle so its domain stays whole, then a "+2 more"
that opens every hostname in a popover. The strip names a problem; the card
below it explains it, so no incident list or banner sits between them.

The tabs: Overview, Deploys (with its mono
count), Logs (for whoever holds `stacks:logs`) and Settings, each its own path
(`/stacks/:id`, `/deploys`, `/logs/:service?`, `/settings/:section?`).
Overview is Services, then Runbooks (only while the viewer can open one: one row per doc, a muted file mark, the title over its
first lines clamped to two, the whole row a link with the hover lift), then Requests (a stack with a hostname: the mono totals
for the last hour with the 5xx share behind its hue, per-minute bars straight
on the card over a hairline floor, the 5xx part in the status hue, a quiet minute leaving the
floor bare and a minute nobody counted a dash on the floor, never a bar, so an uncounted stretch never reads as traffic, and the error-rate rule
in the footer). The Services card has no column headers and one line per
service, rows sorted down first, then on their way, healthy, then stopped: the
name, the image by its last segment cut in the middle, how it is reached (the
first public hostname as a link, else `service:port`, then a "+N" that lists the other
addresses when pressed; dropped below a 48rem card, where the strip carries the
hostnames), the status (one still dot in its hue and the word, the same mark for every state, so
running, a steady state with no healthcheck, and healthy are both a `success` dot, never a check or a spinner) in a fixed column, and
a ghost Logs icon at the end. The name's tooltip holds the container name,
every address and how the next deploy treats the service (swapped, or restarted
in place and why). The 14px name sits 1px higher than its box centre so the row's
texts share one baseline. A service's open outage replaces its status and is
one line under the row: a `destructive` icon and "Down since 10:42" in plain
text, then the exit code, "out of memory" and the restart count. The count and the
networks sit in muted mono beside the card's title, not as a sentence under the
rows. A quiet hour draws no bars: the chart holds one muted
sentence over its floor hairline, and the totals line above it is left out.
Deploys is one untitled card (the tab names it) with All / Failed on the
tab row's right, then one hairline row per deploy straight on the card, each one line high: the outcome at row size, muted for a success and in ink otherwise (a
running one with its elapsed time) in a 6.5rem column, what was deployed (the
image by its last segment, or a branch icon with the ref and the short commit
for a build), a neutral `live` chip with a `success` dot on the deploy whose
image runs now, then who and why in their own column in muted mono on every row (the actor by name,
pull request, rule; nothing, not a dash, when there is none), how long a settled deploy took in mono ("1m 12s"), the time
("29 Oct 14:02") with the relative age in its tooltip, and a trailing chevron on a row that opens. The newest 25 show,
the rest behind "Show 11 older". Logs is the Logs view below.

Settings is the settings shell: `SettingsSectionNav` driving a `/:section`
path segment (Environment, Alerts, Exposures, Branch deploys, Danger zone), one
or two `SettingsCard`s per section. Environment shows a masked value as one fixed run of dots until it is focused, so the column never hints at a value's length, and a row's remove shows on hover or focus (always on a coarse pointer). Alerts holds a Crash tickets card (one
switch row), a Crash notices card (a Channel select row, Off first, then a Post as select row of the channel's bots
after System message while a channel is named, both applying on pick) and an Error rate card (one switch row stating the rule, its
recovery in the footer, greyed with the reason when the stack has no hostname
or the instance can't read analytics), and under the switch row the rule's three numbers as small number fields saved from the
footer, whose hint states how it recovers. Last comes a Runbooks card: the Overview's rows, each with a quiet Remove that
arms before it unlinks, an empty line while there are none, and an outline Add runbook in the footer opening the doc
picker of the stack's project. A stack whose rule is off still shows the Requests card, with one line saying nothing
is counted and a link to Alerts, and no footer. The settings nav
is a scrolling top row below 1024px and a side column from it, on every
settings-style page (Your settings, Configuration, Project settings, a stack's Settings);
a nav with two jobs (Your settings' You and Instance settings, Configuration's Workspace and Templates, Project
settings' Project, Board and Delivery) labels each group with a mono microheader in the side column and a hairline
between the groups in the top row, which fades over 48px on each side that has more to scroll to, and a group
with nothing the viewer may open shows no label. Danger zone is set apart the
same way: a hairline above it in the side column, with even space either side,
and before it in the top row. Each label holds its medium-weight width, so the
current item turning medium never moves the others, and focus draws inside
the item, clear of its neighbours. A sideways row (this nav's top
row, a tab row) never draws a scrollbar under its labels (`scrollbar-none`);
its fade says there is more. Environment is one card of mono name and
value rows under Name and Value microheads: the name a borderless mono field that reads as a label until hovered or
focused, the value one quiet `surface-2` field, dots until the eye toggle that heads the value column, hairline rows
straight on the card, its footer stuck to the bottom, with Deploy now in the footer beside Save; someone who can't change
the stack sees the names over dots and nothing to edit. A card's action lives in its footer strip (`footer` prop: Save,
Expose, Add rule), never floating in the body, and a form that is not the
section's main job stays collapsed behind that footer button. Lists inside a
card are hairline rows straight on the card, under the rule that opens its body (`settingsListClass`), never a bordered box
inside the card; permission and access rows (Permission rows, below) and a list whose rows each fold open an editor (Run settings) keep their bordered list.
Nothing nests a card inside a card.
A project's Services card lists each attached repository no service builds
from under a Not deployed microheader, after the services or in place of the
empty line, as project settings rows: the GitHub mark, the mono name and
"Attached, not deployed yet", and an outline Deploy with a rocket. No banner,
no dismiss; the row goes once a service builds from it.

Permission rows. Wherever access is set (a role, an automation's scopes) the
domains sit in one list led by an "Every domain" or "Every area" row on a
`bg-muted/40` strip that sets them all and selects no rung once the rows
differ. Each domain row is the name on the left, muted at None, with the
level as a segmented strip of None, Read, Write, Delete in four fixed 56px
slots, None first, so each level holds one x on every row and a shorter ladder
leaves its last slots empty. Its extra verbs (Run, Clone, Thread) are
checkboxes on a second line under the name, hung on a hairline rail and
disabled until it holds Read (See on plays, whose first rung is named so), so
they never squeeze the name. Every rung below the chosen one takes `brand` at
10% with `foreground` text, so it reads as "this much access", and the chosen
rung is a 1px `brand` hairline, the 10% wash and a `brand` label; a chosen
None is an `input` hairline with ink text, because no access is not a
selection, and an ember None on every row of a fresh list ran the accent down
the whole dialog. One row (`PermissionDomainRow`) serves both lists. The role
editor (Role dialog, below) puts its lists on one tab per catalog area, its
rows straight on the dialog with hairlines (no box). Each tab opens with its
own bulk row, then its yes-or-no permissions as switch rows (the name over a
muted line), which the bulk row never sets. A viewer who can't change a list sees it disabled.
`PermissionLevels` and `PermissionLevelControl` in `web/src/components/access/`
are the reference.

Access grid. The Projects and Public channels tabs of the Access page are one
grid each, rows by roles, and the card fills the panel's height and width: the grid is
the one scroller, both ways, its rows' strips and rules running to the card's
edges (the name column and the last column pad 24px, keeping the names under
the card's title), and it snaps sideways a whole role column at a
time. Its head row is sticky on top and its name column (240px, 200px below
1024px, the name truncating inside it) sticky on the left, casting its edge
(`edge-shade`) once scrolled sideways; the save strip sits under it, always in
view. Every column head, the name column's, each role's and the last column's,
is one style on one baseline: 12px medium sans in `muted-foreground`, top-aligned
(`headText`). A role column is 72px: the name in up to three lines, cut
at a whole word with its ellipsis when longer (`headName`), over its holder
count in mono ("nobody" at none). The last column takes the grid's spare
width, so it starts right after the last role and no empty band runs between
the roles and it: People on Projects, the faces over one name or a count
("3 people"), and Seen by on Public channels, "Everyone" muted or "Everyone
but Client, QA" in ink; both are `OverflowCount` buttons that list the names
or roles on a tap or click. Rows are one 44px line, the project's 24px mark and name.
The whole 72x44 cell is the box: on Projects a tick is a plain `foreground`
check with no fill, and an empty cell is unticked; on Public channels only the
exception is marked, a role the channel is hidden from as an ink eye-off on a
`foreground` 6% tint inset 2px, and a seen cell a quiet `muted-foreground` eye at 60% that inks on
hover, so every cell reads as a control while Seen by and the ink marks name the exceptions. The ticks are ink, not
the accent: a grid of them would put the ember on most of the page, so the
ember rings an unsaved cell's tint (2px, inset) and the footer counts them
("3 changes"); keyboard focus rings the cell's own edge, outside the tint. The
lead row on the muted strip sets a role on every row shown and says how many
have it, in every state ("9/15", "15/15", "0/15"), in muted mono so it never
outweighs the rows' marks; on Public channels how
many see it, after a muted eye while all do and an ink eye-off once one is hidden. The last column is pinned right, never under 176px, casting its edge while
columns lie under it; People's add button shows on the row's hover or focus where the device can hover, always on touch. The bottom of every scroller fades over 24px while rows lie past it.
`AccessGridTable` and `AccessGridCell` in `web/src/components/accessgrid/` are
the reference.

Settings card. A card scans in three levels of type, set once in the shared
components and never per page. The title (`SettingsCard`, the same 16px
semibold as a dialog title) is `foreground`. A setting's label (`SettingsRow`,
and a field's label in a form) is 14px medium, `foreground`. A description or
hint under either (`SettingsHint`: a card's description, a row's, a field's,
a footer strip's line) is 12px at normal weight in `muted-foreground`, set
`text-wrap: pretty` at a 1.5 leading. A page, a stepper's step or a dialog tab
that sits among settings cards takes the same three levels. A label is never
muted and a hint is never medium. The card opens with its title and an
optional description, no rule under them, then the body and the
optional footer strip (`bg-muted/30` behind a hairline), which only a card with something to save or one real action carries. The card's state, or
one quiet action, sits top right beside the title (`aside`: Up to date,
Enabled, Registered). Inside, settings are rows (`SettingsRow` in
`SettingsRows`): the label over its description on the left, the control on
the right once the card is 27rem wide (a settings card at 1024px) and under
the text below that; a rule above the first row and between rows. A list
inside a card is the same: hairline rows straight on the card, about 56px, no
box of their own and no hover lift unless the row is a link. State is a
`SettingsStatus`, a 6px status dot beside plain text with an optional muted
detail 16px after it, set apart by space alone ("Connected" then "by Alice 20d ago", "Active" then "last used 9d ago", "Revoked 8 Oct"),
never a chip; an active account says nothing, only one that can't sign in
(Disabled, muted, for it can come back; Removed in `destructive`). Destructive actions that are not the card's job (Unlink, Delete,
Disconnect, Revoke, Sign out, Remove key) are one quiet control: a ghost button whose word is `muted-foreground` at rest and turns
`destructive` over a `destructive` 10% fill on hover (`destroyActionClass` and `destroyActionLiveClass` in `ConfirmDestroyButton`),
always in view so a finger reaches it with its 44px hit area, kept apart from the primary action, and asking before it acts
(the button arming into a solid Confirm and an X, or a confirmation dialog). An outline at rest made the destructive word
the loudest mark on every row. A row's other repeating action (a template's Edit) stays quiet until the row is pointed at,
and is always shown where nothing hovers.
A row's rules keep the text's edge; only a hover lift reaches 8px past it. A card footer's lone action sits at its right; a card that saves nothing keeps its actions in the header beside its state
(Version, License, Gateways), so one card never splits its calls to action between header and footer. Facts in a settings card (Running, Channel, Newest;
Licensee, Expires) take a muted 12px label over the value (`Fact` with `plain`), never the mono microheader. A card that edits values saves from its footer with
`SettingsSaveBar`: the strip is always there; Save is the primary button,
disabled (the flat disabled look) until something changes, then Discard and
"Unsaved changes" wake and Save fills `brand`; once a save lands Save reads
Saved with a check for 1.4s. Settings that apply the moment they are picked
(Appearance) have no Save and no confirmation: the control
shows the value picked while it saves, and only a failed save says so, in an
error toast. Copying uses
`CopyButton`; a value to copy sits in a mono `surface-2` well with an icon
button (`CopyValue`), at a field's height and type size so it lines up with the inputs beside it. The page header's meta line carries the open section's facts
(`SettingsHeaderMeta`: Nexul theme, Dark; 2 gateways, 3 hostnames), each fact 16px from the next with no dot between
(`HeaderFacts`, in the UI sans on Your settings, Configuration and Project settings alike, only an id such as the prefix in mono), and marks
instance sections Instance-wide. On Your settings, Configuration and a project's settings the open section is the page
title ("Security" or "Labels" under a `Settings` crumb, "Mention chips" under the workspace and
`Configuration`), with a facts line on every section so the header keeps its height, and no card or tab restates it: a
card that only named the section names its job instead (Name and picture,
People, Starting questions, Ticket mentions). A template a workspace can follow or edit marks only an edit: a muted "Edited here" line under its card's
description with a Reset to instance template link beside it, and Clone to… the one action on the card's right;
following the instance template is the default and goes unsaid. The Interview template card lists its questions as the interview
asks them (a mono number, the question, its hint, its options as plain muted text joined by middots after "Any of:" or "One of:"), each
row's Edit, always in view, opening that question's own markdown in place with Remove and Done, an Add question under the list, and a
segmented Questions | Markdown control over it for editing the whole text at once.
A card whose body outgrows the view keeps its footer stuck to the bottom (`stickyFooter`), fading the text
that scrolls under it, only while there is something to save (a change, a save in flight, the moment of Saved); at rest the
footer stays at the card's end, so it never covers the last row's controls. Stuck, it fills with the opaque `card-tray`. Security is one page in the order of the job: Signed-in devices (this
device first with "This device" in ink in the action column, a plain device icon with no tile, the quiet Sign out on each other row, always in view like a token's Revoke, and an outline Sign out everywhere else that turns
`destructive` on hover), Personal access tokens (revoked ones last), then
Connect a device as two rows, Phone app and Desktop app, the QR opening under
its row only once a code is generated, with Cancel and New code in the row's slot and the code centred on the QR. In a
settings list mono is for identifiers only (handles, IPs, token prefixes, hostnames, the pairing code); counts, dates
and the words between names stay in the UI sans. A row's state sits on its second line, never on the title's: a Team
row's setup, a connector's problem; a connected connector says only who connected it and when, muted after its name, with
what it is for on the line under it, wrapping rather than cut. Connectors list the connected
tools first and the rest under a Not connected microheader, with no filter. A Team row is the name over its
handles and one setup mark in muted meta (only its dot takes the tone; the steps left are read aloud and shown in the
person's dialog), then two fixed columns every row shares, so the eye scans down them: the role as plain ink text with a
count for the rest, or the workspace count muted; and presence, Online beside a `success` dot or when they were last seen. Sign-in providers are one
card per provider, stacked; an off provider shows its redirect URI and keeps its form folded behind Set up in the footer,
and an enabled one shows its client ID in the same copy well as the URI. A starting template's row is one 44px line, its state at the row's end (Edited or Added with who and when, else a muted
Default), and the row is the toggle that opens its editor, a muted chevron
at its end turning down while open; single templates that reach workspaces the same way share one group (Workspace
defaults), and the Interview template is named Interview questions so the play of that name reads apart.

Roles and people. The Access page's Roles and people tab is a list pane (List
pane, above) inside the tab, kept in the page's panel like the other Access
tabs so the header and tab row never move between them: the list and the open
role are cards 16px apart (`ListDetailLayout` with `framed`), the bands pinned
in them painting the card's fill, and below 1024px the list card is only as
tall as its rows. Compare roles sits straight on the panel, its matrix the one card. The list holds the roles, the Owner first with a muted crown after its name, every role
in the header's count as in the page header's, each row its name over its
description with the holder count in mono on the title's baseline (left out at
none, and for a viewer the server shows no Team); under them, pinned below the scroller behind
a hairline so they stay in view however many roles there are, two one-line rows at
the list's 32px pitch and on its gutter, Compare roles and People without a role, each led by a muted mark. The Owner's row
reads "Holds everything here" under its name, so every role row is one height. The `+` in the pane's header is New role, and its search field narrows the
roles by name and description. From 1024px the tab opens on the
first role after the Owner, and below it the list is the page; below 1024px
a muted "Roles" link with a chevron leads the open pane's title line back to the list. The
open role is one page, its header on the list header's line and pinned to the
pane's top on a screen at least 1024px wide and 800px tall, on `panel-opaque` (`sticky-crumbs`), so its section links stay in reach; on a smaller one it scrolls with the pane so the holders get the height. Its header is the name (16px semibold, the crown before
the Owner's) with an outline Edit and the role's `…` menu on the same line at
every width (none for the Owner), then the description and, 12px under it, three
stat cells in a row, one per editor section: the section's name in muted 12px with how many of its areas the role reaches in
mono beside it, over "Up to" and the highest level it holds as a word in 14px medium ("In projects 10/12" over "Up to Delete"), so neither the count nor the level reads as every area's, the cell lifting to `accent` on hover and
jumping to its section below the
holders, so what the role allows is a glance away whatever the list's length; a section with no access reads "No access" muted, not a link.
Then People, headed in 14px semibold like "What <role> can do" with its count in mono, a band that pins under the role's header from 1024px (at the pane's top on a screen under 800px tall, where the header scrolls), opaque to its edge, closed by the list's top hairline and fading over 16px from it, so a passing row's rule never doubles it and a resting row's name stays clear, while the holders are in view: the microheader with its count in mono beside it, never joined by
a middle dot, and, for whoever may give the role, outline Add people and Invite by
link (with a link mark, naming the role only in its accessible name, so a long
name never wraps the row) at its right, or a lock and the reason under it when the role holds
more than they do. Past eight holders a find field (with a clear button, its placeholder "Search people", since the role list's search sits beside it) sits on the People line with Add people and Invite by link, so the count changing width never moves it, filling the room between the count (sized for its widest reading, "33 of 33") and the actions, never under 11rem; below a 40rem band the field takes its own line under the heading while the actions stay on the heading's, Invite by link showing its link mark alone there when the field shares the band (its name in its label), the count reading "2 of 33" while it narrows and each match underlined in the name or handle (`MatchText`), matches starting a word listed first, a search with no match (which drops the count) a
hairline row of its own, and the list stops at its first eight with a "Show all 33" line under them, so what the role
allows stays in reach, and a "Show fewer" right after the count in the band folds them back, the two sharing a slot sized for their widest reading so neither opening nor searching moves the field; a search shows
every match. Holders run in name order. Each holder
is a hairline row, at least 56px, the whole row opening the person's account dialog (the one Settings → Team opens), lifting to `accent` on hover in a fill
inset 4px from its hairlines and 8px past its content, rounded at 6px, the 28px avatar and the name in 14px medium
over a muted line led by their handle in mono, so like names tell apart, its parts 16px apart, then only what says something: Online as a status mark,
when they were last seen in plain words (a grey dot would say nothing), Disabled
or Removed with the name muted too and the avatar greyed, and their
other roles as chips that overhang the line instead of growing it, their text
on the line's baseline, as many chips as the line holds, measured (up to three, each at most 14rem, 18rem from 1280px, with the rest of its name in its tooltip), and the rest
as a mono "+N" 4px after the last of them that lists the rest when pressed; Its
`…` (shown on hover or focus where the device can hover, always on touch, as the settings lists do) holds Take <role>, View as <first name> and, in destructive, Remove from
<workspace>, which asks first. An Owner's row has no menu. Add people is a
popover of the people the viewer's Team shows, split under "In <workspace>" and
"Not in <workspace> yet" microheaders, with a search field on top and the list
fading where it scrolls; it stays open so several can be added in a row, each one saving at once and saying so in
a toast. A link made here shows once above the holders. A count of zero is never shown
beside a heading whose line already says nobody holds the role. The open links giving
the role list under them as Invited, on the holders' grid: a link mark on a
`surface-2` disc in the avatar's slot, rows that open nothing and so never lift, when it expires as its title ("Expires in 7
days", what tells two links apart), over who made it and the other roles it
gives as chips, and a `…` holding Revoke link, which asks first; the links step aside while a search runs. What it allows follows under its own heading, "What <role> can do", set 16px
further down than the gaps above it and 12px over its first section: one microheader per
editor section, in the editor's order, with how many of its areas the role
reaches in mono ("10/12"); a section it doesn't reach is that microheader with
"No access" and a "Show 11 areas" toggle beside it, nothing more, 8px over the next section rather than a section's full gap. Its areas run as rows with a hairline above each, in two columns (a lone area keeps the first) that flow on their
own once the pane is 36rem wide, every row one line so the two columns' rows meet: the name on the left with the extra verbs held
muted after it on its line, cut before the name is, and the level as its word alone in a fixed 80px slot on the right,
on the name's baseline (the matrix keeps its glyph; a word reads faster beside one area); a yes-or-no
permission reads Yes, or a muted No. The areas a role has no
access to fold under one ghost line ("Show 2 with no access"), which opens them
in place, instantly. People without a role is the same page with only the holders, each with an
outline Give a role that opens the roles the viewer may give in a popover that
keeps to the room it has, scrolls with a fade and leads with a find field, each
role named with its description muted beside its name on one line (whole in its tooltip) over the role's reach in three columns named once at the top of the list in muted 11px sans, quieter than the section heads (Instance, Workspace, In projects; each cell the header's count, "up to" and top level as a word, or No access, so a section reads down the list; `RoleReach` and `RoleReachHead`), each row as tall as its content. Compare roles
leaves the Owner out (it holds everything), takes the list pane's place too, full width with the "Roles" link back at every
width, and holds the role matrix (below). `RolesAndPeopleSection` and
`RoleDetail` in `web/src/components/role/` are the reference.

Role matrix. Compare roles, on the Access page's Roles and people tab, compares the roles ticked in its Roles shown menu,
read-only, in the access grid's frame. That menu sits in the matrix head on the Area line, at its right: a ghost trigger
in muted 12px that says how many it shows ("All roles", "2 of 7 roles", so a narrowed matrix never reads as every role),
opening one tick per role in the editor's order, every one on until unticked. It stays open so several change in one
visit, the last role ticked can't be unticked and says "Last one shown" beside its name, and the choice is kept per
browser, never on the server; a ticked role's column comes back in the editor's order, and the "+5" control and the end
fade count only the columns shown. The matrix itself: one column per role, the columns sharing the
width the area column leaves in equal shares, never under 96px (no filler) and ending in a 48px fade while more
lie to the right (the heads fade under it like the cells; Compare roles leaves the Owner out, the Settings matrix keeps it), and a "+5" control, a 28px hairline button in `foreground` ink, at the top of that fade while columns are hidden that scrolls
them into view, clear of the counts and menus; the Owner first where it is shown
with a crown, each head the name (cut like the grids' heads, three 13-character
lines) over the holder count in mono (listing them when pressed; a muted dash, named Nobody, at none) with the role's `…` menu right beside it, shown on hover or focus where the device can hover (Edit, Duplicate, Clone to workspace, Delete; the Owner's
has none); one row per area, its name wrapping to two lines before it cuts (three below 1024px, where the area column narrows to 176px), under a muted band for each of the editor's
sections, Instance, Workspace and In projects, the rows no compared role holds folded under a "Show 7 held by no role" toggle on the band, so what tells the roles apart leads. A cell is the level as a
`LevelGlyph`, three slots on every row, Read, Write and Delete from the left, so one level draws one way on every row: held slots filled, a level it could still hold an
outline, a level the area lacks a tick on the baseline, and its word; a cell the role has no access in
is a muted dash (named None), so the grants stand out, with a mono "+1" on the word's
baseline for the extra verbs held (listing them when pressed); a yes-or-no permission reads as a check or a muted dash (named No). Deleting a role
someone holds asks first, naming how many people lose it. `RoleMatrix` and
`RoleMatrixHead` in `web/src/components/settings/` are the reference.

People in this project. A project's Settings → Access card, a section only
whoever manages its access sees: a Roles microheader over the roles it lets
in, People over the people with a rule of their own, then Kept out over the
people a rule keeps out, each a hairline list straight on the card. A row is
the 24px target mark (a role a muted people icon on a `surface-2` tile with
the hairline ring, a person their avatar) and the name in 14px medium over a
muted line (who holds a role, what a person holds, the rules here); the whole
row opens the permissions panel on that target, and its `⋯` holds Open and
Remove (Let back in on someone kept out), which asks first. The footer's "Add
a role or person" lists one, which lets it in, and opens nothing.
`ProjectPeopleSection` in `web/src/components/settings/` is the reference; the
panel's target column uses the same marks.

Project settings lists. Statuses, Categories, Ticket types, Labels,
Repositories and Services are one row (`SettingsListRow`), a hairline apart
straight on the card, at least 44px: a 16px leading slot, the name in 14px
medium with its muted meta on the same line (a template state, a machine, a
repository's role; the meta gives way before the name), a right-aligned mono
count that says what it counts ("8 tickets", "No tickets", from the project's
grouped ticket counts), and the `⋯`, shown on hover or keyboard focus where the
device can hover, taking the count's place so the row keeps no empty column at its end, and always where it can't. The
row's text and its hairlines share the card's content edge; it lifts on hover inside its hairlines, the lift reaching
8px past them on each side. A control a row keeps in view (a repository's Issues switch, labelled "Issues" and leaving its state to the switch) ends
the row on that edge. A repository's role is a neutral chip (the label chip's pill, no dot) with its service count after
it in the meta, so the count column stays free for the switch. A service row names where it runs ("on" the machine,
"from" the repository, each id in mono) and ends in a
chevron, the whole row opening its stack. Repositories and Services carry their Add in the card head, not a footer. A
sortable row (statuses, categories) shows a quiet grip in the card's gutter at rest, so the drag its description offers
is visible before the pointer finds it.
The leading slot is a colour's dot, or a hollow ring with "No color"
beside the name when none is set (never the hue the board falls back to); a status's icon or its stage's
dot; the GitHub mark on a repository; a service's strategy icon. A ticket
type's dot and a label's pill are the colour button itself; a label has no
`⋯`, its colour being its one action. A status or type that still holds
tickets keeps Delete in its menu, disabled, with the reason under it ("Used
by 8 tickets"). A meta keeps its width up to half the line; a long name
truncates first. Statuses group under the five stages, each a mono microheader with
its `+` in the rows' `⋯` column, and drag (or move from the menu) only within their stage, as categories drag within their list. The section nav groups them under Project
(General, Access), Board (Statuses, Categories, Ticket types, Labels) and
Delivery (Repositories, Services), then Danger zone.

Danger zone. Every danger zone (Configuration, project, stack, automation)
is one `DangerZone` card (`danger`, the warning icon) holding `DangerAction`
rows: the action's name in 14px medium, what it does and what is lost in one
muted sentence, what goes with it or blocks it under that (released
hostnames, "Still holds 55 tickets · 3 repos · 6 services"), and an outline
button in the destructive hue on the right from a 24rem card. The solid red
button is the confirm dialog's, whose confirm names the object ("Delete
stack"). A danger zone with nothing in it says so in one `EmptyRow`. A
page already titled Danger zone names its card for what it acts on (This
workspace). An action that can't be taken here keeps its row, the button off
and the reason as its sentence; a section whose only action the viewer's role
hides is left out of the nav.

Appearance. Mode and Theme are radio groups of tiles, each a miniature of the
app (`ThemeMiniature`: canvas, sidebar with its brand marker, a panel with a
title, two text lines, a brand button and an outline one) drawn from the
palette's own roles in the mode being shown (`themePreviewColors`); System is
light with the dark miniature clipped across its right side. Mode and Theme share one column grid, three across and four
from a 32rem card body, Mode filling three of its columns, so a mode tile is the size of a theme tile and the two read as
one picker. The picked tile gets a 2px `brand` ring and its name in ink at weight 500, one mark rather than a ring and a
badge; arrow keys move the pick.
"Dim behind dialogs" is a row with a miniature of a dialog over the scrim at
the slider's strength.

Person dialog. The Team's person dialog holds one browser-style tab per
workspace the person is in: a row of tabs on a hairline that scrolls
sideways, the selected tab bordered on three sides and joined to the panel
below, and no close button on a tab. A tab's panel is that workspace's roles
as chips, read-only, a muted line saying what follows from them, "Change on
Access" (a link to that workspace's Roles and people tab, for whoever manages
its members) and View as. The footer is the account actions (Disable, Remove
account), which apply at once, and Close. `TeamPersonDialog` and
`TeamWorkspaceTabs` in `web/src/components/team/` are the reference.

Roles checklist. Wherever several roles are picked at once (each workspace of
an invitation) every role shows at once, never a dropdown, straight on the
surface: the microheader and a mono "2 of 5" trailing, one muted line ("Everything
these roles allow, combined."), a find field past eight roles, then one hairline row per role you may give, at
least 44px, the whole row the checkbox's label, the name in 14px medium over the
role's description in muted 12px across the row's full width, two lines at most (whole in its tooltip), then the role's reach in the same three columns, named once under the muted line and pinned at the top of the dialog's scroll (`RoleReach`, `RoleReachHead`), the box on the name's line however tall the row grows. Under a "Can't
give" microheader sit the Owner role and the roles holding more than you hold:
disabled boxes that keep the person's tick, muted names, and a lock with the
reason. With nothing ticked a `warning` triangle and one muted line settle in
(`settle-in`): a warning for a member, "Pick at least one role" on an
invitation, whose Create link waits for one. A role is shown elsewhere as a
chip: a neutral `rounded-full` hairline pill at 20px with no fill, so its muted text holds 4.5:1 in every palette, 11px
medium in `muted-foreground` so it sits under the name, never tinted; three then a mono `+N` that lists the rest when pressed, and
a dashed muted "No roles". `RolesChecklist` and `RoleChipRow` in
`web/src/components/role/` are the reference.

Role dialog. New role and a role's Edit open one dialog, 40rem wide and
`min(52rem, 100dvh - 4rem)` tall at every width: a header with the title and,
on an edit, the holders as overlapping 20px avatars beside the first line of a
muted note of who a save reaches; the Name (and on a new role a 12rem Start from beside it from a
32rem band, under it below that); then one browser-style tab per catalog area,
Instance, Workspace and In projects, each with a mono "3/12" of the areas and
switches it allows and the person dialog's `foreground` dot while it holds changes; then
the open tab's list, the only part that scrolls; and a footer whose muted note
reads "No changes yet", "Name it to create it" or how many changes it holds ("3 changes": each area whose level moved, each extra or switch
flipped, each welcome step, the name, the description), with Cancel and Save
or Create role. It opens on Instance, the first tab, and
focuses no field. Leaving with changes asks "Discard changes?".
`RoleEditorDialog` and `RoleSectionTabs` in `web/src/components/settings/`
are the reference.

Chat stream. The messages run in one centred column up to 48rem wide, the
composer under it at the same width, so your bubble on the right never sits a
panel away from the line it answers. The column has two edges: its own left
edge holds the header's icon (a conversation with one other person: their 24px avatar) and name, the avatars, the day divider's rules
and the composer's frame, and the body indent (avatar and gap) holds what a
message carries, its name line, text and a bot's report. From a 50rem stream
the scroller keeps a scrollbar gutter on both sides, so the column centres on
the header and composer; narrower it draws no scrollbar, so the column spans
their width. The stream fades out over 16px under the header and 12px over the
composer, never cut on a flat line. The
conversation header is 48px, its hairline running the panel's width (in a wide
voice call its name sits over the stage instead, see Voice call): the icon
(a private channel's lock) and name, then on the right a private channel's
members as three 20px avatars and a mono count, and the channel settings gear
for whoever has settings there, both opening the dialog the sidebar row's menu
opens. While the sidebar is the icon rail, the name is a switcher: a chevron and the
unread count of every other listed conversation as a dot and "3 elsewhere", opening a 20rem popover of the
sidebar's own conversation sections. Your own messages are the one bubble
(`brand-tint` under ink), the mono clock time (and "edited") left of it on its
last line, a grouped one's only on hover or focus; everyone else's text runs plain under a 32px avatar and a header
of the name in 13px semibold and the mono clock time (the full time on hover),
2px over the text and held to 72ch, so a long thread reads as a transcript instead of a stack of
boxes. A message is markdown at the stream's 14px: headings in
Inter 600 at 18, 16 and 14px, blocks 8px apart, lists indented 20px, a quote
behind a 2px `input` rule at full ink, a
table as hairline rows that scrolls in its own box, and links underlined in ink;
mail and the server's notices stay as typed. `MessageBlocks` and `MessageInlines` are the reference. A new author starts 12px under the last message; a run of one person's messages drops the avatar and header after the
first and keeps 6px between messages, each grouped one with its mono clock time beside it. Once a run's header has scrolled above the stream's top edge, a pill pinned there over the body indent names it, the sender in semibold `foreground` and the day muted ("Deploy Notifier · Thu 8 Oct", `bg-card`, `shadow-card`, a ring), until a row with its own header reaches the edge. A row's actions pill
sits at the row's top-right, beside the header line and clear of the 72ch text;
your own bubble keeps it on the bubble's corner. The pill and a grouped message's time show on the row's hover or focus; on a touch screen a tap on the message shows them, and the pill's 24px buttons sit 20px apart, the pill flush with the bubble's edge, so their 44px hit areas never overlap or leave the stream. The pill also carries Create ticket, or Open ticket once the message has one, and that ticket shows under the message as a bordered `text-xs` link with its mono key. Each day opens with a divider: the
microheader label ("Today", "Yesterday", "Mon 21 Sep", the year only when it
is not this one) between two hairlines. The composer is one framed field
(`bg-card`, `rounded-lg`, the `input` ring turning to the focus ring) holding
attach, the text and emoji. A history short enough to be all loaded
opens with the conversation's start at the stream's foot: the person's 48px
avatar or the kind's icon on a 48px tile, the name, and "This is the start of
your conversation with Sam." muted, so a short conversation sits above the
composer. `MessageList`, `ConversationHeader`, `ConversationStart` and `ChatComposer` are the
reference.

Scheduled messages. The composer's last icon is a muted ghost clock (Schedule
message) that opens the Schedule message dialog on what is typed: the message,
Day and Time in the browser's zone, Repeats, then Schedule; once saved the
field empties as a send does. Only its author sees one until it posts. While you have any
in a conversation, one 28px muted ghost line sits above the composer at its
left edge, a clock and "2 scheduled messages", opening a popover list up to
26rem wide and 320px tall, soonest first, hairline-divided. A row is the send
time in muted 12px (`Today at 09:00`, then `· Daily` for a repeat) over the
text in 14px, three lines at most, and on the right three 28px ghost icon
buttons, Edit, Send now and Cancel, each named by its tooltip. On a touch
screen the three sit 16px apart so their 44px hit areas never overlap. Edit
opens the same dialog with Save. Send now and Cancel both end the wait, so both
ask first: "Post it now?" with Post now and Keep it scheduled (not red; a
repeat keeps its next time), and "Cancel this scheduled message?" with Cancel
message in red and Keep it. `ComposerScheduleButton`, `ScheduledMessagesBar`
and `ScheduledMessageRow` are the reference.

Voice call. A voice channel is a chat stream with the call at its head.
Before joining, one lobby row sits above the messages in the stream's column:
a `surface-2` well at `rounded-lg`, 64px, holding a stack of up to five 28px
avatars (then a mono `+N`; whoever is speaking wears the call's 2px `success` ring, 150ms, read by a hidden
listener that is not presence, ADR 0175), the first names in medium ("Lena, Sam and Bob",
"Lena, Sam and 6 others") over the count ("3 in the call", the number in
mono), and Join at the right, a 32px mic toggle just left of it (a slashed mic in
`destructive` when you join muted, remembered across reloads); an empty room leads with a dashed 28px ghost
avatar and reads "Nobody's here" with Start call, and Switch call keeps the
count and names the call you are in. Every other state takes the same slot,
height and button place, its one action a primary button and a dismiss beside
it: left after five minutes alone, connecting, voice not set up (an unplugged
mark, not a gear; a link for whoever can fix it, who to ask for everyone else)
and couldn't connect (an ink title beside a `destructive` alert mark, the
library's own error demoted to a mono second line); so does the empty slot
shown while the voice code loads. In a call the
stage is a `surface-2` well under the header, `clamp(260px, 46vh, 460px)` tall
over the stream, and from a 1000px thread (the `thread` container query) the
full height beside it, the stream then a 380px column behind a hairline and
the header's name over the stage, not the stream. The tiles are 16:9 cells as
large as the well allows: the column count gives a camera the largest 16:9
picture with every cell at least 160 by 100, and the grid centres in the well (`lib/stageGrid.ts`), one or two people sit in 16:9
tiles up to 480px wide, tiles sit 12px apart so two speaking rings never
touch, a last row that is not full centres, and the people who don't fit go
behind a `+N` tile opening the list of everyone. A tile is
`card` with the hairline: an avatar with the name under it in muted 12px and a
`destructive` slashed mic after the name when muted, or a camera on
`media` with the name in a chip over it; a weak connection adds a small
signal-low mark after the name (and in the call list), `muted-foreground` when
poor and `destructive` once lost, nothing while it is good. Speaking is a 2px `success` ring
outside the tile, 2px off it on the well, so it reads the same over a camera; an avatar in a list or under a
shared screen takes the same ring.
The grid has a second view, speaker: one 16:9 tile for whoever is speaking
(the last to speak while it is quiet, a camera or the first person before
anyone has), as large as the well allows, with everyone else as the 24px
avatar strip under it and its `+N` list; the large tile changes hands at most
once every 2 seconds, so a short noise never moves the view. The choice
outlives a reload. A shared screen takes the stage in either view, on `media`, whole (`object-fit: contain`),
with its full screen button always shown on a dark chip, across the stage's
full width; under it, whose screen it is and everyone in the call as 24px
avatars, their mute marks muted, since nine red marks would drown the one
that matters. Your own shared screen is not played back to you (you see it,
and a mirror of it loops): its place says so, with Stop sharing. The
controls are icon buttons centred under a hairline, with the view switch (a
grid or a speaker mark naming the view it goes to, pressed in ink while the
speaker view is on) and Hide call at its right end: a muted microphone is the
one state in colour (`destructive` at 12% with the slashed mic in
`destructive`), a camera or share that is on reads as pressed in ink
(`foreground` at 10% under a 25% border), never the ember, which beside the
reds reads as a third alarm, and Leave is a solid `destructive` button past a
short divider, each with a tooltip; how long you have been in the call
(`m:ss`, `h:mm:ss` past an hour) sits at the bar's left end in 12px mono
tabular `muted-foreground`, the buttons staying centred. Your own tile and row add "(you)"; while a
screen is shared, the stacked stage grows to `clamp(320px, 66vh, 640px)`, and
when people overflow, whoever starts talking swaps in from behind the `+N`
without moving the others.
Hide call folds the stage into one row in the lobby row's slot, look and
edges: the avatar stack of who is in the call, "3 in the call" (the number in
mono), the microphone, camera, share and Leave buttons, and Show call, with the
chat back at the thread's full width; the fold lasts until you leave the call.
`VoiceCallSection`, `ConnectedCall` and `components/voice/` are the reference.

Agent turn. Each turn of the Agent in a thread, a trail, a hand-off or a
setup transcript is a fold with no box. Its header is one line led by a 16px
outcome mark: a muted spinner while it runs, a muted check once done, a muted
dashed circle when a call never came back, and a `destructive` warning when a
step failed, the one mark with a hue. While the turn runs the header has no
mark and reads "Working for 12s", muted; once over, "Worked for 14s" in medium
ink and what it did ("· explored 2 files, 1 search, ran 3 commands, used Nexul
2 times", MCP calls counted by server) muted, then the chevron. It is open
while it runs, folded once over, and opens at any time, a running turn beside
it included. Opened, under a hairline, it is a feed: what the Agent said
between steps as prose, each thought it summarised as a 13px muted italic
line led by a brain (never prose, so a thought never reads as something it
said), and the tools it ran between two of them folded to one 13px muted line each, led by the icon of their one kind of step (a wrench
when mixed, the `destructive` warning when one failed), "Used Nexul 5 times,
ran 2 commands" and a chevron. The run in flight is the feed's last line: a
spinning loader and the step in plain words ("Running bun run lint",
"Reading BoardOrder.ts", "Thinking" between steps) under the `shimmer-text`
sweep. A run line opens to its steps; a run of one kind of step opens straight
to its names, since the line already says how many. A finished turn the Agent
said nothing in skips the feed and lists its steps at once.
The steps hang off a hairline rule, every step
one 13px row of the same weight: a muted 14px icon (a file search, a file pen,
a terminal, a plug for an MCP tool, a wrench for any other) in the column the
header's words start at, the verb muted and the name in mono. Neighbouring
reads and searches list under one count ("Explored 2 files, 1 search") with
the file names and quoted patterns side by side, neighbouring edits the same
way ("Edited 2 files"), and neighbouring commands under "Ran 3 commands" one to
a line; a lone command is one row ("Ran bun run lint"), like any other tool
("Called Github · create_pull_request"). A command drops its leading `cd` into
the run's own directory, and a `cd` below it reads relative ("cd web && bun
run test"); the run's directory is the absolute one most of the turn's
commands start in (`runDirectory` in `client-core/agentSteps.ts`). What the
Agent said between steps is plain text at the rule's edge. A name, a command
or a tool row opens its time, arguments and result. A failed step adds a
`destructive` circled cross and the word "failed"; the step in flight spins a
muted loader. A transcript's scroll-to-end button sits in its scroller's
bottom-right corner (`TranscriptScrollButton`), never across the column.
`TrailTurnGroup`, `TurnRunLine` and `TurnStepGroup` are the reference.

Sub-agents. The agents an Agent reply handed work to are one fold under it, a
`card` with the hairline border and an 8px radius, at most 28rem wide: up to
four provider marks overlapped 4px in 24px `surface-2` discs ringed in `card`,
"3 sub-agents" in 12px semibold over how they stand ("2 working, 1 done", in
`info` while one runs, muted after), then the mono time since the first one's
first step and a chevron. Opened, one 13px row per agent under a hairline: its
mark, its title, its model in muted mono cut to fit, and its state dot; a row
opens that agent's conversation in a dialog. `HandoffGroup` is the reference.

Inbox row. A 6px `foreground` unread dot hung in the row's 12px left padding, so the
16px mark sits on the list's microheader edge whether the row is read or not; then the mark for what happened, both level with the title's first line (it shrinks to 0.6 as it fades over 150ms when
the row is read; a folder row's dot sits in the same gutter and shows only
while the folder is collapsed), so unread reads as one column down the pane.
The mark (assigned, mentioned, status, doc created or edited, questions,
memory) is muted, or in its status hue for a notice that carries a state (a
crash or 5xx over the limit `destructive`, their recovery `success`, a play
waiting on an answer or a ticket due tomorrow `warning`; a row whose ticket still waits on an answer leads with that question mark whatever its newest notice was); a play run that
ended shows how, a check in `success`, a cross in `destructive` for failed, a
stop in `warning` for interrupted, named by its label. The title is ink in
both states, semibold while unread, two lines at most, a ticket key inside it
in mono, and the short mono time ("3d", "18 Nov") ends its first line. A ticket a play is waiting on carries "Needs your answer" after its title, a `warning-mark` dot beside ink text, never a second line; a play's notice title mutes its repeated wording and leaves the key in ink. Under
it a muted summary line only when it says what the title does not. Its focus ring draws inside the row (`inset-focus`), where the list's
clip cannot cut it off.

Bot message. A bot's post sits plain like a person's, under the
name and avatar it posted with (the Nexul glyph on a `muted` disc without one) and a `BOT`
outline tag, running the column's width when it carries an embed. Each embed is a report on
the panel, no box: a 3px rounded leading edge, 16px of indent, then the
heading, the description, the facts and a footer line. The server drops the sender's
color, so the report's state is read from its title's words (`embedTone`:
failed, healthy, stopped, running and their kin, worst first) and colours the
edge and an icon before the title in the status hue, the way a
topology node shows its status; a title that names no state takes its tally's
worst problem (a summary with a stopped cache reads as a warning), and with none
the edge is `muted-foreground` at 40%. An author line that only repeats the bot's name is dropped. Closed,
the facts read as sentences (`embedFacts`): short inline fields share one
13px line, each label muted then its value in mono, dot-separated; a long or
full-width field takes a line of its own, six at most; three or more fields
whose value is a state word become one tally, the problems by name worst first
and the rest counted ("● cache stopped · 2 redeployed · 6 healthy"); fewer
keep their dot on the fact line, and a long fact on one line is mono like the line's values. The last line leads with the ghost fold toggle, the footer text and time trailing right as one mono
11px line ("9 Oct 16:02", "Today 16:02"); the toggle reads "Show all 9 fields" for a tally,
"Show 6 more fields" past six long ones, "Show the rest" for a long
description, which shows its first six lines whole rather than a clamp that cuts the last or ends it in an ellipsis); opened, the fields lay out as the sender's grid, each name in
muted 12px sans over its value, as the fact line names it, inline ones three
across (two in a narrow pane). A numbered line's marker takes tabular figures,
so the lines start level.
Past two embeds the same toggle opens the rest. Only a bot's
text renders Discord's markdown subset. `BotMessageRow`, `EmbedCard` and
`EmbedFactLines` in `web/src/components/chat/` are the reference.

Reference chip. A ticket, doc or person mention is one pill (`mention-chip`):
its leading icon rides the label's baseline, lowered to the cap height's
centre, so it stays level with the text wherever the pill lands on a half
pixel. A ticket's text follows the workspace's mention format; fields side by
side read with a `·` between them and an empty one is left out
(`mentionChipText` in `client-core/`).

Time code. A `<t:…>` code in a message, a thread or a body is a live
reference chip (`mention-chip`): a clock and the time in the reader's zone,
the full date, time and zone in its tooltip, a relative one kept current. A
click opens a popover with the full time, the code in mono, then Copy code
and Add to calendar as outline buttons. In a body the code stays in the text
behind its chip and shows raw while the caret is inside it; in inline code it
is never a chip. On the phone it is an underlined time that opens a small
popover with the full time, the selectable code, then the same two outline
buttons, Add to calendar opening the system's new-event screen.
`DiscordTimeChip`, `DiscordTimeCard`, `DiscordTimes` and the phone's
`DiscordTimePopover` are the reference.

Paired computers. They live in the Computers dialog (ADR 0211), opened from the Agent page's header button (a status dot and "2/4 online") and from Your settings' Computers link, a command palette item and any link that sets the `computers` search param on any page (`?computers=` the first computer, `?computers=<id>`, `?computers=defaults`, `?computers=project:<id>`; closing removes it, and `?setup=<id>` beside it opens that computer's Set up step). It is one large dialog (up to 60rem, 46rem tall, a full-screen sheet below 640px), and below 920px of width it is one pane that shows the list or the open record, with a back control on the record and a muted chevron ending every row (the open row shows no fill while only the list does); each column scrolls on its own with the app's `scroll-edge` fade and scrollbar and 24px under its last row; the list's group labels ("Your computers · run order", "Where runs go") and the pane's section labels ("On this computer", "Where its plays land now") are sentence case at the 12px step, medium, `muted-foreground`, never letter-spaced mono caps, and sit with no band; focus opens on the list container, which paints no ring, never on Add a computer or a row; the dialog titled Computers, with Add a computer (`brand`) in its header beside the corner close, and a list beside the detail pane from 768px, stacked below it. The left list has the microheader Your computers: one two-line row per computer in run order, its status dot (the first lane's tone), the name, its mono rank (`#1`) at the right of the name line, then one muted short state line (the rank sits in a fixed 28px column right before the 16px provider marks, so every `#n` lines up; a computer's hostname is always mono (rows, ranked lists, placement lines, the pane's title at the heading step; Fraunces stays for "Computers", "Defaults" and project names); only the "seen 15 days ago" words are `warning`, the name and the rest stay neutral; the rank and the provider marks share the name's line; run-settings previews clamp to two lines) ("Online · idle", "Online · 2 of 4 running", "Offline · seen 2h ago", and once offline for a week or more "Offline · seen 15 days ago" in `warning`; an online computer has a filled `success` dot, an offline one a ring (grey, or `warning-mark` once stale)) with its set-up providers as `HarnessProviderMark`s at the line's end, never written model names, each named for hover and screen readers by provider and model, and the rank titled "Run order"; one readiness (`computerReadiness` in `client-core/computerReadiness.ts`: ready, degraded, offline, stale) serves the row, the pane's status line, the ranked lists, the header button ("2 of 4 ready") and the plays' computer pills: ready a filled `success` dot, degraded (online, but T3 Code or its pairing blocks runs) a filled grey dot with the reason in words, offline a grey ring, stale (a week or more) a `warning-mark` ring; amber is only for stale; the row drags to a new place, and the picked row is a `CurrentRow`. Computers shared with you and left out of your order sit in a Shared with you group below, a shared computer in your order sits in the list marked with the shared glyph, and setups that never enrolled are one muted "N setups never finished" line with Clear, which asks before it deletes them. Then the microheader Where runs go (below). The right pane is the picked computer: its name in the display face over one muted line of `SettingsStatus` (the state that needs doing first) ending in its play-run load, then at the right Open terminal (only while its Terminal switch is on and it is online), at most one outline button for what needs doing, and the `…` menu with Move up and Move down, which asks before Remove. A computer unseen for a week shows one `warning` line, "It stays in your order and is skipped while offline", and an outline destructive Remove computer button under it that asks first. Every pane saves as you go: each pane's title carries a muted "Changes save as you go", which reads "Saved" for a moment after Defaults or a project writes (a failed write puts the previous value back, with the error toast); Defaults and a project have no Save button, in the same bordered card of rows, a project's Reset to defaults an outline button under the card at the left that asks first and is disabled while it already uses the defaults, and where its plays land now is the card's last row. The tie-break row is "If several are free" (First in order, Least busy). Unfinished setups sit below the computers behind a hairline ("2 unfinished setups · started 22h ago") with a ghost "Remove 2 unfinished setups…" that asks first; a mark with no brand fill is drawn in `muted-foreground`. A list row's state line never wraps ("Offline · seen 15d ago") and runs the full row width under the name line, and run-settings previews are one line with an ellipsis. One card of switch rows follows (`SettingsRow`s, the label over its hint, the control at the right, each saving the moment it is flipped): **Plays you start** ("Runs pressed from a ticket, doc or chat"), **Auto plays** ("Runs that start by themselves"), **Terminal** ("Run commands and open a shell here from Nexul"), then **Runs at once** as a select of 1 to 5 (the only place it is edited, and the only limit on how much runs), **Models** (each confirmed provider's mark and its model in mono), **Chat folder** as a select, and **Labels**. **On this computer** (a microheader, then label rows) follows the card. A computer added with its app (a personal runner) reads each lane on its own: Online or Offline (with when it was last seen) for the computer, then T3 Code answering, Open T3 Code for a closed desktop app, Re-pairing (`info`) while Re-pair now runs, or why T3 Code is not answering; its one action is Add this computer again once its app is gone, Re-pair now when a pairing failed or ran out, else Set up or Update skills, and its menu holds Set up or Re-run setup, Re-pair now, Restart Nexul app while it is online (asking first while play runs are going on it), Rename, then Remove. Until the app reports a hostname the row reads "New computer" in muted text. A computer reached through its runner never shows its relay address: On this computer leads with T3 Code's state as a status line (port, version and install in mono after it), and its facts follow as more label rows (provider CLIs with their sign-in status, the tools Nexul runs, git and gh, each as a status line with its version and path in mono, or Not installed with an outline Install button whose confirm shows the command it runs in a quiet `CommandRow`, git identity reading Not set with Use my GitHub identity while git lacks a name or email, T3 projects, the computer, git identity, GitHub sign-in with a warning when there is none, free disk, versions, when they changed); `ComputerFactRows` is the reference. A computer paired through a tunnel or by URL keeps its old pane until it moves: the connection, an expiry warning and the setup state, with Pair, Re-pair (the pairing-link form), Set up and Update skills. Its details are label rows: address, harness version, paired-until date, one line per provider, and the MCP token with its Replace and Revoke. A computer of yours ends its status line with "0 of 5 play runs" in tabular figures and names its set-up providers by their marks after its setup state. Add a computer is one dialog in two steps. The first puts the command beside the live state, the command in the site's install snippet (a macOS / Linux | Windows segmented control, one raised row (`canvas-card`) whose line scrolls under a faded edge with the `brand` copy button inside, then a one-line muted note and the guide link; no terminal chrome) under one muted paragraph on what it needs (sudo on Linux and macOS, no administrator on Windows, and the account it installs for), and the state as the two-tile connection panel over a Checks card of three check rows (an icon tile, the name over a mono line of what it found, the state as a dot and a word): Computer connected, T3 Code found, Paired. A check that cannot pass says what to do in its mono line. Below 42rem the checks drop under the command. The footer's Set up stays disabled until Paired passes, then opens the setup step. The setup step is one column whose run block stays put while only the provider list scrolls. The run block leads with the confirmed count as a 24px figure in the sans with tabular figures, not the mono, whose zero carries a mark that reads as code at that size ("3/4", the denominator only the switched-on providers T3 Code still lists) beside the run's sentence over "confirmed of the providers switched on", its one action Set up all (Re-run all once every switched-on provider is confirmed, Try again while T3 Code can't be reached) at the right (brand until the computer is confirmed, then outline, while Done takes the brand), and a 4px `success` done meter along its bottom edge; until T3 Code's provider list answers it reads "Reading T3 Code's providers", or says in `destructive` that T3 Code can't be reached, with no count, meter or action. Under it, "Runs in" (the folder select, then the folder it sits in, in mono and cut from the start) and "Installs" (the skill folders in mono) sit as label rows. Then one hairline-divided row per provider T3 Code lists, straight on the dialog with no card, on one grid (`1rem` mark, the name, a `17rem` model picker without its own mark, a `5.5rem` action slot, the switch at the end): Set up or Retry (outline) while it waits on the person, a ghost "Re-run" once confirmed, a ghost "Stop" while it runs, nothing while it is off; the ghosts keep full ink, so muted text in the dialog only ever means disabled. Under that line the row's state runs from the name to the switch, a glyph and muted text, a failure's reason in `destructive`, wrapping to two lines before it clamps. A running row shows its model as muted text and holds its switch at full ink; a provider T3 Code no longer lists reads "No longer in T3 Code" beside a `warning` mark, with no picker, a ghost "Remove" that forgets its confirmation and turns, and its switch so it can be turned off. No row is lifted: a failure's red reason and its Retry draw the eye. Once a turn's first steps arrive, the name opens its transcript in a `surface-2` well under it (a name with nothing kept to show is plain text), its replies at 13px, hugging its content up to 280px with the `scroll-edge` fades; one well is open at a time, the one running row or a failed one opening by itself and none while several run, and a well that would end below the list's fade lifts its row to the top. The line under the run block is the first row's own top edge, so a lifted row shows one hairline. The switch saves at once; Done keeps the models and folder, which one muted line beside Cancel and Done says. A tunnel computer still pairing keeps its Tunnel and Pair T3 Code step tabs, its commands in the same snippet. `ComputersDialog`, `ComputerListRow`, `LegacyComputerPane`, `RunnerComputerPane`, `ComputerSettingsCard`, `AddComputerDialog`, `ComputerChecks`, `SetupStep`, `SetupProviderItem` and `CommandSnippet` are the reference.

Run settings. The Computers dialog's Where runs go group lists Defaults first (a muted sliders mark), then the workspace's projects (each `ProjectMark` at 24px), each row the name over one muted line of what its runs use ("Uses defaults" until it changes something). Picking one opens its editor in the right pane, capped at 42rem: the name in the display face over one muted line, then muted labels in an 8rem column beside full-width controls, Computers as a Your order | Only these segmented control (the height of the selects beside it; Defaults lists your order as the same ranked list with grips, reordering the list beside it) over the ranked list, and Save at the end, outline until something changes; a project's pane adds Use defaults and its plays' placement. With no computer online the model shows what is saved, never a text field. `DefaultsRunPane`, `ProjectRunPane` and `RunSettingField` are the reference.

Deploy page. The header names the record, what was deployed (the image's
tag, else the ref or the short commit), with the outcome as the meta line's
status, then the image, branch, commit, who started it by name and the time,
all in mono; Cancel deploy sits with the header's actions while it runs. From a 48rem page the
steps run down a 15rem column beside the log and stay in view while it
scrolls; narrower, they sit above it. The log is one `surface-2` well down
to the panel's bottom (never under 20rem) with its own header bar: a "Log"
microhead with the line count, and Download and Copy as small ghost buttons
at its right; the lines scroll under that bar behind the `scroll-edge` fade. Each step is a node on a rail: a filled
`success` check once done (the rail below it in `success` at 50%), a spinner
ringed in `info` while active, a filled `destructive` cross on failure, a
hollow ring while pending and a dashed one when skipped, the label, and the
mono duration trailing; once the deploy settles, a hairline under the last step and its Total.
A line holding only its timestamp is left out of the well (Copy and Download keep it), and the one
space compose pads its status lines with is dropped so they start on the column. The log names each phase above its first line
(11px uppercase mono, muted), so it reads against the steps. The steps move
rail-led (Motion baseline). `DeployProgressSection` is the reference.

Instance upgrade. While one runs, the version it leaves (muted) and the one it
moves to, 16px mono with an arrow between, replace the card's facts over a 6px
bar in three segments (hand off, download and install, restart, at 1:4:2). A
finished segment is full `brand`; the current one sits on `brand` at 25% and
sweeps (`busy-bar`) until the starting server counts its steps, then fills by
that count. A failure turns the bar `destructive` up to where it stopped. Under
it, one 12px line: the phase's name, and the elapsed time in mono at the right.
`InstanceUpgradeProgress` is the reference.

Logs view. The stack page's Logs tab keeps one tab row: the stack's
services are a segmented control at the head of the log toolbar (a select past
five), each label led by its 6px status dot in the hue the Services card gives
it (running and healthy both `success`), so a service that is down is
found without opening every log, over one terminal-style block per service: a
mono timestamp column and the raw line, wrapped lines indented under the text
and an indented line's wrap hung under its own first character, a long dotted
or slashed token breaking after a dot or slash rather than mid-word,
dense rows. The block reaches down to the panel's bottom, never shorter than
30rem, its lines fading at the top edge once scrolled (`scroll-edge`), and while it has no lines its one sentence under a muted terminal mark (and a Details disclosure
with the server's words) sits centred in it. The toolbar runs the service picker, then All / Errors, then
one mono status marker pushed right, always one word with the reason in its tooltip: Live while following,
Paused after the button, Scrolled up once scrolling released following, and
the connection's own state (Offline, Ended) ahead of those; after a hairline,
Pause, Copy and Download as 32px ghost icon buttons with tooltips (Pause is off
while the stream is not live, Copy and Download while the block is empty, All /
Errors while no line came and none is coming), so the filter is the row's one
boxed control. Errors means a
line that looks like one by its text, from either stream. A thin `destructive`
gutter marks every stderr line, and a line's leading level word takes its
status hue (warn in `warning`; error, fail, crit, fatal in `destructive`;
info and debug muted); nothing else in the block is coloured. A solid
Jump to live control, never a translucent one, resumes following.
`LogsView` in `web/src/components/logs/` is the reference.

Model choice. Wherever a model is picked, it is one frame holding the model
button, a hairline, then the model options button ("High · 1M"); a model with
no options shows the model button alone. The model button opens a searchable
list with a left rail (favourites, then one mark per provider), rows of name,
a mono New mark, and the provider line under it, and legacy models grouped
last under a mono microheader. The options button opens one section per
option the model supports, the harness default marked. Provider marks keep the
brand's own fills (a light and dark pair where the brand has one), an exception
to color being status signal. `ModelChoice` in `web/src/components/model/`
is the reference; a settings row puts it right of the label and description.

Navigation. Three controls move between things, each one component with one
look, and the job picks the control, never the page:

- Section nav (`SettingsSectionNav`): a page of five or more sections, each
  its own job and its own path segment (Your settings, Configuration, Project
  settings, a stack's Settings tab). The sidebar's row grammar at settings scale: muted rows,
  the `bg-accent/60` hover lift, and the sidebar's sliding block (the current
  row's tint with the 2px `brand` edge on its left) on the current one. A side column
  from 1024px, a top row below it that wraps onto a second line rather than scroll, so no
  label is ever cut, where the block drops its edge.
  Danger zone is a plain row set apart at the end by a hairline (a gap in the
  top row): the red lives on its card, and a red label at rest pulled the eye
  to the rarest action on every visit.
- Line tabs (`PageTabs`): two to four separate jobs inside one view or
  section, addressed by the path (below). A neutral row on a hairline with a
  `foreground` underline that slides to the active tab.
- Segmented control (`ToggleGroup variant="segmented"`, size `xs`): two to
  five views, filters or modes of the same content, held in the page and
  never in the path: All / Errors, Doc |
  Tickets | Questions, Fields / Paste .env, Follow | Question, a sort. A `surface-2`
  well with a hairline ring and a 2px inset, holding a raised thumb (`card`,
  the hairline ring drawn inside its edge so a line of the well shows
  between the two rings, `shadow-card`; in dark, `foreground` at 14% over
  the well with the `input` ring, since `card` sat a shade off the well and
  some palettes paint the two alike) that slides to the chosen side;
  the items are muted text, the chosen one `foreground`. It is radios to a
  screen reader. The permission level strip is not one: its rungs fill up to
  the level (Permission rows).

Never two of one kind stacked: a section holds tabs, tabs hold a segmented
control, and nothing nests deeper. The one exception is a stack page, whose
Settings tab holds the section nav (Web decisions).

Tabs. A view whose cards or sections are separate jobs (two or more of them)
splits them into tabs instead of stacking them; a single-card view gets none,
and a left section nav stays as it is, the tabs live inside the section. Tabs
are `PageTabs` in `web/src/components/PageTabs.tsx`: the line tab row above,
scrolling sideways at narrow widths, the active tab the last
path segment (`/settings/connectors/github-app`) with the query left alone,
the first visible tab when the segment is missing or unknown. The first tab
has no segment of its own. A tab the viewer lacks permission for is hidden,
not disabled, and a view left with one tab drops the row, unless it has a `trailing` control, which sits right-aligned on the tab row and keeps the row (the ticket thread's menu while the Thread tab is open). Anything that
deep-links into a tabbed view builds its path with `useTabPath`, never by
hand: `tabPath("versions")` names a tab and `tabPath()` the first one. A tab never opens blank: a section that renders
nothing when empty says so in an `EmptyRow` instead. A filter that narrows one
list (a log's All and Errors) is not a tab; it is a
segmented control.

Doc views. A doc heads its page with a "Doc | Tickets N | Questions N"
segmented control (not `PageTabs`: these are views of one record, so the
choice is the page's `?view=` query, never a path segment, and a shared link
opens on it). Tickets shows once tickets name the doc as their source, N
their count; Questions once the doc has a clarification or the viewer may
start one, N the questions waiting, both in mono. Tickets takes the
article's place: one muted line ("12 tickets · 3 done · Open board", the
counts in mono), then one 32px row per ticket in the order they were
written, the whole row a link: the ticket's column mark (`StatusMark`, the
one the ticket rail shows), the mono key and the title, truncated, on a
grid shared by every row so the titles line up. `DocTicketsView` is the
reference. Questions takes the article's
place in the same card: a "Questions" heading over one state line (the trail
icon, a medium label, a muted detail), the next action trailing right for
people who may close it, then one `QuestionSection` per round of numbered
`QuestionChecklistRow`s, the same checklist the Interview page uses. Only the
open round ends in its "Anything else?" box; an earlier round shows what was
written and its reply under its header, folded or not. The page opens on
Questions while some wait. `DocQuestionsPanel` in
`web/src/components/doc/clarification/` is the reference.

Interview. The page caps at 68rem; each run's state sits beside its own
action (the memory's with Regenerate, the audit's with Audit via AI, on its
own row once written); while the audit has no line, Regenerate and Audit via AI
sit together at the row's right end. Two tabs, Questions and Memory.
Questions opens on a meter, one 4px segment per question grouped by round
(answered `success`, as its row's check, skipped ink at 40%, a draft or suggestion
waiting `warning-mark` at 60%, unanswered ink at 10%, the open one `brand`), over one mono line from
the same partition: answered, skipped, and a "need you" button that opens the
first, and a key naming each kind of segment on screen. The rows are the shared checklist: one glyph each (a check, a dash, or
the number with a `warning` dot while a draft waits), titles that wait on the
person in ink at 500, settled ones muted, and the open row as the current row,
its tint and edge on the title row alone, never down the form under it.
A draft names its sources as neutral chips that open them. A suggested change
is a `surface-2` well: Now, then each pick or sentence it adds (+, `success`)
or drops (−, `destructive`). From a 60rem container the meter takes the grid's
first row and the sources sit in a 20rem rail beside the list, its header a
section header's height so the two rules meet, sticky with its own scroll, grouped Follow and Question
under microheaders, each row's citation count giving way to its actions on
hover and focus. A chip hovered lights its row there, and a row hovered lights
the questions that cite it, only while the two sit side by side. Below 60rem
the rail stacks under the list. `ProjectInterview` and `InterviewSourcesSection` in
`web/src/components/memory/` are the reference.

Sidebar. Straight on the canvas, never a panel. Top to bottom: the logo row,
the workspace switcher (a 32px initial tile), then one scroll: Search and
Inbox, the project (its switcher leads with the project mark at 28px, then
its pages, or while its setup is open one Continue setup row, a plain nav
row with a small `warning` dot trailing the label (on the rail, on the
icon's corner), and a muted Being set up line for whoever cannot change the
project; while the workspace's access setup is open, an Owner keeps the
project and its pages with a Set up access row trailing them, and a member,
who sees no project until it is done, gets one Projects being set up line), the foldable Workspace section (open until a browser folds it, so the sidebar lists the same pages the rail shows), and last the conversations:
Channels, Voice channels, which starts folded and, folded, keeps the ones someone is in, the one you are in and any with unread messages, its `+` beside the chevron, then Direct messages and Threads, which starts folded and, folded, keeps only the open thread and any with unread messages. Places come before
conversations because their length is fixed, so a long channel list never
pushes Board or Runners below the fold. Section labels are 12px medium sans in
sentence case at 80% of `muted-foreground`, with their create `+` trailing; a direct message with one other person leads with
their avatar, a group with the people icon, and a private channel's lock
takes the place of its `#` or speaker. A row with unread messages sets its
name in medium `foreground` and trails the count as an `UnreadBadge`, mono
`tabular-nums` in `muted-foreground` with no disc (on the rail a dot
above the icon's corner over a canvas cut-out, the count in its tooltip). Inbox puts the viewer's Needs you count before the unread one, behind the lane's own 6px `warning-mark` dot, so the two bare numbers never read as one. Rows are `nav-row`s: muted at rest, the
`bg-accent/60` lift on hover, `bg-accent` while pressed, never a scale (a
full-width row scaling from its centre shifts its text). The scroll fades
out over its last 40px under the account row (`scroll-edge`) instead of
cutting a heading in half, and its bottom padding clears the fade at the
end; once scrolled, its top fades the same way. The account row sits under the scroll on a hairline, the gear beside it
named by a tooltip. The icon rail (below 1024px or collapsed) is 68px, so
every icon, tile and avatar keeps the x it has in the open sidebar; it keeps
every page in the same order, with hairlines between the groups, and stands
one Chat link with a dot for unread messages in for the conversation lists.
Its logo is the way back out: under the pointer or focus it turns into the
expand glyph on an accent tile (120ms crossfade), where a separate button
crowded the logo and hung over the panel's edge. Every rail item names
itself in a tooltip to its right (`RailTooltip`, on the app's tooltip clock,
so the next item along the rail names itself at once), and every badge is one 8px dot just clear
of its icon's top-right corner, with no ring (`railDotClass`): `foreground` for unread, `warning` for setup still open, `warning-mark` on Inbox while tickets need the viewer (it wins over unread), the count in the tooltip. A dot cut into the icon by a canvas ring covered the icon's corner and drew a dark ring on the current row's tint.
The switchers work the same on the rail: the tile opens the same menu.

Command palette. ⌘K (Ctrl+K elsewhere), or the sidebar's Search row, opens
one palette from any signed-in page: a solid overlay (`glass-popover`) 40rem
wide, hung at 14% of the viewport so a changing result count only moves its
bottom edge, over the dialog family's scrim. Opened from the Search row it
runs the dialog clock (220ms in, rising 6px from 0.97) and an overlay click
closes it in 150ms; opened or closed with a key, or closed by a pick, it shows and goes in
the same frame, since it is driven a dozen times an hour and a fading scrim
would swallow the next click. A row or group that joins the list after it
opened (a search landing, a letter that matches more) fades in over 120ms,
opacity only. A combobox input heads it, the results below, a footer at its foot. Empty, it
leads with what changed lately in the current project (each row with its
status or age), then every page the sidebar reaches under the same
permissions, every project's board and the create dialogs that already exist,
under microheaders. Typed, it is one list: up to three local rows (pages, boards,
settings, actions, the other workspaces, the light or dark switch, the
palettes) whose label starts with a typed word, then the workspace search's
(`GET /api/search`) title hits by kind (tickets, docs, pull requests, stacks,
automations, channels, memories) in the server's order, then every other local
row that matches, then the tickets and docs found only in their text under the
one visible microheader, In text. The typed runs carry no visible heading and no
gap, one even pitch, only an `sr-only` name for the group. A row is the muted icon, the
title, and under it one 12px muted meta line: a ticket's mono key and its
stage's dot beside the column's name, a pull request's `repo#number`, the
kind in words for everything without a key (Doc, Stack, Theme), then for a doc
or memory the project's name when it is another one and its age in mono, a
settings row's place, and a check (named "current" for screen readers) on the theme
in use; on the active row the meta line takes the row's ink, since a 70%
step fell under 4.5:1 on the palettes whose accent ink is a hue. A row with no
meta (a page, an action) is one 36px line; a row with meta is 48px. The enter mark is reserved on every row and shown on the active
one, which is the cursor and not the current page: the hover lift
(`bg-accent`), a 2px `brand` edge and a `brand` icon. The highlight jumps,
never slides: the palette is driven a dozen times an hour. When a search of two
characters or more finds nothing, one active row offers New ticket with the
typed words as its title over a muted line that says nothing matched. The
footer counts the rows the typed list shows ("7 found", or "More than shown ·
add a word" when a kind had more), then the Enter and Escape keys. The list fades
an edge with more rows past it, 24px at the top and 40px at the bottom (a
scroll-driven mask, so a list that fits has none), keeps the cursor clear of
either fade, keeps its scrollbar gutter out of the right padding so a scrollbar
arriving never moves the rows, and keeps its last rows on screen while a search
is on its way. Arrows wrap, Enter opens, Escape closes and hands focus back to
where it was; the count is announced once a search settles. `CommandPalette` in `web/src/components/command/` is the
reference.

### Web decisions

The web app's pattern decisions, each with what it was picked over.

| Decision | Why |
|---|---|
| The Inbox list keeps the list pane's width beside a "Select a notification" placeholder from the start (2026-11-27) | Reverses the full-page list of 2026-10-30, on the owner's call: the first pick re-laid the whole page out, swapping the page header for the pane's title bar and moving every row. At the 360px pane default a long title wraps to a second line instead of being cut, which the full-page list existed to avoid. The placeholder over a blank pane, because an empty panel reads as still loading |
| The Inbox list fills the page until a row is picked, filters Unread or All, and every list pane starts at 360px (2026-10-30) | Reverses the Inbox row's rejection of a full-width list, on the owner's call after the inbox review: beside an empty "Select a notification" pane the list kept to 300px at 1440 and cut most titles to two lines, while the open pane said one sentence. The jump to the list pane's width on the first pick is the cost. At 300px the list pane cut titles on Docs, Memories and Plays too, so its default moves to 360, which still leaves an open record about 650px at 1280; a width saved at the old default moves with it, and a dragged one stays. Unread sits in the header as a segmented control because it narrows one list, and the row just opened stays listed so reading it never pulls it out from under the pointer |
| The Inbox row leads with its mark, puts the time on the title's line and groups by day; filling the page it keeps to 56rem (2026-11-26) | Reverses the 2026-10-29 meta-line icon: a run of play notices drew one sparkle and "play run ended" on every row, so a failed run read like a finished one and fifteen rows repeated a line that said nothing. Leading with the outcome in its hue reads at a glance, and the title keeps its room at the 360px default because the summary line goes when it adds nothing. At full width the time sat about 1100px from a short title; the 56rem column keeps it beside it |
| The calendar's seven columns are equal, and neighbouring months mute their text instead of taking `well-shade` (2026-11-26) | Against weekends at 0.65 of a weekday above 880px: the grid read uneven at 1440 and equal at 768; and against shaded out-of-month cells, which put two surface steps in one grid. Today's cell takes a quiet tint so the month reads at a glance |
| An open play is one page of sections with its runs, and its list row carries its run health (2026-10-30) | Against the Play and Auto plays tabs: the Play tab was a short facts block over an empty panel, and a play's runs were nowhere on its page, only on each ticket. Runs only make sense read beside the auto plays that start them, so they share one page, and the list row marks a play running, waiting on answers, or failed so a lead finds the one that needs a look without opening each |
| On the board card a label is a pill in its own hue, and the type stays its icon (2026-10-29) | Reverses the neutral chip for the card only, on the owner's call: with the type reduced to an icon and the key on a mono eyebrow, the labels are the card's only tinted shape, so they no longer compete with a type pill, and a hue read at a glance across a column beats a 6px dot. The tint stays at 15% under the hue's ink, so a label stays quieter than the title. The ticket page and the phone card keep the neutral chip until they are brought in line |
| The agent turn: an outcome mark over a rule, every step one row of one weight, commands listed like files (2026-10-29) | Against the fold as shipped: each command took two rows ("Ran a command" over a well holding the whole command), a leading `cd` into the run's directory pushed the command itself off the clamp, commands never grouped while reads and edits did, a tool was a bare line while a command was a box, and the muted 12px header weighed less than the body under it. One row per step and a count over neighbours keeps a run of twelve commands to about thirteen rows. The done mark stays muted rather than `success`: a long run is a column of turns, and a check in a hue on each read as a status board; failure keeps its hue. Rejected: a task card per turn (still the box the fold replaced) and a timer that moves through steps known up front (the Agent does not know its steps ahead) |
| Docs opens on an overview, and its rows are one line with a time (2026-10-29) | Against "Select a doc" beside a list of titles alone: at 1440 the open pane gave about 900px to one sentence, the list could not say what moved lately, and a doc a play waited on hid in a collapsed folder. Rejected: a column table (it lost the folder and creator at 1024, where the list beside it already shows title and time) and a narrow column led by faces (it left the wide pane empty) |
| A doc's outline is a right rail, and its actions sit on the breadcrumb's line (2026-10-28) | Against the 12rem outline to the body's left: beside the app sidebar and the docs list it was a third navigation column, it started the body about 220px right of its own title, and its entries wrapped. On the title's line the actions pushed the title onto two lines at 768 and 1024 |
| Rich-text `h2` at 20px and `h1` at 22px (2026-10-28) | Against 18 and 20px: an 18px `h2` over 16px text did not step up, so a runbook's sections read as one block |
| A label is a neutral chip with a 6px hue dot, and a ticket's type is its icon in the type hue beside plain text (2026-10-26) | Against a filled pill in each label's and each type's hue: on a card the labels were the loudest shapes, louder than the title, and a violet, green or cyan label sat beside the palette's own accent (a purple chip beside a purple Create button) so the accent stopped meaning "act here". A hairline pill on `foreground` 4% with muted text keeps the tag shape and the label's identity on the dot alone. The type is a bounded enum like status, so it takes the status shape: with the tint gone, a violet "feature" no longer reads as the accent on a chip, and the icon is the only coloured part of the card's type |
| A dark card sits at least 0.029 of OKLCH lightness above its panel (2026-10-26) | Against each palette keeping its own card step: the card sits straight on the panel, and the panel is the card mixed 60% into the canvas, so a palette whose card is only a few points above its canvas puts the card 0.012 to 0.020 above the panel and it dissolves into the page. 0.029 is the step Ember, Ocean and Grove hold (0.030), the default holding 0.039; a palette short of it lifts `card` (and `popover` where the two share a value) and keeps its hue and chroma. Light palettes are exempt: a white or near-white card has no lightness left to give, and the ring and shadow separate it. Guarded per palette in `themeContrast.test.ts` |
| A board card's type is its icon alone (2026-10-28) | Against the icon beside the type's name: on a card the name was a third kind of label in the meta row, beside the mono key and the label chips, and it took the width a second label needed; the type is a bounded set whose hue and icon already tell bug from feature, and the name stays in the tooltip and for screen readers |
| Board cards: the key as an eyebrow with the person at its end, the pills on a row of their own (2026-10-28) | Against the avatar-beside-title card, a card with a ruled footer, and the person opposite the pills: with the avatar gone from the title row the title wraps a line less, the key reads first the way people quote it, and the key's line had room the pills' row did not, where a 20px avatar pushed a third chip onto another line in a 220px column; the footer rule made every card taller for a line that spacing already separates |
| Board: every column on a well, cards raised on it (2026-10-28) | Against no well at rest, each column taking it only while a card is held: the cards and the columns shared the page panel, separated by a hairline, so in dark the board read as a wireframe and in light as white boxes on white. Three surface steps (panel, well, card) carry the depth, and the card drops its hairline in dark, where its fill already separates it. This reverses the earlier call that a well under the cards made three nested surfaces: on the board the nesting is the structure |
| Others' chat messages as plain text, yours as the bubble | Against bubbles for everyone: a channel of bubbles was a column of boxes on a panel; plain text under the name reads as a conversation and leaves the ember-tinted bubble to mean "you" |
| Chat in a 48rem column | Against the full panel width: at 1440 your reply sat over 1000px from the message it answered |
| Stack status as one well split in three | Against three separate stat tiles: the tiles were three more boxes inside the panel and had no room to list the services, which are what the stack is |
| Services rows straight on the card, the last deploy in deploy words | Against the rows in their own bordered box with a tinted footer (a box inside a card, and the strip made one muted line look like an action area), and "Healthy" for a deploy that came up (green beside a Health fact reading "db-migrate down", the strip contradicted itself) |
| Deploy steps beside the log | Against the steps over the log: beside it the timeline stays in view while the log scrolls, and the log gets the panel's height |
| Doc body straight on the page panel, like the ticket body | Against a sheet (`bg-card`, ring, shadow, page margins) inside the panel: the page is already a raised panel, so the sheet was a panel inside a panel, its frame the heaviest line on the screen, and it cost the reading column 48px a side; the body now starts at the title's left edge and the measure alone gives it its shape |
| Board: the identity header comes back, and the page stops capping the board (2026-10-29) | Reverses the two rows below, on the owner's call after living with them: the 16px sans title inside the toolbar row left the page with no name on it, so the first thing the eye met was a search box, and the cards, the stage names and the lane names all sat at 13px with nothing above them. The 1280 measure fixed the wrong end: it letterboxed a four-stage board while an eight-stage board still sat on the 180px floor, so the cap belongs on the track (`minmax(180px, 280px)`) and the page takes the panel. The project mark and the display face cost 40px above the first card, which the old board already gave back by never carrying a stage strip |
| Light `warning` is ochre, and a bug's icon is rose (2026-10-29) | Against amber-700 and red-700: in light mode both sat within 15° of the `brand` ember's hue at its lightness, so In review's dot and stage-bar segment and every bug icon read as the accent. `#8a6100` (hue 80, 5.5:1 on white) moves warning toward the dark mode's `#fbbf24`; rose-700/400 keeps a bug red without borrowing `destructive`. Rejected: a per-palette warning, since no palette overrides the status hues |
| Errors are crimson, and a bug's icon is fuchsia (2026-10-29) | Against the coral `destructive` (hue 27) that sat 8° from the `brand` ember (hue 35), so an error line read as the accent: crimson (hue 15) holds 5.4:1 on the dark panel and 5.9:1 on white. A bug's rose would then sit on the error hue at the same lightness in light mode, so the bug icon moves to fuchsia (hue 323). Rejected: rose errors with the bug moved elsewhere, and pink for the bug, which is the design type's |
| Board empty cells take half the well (2026-10-29) | Against every cell at `well-shade`: on a real board most columns are empty, so the heaviest surface was drawn mostly where no work was, and four void columns read as more of the page than the cards did. Half keeps the footprint, the drop target and the three-surface order, and leaves the full well to a cell that holds cards |
| Board lane band carries a progress line again (2026-10-29) | Against the count alone: "4/11 done" in muted 11px on a 32px band is a clause you have to read, and at 1440 a lane's progress was invisible until you found the number. 96 × 4 of `success` over `muted` is the one shape in the board that answers "how far along" without reading, and it sits on a 200px reservation at the board's visible right edge, so it reports on a collapsed lane and never scrolls away with the last stage. Rejected: 64 × 3 (too small to read as an instrument at 1440) and the old per-stage legend (it counted the project beside each lane's own count) |
| Board title in the sans on one line with its count (2026-10-28) — reversed 2026-10-29 | Against the 24px Fraunces title over a mono count line: on the one screen people keep open all day the serif was a display moment above the work, and the two lines put the first card about 225px down; one 16px line brings it near 190px and leaves the display face to the pages that are read, not worked in |
| Board header: the title and its count line only (2026-10-28) — reversed 2026-10-29 | Against the five-colour stage bar beside the title, then a stage legend without the bar, a full-width stage strip and a stat row of stages: the bar was the loudest shape on the board and competed with the project's name; the legend's project-wide counts (Backlog 28) sat beside a lane's column counts (Backlog 6) and read as a contradiction; the strip and the row cost 50 to 80px of height on the page where height is cards. The breadcrumb and the 36px project mark went too: the sidebar's switchers show both, and the green mark was the largest colour block in the header, louder than Create |
| The board is one grid: stage row once, lanes as bands, Done folded (2026-10-28) | Agreed by a review council after six score-driven rounds left it at 6: each lane had drawn its own five-column board, so the stage headers repeated per lane, a one-card stage stretched to the tallest stage in its lane, one lane filled 1440×900, and Done took a fifth of the width. Against dropping lanes for a category label (lanes carry per-category collapse and drag to recategorise) and against no wells (with lanes as bands the stages need their columns). Replaces the folded 72px and 128px rails and the per-lane column headers |
| The ticket page keeps its standing on screen: a header strip in the board card's marks, the rail beside Ticket and Thread, Details below 52rem (2026-10-28) | The blockers, the pull request and the test result sat below the fold of a rail ordered by data type, the rail fell under the whole body at 768 and left the Thread tab entirely, and the meta line repeated the status while leaving out what the card shows. Against one scroll with the thread under the body (the thread is its own virtualised scroller with its own path, so the body shows its three latest lines instead) and against moving the rail inward off the panel edge (it stays where every issue page puts it) |
| What is going on on a ticket sits under its body, and the rail folds the properties without a value (2026-12-22) | A pipeline waiting on you, the attempts to pick from and a goal's pieces started near or below the fold of a 24rem rail, under up to thirteen properties that mostly read None, while the main column stood empty. Against keeping them in the rail above Properties: a piece's run and its button took two lines each there, and the properties fell below the fold instead. Against folding every property: Status and Type decide what to do next. Against moving a property up the moment it is filled in: it left from under the keyboard |
| An empty column is a 72px rail with its name in two lines (2026-10-28) | Against a 160px column with its full header (two of them still took a fifth of the board to say No tickets), a 40px well of mark and count (In progress and Testing could not be told apart), a 40px strip with the name set vertically (the rotated names were the hardest text on the board to read and broke the stages' left-to-right sweep), an empty column at the full width, and narrowing a stage only when every lane is empty: with all five stages on screen, In progress and Testing were two 220px columns of "No tickets" splitting the work into islands, and a stage empty in every lane almost never happens on a real board. Narrowing per lane lets the columns of two lanes sit at different x, which the repeated column headers in each lane make readable |
| Board lanes as 32px bars and columns that fit the panel (2026-10-28) | Against a lane header ruled off with a 56px done bar and 288px columns capped at five cards: the columns scrolled inside the page, so a lane showed four cards and the fifth stage sat off the right edge at 1440. Flexible columns down to 220px fit all five stages, and the page scroll carries the cards |
| Palettes theme the accent and the field | A palette's primary becomes its brand, so Ocean is blue and Grove is green everywhere the ember was, field included |
| An instance's imported theme replaces a person's palette in its mode, and an instance accent repaints only the default palette (2026-11-11) | Against letting both stack: a client's staff do not choose their palette, but a person who picked Ocean chose blue, so a lone accent leaves that choice alone; two palettes mixed would also defeat the contrast check, which holds one palette's pairs at a time. Rejected: forcing the theme's mode on everyone (it takes away light and dark) |
| The light field is derived from the palette, never a fixed hue | The blue and pink glows of the first field showed in every palette: a cool wash behind the sidebar of Ember, Clay and Grove, a magenta bloom beside a teal or blue brand on sign-in, a taupe stain on Zen from a near-black brand at 30%. Each glow is now a relative colour (the brand's hue and chroma at a fixed lightness, so a grey brand adds nothing) or a lift of `card`, held to 40% alpha or less. Rejected: a per-palette field override (a value to keep in step with every palette) and a mix of the brand with the canvas (a dark brand darkens a light canvas into a stain) |
| The live light field on showcase surfaces only | Picked over a fluted-glass refraction (busy vertical bands fought the text and the frosted vocabulary, and no CSS still could stand in for it) and an aurora (a band across the top only, nearly invisible in light mode); the field is the app's own light field moving, so its fallback still is exact and every palette retints it |
| The live field on the signed-out home and sign-in only | It repaints every frame while the page is open and the library's frame cap is out of reach from React; a wizard or an invitation stays open for minutes of form work, so there the still does the job at under 1% CPU |
| Empty states: the orbit mark | Picked over a placeholder card grid (generic, implied an add action the callers do not have, and looped) and a tile of the live field (a GPU canvas inside an everyday panel, grainy at 96px, impossible at compact size); the static orbit carries the field's colours at any size and costs nothing |
| Loading: the orbit at spinner size | Over the plain spinner and a gradient arc; it ties loading to the empty mark, keeps the ember to progress, and stays one small SVG |
| Loading a known layout: placeholders in the page's own shape (2026-11-02) | The orbit centred in a ticket, doc, inbox list or channel was swapped for a full layout of a different shape, so every open jumped; bars on the real containers keep the header and the body where they land. The orbit stays for app boot and unknown shapes, where no layout is there to hold |
| Long page titles step down to 24 and 20px and clamp at three lines | Against stepping alone (a sentence-long ticket title still ran six lines at 20px and pushed the body below the fold, and nothing bounds a title's length) and clamping at 28px alone (three lines held about half as many words); the step keeps short titles at full voice and the clamp bounds the rest |
| Bot embeds as status-edged reports, facts as sentences and a state tally (2026-10-28) | As cards (fill, ring, shadow, a label grid and a footer strip) two deploy posts took about 400 of the 750px a channel shows at 1440, a summary spent a 3×3 grid saying "healthy" to report one stopped cache, and the people sat in the bottom third. Without the box and with the facts on a line a deploy is about 90px and a summary names its one problem. Against folding every healthy post to one line behind a chevron (the facts are what people read in a deploy channel, so it traded height for a click on every post) and against dropping the edge (with the box gone it is what marks where a report starts); the leading edge is the topology node's status signal reused, picked earlier over a 2px bar across the top, which read as the accent's decoration rather than state |
| The command palette is one list of two-line rows, its meta under the title, its typed runs at one pitch (2026-10-29) | Against a microheader per result kind ("deploy" spent five headers on six hits, and the row showed only a title and a key while the search also returned the status and the kind), a one-line row with the meta right-aligned at 36px or in fixed 32px columns (the status and kind squeezed long titles, and a fixed rail cut a settings row's place), and the old row with only its baseline fixed. Two lines show every title whole on the first and the key, status and kind on the second, at the cost of about two rows in the 26rem list |
| List pane placeholder: icon, count and the palette shortcut, compact | Against the icon alone (said nothing about the list) and the full empty-state size with a Fraunces headline (read as an empty page beside a full list) |
| The Inbox row: an unread gutter, the title, then the kind icon, summary and time on one meta line (2026-10-29) | Against the 28px tile with a dot on its corner, row dividers and the time beside the title (about 175px of title at the 300px default, so most ticket titles clamped mid-sentence, and unread sat in two columns with the folder dot); the icon on the meta line gives the title about 260px and a crashed service reads in its hue at a glance. Rejected: the icon beside the title (35px less title), a 16px icon centred on both lines (floated off both), a single-line title (cut most titles in half) and a full-width list until a row is picked (the list jumped to 300px on every first open; adopted 2026-10-30, above) |
| A doc's first heading that repeats its title stays | The title and the body are separate fields; hiding a matching heading in a collaborative editor would put the caret in invisible text and show readers and writers different docs, so the author's content is shown as written |
| Runners: one list, a `well-shade` band per machine, pinned while its rows scroll, over one-line runner rows on shared tracks, a column head row, the fleet's health in the header and the queue above the list (2026-10-29) | Against one card per machine (a server tile, three header actions and a People row on every machine put a one-runner machine at about 200px, columns were laid out per card, and the queue sat in a side rail that fell to the bottom of the page at 768) and against bands separated by space alone or a heading over a box per machine (both read as separate pages); the stat well's four figures moved into the header's health line, the trash column and Import into `⋯` menus, and "just now" was dropped, since a connected runner's last seen always reads that |
| Runners: no column head, a server mark on each band, its runners stepped in under the name, the version trailing, and Add runner… in the band's `⋯` (2026-11-26) | A column head over a band read the band as a row with blank Version and Doing cells; a status dot on the band beside a runner's dot made "1 of 1 online" sit beside two green dots; a band Add runner beside the header's repeated the page's primary action on every machine; and with Doing last a short "idle" left a dead run to the row's end. Rejected: a column head repeated under every band (chrome for one or two rows) |
| Plays: every row two lines, the description as the preview of a play whose group names its type; `auto on` keeps its words; the Agent page opens its first play from 1024px (2026-11-26) | One- and two-line rows side by side broke the list's rhythm, a bare bolt and figure at the default pane width said nothing, and an 830px pane holding a 14px "select a play" line read as empty. Rejected: a Fraunces headline in the placeholder (the list pane spec keeps it compact beside a full list) |
| The Agent page is a tab per play type over one tree, rows unfolding in place, and no list pane (2026-11-27) | The owner picked it from prototypes. One left list mixed four play groups, the computers, the ones shared with you and the projects, so a play and an auto play were two clicks and a page apart and nothing said where a run would land; a tab per type with each play's auto plays beneath it shows the whole of what starts by itself at once, the pills name the computers, and an unfolding row keeps the list in view while it is edited. Against a filter tab strip (All, Starts by itself, Only when pressed: a play is one of several, never one of them), a side sheet or dialog per auto play, and a separate play page |
| Runners: what a runner is doing set right against its version; an unused code's line ends where the versions end (2026-11-26) | With doing left in a wide column a short `idle` and the version sat about 450px apart, each aligned to nothing, and a column head was already rejected; set against each other they read as one group at every width. |
| Runners: a runner's dot moved from before its name to beside its state word, and a code's dashed dot with it (2026-11-26) | A green dot before the name answered "connected" while the word at the row's end said `idle`, so one row spoke two state grammars beside the band's one dot-and-word; with the dot beside its word every state on the page reads as a dot and the word it means, and a busy runner no longer shows two dots |
| A machine's commands are Commands… in its band's `⋯`, opening a dialog (2026-11-25) | A root shell on a server is rare and held by few; a band button for it would sit on every machine for everyone who sees one. Against a section folded under the band: it pushed the runner rows down the page and the band is pinned while they scroll. The dialog reuses the computer row's command rows and log dialog, so a command reads the same wherever it ran |
| No side sheets in the web app: a run's log, a meeting, a machine's commands and a container's logs open in a dialog (2026-12-04) | The owner ruled side sheets out. A panel pinned to the right edge ran the full screen height for a few rows, left most of it empty, and was a second overlay shape beside the dialog that every other record already used. Against keeping the sheet for logs alone: a log dialog at 64rem already reads a command's output |
| Topology in lanes, read at a legible zoom (2026-10-29) | The fitted canvas sat near 0.5, where the mono route rows rendered at 6 to 8px, and its automatic layout scattered the hostnames, gateways and services so the left-to-right sentence only held inside each gateway card; at its worst the fit still cut hostnames and drawn nodes off both sides. Fixed lanes, pills level with their rows and a 0.8 floor keep the sentence whole. Against a docked route index listing every hostname (hostnames shown twice, which the hub rows were chosen to avoid) and against anchoring the camera on one lane (the whole sentence fits at 1440). The gateway, service, pill, drawn-node and frame shapes were picked from screenshot variants |
| Topology at a narrow pane: the floor holds, the camera follows the lanes in view (2026-11-26) | At 768 all three lanes need about 0.6 (a 1,050px drawing in a 680px pane), where the 12px route rows render near 7px, the size the lanes decision rejected; so Services stays a pan away, and the camera and header row top-align to the lanes shown instead of the tallest lane, which had left a 300px empty band above the gateway. Pills left-aligned and boxes snapped to one lane edge, because right-aligned pills and boxes 24px apart read as ragged columns |
| Topology service cards: the name on its own line, status and strategy under it, the machine under a rule (2026-10-29) | Replaced the icon tile with the status trailing the name, which squeezed long names at a fixed lane width; the tile stays on the gateway card, the one card whose icon says something |
| Topology network boxes: opaque over the dot grid, and the machine every member shares named once under the box label (2026-10-30) | Against the translucent box, whose dots read as texture behind the cards, and against repeating one machine on every card in the box, which cost a ruled row per card and said nothing new |
| The setup row is a nav row with a warning dot | Against an accent-filled row (it outranked every page title, read as the current page, and sat beside the destructive red on the stack page); the dot says setup is open without taking the accent's "here" |
| Sidebar rows at 13px, about 28px tall, in a 224px sidebar, with sentence-case labels (2026-10-28) | Against 14px rows near 34px tall in 240px under mono uppercase labels: the labels were the most tracked-out, most technical-looking text in the chrome for the least important words, and the tall rows pushed Voice channels to the fold at 900px; the compact rows sit level with the board's 13px card titles and give the panel 16px |
| Sidebar counts and tags are neutral | Against the solid ink pill and a warning-coloured WIP tag (the brightest things in the sidebar for the least important facts); the number being present says unread, and the sidebar keeps its colour for where you are |
| Sidebar: the Workspace section starts folded (2026-10-28) — reversed 2026-11-26: Workspace starts open and Threads starts folded | Folded, the workspace's seven pages hid behind a chevron while the rail showed all of them, and the current one hung under the header as an orphan row; the long Threads list of truncated doc titles was what filled the fold. Before that, against it starting open: with the project's pages listed, the seven workspace pages (Calendar to Configuration, visited a few times a week) pushed every channel under the account row at 900px, where the last one faded half-drawn into the footer; folded, the project and the conversations fit, and a browser that opens it keeps it open |
| Sidebar: Voice channels starts folded, keeping the occupied ones (2026-11-26) | With Workspace open, Channels and Voice channels filled the rest of a 900px sidebar and Direct messages fell below the fold behind a fading "voice channel 1"; an empty voice channel is a place you join, not news, so folded it shows only where someone is |
| Sidebar: places before conversations, one scroll | With the channels first, Board and the project's pages sat below the fold at 860px and the docked workspace pane took a sixth of the height; with fixed-length pages first and the workspace section in the same scroll, every page is visible at a glance and the variable lists grow downwards |
| Permission levels as a segmented strip per domain | The owner found the trailing level dropdowns harder to read and set than the strip, where every rung up to the level fills and the whole list reads at a glance |
| Segmented control: a well with a raised thumb | Against joined outline buttons with an accent fill (read as a toolbar of buttons, the same box as Copy and Download beside it in the logs) and a ghost row with an accent thumb (the same grey block as the section nav's top row, so a filter looked like navigation); the well and card step is the panel's own depth vocabulary, and it reads as one control |
| Section nav in the sidebar's grammar | Against the grey block alone (the sidebar marks where you are with the ember edge, the section nav with nothing, so the two navs on one screen read as unrelated) and a hairline rail with a sliding ember segment (a table of contents, not navigation, and the rows lost their click target) |
| The Roles tab is a matrix of every area by every role (2026-10-29) | Replaces one row per role with a tally of levels ("Delete 16 · Write 6 · Read 3 · None 10") and a chevron for the areas: the counts changed which levels they listed from row to row and never named an area, and one role opened at a time, so two roles could not be compared. The owner picked the matrix over the tally kept in four fixed columns, as two lines or one, from screenshots on the worst-case workspace |
| Access grid ticks are ink and the ember marks an unsaved cell (2026-10-29) | An ember box per tick put 150 ember marks on a worst-case Public channels tab and buried its few exceptions, and an ember ring on an ember box could not show a change. Picked from screenshots over a hairline box and a bare check: an ink check on a 6% cell tint. Public channels marks the hidden role (an ink eye-off) and a seen cell with a quiet eye, since an empty cell gave no sign it could be clicked |
| The Access grids span the panel, the last column taking the spare width (2026-11-26) | A grid spanning the panel with People pinned at its far edge left a 600 to 750px empty band between the roles and People; sizing the card to its columns instead left a 565px empty band beside the card at 1440 and stopped it short of the tab rule. Spanning the panel with People (or Seen by) starting right after the last role closes both |
| Access grid marks are bare: a tick is a plain check, a channel marks only its hidden roles, and every head is one style (2026-11-26) | A filled tint behind every tick and an eye in every seen channel cell made the grid read as rows of identical buttons, the heaviest marks on the page for a yes-or-no state, and a hidden cell differed from a seen one only by its glyph. Plain checks and exception-only eye-offs leave the few marks that say something; mono caps over the name column beside sans role names put two styles on two baselines in one row |
| The Access grids fill the panel and scroll in one box (2026-10-29) | The card used to scroll inside the page, two scrollbars, the save strip below the fold and the names scrolling away with the boxes. A sticky head inside a box that scrolls sideways sticks to that box, so the box became the only scroller rather than syncing a separate head; it is paint-contained, because its sticky cells otherwise widened the page by 210px at 768 |
| Danger zones are rows of action, consequence and an outline button | Against the solid red button in the card (the loudest thing on the page for the rarest action, and the confirm dialog repeated it); the red fill is the dialog's, where deleting is the one thing left to do |
| Settings start on the list pages' left edge, held to a 64rem column (2026-11-26) | Replaces settings centred in a `max-w-5xl` page: at 1440 their title and nav started at x≈339 against x≈257 on Access, Automations and Runners, so the content edge jumped between top-level pages and every design review round flagged it. The column keeps its readable width rather than spanning the panel |
| Project settings lead with the project mark | The sidebar and the board already show the seeded mark; a plain initial on a square in General made the settings look like another project |
| Project settings: one nav level, the section as the title, one list row (2026-10-29) | Against the Board section with its own tab strip (two navigation levels, two at 768 stacked as scrolling rows), a "Settings" title over a card named like the nav row, and each list in its own bordered box inside the card with its colour dot left on some lists and right on others, "no colour" drawn three ways and a count only on Categories. One row with a named count on every list says what a column or type holds and why it can't be removed; its `⋯` waits for hover so a dense list reads as names. The project mark stays on General's first row, the crumb names the project |
| Settings cards: a quiet header, settings as rows | Against the old header band (an 18px title over a full-width rule, so every section read as the same generic form) and the title outside the card (heading on the glass, content in the card: two surfaces for one unit, and a paired card's heading wrapped out of line with its neighbour's); a title flowing into its rows keeps the unit whole and saves the rule |
| Settings type: 16px title, 14px label, 12px muted hint | Replaces the 15px title over 14px descriptions: the title sat one pixel off the dialog title and the description matched the label's size, so a card was two sizes and one weight told them apart, while the field hints beneath the controls were already 12px, a fourth look. Against 13px hints (a pixel under the label does not separate the levels, and it would have meant re-sizing every field hint that already reads at 12px); 12px is the size meta text already uses, and the longest hint in the settings pages (168 characters) still reads as a short paragraph at it |
| Settings save from a strip that is always there | Against a strip that opens when something changes (it pushed every card below it 52px on the first keystroke), a bar floating over the page (detached from the card it saves and covering the next one) and a Save beside the field (fits one field, not a card of them) |
| Save answers in its button, not a toast | Against the toast (it lands a panel away from the click) and a Saved line at the strip's left (opposite the pointer); the button the pointer is on turns into Saved |
| Theme and mode tiles are the app in miniature | Against swatch dots, which named a palette without showing what it changes; the miniature shows the canvas, the panel, text and the accent in that palette and mode |
| Paired computers: a folded row per computer, the setup as one column of provider rows | Against a row that showed every fact and five buttons at once (status, address, version, three provider lines, the token, two delete icons that read alike) and a setup step of three panes' worth of controls beside a transcript pane; one action for the state, the rest a fold or a menu away, keeps every capability with a fraction on screen |
| Computers: a header button opening a dialog with a list beside a detail pane, providers as marks, switch rows for plays, auto plays and terminal (2026-11-27) | The owner picked it from clickable prototypes. Against computers, shared computers and run settings as three groups under the plays in the Agent page's list (they pushed the plays down and buried a computer's own switches in a details box), written model names that a mark says in a glance, and runs at once edited in two places; one dialog on any page keeps the plays list to plays, the three things a computer is told are rows on one card, and each setting has one home |
| Setup: each provider row carries its own switch, model and run, providers run side by side | A separate Options disclosure hid the switches and models from the rows they belonged to, and one run at a time made a person wait on every provider to try one; a row that ends in exactly one thing (an action while it waits on you, else nothing but its state) reads at a glance |
| Add a computer: the command beside the live connection and three named checks | Against numbered install steps above a single "waiting for connection" line (one line cannot say which part is stuck, and the person only ever runs one command) and a progress bar (it says how far, never what to fix); three checks in the order they happen name the part that is stuck and what to do about it |
| Person dialog: a tab per workspace, changes held until Confirm | Several workspaces stacked in one scroll mixed their controls, and applying each change on the spot made the dialog change under the owner; tabs separate the workspaces and Confirm makes the edit one deliberate act |
| Roles as a checklist with a Can't give group, chips on the rows | Against held roles as chips with an × beside an "Add role" menu of checkable roles (the menu hid the full set and every reason until it opened) and the roles as plain muted text on Team rows (read like any other meta line); every role and why one is out of reach shows at once |
| Role dialog: a browser-style tab per area, not stacked sections | Three stacked sections made a 35-row scroll; tabs keep one area in view under a fixed name and footer. The person dialog's tabs, picked over a segmented control (it read as a filter, its 12px labels beside rows of level strips) and line tabs (the idiom for separate jobs addressed by the path) |
| A stack page is ops tabs (Overview, Deploys, Logs) with its configuration behind a Settings tab, Deploy in the header | Against the settings shell for the whole page: the three daily views shared a 12rem section nav with five configuration sections, so logs and the deploy list got about half the width, the deploy action was the last card under every service, and the history repeated a day header on each deploy. A Settings tab holding the section nav is the one place a tab holds a section nav, because a stack is a record you watch first and configure second |
| A body's code block is a `surface-2` well in both modes, its language picker inside the well (2026-10-30) | Against the `#0b0b0b` console on any canvas: on a dark panel it was a quiet box, on a white panel the heaviest thing on the page. The picker sat 10px above the block at 9px in a grey of its own and read as a stray caption |
| Body headings at 20, 18 and 16px, not 26, 21 and 17px | Against the old scale (an `h1` at 26px sat next to the 28px page title and the two read as one level) and 20, 17 and 15px (a 15px `h3` is smaller than the 16px text it opens, so only weight told it from a paragraph); the 1.9em lead-in does the separating the size no longer has to |
| A doc's tickets are a Tickets view beside Doc and Questions, kept in the `?view=` query, and its `…` menu holds only its actions (2026-11-19) | The menu listed every ticket the doc spawned as boxed cards under its actions: at 12 tickets it was taller than the page, at 40 it ran off the window with no scroll, and the cards were not links. A view of the record gives each ticket a 32px linked row with its column mark; the query keeps the pick across a reload and in a shared link where page state lost it, and a query is not a path, so the views stay one page |

### Motion baseline

The primitives carry the numbers; a new surface reuses them instead of
writing its own.

- Page entrance (`usePageEntrance` in `Layout.tsx`, `enterPage` in
  `lib/motion.ts`): when the page (the path's first segment past the
  workspace) changes by a click, the blocks inside its panels rise 6px and
  fade in over 200ms `--ease-out`, the first three 30ms apart, the rest with
  the third. Blocks that mount while the page's data lands (within 400ms) rise
  as they arrive. A block holding an `EnterList` or an `EmptyState`
  (`data-enter-list`, `data-enter-own`) leaves the motion to them; a block
  that runs its own entrance keeps it. A tab, a settings
  section or another record inside the same page does not replay it (Tab and
  section swap, below).
- Tab and section swap (`swapIn` in `lib/motion.ts`, through
  `useSwapEntrance`; `PageTabs` and `SettingsShell` carry it): picked by a
  pointer, the new content comes in 6px from the side of the item it was
  picked from and fades in over 160ms `--ease-out`, sideways under a tab row
  or the section nav's top row, up or down beside its column. Nothing leaves:
  the old content is gone in the same frame, so a click never waits, and the
  transform never moves the layout. A list inside it that would cascade
  arrives with it instead (one entrance per container). A key press swaps at
  once; reduced motion is a 120ms fade.
- Lists (`EnterList`): the rows on screen at mount rise 4px and fade over
  200ms, the first eight 25ms apart, the rest with the eighth; a list of 50 or
  more mounts at once. A row added later (a filter or search bringing it
  back) pops in from 0.97 over 150ms; `arrival="rise"` makes it rise 8px over
  200ms instead, for news (the Inbox). A row React only moved keeps still. A
  row opts out with `data-no-enter` (a board card mounted mid-drag).
- Sliding highlight (`ActiveIndicator`): the sidebar's active row, the
  section nav's block, the line tab row's underline (`TabUnderline`, on
  `PageTabs` and the logs tabs) and every segmented control's thumb each own
  one highlight that slides to the active item, transform only, 200ms
  `--ease-spring`. It sizes to the item and plays back from wherever it was,
  so a click mid-slide carries on. Moving between the sidebar's two navs it
  fades out of one and into the other.
- Overlays (`index.css`, Overlays) move on transitions from `@starting-style`,
  never keyframes, so one reopened mid-close turns back from where it is; a
  closing overlay never takes a click; and one opened or closed from a key
  shows and goes in the same frame (the root's `data-input`, written by
  `lib/motion.ts`). Popovers, menus, hover cards and selects open in 150ms
  and close in 120ms from 0.97 and 4px toward their trigger, from the
  trigger's corner; their opacity lands in 90ms, before the scale settles,
  so the sidebar text never reads through a switcher. A dialog rises 6px from 0.97 over 220ms and leaves in
  150ms to 0.98; its scrim fades on the same clock. A tooltip that
  waited fades in from 0.97 over 125ms; one shown at once beside another
  does not animate; it fades out in 100ms. Toasts keep the library's
  choreography at 250ms `--ease-out` (a stacked toast leaves in 200ms). A
  spinner waits 300ms before it shows. Reduced motion: every overlay fades
  over 150ms in place.
- Disclosure (`.disclosure` with `data-closed`: swimlanes, question rounds;
  `AdvancedFields` does the same with the collapsible's enter and exit):
  opening, the box snaps open and the content fades in as it settles 4px over
  200ms; closing, the content fades out in 120ms and the box shuts after.
  Chevrons turn in 150ms `--ease-standard`. The sidebar's Workspace section (`settleIn`)
  settles its pages in the same way when a click opens it, and shuts at once;
  a key opens it without motion, and it never plays as the sidebar mounts.
- Inline editors (`settle-in`: a role, a category, a branch rule's overrides,
  the new-role, new-type and secret forms): the form that takes a row's place
  or opens under a footer button fades in as it settles 4px over 200ms
  `--ease-out`, the disclosure's own numbers; it closes at once. Reduced
  motion: a 150ms fade.
- A row moved within its list from a menu (a category's Move up or down)
  glides to its new place over the row-removal glide's 200ms `--ease-out`,
  riding over the row it trades with; a drag settles on the same numbers, and a
  move made with a key lands at once.
- Nav rows (`nav-row`: the sidebar, the section nav, the switchers and the
  account row): the hover lift lands at once and lets go over 150ms
  `--ease-standard`, so the highlight is under the pointer the moment it
  arrives and leaves a short trail. Rejected: 150ms both ways (the incoming
  row lagged the pointer as it ran down the list) and no transition (the
  sweep flickered row by row).
- Hover and press: a draggable card lifts 1px with a soft elevated shadow
  (an opacity fade on a pseudo layer), 150ms, on hover-capable pointers only;
  a strip below the card keeps the vacated pixel inside it so the hover never
  flickers. A labelled button presses to 0.97 over 150ms `--ease-out`; an icon
  button answers with its background alone, 120ms. Row hover is a background
  lift only.
- Controls: the switch thumb slides on `--ease-spring`, 200ms. The checkbox
  mark pops in from 0.6 on `--ease-spring-pop` (350ms) and fades out in 150ms;
  a box that loads ticked shows still.
- Progress fills grow from the left with `scaleX`, 300ms `--ease-out` the
  first time they show, then follow a change in 250ms `--ease-standard`.
- Live updates (runner status, execution log, `HealthDot`): reuse the
  `status-pulse` keyframe in `index.css`; no second pulse. A status change
  gets one 150ms `--ease-standard` cross-fade on the affected chip or dot,
  never a full-row re-entrance.
- Command palette: see its pattern above; the one keyboard surface with any
  motion, and only for a pointer open and for results landing late.
- Chat: someone else's message, and the Agent's reply as its stream starts,
  rise 8px and fade in over 200ms (`arrive`); what was on screen when the
  conversation opened never animates. A day divider that arrives with the
  day's first message draws its hairlines outward from the label (`scaleX`,
  320ms `--ease-out`, 40ms in). A confirmed message keeps its pending
  row's identity (`client_key`), so nothing replays when the server answers.
- Board: a ticket that lands in a done-stage column from a working one gets
  a success wash, the `success` hue at 15% fading out over 800ms (400ms under
  reduced motion).
- Empty state (`.empty-state` in `index.css`): a whole-page one turns its
  orbit into place. The outer ring settles from 0.92 (520ms), the dashed one
  turns in from -40° and 0.9 (620ms), the brand and muted dots swing 75° along
  their orbits (700ms, 60 and 100ms in), the disc settles from 0.94 (320ms),
  and the headline, line and action rise 6px over 260ms at 90, 140 and 190ms,
  all `--ease-out`: readable by 350ms, still by 760ms, which a rare first-run
  screen can afford. A compact one fades and rises 4px over 200ms. Reduced
  motion: one 150ms fade.
- Loader hand-off (`LoadingDisplay`, `enterAfterLoader`): content that
  replaces a loader that was on screen rises 6px and fades in over 200ms where
  the loader stood, the page entrance's own numbers, so late data arrives the
  same way as data that landed inside the entrance's 400ms; never a panel,
  and never outside the page frame. The loader itself stays a linear 1.2s
  turn.
- Deploy steps (`DeployStepList`, `stepMotion.ts`): the steps cascade in as
  an `EnterList`. A step that finishes pops its mark from 0.6 on the
  checkbox's `--ease-spring-pop` (350ms) while its rail draws down to the next
  rung (`scaleY` from the top, 260ms `--ease-out`); the next node lights from
  0.85 over 200ms once the rail reaches it (180ms in), the same rail-led order
  as the DNS stepper. Reduced motion: the changed node fades in 150ms.
- Paired elements (overlay and dialog, drawer and backdrop, filter bar and
  result list) share identical duration and easing, or the pair reads as two
  events.
- The one exception to the 150 to 250ms rule beyond the heroes below is the
  phone-connected moment on the Devices tab, because it happens once per
  phone and the list has to answer too: the QR content crossfades to a check
  tile at 800ms `--ease-out` with a 4px blur and 0.98 scale; the new row
  enters Other devices with a 4px rise over 800ms `--ease-out`; and a
  `bg-accent` glow behind it fades out over 5600ms after an 800ms hold.
  Nothing else adopts these numbers.

- Settings save strip (`SettingsSaveBar`): when a value changes, "Unsaved
  changes" and Discard fade in as they settle 4px from the left over 150ms
  `--ease-out` and Save's fill turns `brand` (150ms colour); undoing the change
  plays it back, since it is all transitions. On a save, Save swaps to Saved in
  the same cell (`.swap`): the old label leaves up 6px with a 2px blur as the
  new one rises 6px, 150ms `--ease-out`, the check popping from 0.6 on
  `--ease-spring-pop` (350ms); it holds 1.4s and swaps back. Reduced motion:
  the swap is a 150ms fade, nothing travels.
- Copy (`CopyButton`): the copy icon shrinks to 0.6 and fades with a 2px blur
  over 150ms as the check takes its place on `--ease-spring-pop` (350ms); held
  1.4s, announced as Copied in a status; the label never changes.
- A row leaving a list on request (a signed-out device, `rowGlide`): it fades
  and shrinks to 0.98 over 150ms `--ease-standard`; once it is gone the rows
  under it glide up from where they were, `translate` over 200ms `--ease-out`,
  while the list holds its height and then shuts in one step. Only rows on
  screen glide. Reduced motion: the fade, and the gap closes at once.
- A theme or mode change lands in one frame with every colour transition held
  (`withoutTransitions`); the picked tile's ring changes over 150ms and its
  check pops on `--ease-spring-pop`.

### Motion locks: board, chat and ticket

Each was built as three live variants on the real surface, recorded at 1x
and 0.25x, and picked against the motion character above.

Board drop: decided 2026-10-08.
- Direction: Settle with Swing. Picked up, the card lifts to 1.03 with the
  elevated shadow in 150ms. While dragged it hangs from the point it was
  grabbed and leans with the pointer's horizontal speed, never its position:
  3.5° per px/ms eased into a 5° cap by `tanh`, on a spring of stiffness 200
  and damping ratio 0.45, so it sways back a little when the hand stops and
  rests level when it holds still (`dragTilt.ts`). Dropped, dnd-kit's overlay
  glides onto the slot in 220ms `--ease-out`, coming down to 1 and losing its
  shadow on the way, while the lean eases to level in 200ms, and hands over to
  the card already sitting there in the same frame (the card never
  transitions its opacity, so the handover cannot blink).
- Reduced motion and keyboard drags: no lean, and reduced motion drops the
  lift scale too; the glide stays (the card has to reach its slot), the done
  wash stays as a fade.
- Rejected: Lean (the same speed lean about the card's centre, critically
  damped, 4° cap) and Settle with no lean were tried beside Swing on the live
  board and passed over. Land (a tilted card that levels as it glides, then a 1.04 and
  -1.2° settle on a bouncy spring) took two stages and about 440ms and read as
  playful on the gesture the board is used for all day. Snap and ring (a 160ms
  snap, then a brand ring fading over 600ms) put the accent on something that
  isn't action, focus or selection, and the ring read as the card having
  focus.

Sending a chat message: decided 2026-10-08.
- Direction: Rise. Your message rises 12px into place over 240ms
  `--ease-out` while its bubble grows from 0.96 out of its bottom-right
  corner; nothing waits on it, the composer clears at once.
- Reduced motion: a 150ms fade.
- Rejected: composer to bubble (the bubble leaves from where the text was
  typed and travels to its place) crossed the whole panel, over 1000px at
  1440, on an action repeated dozens of times an hour. Slide and glow (a
  180ms slide, then a brand halo fading over 600ms) lingered on every message
  and animated a paint property.

Opening a ticket from the board: decided 2026-10-08.
- Direction: the standard page entrance; nothing extra.
- Rejected: title morph (a view transition carrying the card's title into
  the page title) cross-faded the whole page meanwhile, so the board and the
  ticket's two panels showed through each other for 200ms, and it froze input
  for the transition and depended on the ticket being cached. Panels grow
  (the ticket's panels scale from 0.98 out of the card's spot) moved the
  panels, which never move on a route change, and 0.98 was too small to read
  as coming from the card.

Agent's live step: decided 2026-10-15, moved 2026-11-02.
- Direction: a highlight sweeps left across the step's muted label, 2s a
  pass, linear, looping while the step runs; steps that join the open fold
  settle in 4px over 200ms (`settle-in`); the loader on the step's row spins.
- Since 2026-11-02 the label is the last line of the turn's feed rather than
  its header, which reads "Working for": the owner picked the feed (the
  Agent's sentences as prose between one-line tool runs) over a rail and a
  latest-update-only view, for reading what the Agent is doing as it says it.
  Each run line still opens to its commands.
- Reduced motion: the label sits still in `muted-foreground`.
- Rejected: task cards (a bordered card per turn with the live step as its
  title and the steps on a rail) put a box around every turn of a long run;
  a timeline (the Agent's sentences as nodes, the steps behind an icon count
  line, a dotted orb for the live node) hid the commands a reader checks
  first. Both were built on seeded data beside this one and judged by the
  owner.

### Motion locks: lists, states and feedback

Decided 2026-10-09 without the owner in the loop: each built as two to four
live variants on the real surface with seeded data, scrubbed frame by frame
and recorded at 1x and 0.25x, and judged against the baseline above.

Command palette.
- Open and close: no motion from a key (⌘K, Escape, Enter) or a pick, the
  dialog clock from the Search row. Rejected: the dialog clock for every open
  (on Escape or Enter the closing scrim covered the page for 150ms and ate
  the next click, and on a pick it faded over the arriving page) and a
  quicker 120ms clock for both (the same problem, shorter).
- Results: rows that join after opening fade in over 120ms. Rejected: no
  motion (a search landing popped six rows at once) and a pop from 0.97 (a
  full-width row scaling from its centre shifted its text sideways).
- Active row: still jumps. Rejected: a sliding highlight on pointer moves,
  which trailed the cursor and split from the brand icon and enter mark that
  jump with it.

Empty state and loader.
- Entrance: the orbit turns into place (above). Rejected: the block's plain
  fade and 4px rise (it also doubled with the page entrance's rise of the
  block around it) and a quiet stagger of mark, headline, line and action
  (correct and forgettable; the mark's motion is what says it is an orbit).
- Loader idle: unchanged, linear. Rejected: a two-dot comet tail (a smear at
  16px) and an eased turn (it slowed at the top of every turn, which read as
  the load stalling).
- Hand-off: the rise. Rejected: a snap (content popped where the loader
  was) and an opacity-only fade (a second arrival vocabulary beside the page
  entrance's rise).

Deploy steps.
- Rail-led (above). Rejected: everything at once (the check, the rail colour
  and the next spinner changed in the same frame and the timeline lost its
  sense of order). A deploy changes step a few times a day, so the 440ms
  hand-down is affordable.

Inbox.
- Unread dot: shrinks and fades over 150ms, in step with the title losing
  weight. Rejected: dropping it (nothing showed what the click changed) and
  a 300ms fade (a grey dot lingered after the title had already gone read).
- Selection: unchanged colour crossfade. Rejected: the sidebar's sliding
  highlight, which slid a full-width box across the hairline rows on an
  action repeated through a whole triage, and which the Docs list pane the
  Inbox mirrors does not use.

Chat day divider.
- Hairlines draw outward from the label. Rejected: riding in with the
  message (nothing marked that a new day had begun). It happens once a day.

Sidebar.
- Active indicator: unchanged; at 0.1x it carries the longest jump (Docs to
  Configuration, about 240px) cleanly in 200ms.
- Workspace fold: the disclosure's 4px settle on open. Rejected: a snap (the
  pages popped in under the header) and a 25ms cascade per page (a list
  entrance in the nav, a second vocabulary for opening a section).

Settings save. Decided 2026-10-09 from four variants on the real card.
- Always there: the strip never moves; a change wakes Discard, the note and
  Save. Rejected: a strip that opens as a disclosure (the box snapped 52px open
  on the first keystroke and pushed every card below it), a bar floating at the
  foot of the page (rose 12px over the next card and no longer said which card
  it saved), and a Save that pops in beside the field (works for one field, not
  for Profile's two).
- Success: Save turns into Saved in place. Rejected: the toast (lands at the
  screen's corner, a panel away from the click) and a Saved line where
  "Unsaved changes" was (the far side of the strip from the pointer).

Removing a row. Glide. Rejected: a fade then a snap (the rows under it jumped
a row's height in one frame) and a collapse that shut the row's box after its
fade (the same jump, a frame later). The list's box holds its height until
the glide ends: shrinking it at once let the last row slide up from outside it
and be clipped.

Copy. Icon swap. Rejected: the label turning into Copied (the button kept the
long label's width, so "Copied" floated in a half-empty button) and a Copied
bubble over the icon (covered the text above a 14px icon at the top of a card).

Theme switch. One frame. Rejected: the new palette spreading as a circle from
the picked tile through a view transition (built and tuned at 320, 400 and
480ms; it read well, but capturing the page froze 180ms and the reveal dropped
about fifteen frames in a headless measurement with no throttle, 300ms and
twelve 67ms frames under 4x) and a crossfade through the same view transition
(the same capture cost). Holding the colour transitions while the palette
changes took the instant swap from about ten frames over budget to one under
a 4x throttle.

Toasts, dialogs, popovers, menus: on the baseline's clocks, moving as
Motion locks: overlays sets out; no overlay carries an unnamed transition
list.

### Motion locks: overlays

Decided 2026-10-09 without the owner in the loop, each built as three or four
live variants on the real surface, judged from frame strips seeked to fixed
times (0 to 300ms), interrupted open-close-open strips and 1x and 0.25x
recordings.

Mechanism: transitions with an empty hold animation. Rejected: the
keyframes (`animate-in`/`animate-out`) every overlay used, which restart from
their first frame when an overlay reopens mid-close, and whose closing scrim
caught clicks for 150ms because Radix writes `pointer-events: auto` inline.

Dialog: centred, rising 6px from 0.97 (220ms in, 150ms out). Rejected: from
the trigger (0.9 from the click point: a 32rem panel travelling diagonally
from a corner button, and no trigger left to point at when a menu item
opened it), a bounce-free spring rise (320ms; still nine tenths transparent
at 50ms, so the form read late) and materialize (a 6px blur clearing: mush
for the first 50ms and a filter on the largest surface over a 24px backdrop
blur). Tuning: the plain 0.97 scale against the 6px rise; the rise matches
the page entrance's vocabulary for arriving. The confirmation dialog runs the
same clock: it is the same family.

Menus: 0.97 and 4px toward the trigger, kept. Rejected: 0.9 from the trigger
(read as a zoom on something opened tens of times a day), a clip reveal (a
curtain with no origin point, and the clip cut the shadow) and a spring
(half transparent at 50ms).

Toasts: unchanged at 250ms `--ease-out`. Rejected: the library's 400ms
`ease` (a stack shuffle that lingered) and the drawer curve at 350ms (slower
than the dialog family beside it).

Look. Dialog surface: the palette's glass with a footer tray over a
canvas-coloured scrim. Rejected: hairlines under the header and over the
footer (an empty band on a dialog with no body; and the glass over a black
scrim turned grey in light mode) and an opaque card (lost the frosted
language the panels speak). Menus: the glass at 8px with 32px rows on a 4px
corner. Rejected: a solid panel with 36px rows and inset rules (a three-item
menu a quarter taller; the inset rule read as a gap) and the palette's
brand edge on the highlighted row (the accent on a pointer hover). Focus: the
ink outline. Rejected: the ember drawn as a 2px inset border (still read as
an error) and an ink border with a soft halo (a focused field in error was
barely different from one unfocused). Destructive button: white on a deeper
red. Rejected: a tinted outline (too quiet for the act it confirms) and the
coral with dark ink (the ember's twin beside the primary).

### Motion locks: navigation

Decided 2026-10-09 without the owner in the loop, each built as live
variants on the seeded app, recorded at 1x and 0.25x with frame strips at
0.1x, and judged against the baseline.

Sliding highlight (underline, segmented thumb, section nav block).
- Unchanged: transform only, 200ms `--ease-spring`, interruptible from where
  it is; a key moves it at once. Rejected: a crossfade (the old mark vanished
  and the new one faded in, so nothing said where the selection went) and a
  stretch that reaches the new item before letting go of the old (it
  underlined every tab in between for 260ms, ran past the label's own
  change, and on a two-sided control read as both sides chosen).

Tab and section swap.
- Directional: 6px from the picked item's side and a fade, 160ms
  `--ease-out`, enter only. Rejected: none (the card's content popped with
  nothing tying it to the row above), an opacity fade alone (every switch
  blinked to an empty card for a frame or two), a 4px rise (the page
  entrance's vocabulary on an act that is not a page change), and a 2px blur
  crossfade (a filter on a whole card for no gain). Tuned against 8px over
  200ms and 12px over 220ms, which read as travel on an act repeated through
  a whole settings session.

Sidebar collapse.
- A 68px rail that keeps every icon in place, layout swapped in one step,
  labels wiped in by a clip-path on open (220ms `--ease-out`), close snaps.
  Rejected: animating the width (every frame relaid the board and re-truncated
  the switcher names; 4x CPU throttle p95 16ms against 2.5ms for the wipe)
  and gliding the page beside it (moved the frosted panels, which never move,
  and its backdrop re-blur peaked at 130ms frames). Measured on the board at
  1440 under a 4x throttle: the toggle's own render and layout costs 165 to
  640ms whichever variant runs, and is the thing to make cheaper next.

Nav row hover: lands at once, lets go over 150ms (Motion baseline).

Switchers: the overlay clock (Motion locks: overlays), from the
trigger's corner, with the trigger holding its pressed fill while the menu
is open so the menu reads as coming from it.

### Motion locks: settings sections

Decided 2026-10-09 without the owner in the loop, each built as live
variants in Configuration's Roles card and the Categories card with seeded
roles and categories, recorded at 1x and 0.25x with frame strips at 0.1x.

Opening a role's areas.
- The disclosure (box snaps, content fades in settling 4px over 200ms, out in
  120ms). Rejected: a clip-path wipe from the top (a curtain on a short
  reveal, and the lower rows popped in at its end), a 12ms cascade of the
  domain rows (37 rows trickled in over 340ms, a list entrance inside a
  disclosure) and a snap (only the chevron said anything opened). Tuned
  against 2px over 160ms and 8px over 240ms, which were indistinguishable at
  1x and 8px read as a drop at 0.25x.

Opening an inline editor.
- Settle in (above). Rejected: a pop from 0.98 out of the row's top (a
  full-width form scaling shifted its text at the edges), a 4px blur fade (a
  blurred field read as loading) and a snap (a form 600px taller than its
  row appeared in one frame with nothing tying it to the row).

Moving a category from its menu.
- Glide (above). Rejected: a snap (the two names traded places in one frame
  and the eye had to re-read the list to find the row it moved) and a fade of
  the two rows that traded (said which rows changed, not where the row went,
  and the row under the menu vanished from under the pointer).

Removing a row, and saving a card: the shared locks (Removing a row,
Settings save, in Motion locks: lists, states and feedback) apply to roles, plays, categories, repositories, exposures,
secrets and the workspace, template and automation configuration cards. A
Motion `layout` glide on a bounce-free spring was built first and lost to the
shared glide only for being a second vocabulary for the same act.

## Public site

The public site in `website/`: the home page, the changelog, the
docs pages and the 404. It is built mobile first at 320, 375 and 414px and
verified at 320, 375, 414 and 768px, the docs pages at 1024 and 1440px too,
in both schemes.

Every site decision below was made on 2026-10-09 without the owner in the
loop: each built as live variants on the real, built pages (the roadmap and
changelog with real release data), shot at 320 to 1440px in both schemes, and
the motion judged from frame strips at 0.1x and recordings at 1x and 0.25x.

### What the site adapts

The site shares the tokens under the app's names, the `type-display`
settings, the accent's roles, ink focus, status hues, the radii, and the app's
sheet, dialog, palette, sliding-highlight and copy clocks. It adapts these,
each for a reason recorded below:

- Reading text sits on the canvas, with no panel and no sheet, and the light
  field shows only beside the reading column from 1280px.
- Prose links are ink with a `brand` underline, not `brand` text.
- The header is the canvas colour with a hairline foot, not frosted.
- Fraunces ships as one pinned file, and the landing pages set their section
  titles in it.
- Code blocks are a console in both modes.
- Each docs page is a full page load, so the docs sidebar's active row stays
  still.
- The home page and the footer have dark bands that stay near-black in both
  schemes, and the home page alone runs a scene and scroll reveals (Home page,
  Site motion).

### Site tokens and type

Tokens. `website/src/styles/tokens.css` holds the app's values under the app's
names (`--background`, `--surface-2`, `--card`, `--popover`, `--foreground`,
`--muted-foreground`, `--accent`, `--brand`, `--brand-foreground`, `--brand-tint`,
`--border`, `--input`, `--focus`, `--scrollbar`, the status hues, the panel and
field values, the shadows, `--shape-*` and the curves, plus the docs console's
`--console-*`) and maps Fumadocs' `--color-fd-*` onto
them: `fd-primary` is the ink, as the app's `primary`; `fd-ring` is `focus`;
`fd-overlay` is the dialog scrim (the canvas at 60%). Colours are written once
with `light-dark()`; shadows, which change geometry between modes, are
restated for light. The scheme follows the system until the header's toggle
sets `.light` or `.dark` on `<html>`, which a head script restores before
first paint. Selection is `brand` at 32%, as in the app. The ember holds the
app's roles here too: the primary action (the home page's copy button, the
404's Open the docs), the active nav marker (header and docs sidebar),
selection, and the link underline. Pages add no tokens of their own: the
home page's `--night-*` and `--paper-*` sets (its dark and paper bands) live in
`tokens.css` with the rest. A dark band sets `color-scheme: dark`, so
the shared tokens inside it resolve to their dark values in either scheme.

Fraunces. Docs titles, the changelog and the 404 use `.type-display` (the
app's settings). The home page sets its headlines in Inter (Home page).

- A docs title is 28px on a phone and 32px from 768px. Rejected: 28px
  everywhere (small against the 18px lede under it) and 40px (a showcase size
  on a page people read in sequence).
- A changelog hero headline is 36px rising to 56px from 1100px.
- The 404's "Page not found" is 32px, 40px from 768px.

The face ships as one file, `fraunces-display-latin.woff2`: the Latin build
with weight 560, SOFT 50 and WONK 1 pinned and optical sizing kept, 34KB
against the package's 121KB, so it renders exactly as the app's settings do.
Mobile Lighthouse on the built home page, three serial runs each, median:

| Variant | Score | LCP | Other |
|---|---|---|---|
| Full file, preloaded | 94 | 3.08s | |
| Full file, not preloaded | 94 | 2.93s | FCP 1.95s, CLS 0.035 from the swap |
| Full file, `font-display: optional` | 93 | 3.08s | |
| No Fraunces at all | 98 | 2.25s | |
| Pinned file, not preloaded | 97 | 2.40s | CLS 0.035 |
| Pinned file, preloaded with `swap` | 98 | 2.40s | FCP 1.20s, CLS 0 |

The pinned file, preloaded, is the pick: the same score as no display face,
and no layout shift. Its cost: any weight but 560 renders at 560, which the
type rule already forbids.

### Site chrome

Header. One header on every page: the wordmark, then from 768px Docs and
Changelog as words, docs search (an icon below 1024px, the field from
there), GitHub as an icon button and the theme toggle. No button in `brand`:
the home page's install block is the call to action, and a header button
repeated it on pages where nobody was about to install. The current page is
ink with a 2px `brand` edge along the header's foot. Rejected: the section
nav's `bg-accent` block (read as a button) and ink text alone (the current
page barely differed from the rest). The header is the canvas colour with a
hairline foot, not frosted: text scrolls under it all the time, and nothing
may move behind a blur. The home page is the one exception: its header lies
over the near-black hero, transparent and dark in both schemes, and scrolls
away with it; beside the icons sits an Install link, an uppercase outline
pill that jumps to the closing install and takes the header's 44px to hit.

Header icons, per [Icons over words](#icons-over-words). GitHub, theme,
search and menu are each a 44px ghost icon button, muted until hovered, with
an `aria-label` and a native `title` tooltip of the same words. The filled
GitHub mark is 16px beside the 18px stroked icons. GitHub goes before the
theme toggle: the toggle is a setting and ends the row. Rejected: GitHub
after the toggle (the setting landed between two destinations), the GitHub
icon in the phone bar too (four icons beside the wordmark on a docs page at
320px; it fit, but the menu already lists it), and the mark in ink (the
filled shape outweighed every other control).

Phone menu. Below 768px every page shows the wordmark, search on docs pages,
the theme toggle and a menu button. The menu is one sheet everywhere: a solid
`popover` sheet, 8px from the right edge at 12px, up to 320px wide (a fixed
box's percentage, so a classic scrollbar never sits over it), over the dialog
scrim. On the landing pages it is a `<dialog>` holding Docs,
Changelog and GitHub, as tall as its links; on docs pages it is the sidebar
drawer, one scroller holding the page tree and then, after a hairline,
Changelog and GitHub. Its close mark sits on the first row and stays
there as the tree scrolls, over a fade that shows once the tree has moved; the
list fades into the sheet's foot over 40px while there is more below, and the
hairline over the links is inset the same on both sides. Docs is left out
there: the tree starts with the docs home, so the drawer shows one current
mark. GitHub is a row like the others with its mark before the word.
Rows are 44px, the current one the app's current row
(`brand-tint`, an ink label at 500, the 2px `brand` edge 8px in); its close
mark is an X on both. Rejected: the frosted sheet (the app made panels and
dialogs opaque on 2026-11-02), the links pinned as the drawer's foot (at 812px
tall they took 211px and cut the tree under a group label, with Docs a second
current mark beside the open page) and `bg-accent` for the current row (the
same fill as the hover).

Theme toggle. A 44px ghost icon button showing the mode you are in (moon in
dark, sun in light). The palette lands in one frame with every colour
transition held, as in the app.

404. The app's error page: the light field at half strength fading out
toward the footer, the orbit mark around a compass, "Page not found" in
Fraunces, one muted line, then Open the docs in `brand` and Home as an
outline button.

### Docs pages

Reading surface. Docs text sits on the canvas with no panel and no sheet. The
light field shows only from 1280px, at half strength and with its warm and
cool glows only, where they fall beside the reading column (behind the
sidebar and the on-this-page rail). Rejected: the field at every width (at
375px its blue and pink glows sat behind body text), a sheet
behind the article (narrowed the phone measure by 16px a side, and put the
console code blocks in a box inside a box) and a frosted panel for the whole
page (the panel stopped at the rail and doubled the edges on a page that is
all reading).

Links. Prose links are ink with a 1px `brand` underline 3px below, 2px on
hover. Rejected: `brand` text, as the app's prose links (4.3:1 on the light
canvas, under the 4.5:1 body text needs; it passes only on the app's white
sheet) and a 2px underline at rest (heavy in a paragraph with several links).

Reading column. The text holds a 42rem (672px) measure at every width, Inter
16px at 1.7, `h2` 24px and `h3` 18px at 600. The on-this-page rail sits 64px
after it, and the layout (sidebar, column, rail) is centred in the width left
over, so a wide window grows the margins, never the line; from 1280px the
rail's 268px counts on a page without one too, so the docs home keeps the
sidebar where every article has it. A heading jumped to lands 16px under the
header (and under the on-this-page bar below 1280px).
Rejected: the column at the library's 900px (about 100 characters a line at
1440px, the lede wrapping around Copy page).

Heading. The page's group in Inter 13px muted on one row with Copy page at
its end, then the Fraunces title and its muted lede (16px, 18px from 768px)
12px under it, both on the full measure. Rejected: Copy page beside the title
(it narrowed the title and the lede wrapped around it) and the group in mono
(mono is for technical data, and a group name is not).

Docs sidebar. The app sidebar's grammar on the canvas: the docs home as the
first row, above the groups, so it is marked when open; group labels in Inter
12px at 500, muted and sentence case, with no icon, as the app's sidebar
labels; 14px muted rows with the `bg-accent/60` hover that lands at once and
lets go over 150ms; the open page the app's current row (`brand-tint`, an ink
label at 500, the 2px `brand` edge 8px in from its top and bottom), 32px
rows on a desktop and 44px in the phone drawer. Rejected: 36px desktop rows
(the first screen at 1440px lost a group of reach), mono uppercase tracked
group labels (a fourth voice beside the title, the body and the code, and
the app had already moved its sidebar labels to sentence case)
and the open page in `bg-accent`
(the hover's own fill, so the open page read as a hovered row).

On this page. The rail beside the column from 1280px and the bar under the
header below it list the page's `h2` and `h3` (an `h3` 12px further in) at
13/20 muted, on a straight 1px `border` hairline; the one section in view
(the first heading inside the viewport) is ink with a 2px ink thumb over the
hairline beside it. "On this page" is Inter 12px at 500, level with the
heading's group row. The bar below 1280px is opaque, as the header is, and
names the section in view with its chevron. Rejected: the library's rail (a
line that curved at every depth change, an ember dot for a thumb, and every
heading in view marked at once), an ember thumb (the open page in the sidebar
is the screen's one ember "here") and the bar's progress ring (it read as a
loading spinner).

Code. A console in both modes: `console` (`#0b0b0b`) in a `console-edge`
(`#232323`) hairline, 8px, `console-ink` 13px mono at 1.65 with 16px padding,
emphasis from a grey ramp (keywords `#f5f5f5`, strings and arguments at the
console ink, comments and punctuation `#7c7c7c`, comments italic; the ramp
lives in `website/src/lib/shiki-mono.ts`). Every block carries a copy button,
built into the page at build time: a 32px ghost icon in `console-control`,
centred on the first line, with the home page's icon swap and "Copied"
announcement. A line wider than the block scrolls inside it, its cut edge
fading out before the copy button until the end is reached; the 6px thumb shows
on a mouse and no bar on a touch screen. Below 768px a shell command (`sh`,
`powershell`) wraps instead, each piece on the line's 16px inset, so the whole
command reads before it is run. Rejected: strings at `#a3a3a3` (the install
URL, the part a careful reader checks, read dimmer than `curl`), comments and
punctuation at `#737373` (4.15:1 on the console, under 4.5:1), a `brand` copy
button (the ember is the home page's one primary action, not a mark on every
block), ember keywords (the accent on something that is not an action; YAML
keys read as links) and the app's editor hues (green strings read as success
and indigo as a second accent on a reading page). Astro's own highlighter is
off so the docs highlighter sees each block's language; with it on, every block
rendered as plain text.

Tables and inline code. Tables are the app's ruled data: collapsed, no box
and no fill, a hairline under each row, a muted 13px header that does not
wrap over a stronger rule, tabular figures; a table wider than the column
scrolls sideways. Code in a cell is bare mono that never breaks. Inline code
in prose is mono at 0.85em on `muted` with a hairline, its chip drawn on both
halves when a line break cuts it. The docs content has no callouts or
blockquotes; a blockquote takes the app's 2px rule in `foreground` at 25%.
Rejected: separate borders (the library's `border-collapse: separate`
swallowed the row rules, so tables read as filled boxes).

Docs home. Each group is a list of rows on the canvas under its name (Inter
13px at 500, muted): the page's title in Inter 15px at 500 over its
description in 13px muted, a hairline under each row; from 1024px the list
flows down two columns, each a stack of its own, so a row is as tall as its
own text. A row's title takes the `brand` underline under the pointer,
and a press fills the row with `accent`. Picked by the owner on 2026-11-04
from four built variants. The rows take the index from 5,197px to 4,181px tall
at 375px; at 1440px it grows from 2,253px to 2,732px, two columns in the
reading measure against four card columns. Rejected: two columns sharing grid
rows (a row took the height of the page beside it, up to 40px of dead space),
the app's card per page (a box per item where rows already separate), one
card per group of hairline rows (the owner chose the lighter rows) and
one-line rows in a card (long descriptions cut at 1440px).

Copy page. A quiet 28px outline control (`border` hairline, muted text,
6px) at the end of the heading's group row.

Search. The app's command palette: a solid `popover` at 12px over the dialog
scrim, 40rem wide, hung at 14% of the viewport from 768px. It searches headings
and paragraphs, never table rows; a page shows at most three hits, one per
section. A hit is the palette's two-line 48px row: the section's heading in
14px ink at 500 with its page muted after it, then a one-line excerpt from a
few words before the first match. A section name never shrinks: it takes what
its page name leaves and at least 75% of the line, so its page stays named and
gives way first; a hit in a page's intro names the page once. A match is ink at
600 to the end of its word, with no underline or fill, and the active row is
the palette's (`accent`, the 2px `brand` edge). A page that matched by its
title alone keeps its description as the second line; a page whose only hits
were table rows is left out. The list fades into the dialog's foot over 40px
while more lies below. Pages whose title matches come before pages that matched
in their text. On a touch screen the close control is a 44px X, not the Esc
keycap. Nothing found reads "No results for" and the query in mono, over the
docs home, Install and Upgrade as rows to start from. Picked by the owner on
2026-11-04 from four built variants. Rejected: the library's results (a hit was
a whole paragraph or a flattened table row, every match underlined), hits
grouped under a page row (fewer hits fit) and one-line rows without an excerpt
(nothing said why a section matched).

### Home page

The home page (`website/src/pages/index.astro`, `website/src/styles/home.css`)
was rebuilt on 2026-12-07 from one finished landing page adopted whole (its
type, layout, effects and motion together) and kept in the site's own
near-black and ember, made Nexul's own with its words and its screenshots.
The values below are the build's.

System.
- Type: Inter at 600 for every headline, tight: the hero 44px at 320, 64 from
  768, 84 from 1024 (line-height 0.9, tracking -0.04em), clipped to a gradient
  from white into a warm tint of the ember; section titles 40, 56 and 80px
  (0.9, -0.05em). Body 16 to 18px. Fraunces stays off the home page.
- Colour: the hero, your servers and the close are near-black (`--night`,
  `--night-raised`) in both schemes; the paper bands (`--paper`) are light
  grey in light mode and the canvas in dark. The ember is the primary action
  (the Install pill's glow and the copy button), the beam, the icon tiles and
  the lit frames.
- Lines: an uppercase outline pill in the header; a light pill whose right end
  burns ember for the hero's action; 14px dark tiles; frames lit along their
  edges.

Sections, in order.
- The hero: the headline, lede and Install pill top right; under them the
  Accounts board in a frame the beam lands on; then a row naming Nexul's
  areas, each a link to its guide page.
- One feature, from spec to rollout (paper): the passkey feature's four
  screens as a bento of dark tiles, 4 + 8 and 7 + 5 of twelve columns from
  1024, each shot fading into its caption.
- Agents work in it. As you. (paper): the example transcript on a lit stage,
  then three points with ember icon tiles.
- Keep your work. Own where it runs. (darker band): the deploy in a frame lit
  ember along its top over a halftone halo, then the guide's six areas as a
  three-by-two grid of icon points.
- One command on your server (dark): an ember-ringed orb with the Nexul mark
  beside the install block, two streaks of light crossing behind it.

The hero moment, the beam (`src/lib/beam.ts`). A shaft of light falls onto the
board's frame: a hairline core in a soft column that flares into a white-hot
tent over its last couple of hundred pixels, fringed in ember, over a dotted
skirt, in drifting ember smoke that leans away from the copy; where it lands
a bright line runs along the frame's top edge toward its right corner and a
rim lights down the right side. One fragment shader, plain WebGL, at most 1.5x
device pixels, screen-blended so it only adds light. The flare and cloud
narrow with the screen. The shaft lands at 0.31 of the frame, and below 1024px
further left (0.22, then 0.14, then 0.06) and starts under the header, so it
never crosses the copy. Rejected: a pre-rendered video (bytes, and no way to
keep it on the frame's edge at every width).

Showing the product. 2x shots of the seeded Northwind workspace; every shot
follows passkey sign-in in the Accounts project; seeded people show their
avatar fills. Each one sits on a dark stage (the hero frame, the bento tiles,
the agents room, the lit frame), so the page shows the app's dark screens in
both schemes: a light screen fading into a dark stage read as a grey band.

### Changelog

`website/src/styles/pages.css` holds the rules.

Page hero. A microheader eyebrow, the headline in Fraunces, a muted lede whose
links take the prose-link role (`--color-fd-primary`). The hero matches the
width of the content under it, so both start on one edge.

Changelog.
- One row per release: a leading chevron, the version in 15px mono, the date
  and the change count in 12px mono, the newest marked Latest and open; the
  rest are closed `<details>`. From 768px the version holds a 9.5rem gutter
  and the changes align under the date. Below it, the date and count drop to a
  second line. Rejected: each release as a card (a box per row, against the
  row rule) and the full open list (one long wall).
- Changes keep the pull request titles; Dependabot's bumps sit last under a
  "Dependency updates" microheader, muted. Grouping by verb was rejected: only
  5 of 469 titles start with Fix, so a Fixes group would have been mostly
  wrong.
- Each release is a permalink (`/changelog/#v0.3.31-beta`), from its Link in
  the meta row; landing on one opens it.

### Site motion

Shared layer: the header, menu, docs and 404.
- Phone menu: the app's sheet clock, sliding in from its edge 300ms on
  `--ease-drawer` and out in 220ms `--ease-out`, the scrim fading on the same
  clock; instant when opened or closed from a key. The dialog runs it as
  transitions with `@starting-style`, so a menu reopened mid-close turns back;
  the docs drawer runs the same numbers as keyframes, which its library waits
  for before it unmounts. Rejected: the menus' pop (0.97 and 4px from the top
  right, 150ms; it read as a dropdown, and a 0.97 scale on the full-height
  docs drawer read as a zoom) and a fade alone (nothing said where the sheet
  came from).
- Theme toggle: the page in one frame; the icon swaps as the app's copy
  button does (the old icon shrinks to 0.6 and blurs 2px out over 150ms as
  the new one pops in on `--ease-spring-pop`, 350ms). Rejected: an instant
  icon (nothing confirmed the click on a page that changed all at once) and
  the library's view-transition crossfade (the whole page passed through a
  grey wash for 250ms, and the app measured its capture freezing 180ms).
- Docs sidebar active row: still. Each docs page is a full page load, so the
  app's sliding highlight has no element to carry. Rejected: a cross-document
  view transition sliding the ember edge (200ms `--ease-spring`; the edge
  travelled while its row's block landed at once, so the two split, and a
  snapshot covered the page while it ran) and the edge growing in on arrival
  (replayed on every page load, decoration on the most frequent act in the
  docs).
- Search: from a pointer, the app's dialog clock (rising 6px from 0.97 over
  220ms `--ease-out`, out in 150ms to 0.98, the scrim on the same clock);
  from a key (Ctrl K, /) it shows and goes in the same frame. Rejected: the
  library's default (from 1.06 over 300ms: the box bloomed toward the reader,
  half transparent over a page not yet dimmed) and no motion from a pointer
  (the palette popped over an undimmed page).
- Reduced motion: the menu, drawer and search fade over 150ms in place;
  everything else the docs move lands at its end state; the theme icon swap
  keeps its fade without the scale and blur; the 404's orbit becomes one
  150ms fade.
- Under a 4x CPU throttle at 375px the landing menu held 16.7ms frames; the
  docs drawer and search hit a 33ms p95 from mounting their React trees in the
  first frame, not from the slide.

Home page.
- The beam drops from the top of the page to the frame over 1.1s and its
  light runs along the frame's edge over 0.9s after it, both easing out; then
  the smoke drifts and the core flickers faintly. The orb's ring turns once
  every 18s. The text never moves.
- Each block below the hero fades up 24px over 0.8s once as it enters.
- Reduced motion: no scene (the CSS beam stands in), every block at its end
  state, the ring still.
- Platform switch and copy keep the app's clocks: the sliding highlight
  (200ms `--ease-spring`), the command's 6px tab swap (160ms `--ease-out`),
  the copy icon swap held 1.4s and announced as Copied; a key acts at once.

Changelog.
- A release opening: the disclosure (the box snaps open, the content fades in
  as it settles 4px over 200ms `--ease-out`; closing, it fades out in 120ms and
  the box shuts after), built on `::details-content` with `content-visibility`
  as a discrete transition; a browser without it snaps. Chevron turns 90° in
  150ms `--ease-standard`. Rejected: a snap (only the chevron said anything
  opened) and a height animation with `interpolate-size` (the rows below glide,
  but every frame re-lays the page: 89 layouts across six toggles of the
  33-change release under a 4x CPU throttle against 7 for the disclosure, 2.5
  times the layout time, growing with the page; the app's rule is that a box
  changing size snaps). A grid-rows height animation was not built: it costs
  the same layout per frame.
- A jump to a release lands at once and its heading row
  takes a wash, `foreground` at 9% fading out over 900ms `--ease-out`.
  Rejected: native smooth scrolling (about 800ms to travel 1850px at 375px,
  its curve out of our hands, and it delays reading on every keyboard jump)
  and smooth scrolling plus the wash (slower still).
- Reduced motion: the release content fades in 150ms with no travel, and the
  wash shortens to 400ms.

### Pages for people with no account

The Go server renders the pages a stranger opens from a link, mostly on a
phone with no app to fall back on: the intake form
(`internal/tickets/intake_handler.go`), the feedback board and its request
pages (`internal/tickets/board_handler.go`), the Feedback widget a team embeds
on its own site (`internal/tickets/intake_widget.js`), the status page
(`internal/deploy/status_page_handler.go`), and published docs and share links
(`internal/docs/public_handler.go`). They are mobile first like `website/`,
checked at 320, 375 and 768px in both schemes and once in a touch context,
and never scroll sideways at 320. They keep the touch rules of the web app:
every field reads at 16px and is drawn 44px tall, every button is 44px tall,
and a row or link a finger taps takes a 44px hit area. Each handler's test
reads its page's `<style>` through `internal/platform/publicweb/testutil` and
fails a field under 16px or a control under 44px.

## Phone app

The phone app in `native/` keeps this language's names, meanings and status hues, and has values, type and a structure of
its own (ADR 0613). Its mechanics (Uniwind, `useCSSVariable`, Reanimated worklets, the navigation shape) are in
`practices/native.md`; this section holds how it looks and moves, and wins over the shared core where the two differ.

### What the phone adapts

It shares the token names, the accent's roles, the status hues, the glyphs and the web's curves. It differs in these:

- No outlines. A list stands on the open ground, its groups told apart by one full-width hairline; a filled well holds facts
  about one thing. Rows have no rule between them.
- No serif, no capitals, no letter-spaced labels. Mono is only for code, logs, diffs, commands, hashes, image tags and
  hostnames people copy.
- Every control is a pill, and the ones that stay put float over the content.
- No colour field, no blur, no palette picker; light and dark follow the system until the Appearance setting picks one.
- Push, back and sheets move as the platform does; every gesture has a second way to do the same thing.

### Phone tokens and type

`native/src/global.css` holds the values, dark and light. Beside the shared names it has:

| Token | Role |
|---|---|
| `soft-foreground` | prose, and glyphs that act but aren't the main act |
| `faint` | a chevron, a mark nobody has to read; never text |
| `float`, `float-selected`, `float-edge` | the floating material, the pill of what is selected on it, its hairline edge |
| `popover-card` | a well on a sheet, where `card` would sink into it |
| `scrim` | the ground laid over the screen behind the menu |
| `shadow-float` | the one shadow: only what floats has it |

`card` is the well, `secondary` the quiet fill of a chip or a second button, `brand-tint` the ember under a question in a
run's transcript that waits for the viewer.

Type. Inter, and `Inter Display`, a static cut at optical size 32 and weight 600, through `font-display` for titles alone.

| Utility | Size / leading | Use |
|---|---|---|
| `text-micro` | 12 / 16pt | a count in a badge |
| `text-row` | 13 / 18pt | the second line of a row, a time, a value |
| `text-label` | 14 / 20pt | a group's name, a chip, a segment, a small button |
| `text-body` | 16 / 22pt | a row's title (medium), prose (regular), a button (semibold) |
| `text-sheet-title` | 19 / 24pt | a sheet's title, an empty screen's, a record's title past 100 characters |
| `text-record-title-sm` | 20 / 25pt | a record's title past 70 characters |
| `text-screen-title` | 25 / 30pt | a tab's name, a record's title |
| `text-connect-headline` | 36 / 40pt | the connect screen |

### Phone surfaces

- **Screen.** Content runs under the status bar and to the bottom edge. The header is 56pt: a tab's name large at the
  left, or a back capsule; actions in one capsule at the right, two and then `…`. The ground fades in behind the header
  and the bar, so nothing is cut by a line; it is solid behind a control, since a row half seen between two of them reads as a fault. A place (Settings, Docs, Plays) is named large beside the way back, as
  a tab is. A record's title stands in its content, and the header takes it over
  once it has scrolled away: at the left, with its small line (a ticket's key, the project) over it.
- **The bar.** A 58pt pill with Inbox, Chat, Board, Deploys and the switch, 8pt over the phone's own inset; the current
  place is a lighter pill and a filled glyph, and the switch wears the glyph of the place opened from the menu. A screen with a footer of its own (a composer, a record's main acts) puts it
  where the bar was, and the bar steps aside.
- **The menu.** The bar grown up, one surface: its four places stay where they are at the foot, and over them stand the
  workspace, search and settings, then what a team works in, in one column that ends in All, a screen that adds what runs
  the instance. The place that is open has the pill and its filled glyph. The page behind steps back into its own ground
  (`scrim`), not into the dark. It opens on the switch or by holding any tab, and goes when the page under it changes.
- **Now.** The mark in a circle beside the bar. Ink, still at rest, with an ember satellite and turning while a play
  runs, with an ember count of the questions only the viewer can answer.
- **Sheets.** A panel 8pt in from the edges with a 32pt corner; a choice in it is a 50pt row, checked in ember.
- **Wells** have a 20pt corner and stand 14pt apart, 16pt from the edge. A record's properties are chips in one well under
  its title, reaching 8pt past the text; what the viewer
  could still set is behind one plus at the end, and anything else that isn't set is left out.

### Phone lists and chat

- A row is 48pt: a mark, one line, and at the right only what changes what the reader would do. A second line where it
  does. Keys, types and labels live on the record, and in the row's accessibility label.
- A row says what it is about before what happened: a notice, a thread and a run are named by their ticket's title, with the
  key and the event on the second line. Plain news about one thing is one row, at its newest word; whatever asks
  something of its reader (a question, an approval, a mention) keeps a row of its own, so nothing newer covers it.
- Lists of things that happened are newest first, under Today, This week and Earlier in the Inbox. A thread leads with the
  face of whoever spoke last.
- When something happened stands at the right end of the second line, in every list.
- How something ended is a filled check or cross, the same mark everywhere; on a disc it is a small badge. The disc keeps its colour for what waits or warns.
- A switch belongs on the page of the thing it switches. A list says "Off" and never shows a column of switches.
- A ticket's stage is a ring that fills: dashed, half, three quarters, a dot in its middle, then a solid disc with a check.
- The board leads with what is under way: progress, review, testing, then the backlog, and done last.
- Titles share one left edge down a screen, whatever mark stands before them, and take a second line once the reader's text size passes 1.25.
- An unread count is ember where something was sent to the viewer, and the quiet fill in a channel.
- A state that needs a word is a glyph on a disc tinted with its own hue at 15%.
- Ways to look at one list are segments over it, with a count where it tells something; a pill of the
  floating material slides to the one in force.
- The first answer on its way is a skeleton in the list's own shape, still, held back 300ms. The mark turning is the only
  spinner but a pull's own.
- Chat: other people's text runs plain beside a 30pt avatar; the viewer's own is a quiet bubble at the right; a mention is
  ember. The composer is a floating panel, its send button ember once there is something to send.

### Phone motion

Motion says where a thing came from or what changed. One spring (`settle` in `lib/motion.ts`) moves the bar, the menu, a
segment's pill and a mark that changes; a dragged ticket keeps the finger's own path and lands on the out curve.

| Moment | How |
|---|---|
| Push and back | slide from the right with the screen behind following, on Android too |
| Tab switch | none; the selection pill slides in the bar |
| Menu | grows from the bar's bottom edge on the spring while the ground dims; goes back in 150ms |
| Segments | the pill slides and takes the new width |
| Title into the header | rises 6pt over 180ms when the record's own has scrolled 44pt |
| Press | a tint on rows, a dim on chips; a button also presses to 0.97 |
| Sending a message | rises 12pt from 0.96 out of the bubble's corner over 240ms |
| Moving a ticket | hold 280ms, lifts at 1.03, follows the finger, glides onto the target |
| A stage, a reply or a run's state changes | its mark pops once from 0.8, never as the screen opens |
| A fold opens | its content fades in over 180ms, on a stack dropping 6pt into place |
| Someone else's message | rises 8pt over 200ms |
| Late content | rises 6pt over 200ms where the skeleton stood; nothing already kept on the phone animates in |
| The mark while a play runs | one eased turn of 1.1s every 7s, then rest; only a loader turns without a stop, since a mark that never rested had the phone draw every frame |
| Reduced motion | springs jump, the mark holds still, everything else is a fade of 150ms at most |

A question's answers are rows of one quiet group on the open sheet; the ember stays on the mark over them. Inline code is
mono in the text's own colour without a fill, since a fill behind wrapped code paints ragged slabs through the text, and the
mono face has its ligatures taken out.

Rejected: a crossfade between tabs (paid on every switch, says nothing), rows arriving one after another, a shimmer over
the skeleton, blur behind the floating controls.
