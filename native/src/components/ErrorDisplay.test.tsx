import { render, screen } from "@testing-library/react-native";

import { ApiError } from "@/api/errors";
import { ErrorDisplay } from "@/components/ErrorDisplay";

const notFoundError = new ApiError(404, { message: "get doc x: not found", code: "not_found" }, "GET failed: 404");

describe("ErrorDisplay", () => {
  test("shows the not-found message instead of the raw one on a 404", async () => {
    await render(<ErrorDisplay error={notFoundError} notFound="This doc doesn't exist or was deleted." />);
    expect(screen.getByText("This doc doesn't exist or was deleted.")).toBeTruthy();
    expect(screen.queryByText(/not found/)).toBeNull();
  });

  test("treats a 403 as not found, so a refused deep link reads like a missing one", async () => {
    const forbidden = new ApiError(403, { message: "tickets:read permission required", code: "forbidden" }, "GET failed: 403");
    await render(<ErrorDisplay error={forbidden} notFound="This ticket doesn't exist or was deleted." />);
    expect(screen.getByText("This ticket doesn't exist or was deleted.")).toBeTruthy();
    expect(screen.queryByText(/permission required/)).toBeNull();
  });

  test("keeps the server message for a 404 when the screen gave no not-found text", async () => {
    await render(<ErrorDisplay error={notFoundError} />);
    expect(screen.getByText("get doc x: not found")).toBeTruthy();
  });

  test("keeps the server message for any other refusal", async () => {
    const error = new ApiError(409, { message: "the doc changed since you opened it", code: "CONFLICT" }, "GET failed: 409");
    await render(<ErrorDisplay error={error} notFound="This doc doesn't exist or was deleted." />);
    expect(screen.getByText("the doc changed since you opened it")).toBeTruthy();
  });

  test("a 500 says nothing happened and gives its reference, never the server's own words", async () => {
    const error = new ApiError(500, { message: "internal error", code: "INTERNAL", request_id: "r-1" }, "GET failed: 500");
    await render(<ErrorDisplay error={error} notFound="This doc doesn't exist or was deleted." />);
    expect(screen.getByText(/didn't happen.*reference: r-1/)).toBeTruthy();
  });
});
