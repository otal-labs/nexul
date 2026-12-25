---
title: Secrets in trails
description: What Nexul masks before it saves what an agent printed, and which secrets can still slip through.
sidebar:
  order: 10
---

An agent prints what it reads, and that can include a key. Before a [run's trail](/docs/guide/running-plays/#follow-a-run) is saved or pushed to anyone's screen, Nexul replaces the secrets it finds with `[masked secret]`. A token Nexul made, such as an MCP token, becomes `[redacted token]`. The same goes for a run's messages in the thread, an interview round saved from your answer, and the output a [crash investigation](/docs/guide/built-in-plays/#investigate-a-crash) is handed.

A run that hid something shows **Masked** with a count beside its other facts, and `trail_list` returns it as `masked`. One key printed three times counts three. Masking can't be undone or turned off, and nobody can reveal a masked value. When in doubt it masks: a hidden line is better than a leaked key.

## What it masks

- **Values your instance holds**: a connector's or sign-in provider's credentials, a bot's webhook token, a computer's pairing token, an automation secret, the secret of a notification destination or an invitation, and a value read from a [secret reference](/docs/guide/external-secrets/). Also each stack environment value whose name ends in `SECRET`, `SECRET_KEY`, `TOKEN`, `PASSWORD`, `PASSWD`, `PASS`, `API_KEY`, `APIKEY`, `PRIVATE_KEY` or `ACCESS_KEY`. For a webhook or other URL, the part after the host is masked. A value shorter than 20 characters is masked only where it stands as a word of its own.
- **Well-known key shapes**: private key blocks, the credential after `Bearer`, the password in a URL such as `postgres://app:password@db`, a `NAME=value` line whose name ends in one of the words above, `password=` flags, `"password": "…"` fields in printed JSON, JWTs, and GitHub, GitLab, AWS, Slack, Stripe, `sk-` and Google API keys.
- **A config file's setting**, such as `password: …` in YAML or `DB_PASSWORD = "…"` in TOML, INI or Python, on a line of its own, when the value looks generated: 12 characters or longer, with digits in more than one place among small and capital letters or symbols, or 24 or longer as hex is.

## What it doesn't catch

Keep real keys out of what agents print. These get through:

- **A secret with no known shape that Nexul hasn't opened since it last started.** It learns a value when it opens, reads or makes it, so after a restart a stack's values are masked once the stack has been read again.
- **A short or plain-word secret**, such as `postgres`. A value is learned only when it is 16 characters or longer, or 8 or longer with three of lower case, upper case, digits and symbols, so an ordinary word is never blanked from everyone's trails. A value with a space or a non-ASCII character in it is never learned. On a `NAME=value` line the shape still masks it; on a `password: value` line it doesn't, since prose and code are written that way too.
- **A secret Nexul keeps only as a hash**, such as a check's ping token or an invitation link. It is masked from when it is made until a restart, or until 20,000 newer values push it out.
- **A secret cut in two**, over two steps of a run or at a step's size limit: neither half has its shape.
- **An encoded form of a secret**, such as base64 or a URL-encoded string.

## Runs saved before masking

The upgrade that brought this masks older runs once, in the background, starting a minute after the server does: each run's steps, error, instructions and question, then the agent's replies in threads and chat, then Nexul's own lines in a thread that say why a run or an agent turn failed. An instance that finished this before it covered those lines goes through them once after its next upgrade. It replaces what it finds and changes nothing else. A reply or line that somebody edited is left as it is. It can't be undone, so it is stricter than above about the values your instance holds: it hides one only when it looks generated, with letters and digits mixed. A password made of words, an address or an id stays readable. It also leaves what is code in a secret's place, such as `password=password)` or `API_KEY=${API_KEY}`, and so **a password without a digit stays readable even on a `DB_PASSWORD=` line**, in a `"password"` field or in a URL. Values read from a secrets manager aren't looked for either.

**Settings → Instance → Instance version** shows how far it is, then how many secrets it hid, when, and how many rows it had to leave, and so does `instance_get` (`old_run_masking`). A line that isn't there means the instance had no older runs. A restart carries on where it stopped, and once finished it never runs again.

It leaves these as they were, so change any key that was printed there:

- messages written by people or bots, Nexul's other lines in a thread, and notes agents attached;
- events already sent to integrations and automations;
- interview answers, saved play cases, a computer's setup transcript and test evidence on tickets;
- project exports and **backups made before, the copy the upgrade itself takes in `data/backups/` included**: they still hold the old text. Delete them once you no longer need them, and don't share one. Restoring one from before the upgrade brings the old text back, and the next start on this version masks it again.

Masking hides a key, it doesn't revoke it. Replace a key that people without a right to it could read.
