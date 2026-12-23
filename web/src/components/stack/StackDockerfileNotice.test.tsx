import { render } from "@testing-library/react";
import { expect, it } from "vitest";

import { StackDockerfileNotice } from "@/components/stack/StackDockerfileNotice";
import type { Deploy } from "@/models/Stack";

const deploys = (...builtWith: string[]) => builtWith.map((built_with) => ({ built_with }) as Deploy);

it.each([
  ["the deploy that switched says so", deploys("dockerfile", "railpack 0.46.1"), true],
  ["so does a first deploy that found one", deploys("dockerfile"), true],
  ["the deploy after it does not say it again", deploys("dockerfile", "dockerfile"), false],
  ["a build with Railpack says nothing", deploys("railpack 0.46.1", "dockerfile"), false],
  ["a stack with no deploy says nothing", [], false],
])("%s", (_name, items, shown) => {
  const { container } = render(<StackDockerfileNotice deploys={items} />);
  expect(container.childElementCount > 0).toBe(shown);
});
