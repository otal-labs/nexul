import { z } from "zod";

// An address the Owner sets that speaks the OpenAI format, as the server returns it: the key never comes back.
export interface ModelService {
  url: string;
  model: string;
  key_set: boolean;
}

export interface ModelServicePatch {
  url: string;
  model: string;
  key?: string;
}

const isAddress = (raw: string) => {
  try {
    const u = new URL(raw);
    return (u.protocol === "https:" || u.protocol === "http:") && u.username === "" && u.password === "" && u.search === "" && u.hash === "";
  } catch {
    return false;
  }
};

export const modelServiceFormSchema = z.object({
  url: z.string().trim().refine(isAddress, "The address up to its version, such as http://localhost:11434/v1"),
  model: z.string().trim().min(1, "Enter the model's name").max(200, "That name is too long"),
  key: z.string().trim(),
});

export type ModelServiceFormData = z.infer<typeof modelServiceFormSchema>;

export const modelServiceValues = (s: ModelService): ModelServiceFormData => ({ url: s.url, model: s.model, key: "" });

// What a test or a save sends: the key only when one was typed, so a blank one keeps the saved key.
export const modelServicePatch = (data: Record<string, string>): ModelServicePatch => {
  const { url = "", model = "", key = "" } = data;
  return { url: url.trim(), model: model.trim(), ...(key.trim() !== "" && { key: key.trim() }) };
};
