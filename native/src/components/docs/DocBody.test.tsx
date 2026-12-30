import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import type { MentionChipData } from "@nexul/client-core/mention";

import { api } from "@/api/client";
import { DocBody } from "@/components/docs/DocBody";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));
jest.mock("@/hooks/PeopleHooks", () => ({ useMentionName: () => () => undefined }));
jest.mock("@/hooks/WorkspaceHooks", () => ({
  useSelectedWorkspace: () => ({ id: "ws-1", name: "Acme", slug: "acme", mention_chip_template: "{ticket.Ticket} {ticket.Status}" }),
  useAreaAccess: () => () => true, areaAccessNow: () => () => true,
}));
jest.mock("@/stores/sessionStore", () => ({ useSessionStore: { getState: () => ({ host: "https://nexul.example.com" }) } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ router: { push: (href: unknown) => mockPush(href) } }));

interface MarkdownProps {
  markdown: string;
  onLinkPress: (e: { url: string }) => void;
  onTaskListItemPress?: (e: { index: number; checked: boolean; text: string }) => void;
}

// Stands in for the native view: a link is a pressable run that reports { url }, an inline image is its alt text's image,
// and each box is a checkbox reporting its index within this one text, as the renderer does.
jest.mock("react-native-enriched-markdown", () => {
  const { Text, View } = jest.requireActual("react-native");
  return {
    EnrichedMarkdownText: ({ markdown, onLinkPress, onTaskListItemPress }: MarkdownProps) => (
      <View>
        {[...markdown.matchAll(/^- \[ \] (.*)$/gm)].map((box, index) => (
          <Text key={`box-${index}`} role="checkbox" onPress={() => onTaskListItemPress?.({ index, checked: false, text: box[1] ?? "" })}>
            {box[1]}
          </Text>
        ))}
        {markdown.split(/(!?\[[^\]]*\]\([^)]*\))/).map((part, i) => {
          const image = /^!\[([^\]]*)\]/.exec(part);
          const link = /^\[([^\]]*)\]\(([^)]*)\)$/.exec(part);
          if (image) return <View key={i} accessible role="img" aria-label={image[1]} />;
          if (link) return <Text key={i} role="link" onPress={() => onLinkPress({ url: link[2] ?? "" })}>{link[1]}</Text>;
          return <Text key={i}>{part}</Text>;
        })}
      </View>
    ),
  };
});

const body = JSON.stringify({
  type: "doc",
  content: [
    {
      type: "paragraph",
      content: [
        { type: "text", text: "See " },
        { type: "mention", attrs: { type: "doc", id: "d-2", label: "old doc" } },
        { type: "text", text: " and " },
        { type: "mention", attrs: { type: "ticket", id: "t-9", label: "old ticket" } },
      ],
    },
  ],
});

const renderBody = async (chips: MentionChipData[]) => {
  jest.mocked(api.post).mockResolvedValue({ chips });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <DocBody body={body} />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  mockPush.mockReset();
  jest.mocked(api.post).mockReset();
});

test("a doc and a ticket the viewer can't open show their text, locked, and don't open", async () => {
  await renderBody([
    { type: "doc", id: "d-2", title: "Secret vault", can_open: false },
    { type: "ticket", id: "t-9", title: "Rotate keys", status_label: "In progress", can_open: false },
  ]);

  await screen.findByText(/Secret vault/);
  expect(screen.getByText(/Rotate keys · In progress/)).toBeTruthy();
  expect(screen.getAllByRole("img", { name: "You don't have access" })).toHaveLength(2);
  expect(screen.queryByRole("link")).toBeNull();
  await userEvent.press(screen.getByText(/Secret vault/));
  await userEvent.press(screen.getByText(/Rotate keys/));
  expect(mockPush).not.toHaveBeenCalled();
});

test("a doc and a ticket the viewer can open stay links into the app", async () => {
  await renderBody([
    { type: "doc", id: "d-2", title: "Architecture", can_open: true },
    { type: "ticket", id: "t-9", title: "Rotate keys", status_label: "In progress", can_open: true },
  ]);

  await userEvent.press(await screen.findByRole("link", { name: "Architecture" }));
  await userEvent.press(screen.getByRole("link", { name: "Rotate keys · In progress" }));

  expect(mockPush).toHaveBeenNthCalledWith(1, "/more/docs/d-2");
  expect(mockPush).toHaveBeenNthCalledWith(2, "/board/ticket/t-9");
  expect(screen.queryByRole("img", { name: "You don't have access" })).toBeNull();
});

