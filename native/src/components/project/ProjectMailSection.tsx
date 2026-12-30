import { View } from "react-native";

import type { ProjectMailAddress } from "@nexul/client-core/projectMail";

import { ActionButton } from "@/components/action/ActionButton";
import { CopyButton } from "@/components/CopyButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchProjectMailAddress, useSetProjectMailAddress } from "@/hooks/ProjectHooks";
import { cn } from "@/lib/utils";

// The project's address for mail that files tickets, the web's Mail card; turning it off is how a leaked one stops.
export const ProjectMailSection = ({ projectId }: { projectId: string }) => {
  const { data, error, isPending } = useFetchProjectMailAddress(projectId);
  const setAddress = useSetProjectMailAddress(projectId);
  return (
    <View className="gap-2">
      <Well title="Mail">
        {isPending && <Skeleton message="Loading the project's address" rows={2} className="px-4" />}
        {error && !data && <ErrorDisplay error={error} className="px-4 pb-3" />}
        {setAddress.error && <ErrorDisplay error={setAddress.error} className="px-4" />}
        {data && <MailFields projectId={projectId} mail={data} busy={setAddress.isPending} onSet={(on) => setAddress.mutate(on)} />}
      </Well>
      <Text className="px-4 text-row text-muted-foreground">{"Mail to this project's address lands in its backlog as a ticket labelled email."}</Text>
      {data && !data.inbound_on && (
        <Text className="px-4 text-row text-muted-foreground">Nothing arrives until an admin turns on inbound mail under Connectors, Email.</Text>
      )}
    </View>
  );
};

interface MailFieldsProps {
  projectId: string;
  mail: ProjectMailAddress;
  busy: boolean;
  onSet: (on: boolean) => void;
}

const MailFields = ({ projectId, mail, busy, onSet }: MailFieldsProps) => (
  <>
    <FactRow label="File mail as tickets">
      <View className={cn("size-2 rounded-full", mail.enabled ? "bg-success" : "bg-muted-foreground")} />
      <Text className="text-label">{mail.enabled ? "On" : "Off"}</Text>
    </FactRow>
    <View className="gap-2 px-4 pb-3 pt-1">
      {mail.address && (
        <>
          <Text className="text-label text-muted-foreground">Address</Text>
          <Text selectable className="font-mono text-row">
            {mail.address}
          </Text>
          <Text className="text-row text-muted-foreground">Anyone who has it can file a ticket. Turn it off and on for a new one.</Text>
        </>
      )}
      {mail.dropped_last_hour > 0 && (
        <View className="flex-row items-center gap-2">
          <View className="size-2 rounded-full bg-warning-mark" />
          <Text className="text-row text-warning">{`${mail.dropped_last_hour} ${mail.dropped_last_hour === 1 ? "mail" : "mails"} dropped in the last hour`}</Text>
        </View>
      )}
      <View className="flex-row flex-wrap gap-2">
        {mail.address && <CopyButton value={mail.address} what="project mail address" />}
        <ActionButton
          permission="projects:write"
          projectId={projectId}
          verb="file mail as tickets"
          name={mail.enabled ? "Turn off" : "Turn on"}
          variant="outline"
          size="sm"
          onPress={() => onSet(!mail.enabled)}
          aria-busy={busy}
        >
          <Text>{mail.enabled ? "Turn off" : "Turn on"}</Text>
        </ActionButton>
      </View>
    </View>
  </>
);
