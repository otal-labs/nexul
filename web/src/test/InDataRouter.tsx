import { createContext, use, useState, type ReactNode } from "react";
import { createMemoryRouter, RouterProvider } from "react-router";

const Children = createContext<ReactNode>(null);
const Page = () => use(Children);

// A data router around what a test renders, for a part that guards leaving it; a rerender changes the children, not the router.
export const InDataRouter = ({ children }: { children: ReactNode }) => {
  const [router] = useState(() => createMemoryRouter([{ path: "*", element: <Page /> }]));
  return (
    <Children value={children}>
      <RouterProvider router={router} />
    </Children>
  );
};
