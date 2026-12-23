import { useState } from "react";
import { View } from "react-native";

import {
  ACCOUNT_ACTION_LABEL,
  accountConfirm,
  leavesOwners,
  reviewRoleText,
  tokenKindLabel,
  type AccessReviewPerson,
  type AccessReviewToken,
  type AccountAction,
} from "@nexul/client-core/accessReview";
import type { PermissionAction } from "@nexul/client-core/permissionActions";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PersonAvatar } from "@/components/PersonAvatar";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useRemoveAccount, useStoppingDestinations, useUpdateAccountStatus, useWithoutOwner } from "@/hooks/AccessReviewHooks";
import { formatRelativeTime } from "@/lib/time";
import { cn } from "@/lib/utils";

const reviewName = (person: AccessReviewPerson) => person.display_name || person.name || person.login;

const ago = (iso: string) => {
  const since = formatRelativeTime(iso);
  return since === "now" ? "just now" : `${since} ago`;
};

// The keys a token is held to; a deleted project has no key left.
const tokenProjects = (token: AccessReviewToken) => {
  const [first, ...rest] = token.project_keys;
  if (token.project_ids.length === 0) return "Every project";
  if (!first) return "No project left";
  return rest.length ? `${first} +${rest.length}` : first;
};

const tokenUse = (token: AccessReviewToken) => {
  if (token.last_used_at) return `Used ${ago(token.last_used_at)}`;
  return token.stale ? "Never used" : "Not used yet";
};

const TokenRow = ({ token }: { token: AccessReviewToken }) => (
  <View className="gap-0.5">
    <Text numberOfLines={2} className="text-row">
      {token.name}
    </Text>
    <Text className="text-xs text-muted-foreground">
      {tokenKindLabel[token.kind]} · {tokenProjects(token)} · <Text className={cn("text-xs", token.stale ? "text-warning" : "text-muted-foreground")}>{tokenUse(token)}</Text>
    </Text>
  </View>
);

// Each account state's way back or out, as on the web; Remove account stays until the account is removed.
const STATUS_ACTION = { active: "disable", disabled: "reactivate", removed: "restore" } as const;

const ACTION_GATE: Record<AccountAction, { permission: PermissionAction; verb: string }> = {
  disable: { permission: "accounts:write", verb: "disable accounts" },
  reactivate: { permission: "accounts:write", verb: "reactivate accounts" },
  restore: { permission: "accounts:write", verb: "restore accounts" },
  remove: { permission: "accounts:delete", verb: "remove accounts" },
};

const actionsFor = (person: AccessReviewPerson): AccountAction[] =>
  person.status === "removed" ? [STATUS_ACTION.removed] : [STATUS_ACTION[person.status], "remove"];

// Each action asks first with the web's words; the review refetches once it lands, here and on every other screen.
const AccountActions = ({ person }: { person: AccessReviewPerson }) => {
  const update = useUpdateAccountStatus();
  const remove = useRemoveAccount();
  const [asking, setAsking] = useState<AccountAction | null>(null);
  const withoutOwner = useWithoutOwner(person.id, leavesOwners(asking));
  const stopping = useStoppingDestinations(person.id, leavesOwners(asking));
  const reading = withoutOwner.isLoading || stopping.isLoading;
  const busy = update.isPending || remove.isPending || reading;
  const workspaces = new Set(person.roles.map((role) => role.workspace_name)).size;
  const confirm = asking && !reading && { action: asking, ...accountConfirm(asking, reviewName(person), workspaces, withoutOwner.data, stopping.data ?? "unread") };
  const run = (action: AccountAction) => {
    const done = { onSuccess: () => setAsking(null) };
    if (action === "remove") return remove.mutate(person.id, done);
    update.mutate({ id: person.id, status: action === "disable" ? "disabled" : "active" }, done);
  };

  return (
    <View className="gap-2">
      {(update.error || remove.error) && <ErrorDisplay error={update.error ?? remove.error} className="px-0" />}
      {!confirm && (
        <View className="flex-row flex-wrap gap-2">
          {actionsFor(person).map((action) => (
            <ActionButton key={action} {...ACTION_GATE[action]} name={ACCOUNT_ACTION_LABEL[action]} variant="outline" size="sm" disabled={busy} onPress={() => setAsking(action)}>
              <Text>{ACCOUNT_ACTION_LABEL[action]}</Text>
            </ActionButton>
          ))}
        </View>
      )}
      {confirm && (
        <View className="gap-2 rounded-lg bg-surface-2 px-3 py-3">
          <Text className="text-row font-medium">{confirm.title}</Text>
          <Text className="text-row text-muted-foreground">{confirm.message}</Text>
          <View className="flex-row flex-wrap gap-2">
            <Button size="sm" variant={confirm.destructive ? "destructive" : "default"} aria-busy={busy} disabled={busy} onPress={() => run(confirm.action)}>
              <Text>{confirm.confirmLabel}</Text>
            </Button>
            <Button size="sm" variant="outline" disabled={busy} onPress={() => setAsking(null)}>
              <Text>Cancel</Text>
            </Button>
          </View>
        </View>
      )}
    </View>
  );
};

// One account: its roles, its last live sign-in and its tokens, stale ones marked, with the existing account actions.
export const AccessReviewRow = ({ person, first }: { person: AccessReviewPerson; first: boolean }) => {
  const name = reviewName(person);
  return (
    <View className={cn("gap-3 px-4 py-3", !first && "border-t border-border")}>
      <View className="flex-row items-center gap-3">
        <PersonAvatar person={{ user_id: person.id, login: person.login, display_name: name, avatar_url: person.avatar_url }} size={32} />
        <View className="min-w-0 flex-1 gap-0.5">
          <View className="flex-row flex-wrap items-center gap-x-2">
            <Text numberOfLines={1} className={cn("shrink text-body font-medium", person.status !== "active" && "text-muted-foreground")}>
              {name}
            </Text>
            {person.status === "disabled" && <Text className="text-xs text-muted-foreground">Disabled</Text>}
            {person.status === "removed" && <Text className="text-xs text-destructive">Removed</Text>}
            {person.stale && (
              <View className="flex-row items-center gap-1">
                <View className="size-2 rounded-full bg-warning-mark" />
                <Text className="text-xs text-warning">Stale</Text>
              </View>
            )}
          </View>
          <Text className="text-row text-muted-foreground">{person.roles.length ? person.roles.map(reviewRoleText).join(", ") : "No roles"}</Text>
          <Text className="text-row text-muted-foreground">{person.signed_in_at ? `Signed in ${ago(person.signed_in_at)}` : "No live sign-in"}</Text>
        </View>
      </View>
      {person.tokens.length > 0 && (
        <View aria-label={`Tokens of ${name}`} className="gap-2 border-l-2 border-border pl-3">
          {person.tokens.map((token) => (
            <TokenRow key={token.id} token={token} />
          ))}
        </View>
      )}
      <AccountActions person={person} />
    </View>
  );
};
