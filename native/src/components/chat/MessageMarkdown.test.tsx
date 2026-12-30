import { render, screen, userEvent } from "@testing-library/react-native";
import { Linking } from "react-native";

import { CalendarTitleContext } from "@/components/chat/calendarTitle";
import { MessageMarkdown } from "@/components/chat/MessageMarkdown";

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ router: { push: (href: unknown) => mockPush(href) } }));
jest.mock("@/stores/sessionStore", () => ({
  useSessionStore: { getState: () => ({ host: "https://nexul.example.com" }) },
}));

let mockCanReadTickets = true;
let mockCanReadStacks = true;
jest.mock("@/hooks/WorkspaceHooks", () => ({
  useAreaAccess: () => (area: string) => (area === "tickets" && mockCanReadTickets) || (area === "stacks" && mockCanReadStacks), areaAccessNow: () => (area: string) => (area === "tickets" && mockCanReadTickets) || (area === "stacks" && mockCanReadStacks),
}));

// Stands in for the native view, which reports a tapped link as { url }: the first [label](url) in the markdown, else the
// whole markdown as that one link.
jest.mock("react-native-enriched-markdown", () => {
  const { Text } = jest.requireActual("react-native");
  return {
    EnrichedMarkdownText: ({ markdown, onLinkPress }: { markdown: string; onLinkPress: (e: { url: string }) => void }) => (
      <Text role="link" onPress={() => onLinkPress({ url: /\]\(([^)]+)\)/.exec(markdown)?.[1] ?? markdown })}>
        {markdown}
      </Text>
    ),
  };
});

const mockSetString = jest.fn((_text: string) => Promise.resolve(true));
jest.mock("expo-clipboard", () => ({ setStringAsync: (text: string) => mockSetString(text) }));

const mockCreateEvent = jest.fn((_event: unknown) => Promise.resolve({ action: "saved" }));
jest.mock("expo-calendar/legacy", () => ({ createEventInCalendarAsync: (event: unknown) => mockCreateEvent(event) }));

const openURL = jest.spyOn(Linking, "openURL").mockResolvedValue(true);

beforeEach(() => {
  mockCanReadTickets = true;
  mockCanReadStacks = true;
  mockPush.mockReset();
  openURL.mockClear();
});

const keyRoute = (id: string, workspace: string) => ({ pathname: "/board/ticket/[id]", params: { id, workspace } });

test.each<[string, string, unknown]>([
  ["a mentioned doc", "/docs/doc-2", "/more/docs/doc-2"],
  ["a mentioned ticket", "/tickets/t-9", "/board/ticket/t-9"],
  ["a doc page", "/otal/docs/CHK/doc-2", "/more/docs/doc-2"],
  ["a doc page on the instance", "https://nexul.example.com/otal/docs/CHK/doc-2", "/more/docs/doc-2"],
  ["a ticket page, whose key needs its workspace", "/otal/tickets/WEB-1", keyRoute("WEB-1", "otal")],
  ["a ticket page on the instance with a fragment", "https://nexul.example.com/otal/tickets/WEB-1#thread", keyRoute("WEB-1", "otal")],
  ["a crash ticket's episode link", "https://nexul.example.com/otal/stacks/s-1/episodes/out-1", { pathname: "/deploys/stack/[id]/episodes/[episodeId]", params: { id: "s-1", episodeId: "out-1" } }],
])("%s opens in the app", async (_, url, route) => {
  await render(<MessageMarkdown markdown={`[page](${url})`} />);

  await userEvent.press(screen.getByRole("link"));

  expect(mockPush).toHaveBeenCalledWith(route);
  expect(openURL).not.toHaveBeenCalled();
});

test.each([
  ["an external site", "https://example.com/status", "https://example.com/status"],
  ["another web page of the instance", "/otal/board/CHK", "https://nexul.example.com/otal/board/CHK"],
  ["a deeper docs path", "/otal/docs/CHK/doc-2/history", "https://nexul.example.com/otal/docs/CHK/doc-2/history"],
  ["a doc on another instance", "https://other.example.com/docs/doc-2", "https://other.example.com/docs/doc-2"],
])("%s opens in the browser", async (_, url, opened) => {
  await render(<MessageMarkdown markdown={`[page](${url})`} />);

  await userEvent.press(screen.getByRole("link"));

  expect(openURL).toHaveBeenCalledWith(opened);
  expect(mockPush).not.toHaveBeenCalled();
});

test("a ticket link opens in the browser, not the Board tab, without tickets:read", async () => {
  mockCanReadTickets = false;
  await render(<MessageMarkdown markdown="[page](/tickets/t-9)" />);

  await userEvent.press(screen.getByRole("link"));

  expect(openURL).toHaveBeenCalledWith("https://nexul.example.com/tickets/t-9");
  expect(mockPush).not.toHaveBeenCalled();
});

