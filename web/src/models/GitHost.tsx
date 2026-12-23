import { z } from "zod";

const isHostAddress = (raw: string) => {
  try {
    const u = new URL(raw);
    return (u.protocol === "https:" || u.protocol === "http:") && u.username === "" && u.password === "" && u.search === "" && u.hash === "";
  } catch {
    return false;
  }
};

// Editing never shows a stored token: a blank field keeps it, and the row's menu forgets the optional ones.
export const gitHostFormSchema = (editing: boolean) =>
  z.object({
    address: z.string().trim().refine((v) => editing || isHostAddress(v), "The address its people sign in at, such as https://git.example.com"),
    token: z.string().trim().refine((v) => editing || v !== "", "An access token of the bot account"),
    clone_token: z.string().trim(),
    ca_cert: z.string().trim(),
  });

export type GitHostFormData = z.infer<ReturnType<typeof gitHostFormSchema>>;

export type GitHostPatch = Partial<Omit<GitHostFormData, "address">>;

export const gitHostFormValues: GitHostFormData = { address: "", token: "", clone_token: "", ca_cert: "" };

export const gitHostPatchOf = (data: GitHostFormData): GitHostPatch => ({
  ...(data.token !== "" && { token: data.token }),
  ...(data.clone_token !== "" && { clone_token: data.clone_token }),
  ...(data.ca_cert !== "" && { ca_cert: data.ca_cert }),
});

// A token sent to an http address can be read on the way there.
export const sendsInTheClear = (address: string) => address.trim().toLowerCase().startsWith("http://");
