# The phone app has a look of its own on the shared token names

Changes the 2026-10-09 rule that one design language, with one set of values, covers `web/`, `website/` and `native/`.

The phone app wore the web's look at a phone's width: serif titles, capitals in mono over every group, a border on every
card, a colour field behind each tab, the platform's tab bar. With five screens it held. With sixty it read as a settings
app: everything outlined at one weight, a second row of chrome on every screen, and fifteen places reached through a
list called More.

Decision: the phone keeps the token names, the ember's meaning, the status hues, the radii idea of nested corners and the
web's icon set, and sets its own values, type and structure for them.

- **Ground and wells.** A flat ground, groups as filled wells, no outlines and no colour field. Colour is left for what
  carries meaning: a stage, a state, a person, the one main act.
- **One sans.** Inter for everything, with a display cut for titles. Mono only for what is code or is copied.
- **Controls float.** The header's buttons, the bar and a screen's own footer are one material over content that runs from
  edge to edge. The header is drawn by the app; the push, the back gesture and the back button stay the platform's.
- **The bar opens into the menu.** Four places, and a switch that grows into everything else the viewer may open. The Menu
  tab's own screen stays, as what a deep link and the back button land on.
- **Now.** The app's mark stands beside the bar and turns while a play runs. It opens what runs, what waits for the
  viewer's answer, and what is queued. An agent at work is the one thing only this product has to show at a glance.

Consequences. A colour or size changed on the web no longer has to change on the phone in the same pull request; a new
token name still goes to every surface that uses it, and a status hue keeps its meaning on all of them. The phone's values
are held to the same contrast floor. A person moving from the web to the phone meets the same words, marks and colours of
state in a different room.

Rejected: restyling the old structure (the outlines and the More list were the problem, not their colours); the platform's
own bar with new icons (it can't become the menu); blur behind the floating controls (measured in October: the slowest
frames on a drag took seconds on the test device).

Decided: 2026-12-30.
