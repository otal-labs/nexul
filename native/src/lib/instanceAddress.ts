// Before the instance has an address the server sends the path alone, which the phone reads against its own host.
export const instanceAddress = (url: string, host: string | null | undefined): string => (url.startsWith("/") && host ? `${host}${url}` : url);
