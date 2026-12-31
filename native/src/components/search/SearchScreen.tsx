import { useRouter, type Href } from "expo-router";
import { useCallback, useState } from "react";
import { Pressable, TextInput, View } from "react-native";

import { groupSearchHits, searchCut, type SearchHit } from "@nexul/client-core/search";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SearchFeed } from "@/components/search/SearchFeed";
import { Search as SearchIcon, X } from "@/components/ui/glyphs";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { FLOAT } from "@/components/ui/capsule";
import { Icon } from "@/components/ui/icon";
import { useSearchWorkspace } from "@/hooks/SearchHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";

// Every hit has a screen here: a pull request opens the ticket it is linked to.
export const searchHitRoute = (hit: SearchHit): Href => {
  if (hit.type === "ticket") return `/board/ticket/${hit.id}`;
  if (hit.type === "pull_request") return `/board/ticket/${hit.ticket_id ?? ""}`;
  if (hit.type === "stack") return `/deploys/stack/${hit.id}`;
  if (hit.type === "channel") return `/chat/${hit.id}`;
  if (hit.type === "release") return `/board/release/${hit.id}`;
  if (hit.type === "memory") return `/more/memories/${hit.id}`;
  if (hit.type === "meeting") return `/more/calendar/${hit.id}`;
  if (hit.type === "automation") return `/more/automations/${hit.id}`;
  return `/more/docs/${hit.id}`;
};

export const SearchScreen = () => {
  const router = useRouter();
  const workspace = useSelectedWorkspace();
  const [text, setText] = useState("");
  const { data, error, isFetching, settled } = useSearchWorkspace(workspace?.id, text);
  const onSelect = useCallback((hit: SearchHit) => router.push(searchHitRoute(hit), { withAnchor: true }), [router]);
  const typed = text.trim().length >= 2;
  const groups = typed && data ? groupSearchHits(data.hits) : [];
  const waiting = typed && (!settled || isFetching);

  return (
    <Screen
      title="Search"
      center={
        <View className={cn("h-11 w-full flex-row items-center gap-2 rounded-full pl-3.5", FLOAT)}>
          <Icon as={SearchIcon} className="size-[18px] text-muted-foreground" />
          <TextInput
            autoFocus
            value={text}
            onChangeText={setText}
            placeholder={workspace ? `Search ${workspace.name}` : "Search"}
            placeholderTextColorClassName="accent-muted-foreground"
      cursorColorClassName="accent-brand"
      selectionColorClassName="accent-brand/40"
            aria-label="Search this workspace"
            returnKeyType="search"
            autoCapitalize="none"
            autoCorrect={false}
            className="h-11 min-w-0 flex-1 p-0 font-sans text-body text-foreground"
          />
          {text !== "" && (
            <Pressable role="button" aria-label="Clear" onPress={() => setText("")} className="size-11 items-center justify-center rounded-full active:bg-accent">
              <Icon as={X} className="size-[18px] text-muted-foreground" />
            </Pressable>
          )}
        </View>
      }
    >
      {groups.length === 0 && (
        <ScreenFill>
          {!typed && <EmptyState icon={SearchIcon} title="Search this workspace" message="Tickets, docs, pull requests, stacks, automations, channels, memories, meetings and releases you can open." />}
          {waiting && <Skeleton message="Searching" rows={6} />}
          {typed && error && <ErrorDisplay error={error} />}
          {typed && !waiting && data && <EmptyState icon={SearchIcon} title="No results" message={`Nothing you can open here matches “${text.trim()}”. Try other words.`} />}
        </ScreenFill>
      )}
      {groups.length > 0 && <SearchFeed groups={groups} cut={searchCut(data)} error={error} onSelect={onSelect} />}
    </Screen>
  );
};
