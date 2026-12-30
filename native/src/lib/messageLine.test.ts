import { messageLine } from "@/lib/messageLine";

test.each([
  ["marks and headings go", "## Done\n\nThe **retry** now keeps `key`", "Done The retry now keeps key"],
  ["a link keeps its words", "See [the plan](https://acme.example.com/docs/1) first", "See the plan first"],
  ["a list reads on one line", "- one\n- two", "one two"],
])("%s", (_, body, line) => expect(messageLine(body)).toBe(line));

test("a long body stops at 140 characters", () => expect(messageLine("a".repeat(300))).toHaveLength(140));
