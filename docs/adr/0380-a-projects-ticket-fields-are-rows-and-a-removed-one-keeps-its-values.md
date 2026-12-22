# A project's ticket fields are rows, and a removed one keeps its values

Builds on ADRs 0246 and 0351.

A team records a customer, an environment or a go-live day in the ticket's body or in labels, where an agent has to guess
at it.

Decision: a project defines its own fields, `ticket_fields`, and a ticket holds at most one value in each,
`ticket_field_values` (migration 0340). Both tables are new; no ticket row changes.

- **Two tables, not a JSON column.** A field is renamed once instead of in every ticket, the value and its field are
  checked in one statement, and a later filter reads an index on `(field_id, value)` instead of every ticket's JSON.
- **Text, choice or date, and the type never changes.** A text is one line of at most 200 characters, a choice one of up
  to 50 options, a date a real `YYYY-MM-DD` day. With a fixed type no stored value is ever of the wrong kind; another type
  is another field.
- **An option taken out stays on the tickets that hold it** until someone changes them, so editing a list never rewrites
  tickets. Nobody can pick it again.
- **Removing hides, restoring brings back.** A removed field keeps its row and its values, and nothing deletes them on a
  schedule. It counts towards the 50 fields a project keeps, so the list stays bounded.
- **Values belong to the project the ticket is in.** A ticket moved to another project shows none of the old one's; moved
  back, it shows them again.
- **A value is a change like a label.** It raises the ticket's `revision`, is in its history as `field:` and the field's
  name, so a field named Status never reads as the status, and publishes `ticket.field_changed`. A field added, changed,
  removed or restored publishes `ticket_field.changed`.
- **A merge copies no values.** They stay on the duplicate, where an un-merge finds them: filling the kept ticket's empty
  fields would need every other duplicate's say in them recorded, as labels do (ADR 0265). A project export carries each
  ticket's values by name, a removed field's left out.
- **Who.** `projects:write` shapes the fields, as it does ticket types; `tickets:write` sets a value. No new permission.
- **Agents.** `project_get` lists the fields and `project_update` `ticket_fields` changes them; `ticket_get` returns a
  ticket's `fields` by name and `ticket_update` `fields` sets them by name. The text was paid for by shortening the two
  project tools, so `advertisedBudget` is unchanged.

Left for later: filters and board grouping, search, fields a type requires, conditions in automations and auto plays,
number and person fields, fields on docs, values on a new ticket's form, and the phone app.

Decided 2026-12-22.
