import { useId, type ReactNode } from "react";

import { microheaderClass } from "@/components/Microheader";

interface TicketWorkSectionProps {
  title: string;
  children: ReactNode;
}

// One part of what is going on on a ticket, under its body at the column's full width; rows bleed 8px so text lines up with the body.
export const TicketWorkSection = ({ title, children }: TicketWorkSectionProps) => {
  const headingId = useId();
  return (
    <section aria-labelledby={headingId} className="@container/work mt-8 border-t border-border pt-6">
      <div className="-mx-2 space-y-2">
        <h2 id={headingId} className={`${microheaderClass} px-2`}>
          {title}
        </h2>
        {children}
      </div>
    </section>
  );
};
