import { memo, useState } from "react";
import { Pressable, View } from "react-native";

import {
  ACCOUNT_ACTION_LABEL,
  accountActions,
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
import { ChevronDown, ChevronUp } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useRemoveAccount, useStoppingDestinations, useUpdateAccountStatus, useWithoutOwner } from "@/hooks/AccessReviewHooks";
import { useFetchMe } from "@/hooks/AuthHooks";
import { formatAgo } from "@/lib/time";
import { cn } from "@/lib/utils";
import { useClockStore } from "@/stores/clockStore";

const reviewName = (person: AccessReviewPerson) => person.display_name || person.name || person.login;

// The keys a token is held to; a deleted project has no key left.
const tokenProjects = (token: AccessReviewToken) => {
  const [first, ...rest] = token.project_keys;
  if (token.project_ids.length === 0) return "Every project";
  if (!first) return "No project left";
  return rest.length ? `${first} +${rest.length}` : first;
};

const tokenUse = (token: AccessReviewToken, now: number) => {
  if (token.last_used_at) return `Used ${formatAgo(token.last_used_at, now)}`;
  return token.stale ? "Never used" : "Not used yet";
};

const TokenRow = ({ token, now }: { token: AccessReviewToken; now: number }) => (
  <View>
    <Text numberOfLines={2} className="text-label font-medium">
      {token.name}
    </Text>
    <Text className="text-row text-muted-foreground">
      {tokenKindLabel[token.kind]} · {tokenProjects(token)} · <Text className={cn("text-row", token.stale ? "text-warning" : "text-muted-foreground")}>{tokenUse(token, now)}</Text>
    </Text>
  </View>
);

const ACTION_GATE: Record<AccountAction, { permission: PermissionAction; verb: string }> = {
  disable: { permission: "accounts:write", verb: "disable accounts" },
  reactivate: { permission: "accounts:write", verb: "reactivate accounts" },
  restore: { permission: "accounts:write", verb: "restore accounts" },
  remove: { permission: "accounts:delete", verb: "remove accounts" },
};

// Each action asks first with the web's words; the review refetches once it lands, here and on every other screen.
const AccountActions = ({ person }: { person: AccessReviewPerson }) => {
  const actions = accountActions(person, useFetchMe(true).data?.user.id);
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

  if (actions.length === 0) return null;
  return (
    <View className="gap-2">
      {(update.error || remove.error) && <ErrorDisplay error={update.error ?? remove.error} className="px-0" />}
      {!confirm && (
        <View className="flex-row flex-wrap gap-2">
          {actions.map((action) => (
            <ActionButton key={action} {...ACTION_GATE[action]} name={ACCOUNT_ACTION_LABEL[action]} variant="outline" size="sm" disabled={busy} onPress={() => setAsking(action)}>
              <Text>{ACCOUNT_ACTION_LABEL[action]}</Text>
            </ActionButton>
          ))}
        </View>
      )}
      {confirm && (
        <View className="gap-2 rounded-xl bg-card px-4 py-3">
          <Text className="text-body font-medium">{confirm.title}</Text>
          <Text className="text-label text-soft-foreground">{confirm.message}</Text>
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

const STATUS_WORD = { active: "", disabled: "Disabled", removed: "Removed" } as const;

interface AccessReviewRowProps {
  person: AccessReviewPerson;
  open: boolean;
  onToggle: (id: string) => void;
}

// One account by its roles and its last live sign-in, stale ones marked; a tap unfolds its tokens and the account actions.
const AccessReviewRowView = ({ person, open, onToggle }: AccessReviewRowProps) => {
  const now = useClockStore((s) => s.now);
  const name = reviewName(person);
  const roles = person.roles.length ? person.roles.map(reviewRoleText).join(", ") : "No roles";
  const signedIn = person.signed_in_at ? `Signed in ${formatAgo(person.signed_in_at, now)}` : "No live sign-in";
  const status = STATUS_WORD[person.status];
  return (
    <View>
      <Pressable
        role="button"
        aria-label={[name, status, person.stale && "Stale", signedIn, roles].filter(Boolean).join(", ")}
        aria-expanded={open}
        onPress={() => onToggle(person.id)}
        className="min-h-[60px] flex-row items-center gap-3 px-5 py-2 active:bg-accent"
      >
        <PersonAvatar person={{ user_id: person.id, login: person.login, display_name: name, avatar_url: person.avatar_url }} size={38} />
        <View className="min-w-0 flex-1">
          <View className="flex-row items-baseline gap-2">
            <Text numberOfLines={1} className={cn("shrink text-body font-medium tracking-[-0.2px]", person.status !== "active" && "text-muted-foreground")}>
              {name}
            </Text>
            {!!status && <Text className={cn("text-row", person.status === "removed" ? "text-destructive" : "text-muted-foreground")}>{status}</Text>}
          </View>
          <Text numberOfLines={open ? undefined : 1} className="text-row text-muted-foreground">
            {roles}
          </Text>
        </View>
        {person.stale && <Text className="text-row text-warning">Stale</Text>}
        <Icon as={open ? ChevronUp : ChevronDown} className="size-4 text-faint" />
      </Pressable>
      {open && (
        <View className="gap-3 pb-4 pl-[70px] pr-5">
          <Text className="text-row text-muted-foreground">{signedIn}</Text>
          {person.tokens.length > 0 && (
            <View aria-label={`Tokens of ${name}`} className="gap-2">
              {person.tokens.map((token) => (
                <TokenRow key={token.id} token={token} now={now} />
              ))}
            </View>
          )}
          <AccountActions person={person} />
        </View>
      )}
    </View>
  );
};

export const AccessReviewRow = memo(AccessReviewRowView);
