import { runSheetRoute } from "@/models/Play";

describe("runSheetRoute", () => {
  test("carries the ticket's stage, so the sheet finds the play in the same list", () => {
    const route = runSheetRoute("board", { id: "pl-1", label: "Fix with AI" }, { type: "ticket", id: "t-1", projectId: "p-1", stage: "progress" });

    expect(route).toBe("/board/run-play?playId=pl-1&label=Fix%20with%20AI&targetType=ticket&targetId=t-1&projectId=p-1&stage=progress");
  });
});
