import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import type { ReactNode } from "react";

// A failed read fails at once, so a test of an error does not wait for the retries.
export const testClient = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });

// Renders ui inside a query client: a fresh one, or the one a test seeds or reads.
export const renderWithClient = (ui: ReactNode, client = testClient()) =>
  render(ui, { wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> });
