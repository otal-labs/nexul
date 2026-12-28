import { toast } from "sonner";

// Whether the text was copied; a refusal says so. Over plain http a browser offers no clipboard at all.
export const copyText = async (text: string): Promise<boolean> => {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    toast.error("The browser refused the clipboard");
    return false;
  }
};
