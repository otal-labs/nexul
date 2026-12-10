import { Controller, useWatch } from "react-hook-form";

import { Switch } from "@/components/ui/switch";
import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { SettingsRow } from "@/components/settings/SettingsRow";
import { InlineNotice } from "@/components/InlineNotice";
import { useFetchPublishing, usePublishDocFolder } from "@/hooks/DocFolderHooks";
import { sitePath, type DocFolder, type PublishFolderFormData } from "@/models/DocFolder";

interface PublishFolderFormProps {
  folder: DocFolder;
}

// The folder's public site: a switch that publishes or takes it down, whether search engines may index it, and its address once it is up.
export const PublishFolderForm = ({ folder }: PublishFolderFormProps) => {
  const { control, onSubmit } = useFormDialogContext<PublishFolderFormData>();
  const publish = usePublishDocFolder();
  const isPublic = useWatch({ control, name: "public" });
  const { data: reach } = useFetchPublishing();

  onSubmit(async (data) => {
    await publish.mutateAsync({ id: folder.id, ...data });
    return data;
  });

  return (
    <div className="@container">
      {reach?.proxy_untrusted && (
        <InlineNotice tone="warning" title="Set the trusted proxies first">
          This instance sits behind a proxy whose forwarded addresses it doesn't trust, so every reader shares one rate limit and a busy reader slows the site for everyone. Set NEXUL_TRUSTED_PROXIES to its address before you publish.
        </InlineNotice>
      )}
      <SettingsRow
        label="Public"
        description="Anyone with the address reads this folder's docs, and agents read them through its llms.txt and MCP endpoint. Folders inside it stay private. Turned off, the address stops working at once."
        htmlFor="folder-public"
      >
        <Controller control={control} name="public" render={({ field }) => <Switch id="folder-public" checked={field.value} onCheckedChange={field.onChange} />} />
      </SettingsRow>
      <SettingsRow label="Let search engines index it" description="Off, every page asks search engines to leave it out." htmlFor="folder-indexable">
        <Controller
          control={control}
          name="indexable"
          render={({ field }) => <Switch id="folder-indexable" checked={field.value} onCheckedChange={field.onChange} disabled={!isPublic} />}
        />
      </SettingsRow>
      {folder.public && (
        <SettingsRow label="Address" description="Unpublishing and publishing again gives the site a new address.">
          <a href={sitePath(folder.public)} target="_blank" rel="noreferrer" className="font-mono text-xs break-all underline decoration-border underline-offset-4 hover:decoration-current">
            {sitePath(folder.public)}
          </a>
        </SettingsRow>
      )}
    </div>
  );
};
