import { ArrowRightLeft } from "lucide-react";

import { destinationsNote, ownerNote } from "@nexul/client-core/accessReview";

import { Microheader } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { useMoveSsoSignIn, usePublicSso } from "@/ee/hooks/SsoHooks";
import { useHasInstancePermission } from "@/hooks/AccessHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useFetchTeam, useReadStoppingDestinations, useReadWithoutOwner } from "@/hooks/TeamHooks";
import type { TeamPerson } from "@/models/Team";
import { loginHandle } from "@/models/User";
import { personName } from "@/utils/TeamUtility";

// The Team sends the single sign-on identity among the providers, though Provider names only the ones with a mark.
const providersOf = (person: TeamPerson): readonly string[] => person.providers;

// An account a first sign-in through the provider made: single sign-on, stored under its protocol, is its only way in.
const onlySso = (person: TeamPerson, protocol: string): boolean => providersOf(person).length === 1 && providersOf(person)[0] === protocol;

// Whether the person signs in through the provider; for a holder of sign_ins:move, also the way to move that sign-in here
// from the duplicate account a first sign-in made.
export const TeamSsoRow = ({ person }: { person: TeamPerson }) => {
  const { data: sso } = usePublicSso();
  const { data: team } = useFetchTeam();
  const canMove = useHasInstancePermission("sign_ins:move");
  const move = useMoveSsoSignIn();
  const withoutOwner = useReadWithoutOwner();
  const stopping = useReadStoppingDestinations();
  const { open: confirm } = useConfirmationDialog();
  if (!sso?.active) return null;
  const linked = providersOf(person).includes(sso.protocol);
  const duplicates = (team?.people ?? []).filter((other) => other.id !== person.id && other.status !== "removed" && onlySso(other, sso.protocol));
  if (!linked && (!canMove || duplicates.length === 0)) return null;
  const name = personName(person);

  const moveFrom = async (duplicate: TeamPerson) => {
    const [left, stops] = await Promise.all([
      withoutOwner.mutateAsync(duplicate.id).catch(() => undefined),
      stopping.mutateAsync(duplicate.id).catch(() => "unread" as const),
    ]);
    const ok = await confirm({
      title: `Move ${loginHandle(duplicate.login)} to ${name}?`,
      message: `Signing in through ${sso.name} as ${duplicate.login} opens ${name}'s account from now on. The other account is disabled and signed out, and what it made stays.${destinationsNote(stops)}${ownerNote(left)}`,
      confirmLabel: "Move sign-in",
    });
    if (ok) move.mutate({ from: duplicate.id, to: person.id });
  };

  return (
    <section aria-labelledby="team-sso-title" className="flex flex-wrap items-center justify-between gap-2 px-6 pb-4">
      <Microheader id="team-sso-title">Single sign-on</Microheader>
      {linked && <span className="text-sm text-muted-foreground">Signs in through {sso.name}</span>}
      {!linked && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button type="button" variant="outline" size="sm" loading={move.isPending || withoutOwner.isPending || stopping.isPending}>
              <ArrowRightLeft aria-hidden />
              Move from another account
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-56">
            {duplicates.map((duplicate) => (
              <DropdownMenuItem key={duplicate.id} onSelect={() => void moveFrom(duplicate)}>
                <span className="min-w-0 truncate">{personName(duplicate)}</span>
                <span className="ml-auto truncate font-mono text-xs text-muted-foreground">{duplicate.login}</span>
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </section>
  );
};
