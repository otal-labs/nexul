import { memo } from "react";
import { View } from "react-native";

import { Dot } from "@/components/Dot";
import { Row } from "@/components/Row";
import { runnerStatusDot, type Runner } from "@/models/Runner";

const doing = (runner: Runner) => {
  if (!runner.connected) return "offline";
  if (!runner.running_job) return "idle";
  const { kind, service, other_stack: otherStack } = runner.running_job;
  const whose = otherStack ? "another stack" : service;
  return whose ? `${kind} · ${whose}` : kind;
};

// A runner's place and version under its name, and what it does now at the right; an offline one steps back.
const RunnerRowView = ({ runner }: { runner: Runner }) => (
  <View accessible>
    <Row
      quiet={!runner.connected}
      leading={<Dot className={runnerStatusDot(runner.connected)} />}
      title={runner.name || "Runner"}
      sub={[runner.machine !== runner.name && runner.machine, runner.version].filter(Boolean).join(" · ")}
      trailing={doing(runner)}
    />
  </View>
);

export const RunnerRow = memo(RunnerRowView);
