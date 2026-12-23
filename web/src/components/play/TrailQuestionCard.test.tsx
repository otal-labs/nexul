import { QueryClient } from "@tanstack/react-query";
import { act, screen } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { TrailQuestionBody } from "@/components/play/TrailQuestionCard";
import { usePlayRunStore } from "@/stores/playRunStore";
import { makeTrail } from "@/test/makeTrail";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn(), patch: vi.fn() }, errorMessage: vi.fn(() => "Refused") }));
vi.mock("@/hooks/AuthHooks", () => ({ useFetchMe: () => ({ data: { user: { id: "u-bob" } } }) }));
vi.mock("@/hooks/useCanActOnTrail", () => ({ useCanActOnTrail: () => true }));

const question = { request_id: "req-1", asked_at: "2026-10-10T10:00:00Z", questions: [{ id: "q1", text: "Go on?", options: [{ label: "Yes" }, { label: "No" }] }] };
const waiting = makeTrail({ id: "tr-1", play_id: "play-1", target_type: "ticket", target_id: "t-1", state: "waiting", question, teammates_steer: false });

beforeEach(() => usePlayRunStore.setState({ frames: {}, steps: {}, activeByTarget: {} }));

it("lets a teammate type an answer only once the starter lets teammates steer", () => {
  renderWithClient(<TrailQuestionBody trail={waiting} />, new QueryClient());
  expect(screen.getByRole("radio", { name: "Yes" })).toBeInTheDocument();
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  expect(screen.getByText(/^Pick an option\. To type an answer of your own, ask whoever started the run to turn on Teammates can steer/)).toBeInTheDocument();

  act(() =>
    usePlayRunStore.getState().applyFrame({
      trail_id: "tr-1", play_id: "play-1", target_type: "ticket", target_id: "t-1", state: "waiting", activity: null, question, ended_at: null, last_error: "", teammates_steer: true,
    }),
  );
  expect(screen.getByRole("textbox", { name: "Something else" })).toBeInTheDocument();
});

it("tells a teammate to pick nothing when the question offers no options", () => {
  renderWithClient(<TrailQuestionBody trail={{ ...waiting, question: { ...question, questions: [{ id: "q1", text: "Which flag?", options: [] }] } }} />, new QueryClient());
  expect(screen.getByText(/^To type an answer of your own/)).toBeInTheDocument();
  expect(screen.queryByText(/Pick an option/)).not.toBeInTheDocument();
});
