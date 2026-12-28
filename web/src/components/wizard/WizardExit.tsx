import type { ComponentProps } from "react";

import { Button } from "@/components/ui/button";

type WizardExitProps = Pick<ComponentProps<typeof Button>, "onClick" | "loading" | "children">;

export const WizardExit = (props: WizardExitProps) => <Button variant="ghost" size="sm" className="-mr-2 h-7 px-2 text-muted-foreground" {...props} />;