describe("a <t:…> code", () => {
  const UNIX = 1792867165;

  test("shows the reader's local time instead of the code, and a tap opens it with the code to copy", async () => {
    await render(<MessageMarkdown markdown={`Standup <t:${UNIX}:F> today`} />);
    const link = screen.getByRole("link");
    expect(link).toHaveTextContent(/2026.*\]\(nexul-time:/);
    expect(link).not.toHaveTextContent(`<t:${UNIX}:F>`);

    await userEvent.press(link);

    expect(screen.getByText(`<t:${UNIX}:F>`)).toBeOnTheScreen();
    expect(openURL).not.toHaveBeenCalled();
    expect(mockPush).not.toHaveBeenCalled();
  });

  const openTime = async () => {
    await render(
      <CalendarTitleContext value="Release sync">
        <MessageMarkdown markdown={`Standup <t:${UNIX}:F> today`} />
      </CalendarTitleContext>,
    );
    await userEvent.press(screen.getByRole("link"));
  };

  test("a calendar that refuses the event still closes the popover", async () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => undefined);
    mockCreateEvent.mockRejectedValueOnce(new Error("no calendar app"));
    await openTime();

    await userEvent.press(screen.getByRole("button", { name: "Add to calendar" }));

    expect(screen.queryByText(`<t:${UNIX}:F>`)).not.toBeOnTheScreen();
    expect(warn).toHaveBeenCalled();
    warn.mockRestore();
  });

  test("Copy code puts the code as written on the clipboard", async () => {
    await openTime();

    await userEvent.press(screen.getByRole("button", { name: "Copy code" }));

    expect(mockSetString).toHaveBeenCalledWith(`<t:${UNIX}:F>`);
    expect(screen.getByText("Copied")).toBeOnTheScreen();
  });

  test("Add to calendar opens a one-hour event at the instant, titled after where it was posted", async () => {
    await openTime();

    await userEvent.press(screen.getByRole("button", { name: "Add to calendar" }));

    const start = new Date(UNIX * 1000);
    expect(mockCreateEvent).toHaveBeenCalledWith({ title: "Release sync", startDate: start, endDate: new Date(start.getTime() + 3600_000) });
    expect(screen.queryByText(`<t:${UNIX}:F>`)).not.toBeOnTheScreen();
  });

  test("stays as typed inside inline code", async () => {
    await render(<MessageMarkdown markdown={`\`<t:${UNIX}:F>\``} />);
    expect(screen.getByRole("link")).toHaveTextContent(`\`<t:${UNIX}:F>\``);
  });
});

test("an episode link opens in the browser, not the Deploys tab, without the stacks area", async () => {
  mockCanReadStacks = false;
  await render(<MessageMarkdown markdown="[page](/otal/stacks/s-1/episodes/out-1)" />);

  await userEvent.press(screen.getByRole("link"));

  expect(openURL).toHaveBeenCalledWith("https://nexul.example.com/otal/stacks/s-1/episodes/out-1");
  expect(mockPush).not.toHaveBeenCalled();
});

describe("an @handle the server took as a mention", () => {
  test("goes to the renderer marked, and a tap on it leads nowhere", async () => {
    await render(<MessageMarkdown markdown="@Agent look at this" mentions={["Agent"]} />);
    expect(screen.getByRole("link")).toHaveTextContent("[@Agent](nexul-mention:) look at this");

    await userEvent.press(screen.getByRole("link"));

    expect(openURL).not.toHaveBeenCalled();
    expect(mockPush).not.toHaveBeenCalled();
  });

  test.each([
    ["inline code", "run `@Agent help`"],
    ["a link's label", "[@Agent docs](https://example.com/a)"],
    ["a quoted block", "~~~\n@Agent help\n~~~"],
    ["a mail address", "write to ops@Agent.example.com"],
  ])("stays as typed in %s", async (_, markdown) => {
    await render(<MessageMarkdown markdown={markdown} mentions={["Agent"]} />);
    expect(screen.getByRole("link").props.children).toBe(markdown);
  });
});

// A plain sentence is drawn as the platform's text; what markdown would change must still reach the renderer.
test.each([
  ["plain words", "Taking the review now, thanks", false],
  ["bold", "It is **inside** the retry", true],
  ["a list", "- one\n- two", true],
  ["a numbered line", "1. one", true],
  ["a bare address", "see https://example.com/a", true],
  ["a second paragraph", "one\n\ntwo", true],
  ["a mail address", "ask alice@example.com", true],
])("%s goes to the markdown renderer only where markdown says something", async (_, markdown, rendered) => {
  await render(<MessageMarkdown markdown={markdown} />);

  expect(!!screen.queryByRole("link")).toBe(rendered);
});
