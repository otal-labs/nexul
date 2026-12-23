# A mention in a ticket's or doc's thread tells that person in their inbox

Chat messages gave no notice: chat has unread counts of its own. Those count only conversations a person already takes part
in, so "@bob have a look" in a ticket's thread reached Bob nowhere.

Decision: a person's message on a ticket's or a doc's thread gives everyone it mentions the notice a mention in the ticket's
description or the doc's text gives, `ticket.mentioned` or `doc.mentioned`, about the ticket or doc. It goes to the phone, by
mail and to the unread counts by the same rules, and only to someone who may read the ticket or doc.

- **Once for each message.** The notice's id comes from the message, and `chat.message.updated` names only the people an edit
  adds (`mentioned_handles`), so an edit that adds nobody tells nobody.
- **Only a member's own words.** An agent's final reply, a system line, a bot's post, mail and imported comments tell nobody.
  An agent that means to tell someone posts with `message_post`, as its person.
- **Channels and direct messages stay with their unread counts**, and an `@Agent` mention stays with the agent pipeline.
- **A login that is an email address is one handle.** Accounts signed in with Google or Discord have one; the parser used to
  stop at the second @.
