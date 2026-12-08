// What the run order reads of a computer (the apps' `Computer` satisfies it).
export interface OrderedComputer {
  id: string;
  position: number;
  unfinished?: boolean | undefined;
  shared?: { in_order?: boolean | undefined } | undefined;
}

// The viewer's run order: their own finished computers and the shared ones they added, by position, their own first on a tie.
export const orderComputers = <C extends OrderedComputer>(computers: C[]): C[] =>
  computers.filter((c) => !c.unfinished && (!c.shared || c.shared.in_order)).sort((a, b) => a.position - b.position || Number(!!a.shared) - Number(!!b.shared));

// The computer picked for @Agent turns, "" for the run order; a pick that left the list reads as the run order.
export const agentComputerPick = (computers: OrderedComputer[] | undefined, picked: string | undefined): string =>
  picked && computers?.some((c) => c.id === picked) ? picked : "";
