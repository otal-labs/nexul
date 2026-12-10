import { DocShareLinkCreate } from "@/components/doc/DocShareLinkCreate";
import { DocShareLinkRow } from "@/components/doc/DocShareLinkRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchDocShareLinks } from "@/hooks/DocShareLinkHooks";
import type { Doc } from "@/models/Doc";

interface DocShareDialogProps {
  doc: Doc;
  onClose: () => void;
}

// A doc's read-only links: a new one shows its address once, and each live one says who made it, when it ends and was last opened.
export const DocShareDialog = ({ doc, onClose }: DocShareDialogProps) => {
  const { data: links, error, isPending } = useFetchDocShareLinks(doc.id);
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Share link</DialogTitle>
          <DialogDescription>Anyone with a link reads this doc without signing in: its text only, with no comments, files or names. Links to private docs show as “(private link)”.</DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-4">
          <DocShareLinkCreate doc={doc} />
          {isPending && <LoadingDisplay />}
          {error && <ErrorDisplay error={error} title="Couldn't load the links." />}
          {links && links.length === 0 && <NoDataDisplay message="No live links" />}
          {links && links.length > 0 && (
            <ul className="divide-y divide-border rounded-md border border-border" aria-label="Live links">
              {links.map((link) => (
                <DocShareLinkRow key={link.id} doc={doc} link={link} />
              ))}
            </ul>
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
};
