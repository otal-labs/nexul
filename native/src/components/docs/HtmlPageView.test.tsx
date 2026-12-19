import { act, fireEvent, render, screen } from "@testing-library/react-native";
import { Linking } from "react-native";

import { HtmlPageView, allowPageLoad } from "@/components/docs/HtmlPageView";

const post = (data: unknown) => screen.getByTestId("webview").props.onMessage({ nativeEvent: { data: JSON.stringify(data) } });

describe("HtmlPageView", () => {
  test("refuses a page navigating its top frame away, and lets its own frames load", () => {
    expect(allowPageLoad({ url: "https://example.com/phish", isTopFrame: true } as never)).toBe(false);
    expect(allowPageLoad({ url: "intent://open#Intent;end", isTopFrame: true } as never)).toBe(false);
    expect(allowPageLoad({ url: "about:blank", isTopFrame: true } as never)).toBe(true);
    expect(allowPageLoad({ url: "https://example.com/embed", isTopFrame: false } as never)).toBe(true);
  });

  test("ignores a message from anything but the page's bootstrap", async () => {
    await render(<HtmlPageView code="<p>hi</p>" />);
    await act(async () => post({ type: "height", height: 900 }));
    expect(screen.getByTestId("webview").props.style.height).toBe(40);
  });

  // The page's own script can post a link message, so without a touch it would open any address in the browser at will.
  test("opens no link the page sends while nobody touches it", async () => {
    const open = jest.spyOn(Linking, "openURL").mockClear().mockResolvedValue(true);
    await render(<HtmlPageView code="<p>hello page</p>" />);

    await act(async () => post({ source: "nexul-html-page", type: "link", url: "https://example.com/sign-in" }));

    expect(open).not.toHaveBeenCalled();
  });

  test("runs the block's code with the theme, fits the reported height, and opens a link the reader just tapped", async () => {
    const open = jest.spyOn(Linking, "openURL").mockClear().mockResolvedValue(true);
    await render(<HtmlPageView code="<p>hello page</p>" />);
    const view = screen.getByTestId("webview");
    expect(view.props.source.html).toContain("<p>hello page</p>");
    expect(view.props.source.html).toContain("--font-sans:");

    await act(async () => post({ source: "nexul-html-page", type: "height", height: 321 }));
    expect(screen.getByTestId("webview").props.style.height).toBe(321);

    await fireEvent(screen.getByTestId("webview"), "touchEnd");
    await act(async () => post({ source: "nexul-html-page", type: "link", url: "https://example.com/plan" }));
    expect(open).toHaveBeenCalledWith("https://example.com/plan");
  });

  test("stops a page taller than its cap at the cap and scrolls it inside", async () => {
    await render(<HtmlPageView code="<p>tall</p>" maxHeight={560} />);

    await act(async () => post({ source: "nexul-html-page", type: "height", height: 900 }));

    expect(screen.getByTestId("webview").props.style.height).toBe(560);
    expect(screen.getByTestId("webview").props.scrollEnabled).toBe(true);
  });
});
