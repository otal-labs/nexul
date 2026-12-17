import type { AxiosError } from "axios";

// axios names a deadline that passed ECONNABORTED, or ETIMEDOUT when told to tell it apart from an abort.
export const isTimeout = (error: unknown): boolean => {
  const code = (error as AxiosError | null)?.code;
  return code === "ECONNABORTED" || code === "ETIMEDOUT";
};
