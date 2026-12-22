import { zodResolver } from "@hookform/resolvers/zod";
import { useId } from "react";
import { useForm, useWatch } from "react-hook-form";

import type { NewServiceAccount, NewServiceAnswers } from "@nexul/client-core/newService";

import { FormInput } from "@/components/FormInput";
import { MachinePicker } from "@/components/MachinePicker";
import { ActionButton } from "@/components/action/ActionButton";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { FormSelect } from "@/components/ticket/FormSelect";
import { CandidateChoice } from "@/components/wizard/CandidateChoice";
import { NewServiceAccessNotice } from "@/components/wizard/NewServiceAccessNotice";
import { WizardFooter } from "@/components/wizard/WizardFooter";
import { useFetchDnsZones } from "@/hooks/DnsHooks";
import { soleItem } from "@/models/DNS";
import { answersFrom, NewServiceFormSchema, routeOf, type NewServiceFormData } from "@/models/NewService";
import type { ScanResult } from "@/models/Repository";

interface NewServiceSettingsStepProps {
  template: string;
  projectId: string;
  scan: ScanResult;
  accounts: NewServiceAccount[];
  // What was filled in before, when the person came back to change it.
  before: NewServiceFormData | null;
  onDone: (answers: NewServiceAnswers, form: NewServiceFormData) => void;
  onBack: () => void;
}

export const NewServiceSettingsStep = ({ template, projectId, scan, accounts, before, onDone, onBack }: NewServiceSettingsStepProps) => {
  const formId = useId();
  const { data: zones, error: zonesError } = useFetchDnsZones();
  const first = scan.candidates[0];
  const form = useForm<NewServiceFormData>({
    defaultValues: before ?? {
      owner: soleItem(accounts)?.login ?? "",
      name: "",
      visibility: "private",
      machine: "",
      path: first?.path ?? "",
      subdomain: "",
      zone: "",
      ...routeOf(first),
    },
    resolver: zodResolver(NewServiceFormSchema),
  });
  const [owner, path, zone] = useWatch({ control: form.control, name: ["owner", "path", "zone"] });
  const account = accounts.find((a) => a.login === owner);
  const candidate = scan.candidates.find((c) => c.path === path);
  const services = candidate?.kind === "compose" ? candidate.services : [];

  return (
    <form id={formId} onSubmit={form.handleSubmit((data) => onDone(answersFrom(template, data), data))} className="space-y-5">
      <div className="grid gap-4 sm:grid-cols-2">
        <FormSelect control={form.control} name="owner" label="GitHub account" placeholder="Choose an account…" options={accounts.map((a) => ({ value: a.login, label: a.login }))} />
        <FormInput control={form.control} name="name" label="Repository name" placeholder="orders" />
      </div>
      {account && <NewServiceAccessNotice account={account} />}
      <div className="grid gap-4 sm:grid-cols-2">
        <FormSelect
          control={form.control}
          name="visibility"
          label="Visibility"
          options={[
            { value: "private", label: "Private" },
            { value: "public", label: "Public" },
          ]}
        />
        <MachinePicker control={form.control} name="machine" />
      </div>
      {scan.candidates.length > 1 && candidate && (
        <CandidateChoice
          candidates={scan.candidates}
          value={candidate}
          onChange={(next) => {
            const route = routeOf(next);
            form.setValue("path", next.path);
            form.setValue("service", route.service);
            form.setValue("port", route.port);
          }}
        />
      )}
      {zones && zones.length > 0 && (
        <div className="grid gap-4 sm:grid-cols-2">
          <FormInput control={form.control} name="subdomain" label="Subdomain" placeholder="orders" />
          <FormSelect control={form.control} name="zone" label="Zone" placeholder="No hostname" options={zones.map((z) => ({ value: z.name, label: z.name }))} />
        </div>
      )}
      {(zonesError || zones?.length === 0) && <SettingsHint>No domains connected, so it gets no hostname. You can add one on its stack later.</SettingsHint>}
      {zone && (
        <div className="grid gap-4 sm:grid-cols-2">
          {services.length > 1 && <FormSelect control={form.control} name="service" label="Service" options={services.map((s) => ({ value: s.name, label: s.name }))} />}
          <FormInput control={form.control} name="port" label="Port" type="number" />
        </div>
      )}
      <WizardFooter onBack={onBack}>
        <ActionButton permission={["projects:create", "projects:write", "stacks:write", "deploys:write"]} projectId={projectId} verb="start services" type="submit" form={formId}>
          Review
        </ActionButton>
      </WizardFooter>
    </form>
  );
};
