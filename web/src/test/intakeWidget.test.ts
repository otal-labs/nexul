import userEvent from "@testing-library/user-event";
import ts from "typescript";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// The server serves this script to other sites, so it is run here as a site would run it: from its own tag.
const source = (ts.sys.readFile("../internal/tickets/intake_widget.js") ?? "").replace("__TITLE__", JSON.stringify("Report a bug"));

const embed = () => {
  const script = document.createElement("script");
  script.src = "https://nexul.example.com/pub/intake/abc/widget.js";
  vi.spyOn(document, "currentScript", "get").mockReturnValue(script);
  new Function(source)();
  const root = document.body.lastElementChild?.shadowRoot;
  if (!root) throw new Error("the widget did not start");
  const dialog = root.querySelector("dialog")!;
  Object.assign(dialog, { showModal: () => dialog.setAttribute("open", ""), close: () => dialog.removeAttribute("open") });
  return root;
};

describe("the feedback widget", () => {
  beforeEach(() => {
    Object.defineProperty(document, "currentScript", { configurable: true, get: () => null });
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    document.body.replaceChildren();
  });

  it("sends one report however often Send is pressed, and the next one once it is through", async () => {
    let answer: (r: Response) => void = () => undefined;
    const post = vi.fn(() => new Promise<Response>((done) => (answer = done)));
    vi.stubGlobal("fetch", post);
    const root = embed();
    const submit = () => root.querySelector("form")!.dispatchEvent(new Event("submit", { cancelable: true }));

    submit();
    submit();
    expect(post).toHaveBeenCalledTimes(1);

    answer(new Response(null, { status: 204 }));
    await vi.waitFor(() => expect(root.querySelector(".msg")!.textContent).toBe("Thanks, your report was sent."));
    submit();
    expect(post).toHaveBeenCalledTimes(2);
  });

  it("keeps what the reader types from the site's own shortcuts", async () => {
    const shortcut = vi.fn();
    document.addEventListener("keydown", shortcut);
    const title = embed().querySelector<HTMLInputElement>("[name=title]")!;

    title.focus();
    title.dispatchEvent(new KeyboardEvent("keydown", { key: "k", bubbles: true, composed: true }));
    expect(shortcut).not.toHaveBeenCalled();

    await userEvent.type(document.body, "k");
    expect(shortcut).toHaveBeenCalled();
    document.removeEventListener("keydown", shortcut);
  });
});
