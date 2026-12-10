#!/usr/bin/env python3
"""Checks a Nexul audit proof offline, with nothing but Python 3.

    python3 verify.py [audit-chain.jsonl] [--expect SEQ:HASH]

It recomputes every row's hash from its fields and the row before it, and names the first row that does not match.
--expect checks a head you copied out of Nexul earlier is still on the chain.
Exit status: 0 when the chain holds, 1 when it does not.
"""
import hashlib
import json
import struct
import sys

TEXT_BEFORE_TIME = ("id", "actor_type", "actor_id", "token_id", "action")
TEXT_AFTER_TIME = ("computer_id", "computer_owner_id", "job_id", "via", "via_computer_id", "via_trail_id")


def text(h, value):
    if value is None:
        h.update(b"\x00")
        return
    raw = value.encode("utf-8")
    h.update(b"\x01" + struct.pack(">I", len(raw)) + raw)


def row_hash(prev, row):
    if row["version"] != 1:
        raise ValueError("hashed with version %s, which this verifier does not know" % row["version"])
    h = hashlib.sha256(b"nexul-audit-chain/1\n")
    h.update(struct.pack(">q", row["seq"]))
    h.update(bytes.fromhex(prev))
    for key in TEXT_BEFORE_TIME:
        text(h, row[key])
    h.update(struct.pack(">q", row["created_at"]))
    for key in TEXT_AFTER_TIME:
        text(h, row[key])
    return h.hexdigest()


def fail(message):
    print("BROKEN: " + message)
    sys.exit(1)


def main(argv):
    path, expect = "audit-chain.jsonl", None
    args = list(argv)
    while args:
        arg = args.pop(0)
        if arg == "--expect":
            seq, _, digest = args.pop(0).partition(":")
            expect = (int(seq), digest.lower())
            continue
        path = arg
    with open(path, encoding="utf-8") as f:
        header = json.loads(f.readline())
        checkpoint = header.get("checkpoint")
        prev, seq = header["genesis"], 1
        if checkpoint:
            prev, seq = checkpoint["hash"], checkpoint["seq"] + 1
        first, count, last = seq, 0, None
        for line in f:
            row = json.loads(line)
            if row["seq"] != seq:
                fail("row %s (seq %d): rows are missing before it, expected seq %d" % (row["id"], row["seq"], seq))
            try:
                got = row_hash(prev, row)
            except ValueError as err:
                fail("row %s (seq %d): %s" % (row["id"], row["seq"], err))
            if got != row["hash"]:
                fail("row %s (seq %d): it, or the row before it, was changed after it was written" % (row["id"], row["seq"]))
            if expect and expect[0] == row["seq"] and expect[1] != row["hash"]:
                fail("seq %d has hash %s, not the %s you copied out" % (row["seq"], row["hash"], expect[1]))
            prev, seq, count, last = row["hash"], seq + 1, count + 1, row
    if expect and expect[0] >= seq:
        fail("the chain ends at seq %d, before the seq %d you copied out: rows were removed from its end" % (seq - 1, expect[0]))
    if expect and expect[0] < first:
        print("note: seq %d was pruned since you copied it, so it cannot be checked" % expect[0])
    if checkpoint:
        print("chained from the checkpoint at seq %d (%s); older rows were pruned" % (checkpoint["seq"], checkpoint["created_at"]))
    if header.get("unchained"):
        print("%d earlier rows were written before the chain began and are not chained" % header["unchained"])
    if last is None:
        print("OK: no chained rows")
        return
    print("OK: %d rows, head seq %d hash %s" % (count, last["seq"], last["hash"]))


if __name__ == "__main__":
    main(sys.argv[1:])
