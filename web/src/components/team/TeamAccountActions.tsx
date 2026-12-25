import { UserMinus, UserRoundCheck, UserRoundX } from "lucide-react";

import { accountActions, accountConfirm, leavesOwners, type AccountAction } from "@nexul/client-core/accessReview";

import { ActionButton } from "@/components/action/ActionButton";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useReadStoppingDestinations, useReadWithoutOwner, useRemoveAccount, useUpdateAccountStatus } from "@/hooks/TeamHooks";
import type { TeamPerson } from "@/models/Team";
import { personName } from "@/utils/TeamUtility";

// Account status is instance-wide: disabling blocks sign-in everywhere, and each way in has its way back. Changing it
// takes accounts:write and removing an account accounts:delete, each held in any workspace.
// Only what the actions read, so the access review passes its own rows.
type AccountPerson = Pick<TeamPerson, "id" | "login" | "name" | "display_name" | "status"> & { workspaces: readonly unknown[] };

export const TeamAccountActions = ({ person }: { person: AccountPerson }) => {
  const { data: me } = useFetchMe();
  const actions = accountActions(person, me?.user.id);
  const update = useUpdateAccountStatus();
  const remove = useRemoveAccount();
  const withoutOwner = useReadWithoutOwner();
  const stopping = useReadStoppingDestinations();
  const { open: confirm } = useConfirmationDialog();
  const busy = update.isPending || remove.isPending || withoutOwner.isPending || stopping.isPending;
  const name = personName(person);

  // The question each action asks is shared with the phone, so both confirm in the same words.
  // A failed read never blocks the action: the question says it could not check.
  const ask = async (action: AccountAction) => {
    if (!leavesOwners(action)) return confirm(accountConfirm(action, name, person.workspaces.length));
    const [left, stops] = await Promise.all([
      withoutOwner.mutateAsync(person.id).catch(() => undefined),
      stopping.mutateAsync(person.id).catch(() => "unread" as const),
    ]);
    return confirm(accountConfirm(action, name, person.workspaces.length, left, stops));
  };

  const setStatus = async (status: "active" | "disabled", action: AccountAction) => {
    if (await ask(action)) update.mutate({ id: person.id, status });
  };

  const removeAccount = async () => {
    if (await ask("remove")) remove.mutate(person.id);
  };

  if (actions.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-1">
      {actions.includes("disable") && (
        <ActionButton permission="accounts:write" verb="disable accounts" icon={UserRoundX} type="button" variant="ghost" size="sm" className="text-muted-foreground" liveClassName="hover:text-destructive" loading={update.isPending} disabled={busy} onClick={() => void setStatus("disabled", "disable")}>
          Disable
        </ActionButton>
      )}
      {actions.includes("reactivate") && (
        <ActionButton permission="accounts:write" verb="reactivate accounts" icon={UserRoundCheck} type="button" variant="ghost" size="sm" loading={update.isPending} disabled={busy} onClick={() => void setStatus("active", "reactivate")}>
          Reactivate
        </ActionButton>
      )}
      {actions.includes("restore") && (
        <ActionButton permission="accounts:write" verb="restore accounts" icon={UserRoundCheck} type="button" variant="ghost" size="sm" loading={update.isPending} disabled={busy} onClick={() => void setStatus("active", "restore")}>
          Restore
        </ActionButton>
      )}
      {actions.includes("remove") && (
        <ActionButton permission="accounts:delete" verb="remove accounts" icon={UserMinus} type="button" variant="ghost" size="sm" className="text-muted-foreground" liveClassName="hover:text-destructive" loading={remove.isPending} disabled={busy} onClick={() => void removeAccount()}>
          Remove account
        </ActionButton>
      )}
    </div>
  );
};