test("a doc and a ticket mentioned with no label that resolve to nothing read Private doc and Private ticket, locked", async () => {
  const unlabelled = JSON.stringify({
    type: "doc",
    content: [{ type: "paragraph", content: [{ type: "mention", attrs: { type: "doc", id: "d-2" } }, { type: "mention", attrs: { type: "ticket", id: "t-9" } }] }],
  });
  jest.mocked(api.post).mockResolvedValue({ chips: [] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <DocBody body={unlabelled} />
    </QueryClientProvider>,
  );

  expect(await screen.findByText(/Private doc/)).toBeOnTheScreen();
  expect(screen.getByText(/Private ticket/)).toBeOnTheScreen();
  expect(screen.queryByText(/d-2|t-9/)).toBeNull();
  expect(screen.getAllByRole("img", { name: "You don't have access" })).toHaveLength(2);
});

const strangerBody = JSON.stringify({
  type: "doc",
  content: [
    { type: "paragraph", content: [{ type: "text", text: "Typed ![tracker](http://203.0.113.9/t.png) in the text" }] },
    { type: "image", attrs: { src: "https://example.com/shot.png", alt: "shot" } },
    { type: "codeBlock", attrs: { language: "html-page" }, content: [{ type: "text", text: "<script>fetch('https://example.com/')</script>" }] },
    { type: "paragraph", content: [{ type: "mention", attrs: { type: "doc", id: "d-2", label: "old doc" } }] },
  ],
});

const renderTicketBody = async (held: boolean) => {
  jest.mocked(api.post).mockResolvedValue({ chips: [] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <DocBody body={strangerBody} pageAuthor="this ticket" holdOutsideImages={held} />
    </QueryClientProvider>,
  );
};

test("a ticket no member filed loads no image from elsewhere until the reader follows it, and keeps the lock", async () => {
  await renderTicketBody(true);

  // Image syntax typed as text stays text, as on the web; the image beside it waits.
  expect(await screen.findByRole("link", { name: "Show image from example.com" })).toBeOnTheScreen();
  expect(screen.queryByRole("img", { name: "tracker" })).toBeNull();
  expect(screen.queryByRole("img", { name: "shot" })).toBeNull();
  expect(screen.getAllByRole("img", { name: "You don't have access" })).toHaveLength(1);
});

test("a member's ticket shows its images as before", async () => {
  await renderTicketBody(false);

  expect(await screen.findByRole("img", { name: "shot" })).toBeOnTheScreen();
  expect(screen.queryByRole("link", { name: /Show image/ })).toBeNull();
});

test("a page in a ticket runs only when the reader taps Run, named as the ticket's", async () => {
  await renderTicketBody(true);

  expect(await screen.findByText("Page from this ticket")).toBeOnTheScreen();
  expect(screen.queryByTestId("webview")).toBeNull();

  await userEvent.press(screen.getByRole("button", { name: "Run page" }));

  expect(screen.getByTestId("webview").props.source.html).toContain("fetch('https://example.com/')");
});

test("a box after a code block reports its index across the whole body", async () => {
  const boxes = (text: string) => ({ type: "taskList", content: [{ type: "taskItem", attrs: { checked: false }, content: [{ type: "paragraph", content: [{ type: "text", text }] }] }] });
  const fenced = JSON.stringify({
    type: "doc",
    content: [boxes("Reproduce"), { type: "codeBlock", content: [{ type: "text", text: "- [ ] not a box" }] }, boxes("Tests added")],
  });
  const onTaskPress = jest.fn();
  jest.mocked(api.post).mockResolvedValue({ chips: [] });
  await render(
    <QueryClientProvider client={new QueryClient()}>
      <DocBody body={fenced} onTaskPress={onTaskPress} />
    </QueryClientProvider>,
  );

  await userEvent.press(screen.getByRole("checkbox", { name: "Tests added" }));

  expect(onTaskPress).toHaveBeenCalledWith(1, "Tests added");
});
