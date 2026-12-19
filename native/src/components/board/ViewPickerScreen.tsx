import { useRouter } from "expo-router";
import { useMemo } from "react";
import { ScrollView, View } from "react-native";

import { viewMatcher, type TicketView } from "@nexul/client-core/ticketViews";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { PickerRow } from "@/components/PickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchTicketsByProject } from "@/hooks/TicketHooks";
import { useFetchTicketViews, useViewContext } from "@/hooks/TicketViewHooks";
import { effectiveProject } from "@/models/Project";
import { useBoardStore } from "@/stores/boardStore";

// Read only: a view is saved, shared and deleted on the web, and opening one here applies its filter to the board.
export const ViewPickerScreen = () => {
  const router = useRouter();
  const { data: projects } = useFetchProjects();
  const selectedProjectId = useBoardStore((s) => s.selectedProjectId);
  const projectId = effectiveProject(projects, selectedProjectId)?.id;
  const openId = useBoardStore((s) => (projectId ? s.views[projectId] : undefined));
  const openView = useBoardStore((s) => s.openView);
  const { data: views, error, isPending } = useFetchTicketViews(projectId);
  const { data: tickets } = useFetchTicketsByProject(projectId);
  const filters = useMemo(() => (views ?? []).map((v) => v.filter), [views]);
  const { context, pending } = useViewContext(projectId, filters);
  // Counted from the tickets the board already holds, as the web's menu does, so a count costs no request.
  const counts = useMemo((): Record<string, string> => {
    if (!tickets || pending) return {};
    return Object.fromEntries((views ?? []).map((v) => [v.id, String(tickets.filter(viewMatcher(v.filter, context)).length)]));
  }, [tickets, views, context, pending]);
  const pick = (view: TicketView | null) => {
    if (projectId) openView(projectId, view?.id ?? null);
    router.back();
  };
  const mine = views?.filter((v) => v.mine) ?? [];
  const shared = views?.filter((v) => !v.mine) ?? [];
  const row = (view: TicketView) => (
    <PickerRow key={view.id} label={view.name} meta={counts[view.id] ?? ""} selected={view.id === openId} onPress={() => pick(view)} />
  );

  return (
    <SheetBody role="radiogroup">
      <SheetTitle title="Views" />
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {views && (
        <ScrollView>
          <PickerRow label="All tickets" meta={tickets ? String(tickets.length) : ""} selected={!views.some((v) => v.id === openId)} onPress={() => pick(null)} />
          {views.length === 0 && (
            <View className="px-5 pt-3">
              <EmptyRow message="No saved views yet. Save one from the board on the web." />
            </View>
          )}
          {mine.length > 0 && <Microheader className="px-5 pb-1 pt-4">Yours</Microheader>}
          {mine.map(row)}
          {shared.length > 0 && <Microheader className="px-5 pb-1 pt-4">Shared with the project</Microheader>}
          {shared.map(row)}
        </ScrollView>
      )}
    </SheetBody>
  );
};
